// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package jobs runs long changes of a vault in the background: moving,
// copying, the trash. The page asks for their state, shows the progress
// and can stop them. A job keeps running while the page is locked.
package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/rclone/rclone/fs/accounting"
	"github.com/rclone/rclone/fs/rc"

	"github.com/burnersen/CryptCentral/internal/drive"
)

// keepDone is how many finished jobs stay in the list.
const keepDone = 20

// State of a job.
const (
	Running   = "running"
	Done      = "done"
	Failed    = "failed"
	Cancelled = "cancelled"
)

// ErrStopped is the cause of a job's context when the user stopped it
// (Cancel), so the job can tell that from the end of the program.
var ErrStopped = errors.New("the job was stopped")

// Job is what the page sees of a job.
type Job struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // move, copy, delete, rename, mp4, cut, fetch, shrink, repair, upload
	// Owner is the id of the account that started the job, "" for the
	// owner of the program; By is the account's name then. Who sees a job
	// is decided by the server (mayJob), which also tells the page By.
	Owner  string `json:"-"`
	By     string `json:"-"`
	Vault  string `json:"vault"`
	Target string `json:"target,omitempty"` // vault the files go to
	Dir    string `json:"dir,omitempty"`    // folder they go to
	Title  string `json:"title"`            // name of the first item
	Count  int    `json:"count"`            // items asked for
	State  string `json:"state"`
	Files  int64  `json:"files"`
	Done   int64  `json:"done"`
	Bytes  int64  `json:"bytes"`
	Moved  int64  `json:"moved"` // bytes transferred so far
	// Step and Share: a job of several steps (mp4: download, wait,
	// convert, save) says which one runs and how far it is (0 to 1; -1:
	// not known).
	Step  string  `json:"step,omitempty"`
	Share float64 `json:"share"`
	// Live is what a job shows beyond its step (shrink: the file now,
	// Auto-CQ's tries, the outcomes so far); it stays when the job ends.
	Live any `json:"live,omitempty"`
	// Paused: the user wants a break (Pause); a job that knows no break
	// (Pauses) is never paused.
	Paused bool `json:"paused,omitempty"`
	Pauses bool `json:"pauses,omitempty"`
	// Lasts: the job goes on by itself after a restart of the program, so it
	// is no reason to put one off (Busy), except while it says so (Hold).
	Lasts   bool      `json:"-"`
	Error   error     `json:"-"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended"`
}

type job struct {
	Job
	prog   drive.Progress
	cancel context.CancelCauseFunc
	finish chan struct{}
	change chan struct{} // closed and made anew by every Pause
	hold   bool
}

type finishKey struct{}

type selfKey struct{}

// self is a job as its own function sees it.
type self struct {
	r *Runner
	j *job
}

// Paused says whether the job of ctx is to take a break. next is closed when
// the user has pressed Pause or Go on, also when that changes nothing: a job
// that waits for something tries again then.
func Paused(ctx context.Context) (on bool, next <-chan struct{}) {
	me, ok := ctx.Value(selfKey{}).(self)
	if !ok {
		return false, nil
	}
	me.r.mu.Lock()
	defer me.r.mu.Unlock()
	return me.j.Paused, me.j.change
}

// Hold says whether a restart of the program would cost the job of ctx
// something just now, although it goes on afterwards (Job.Lasts).
func Hold(ctx context.Context, on bool) {
	if me, ok := ctx.Value(selfKey{}).(self); ok {
		me.r.mu.Lock()
		me.j.hold = on
		me.r.mu.Unlock()
	}
}

// Finishing tells a job that it should come to an end and keep what it has
// (Finish): the recording of a live stream. nil outside of a job.
func Finishing(ctx context.Context) <-chan struct{} {
	c, _ := ctx.Value(finishKey{}).(chan struct{}) // not there: nil, which never tells
	return c
}

// Runner holds the jobs.
type Runner struct {
	ctx  context.Context
	mu   sync.Mutex
	jobs map[string]*job
	wg   sync.WaitGroup
}

// New makes a runner; ctx ends every job.
func New(ctx context.Context) *Runner {
	return &Runner{ctx: ctx, jobs: map[string]*job{}}
}

// Steps tells which step of a job runs and how far it is.
type Steps func(step string, share float64)

// Start runs fn as a new job and returns its id. fn gets the progress to
// count on; its context ends when the job is stopped.
func (r *Runner) Start(info Job, fn func(ctx context.Context, prog *drive.Progress) error) string {
	return r.StartSteps(info, func(ctx context.Context, prog *drive.Progress, _ Steps) error { return fn(ctx, prog) })
}

// GroupPrefix starts the name of a job's stats group in rclone's
// accounting; internal/app counts the transfers of these groups too.
const GroupPrefix = "job-"

