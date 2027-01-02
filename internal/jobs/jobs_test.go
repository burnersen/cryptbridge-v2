// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/drive"
)

func wait(t *testing.T, r *Runner, id string) Job {
	t.Helper()
	for i := 0; i < 500; i++ {
		if j, ok := r.Get(id); ok && j.State != Running {
			return j
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job %s did not end", id)
	return Job{}
}

func TestJobsEndFailAndStop(t *testing.T) {
	r := New(context.Background())
	ok := r.Start(Job{Kind: "copy"}, func(ctx context.Context, p *drive.Progress) error { return nil })
	bad := r.Start(Job{Kind: "move"}, func(ctx context.Context, p *drive.Progress) error { return errors.New("broken") })
	slow := r.Start(Job{Kind: "trash"}, func(ctx context.Context, p *drive.Progress) error {
		<-ctx.Done()
		return ctx.Err()
	})
	if j := wait(t, r, ok); j.State != Done {
		t.Fatalf("ok: %+v", j)
	}
	if j := wait(t, r, bad); j.State != Failed || j.Error == nil {
		t.Fatalf("bad: %+v", j)
	}
	if len(r.Busy()) == 0 || !r.Cancel(slow) {
		t.Fatal("the slow job should run and stop")
	}
	if j := wait(t, r, slow); j.State != Cancelled || j.Error != nil {
		t.Fatalf("stopped: %+v", j)
	}
	if r.Cancel(slow) {
		t.Fatal("a finished job can not be stopped")
	}
	all := len(r.List())
	r.Clear(func(Job) bool { return false })
	if len(r.List()) != all {
		t.Fatalf("cleared what it may not: %+v", r.List())
	}
	r.Clear(func(Job) bool { return true })
	if len(r.List()) != 0 {
		t.Fatalf("cleared: %+v", r.List())
	}
}

// A job that records can be asked to end and keep what it has.
func TestJobFinish(t *testing.T) {
	r := New(context.Background())
	id := r.Start(Job{Kind: "fetch"}, func(ctx context.Context, p *drive.Progress) error {
		select {
		case <-Finishing(ctx):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	if !r.Finish(id) || !r.Finish(id) || r.Finish("none") {
		t.Error("a running job can be asked, also twice")
	}
	if j := wait(t, r, id); j.State != Done || r.Finish(id) {
		t.Errorf("%+v", j)
	}
	if Finishing(context.Background()) != nil {
		t.Error("nothing to end outside of a job")
	}
}

// A job shows its live state while it runs, and keeps the last one.
func TestJobLive(t *testing.T) {
	r := New(context.Background())
	shown, goOn := make(chan struct{}), make(chan struct{})
	id := r.StartLive(Job{Kind: "shrink"}, func(ctx context.Context, _ *drive.Progress, steps Steps, live Live) error {
		steps("convert", 0.5)
		live(map[string]int{"crf": 24})
		close(shown)
		<-goOn
		live(map[string]int{"crf": 25})
		return nil
	})
	<-shown
	if j, _ := r.Get(id); j.Step != "convert" || j.Live.(map[string]int)["crf"] != 24 {
		t.Fatalf("running: %+v", j)
	}
	close(goOn)
	if j := wait(t, r, id); j.State != Done || j.Live.(map[string]int)["crf"] != 25 {
		t.Fatalf("done: %+v", j)
	}
	if j, _ := r.Get(r.Start(Job{Kind: "copy"}, func(context.Context, *drive.Progress) error { return nil })); j.Live != nil {
		t.Fatalf("a plain job has no live state: %+v", j)
	}
}

// A break: the job hears of it and of the end of it, and a job that goes on
// after a restart does not put one off.
func TestPause(t *testing.T) {
	r := New(context.Background())
	said := make(chan string)
	id := r.Start(Job{Kind: "fetch", Pauses: true, Lasts: true}, func(ctx context.Context, _ *drive.Progress) error {
		for range 3 {
			on, next := Paused(ctx)
			said <- map[bool]string{true: "paused", false: "on"}[on]
			<-next
		}
		Hold(ctx, true)
		said <- "hold"
		<-ctx.Done()
		return ctx.Err()
	})
	if got := <-said; got != "on" || len(r.Busy()) > 0 || !r.Pause(id, true) {
		t.Fatal(got)
	}
	if j, _ := r.Get(id); <-said != "paused" || !j.Paused || !r.Pause(id, false) {
		t.Fatal("not paused")
	}
	if <-said != "on" || !r.Pause(id, false) || <-said != "hold" || len(r.Busy()) == 0 { // "try now"
		t.Fatal("does not go on")
	}
	r.Cancel(id)
	r.Wait()
	other := r.Start(Job{Kind: "copy"}, func(ctx context.Context, _ *drive.Progress) error { <-ctx.Done(); return ctx.Err() })
	if r.Pause(other, true) || len(r.Busy()) == 0 || r.Pause("x", true) {
		t.Error("a job that knows no break")
	}
	r.Cancel(other)
	if on, next := Paused(context.Background()); on || next != nil {
		t.Error("outside of a job")
	}
}