// StartSteps is Start for a job that tells its steps.
func (r *Runner) StartSteps(info Job, fn func(ctx context.Context, prog *drive.Progress, steps Steps) error) string {
	return r.StartLive(info, func(ctx context.Context, prog *drive.Progress, steps Steps, _ Live) error {
		return fn(ctx, prog, steps)
	})
}

// Live sets Job.Live. The value must not change afterwards: give a copy.
type Live func(v any)

// StartLive is StartSteps for a job that shows more (Job.Live).
func (r *Runner) StartLive(info Job, fn func(ctx context.Context, prog *drive.Progress, steps Steps, live Live) error) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails (Go 1.24 and newer)
	id := hex.EncodeToString(b)
	ctx, cancel := context.WithCancelCause(accounting.WithStatsGroup(r.ctx, GroupPrefix+id))
	j := &job{Job: info, cancel: cancel, finish: make(chan struct{}, 1), change: make(chan struct{})}
	ctx = context.WithValue(context.WithValue(ctx, finishKey{}, j.finish), selfKey{}, self{r, j})
	j.ID, j.State, j.Started = id, Running, time.Now()
	steps := func(step string, share float64) {
		r.mu.Lock()
		j.Step, j.Share = step, share
		r.mu.Unlock()
	}
	live := func(v any) {
		r.mu.Lock()
		j.Live = v
		r.mu.Unlock()
	}
	r.mu.Lock()
	r.jobs[id] = j
	r.trim()
	r.mu.Unlock()
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		err := fn(ctx, &j.prog, steps, live)
		moved := accounting.StatsGroup(ctx, GroupPrefix+id).GetBytes()
		cancel(nil)
		r.mu.Lock()
		j.Moved = moved
		j.Ended = time.Now()
		switch {
		case err == nil:
			j.State = Done
		case j.State == Cancelled:
			// stopped by the user: what was done stays done
		default:
			j.State, j.Error = Failed, err
		}
		r.mu.Unlock()
		// Only now: a running job's progress reads its group.
		if call := rc.Calls.Get("core/stats-delete"); call != nil {
			_, _ = call.Fn(context.Background(), rc.Params{"group": GroupPrefix + id}) // ignore: only frees memory
		}
	}()
	return id
}

// trim forgets the oldest finished jobs. Call with r.mu held.
func (r *Runner) trim() {
	var done []*job
	for _, j := range r.jobs {
		if j.State != Running {
			done = append(done, j)
		}
	}
	if len(done) <= keepDone {
		return
	}
	sort.Slice(done, func(a, b int) bool { return done[a].Ended.Before(done[b].Ended) })
	for _, j := range done[:len(done)-keepDone] {
		delete(r.jobs, j.ID)
	}
}

// List returns all jobs, newest first, with their progress now.
func (r *Runner) List() []Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Job, 0, len(r.jobs))
	for _, j := range r.jobs {
		out = append(out, r.snapshot(j))
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Started.After(out[b].Started) })
	return out
}

// Get returns one job.
func (r *Runner) Get(id string) (Job, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[id]
	if !ok {
		return Job{}, false
	}
	return r.snapshot(j), true
}

func (r *Runner) snapshot(j *job) Job {
	out := j.Job
	out.Done, out.Files, out.Bytes = j.prog.Counts()
	if j.State == Running {
		out.Moved = accounting.StatsGroup(r.ctx, GroupPrefix+j.ID).GetBytes()
	}
	return out
}

// Cancel stops a running job. What it did until then stays done.
func (r *Runner) Cancel(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[id]
	if !ok || j.State != Running {
		return false
	}
	j.State = Cancelled
	j.cancel(ErrStopped)
	return true
}

// Pause lets a running job take a break (on) or go on.
func (r *Runner) Pause(id string, on bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[id]
	if !ok || j.State != Running || !j.Pauses {
		return false
	}
	j.Paused = on
	close(j.change)
	j.change = make(chan struct{})
	return true
}

// Finish asks a running job to come to an end and keep what it has
// (Finishing). A job that has nothing to end goes on.
func (r *Runner) Finish(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[id]
	if !ok || j.State != Running {
		return false
	}
	select {
	case j.finish <- struct{}{}:
	default: // asked already
	}
	return true
}

// Clear forgets the finished jobs that may says yes to.
func (r *Runner) Clear(may func(Job) bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, j := range r.jobs {
		if j.State != Running && may(j.Job) {
			delete(r.jobs, id)
		}
	}
}

// Busy gives the jobs a restart of the program would end, the oldest first.
func (r *Runner) Busy() []Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Job
	for _, j := range r.jobs {
		if j.State == Running && (!j.Lasts || j.hold) {
			out = append(out, j.Job)
		}
	}
	slices.SortFunc(out, func(a, b Job) int { return a.Started.Compare(b.Started) })
	return out
}

// Wait waits until every job has ended (after ctx of New ended).
func (r *Runner) Wait() { r.wg.Wait() }
