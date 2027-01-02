// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Converting videos to H.265 or AV1 (0.35, the user's wish), with
// CloudForge's core through package shrink. The page lists the chosen
// videos (POST /api/files/names/list), asks what would become of each
// (POST /api/shrink/look: ffprobe reads the headers through a local
// address, nothing is fetched), and starts the job (POST /api/shrink/start).
// The job fetches one video at a time into the work folder, converts and
// checks it there, saves the result next to the original under its clean
// name, and deletes the original only when asked and only once the result
// is checked and saved. One conversion runs at a time (shrinkSlot), beside
// the quick jobs of FFmpeg (MP4, cutting), and streaming has the upper
// hand: the computing runs at the lowest priority (shrink.Prepare), the
// fetching and saving crawl while a film plays (package yield).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rclone/rclone/lib/diskusage"

	"github.com/burnersen/CryptCentral/internal/cleanname"
	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/jobs"
	"github.com/burnersen/CryptCentral/internal/repair"
	"github.com/burnersen/CryptCentral/internal/shrink"
	"github.com/burnersen/CryptCentral/internal/userr"
)

const (
	// shrinkLookMax: the most videos one look asks for; the page asks in
	// small batches, so the list fills while it reads.
	shrinkLookMax = 8
	// shrinkRoom: what the work folder needs besides twice the video
	// (the video and its result): the measuring windows.
	shrinkRoom = 1 << 30
)

// shrinkSettings are the owner's settings, CloudForge's when none were saved.
func (s *Server) shrinkSettings() shrink.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prefs.Shrink == nil {
		return shrink.Defaults()
	}
	return s.prefs.Shrink.Clean()
}

// apiShrinkSettings: GET /api/shrink/settings, for the owner and
// administrators (they see what a start would use).
func (s *Server) apiShrinkSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"settings":     s.shrinkSettings(),
		"defaults":     shrink.Defaults(),
		"presetsHevc":  shrink.PresetsHEVC,
		"presetsNvenc": shrink.PresetsNVENC,
		"resolutions":  shrink.Resolutions,
	})
}

// apiSetShrinkSettings: POST /api/shrink/settings {settings}, for the owner
// and, since 0.36.1 (the user's wish), administrators.
func (s *Server) apiSetShrinkSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Settings shrink.Settings `json:"settings"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	set := req.Settings.Clean()
	s.mu.Lock()
	p := s.prefs
	s.mu.Unlock()
	p.Shrink = &set
	if err := s.savePrefs(p); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The settings could not be saved.", "The log has the details."))
		return
	}
	writeJSON(w, map[string]any{"settings": set, "saved": true})
}

// shrinkLooked is what the page shows of one video before a start.
type shrinkLooked struct {
	shrink.Verdict
	Size int64 `json:"size"`
}

// apiShrinkLook: POST /api/shrink/look {vault, paths}: what converting
// would do with each video, read from its headers.
func (s *Server) apiShrinkLook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string   `json:"vault"`
		Paths []string `json:"paths"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := checkPaths(req.Paths); err != nil || len(req.Paths) > shrinkLookMax {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	who := whoOf(r)
	for _, p := range req.Paths {
		if !who.sees(req.Vault, drive.MustClean(p)) {
			s.fail(w, r, errNotShared())
			return
		}
	}
	probe, ok := s.ffmpeg.ProbePath()
	if !ok {
		s.fail(w, r, errNoProbe())
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	set, rules := s.shrinkSettings(), s.nameRules()
	names := folderNames{d: d}
	out := map[string]shrinkLooked{}
	for _, p := range req.Paths {
		p = drive.MustClean(p)
		e, err := d.Stat(p)
		if err != nil || e.Dir {
			out[p] = shrinkLooked{Verdict: shrink.Verdict{Reason: shrink.StaysUnread}}
			continue
		}
		v, err := s.shrinkLook(r.Context(), d, p, e.Modified, probe, set, shrink.Ask{Rules: rules, Taken: names.taken(path.Dir(p))})
		if err != nil && r.Context().Err() == nil {
			s.log.Info("shrink: a video could not be read", "err", err)
		}
		out[p] = shrinkLooked{Verdict: v, Size: e.Size}
	}
	writeJSON(w, map[string]any{"looked": out})
}

// errNoProbe: FFmpeg came without ffprobe (0.34 and earlier), or is not there.
func errNoProbe() error {
	return userr.New(http.StatusConflict, "FFmpeg is needed for converting.", "Download it first.")
}

// shrinkLook lets ffprobe read the headers of the video p through a local
// address of its own, as FFmpeg reads films for the other jobs.
func (s *Server) shrinkLook(ctx context.Context, d *drive.Drive, p string, modified time.Time, probe string,
	set shrink.Settings, a shrink.Ask) (shrink.Verdict, error) {
	if ctx.Err() != nil {
		return shrink.Verdict{Reason: shrink.StaysUnread}, ctx.Err()
	}
	addr, stop, err := ffmpeg.Serve(s.opener(d, p), modified)
	if err != nil {
		return shrink.Verdict{Reason: shrink.StaysUnread}, err
	}
	defer stop()
	return shrink.Look(probe, addr, path.Base(p), set, a)
}

// folderNames lists each folder once and says which names it holds.
type folderNames struct {
	d    *drive.Drive
	seen map[string]map[string]bool
}

// taken is the question for the folder dir: is this name there already
// (case does not count, as on most clouds)?
func (f *folderNames) taken(dir string) func(string) bool {
	if dir == "." {
		dir = ""
	}
	if f.seen == nil {
		f.seen = map[string]map[string]bool{}
	}
	names, ok := f.seen[dir]
	if !ok {
		names = map[string]bool{}
		if list, err := f.d.List(dir); err == nil {
			for _, e := range list {
				names[strings.ToLower(e.Name)] = true
			}
		}
		f.seen[dir] = names
	}
	return func(name string) bool { return names[strings.ToLower(name)] }
}

// apiShrinkStart: POST /api/shrink/start {vault, paths, delete, force}: the
// job. delete removes each original once its result is checked and saved;
// force are the paths that are measured although they carry CloudForge's
// mark (the tick "Convert anyway" of a video measured before).
func (s *Server) apiShrinkStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault  string   `json:"vault"`
		Paths  []string `json:"paths"`
		Delete bool     `json:"delete"`
		Force  []string `json:"force"`
	}
	if err := readList(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := checkPaths(req.Paths); err != nil {
		s.fail(w, r, err)
		return
	}
	who := whoOf(r)
	paths := make([]string, len(req.Paths))
	for i, p := range req.Paths {
		paths[i] = drive.MustClean(p)
		if paths[i] == "" || !who.sees(req.Vault, paths[i]) {
			s.fail(w, r, errNotShared())
			return
		}
	}
	if !s.ffmpeg.Info().Available {
		s.fail(w, r, errNoFFmpeg())
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	force := map[string]bool{}
	for _, p := range req.Force {
		force[drive.MustClean(p)] = true
	}
	t := shrinkTask{d: d, vault: req.Vault, paths: paths, set: s.shrinkSettings(), rules: s.nameRules(), delete: req.Delete, force: force}
	writeJSON(w, map[string]string{"job": s.startShrink(r, t)})
}

// startShrink starts the job t for the sender of r.
func (s *Server) startShrink(r *http.Request, t shrinkTask) string {
	info := jobOf(r, jobs.Job{Kind: "shrink", Vault: t.vault, Count: len(t.paths), Title: path.Base(t.paths[0])})
	return s.jobs.StartLive(info, func(ctx context.Context, _ *drive.Progress, steps jobs.Steps, live jobs.Live) error {
		err := s.shrinkJob(ctx, t, steps, live)
		if err != nil && !errors.Is(err, context.Canceled) {
			s.log.Warn("job failed", "kind", "shrink", "err", err)
		}
		return err
	})
}

// shrinkTask is what a job was asked to do.
type shrinkTask struct {
	d      *drive.Drive
	vault  string
	paths  []string
	set    shrink.Settings
	rules  cleanname.Rules // of the names of the results
	delete bool
	force  map[string]bool // measured although marked (CloudForge's .cf)
	// doubled: videos with regularly doubled pictures (repair.go), which
	// only converting takes out: converted also when they do not get smaller.
	doubled bool
}

// shrinkJob converts the videos one after another. A video that fails
// leaves its original as it was, and the job goes on with the next.
func (s *Server) shrinkJob(ctx context.Context, t shrinkTask, steps jobs.Steps, live jobs.Live) error {
	rep := shrink.NewReporter(len(t.paths), func(l shrink.Live) {
		live(l)
		steps(l.Step, l.Share)
	}, func(line string) { s.log.Info("shrink: " + strings.TrimSpace(line)) })
	tools, done, err := s.shrinkReady(ctx, rep)
	if err != nil {
		return err
	}
	defer done()
	work, err := s.newWork("shrink-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work) // ignore the error: emptied at the next start
	conv := shrink.NewConverter(t.set, tools, work)
	rep.SetEncoder(conv.Encoder())
	names := folderNames{d: t.d}
	failed := 0
	for i, p := range t.paths {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		o := s.shrinkOne(ctx, t, p, i+1, conv, rep, work, &names)
		if ctx.Err() != nil && !o.Converted {
			return ctx.Err() // stopped: the video is not done, nothing to show of it
		}
		rep.Finish(o)
		if o.Error != "" {
			failed++
		}
	}
	switch {
	case failed == 1:
		return userr.New(http.StatusUnprocessableEntity, "One video could not be converted.", "Its original is unchanged. The log has the details.")
	case failed > 1:
		return userr.New(http.StatusUnprocessableEntity, "{n} videos could not be converted.", "Their originals are unchanged. The log has the details.").
			With("n", strconv.Itoa(failed))
	}
	return nil
}

// shrinkReady downloads FFmpeg with ffprobe when they are not there (an
// FFmpeg of 0.34 gets its ffprobe) and waits for the turn of this job:
// one conversion at a time. done gives the turn back.
func (s *Server) shrinkReady(ctx context.Context, rep *shrink.Reporter) (shrink.Tools, func(), error) {
	if _, ok := s.ffmpeg.ProbePath(); !ok {
		rep.SetStep(shrink.StepFFmpeg, 0)
		_, err := s.ffmpeg.InstallProbe(ctx, func(done, total int64) {
			if total > 0 {
				rep.SetStep(shrink.StepFFmpeg, float64(done)/float64(total))
			}
		})
		if err != nil {
			if ctx.Err() != nil {
				return shrink.Tools{}, nil, ctx.Err()
			}
			return shrink.Tools{}, nil, userr.Wrap(err, http.StatusBadGateway, "FFmpeg could not be downloaded.", "Check the internet connection and try again. The log has the details.")
		}
	}
	ff, ok := s.ffmpeg.Path()
	probe, okProbe := s.ffmpeg.ProbePath()
	if !ok || !okProbe {
		return shrink.Tools{}, nil, errNoProbe()
	}
	rep.SetStep(shrink.StepWait, -1)
	select {
	case s.shrinkSlot <- struct{}{}:
		return shrink.Tools{FFmpeg: ff, FFprobe: probe}, func() { <-s.shrinkSlot }, nil
	case <-ctx.Done():
		return shrink.Tools{}, nil, ctx.Err()
	}
}

// shrinkOne converts one video; what became of it is the outcome. Errors
// go to the log; the page gets a code (Outcome.Error): room, fetch, save,
// delete, or a part of converting (shrink.Failure).
func (s *Server) shrinkOne(ctx context.Context, t shrinkTask, p string, number int, conv *shrink.Converter,
	rep *shrink.Reporter, work string, names *folderNames) (o shrink.Outcome) {
	began := time.Now()
	name, dir := path.Base(p), path.Dir(p)
	if dir == "." {
		dir = ""
	}
	o.Name = name
	end := s.sources.begin(t.vault, p)
	defer func() {
		o.Seconds = time.Since(began).Seconds()
		end(o.Converted && o.Error == "")
	}()
	fail := func(code string, err error) shrink.Outcome {
		if ctx.Err() == nil {
			o.Error = code
			s.log.Warn("shrink: a video was not converted", "step", code, "err", err)
		}
		return o
	}

	e, err := t.d.Stat(p)
	if err != nil || e.Dir {
		return fail("fetch", fmt.Errorf("stat: %w", err))
	}
	o.Before = e.Size
	rep.StartFile(number, name, e.Size)

	// A look at the headers first: what stays is not fetched.
	rep.SetStep(shrink.StepProbe, -1)
	ask := shrink.Ask{Rules: t.rules, Force: t.force[p], Taken: names.taken(dir)}
	v, err := s.shrinkLook(ctx, t.d, p, e.Modified, conv.Probe(), conv.Settings(), ask)
	// Doubled pictures: converted in any case, unless that does not work at all.
	must := t.doubled && v.Codec != "" && v.Reason != shrink.StaysDolby
	if !v.Convert && !must {
		if err != nil && ctx.Err() == nil {
			s.log.Info("shrink: a video could not be read", "err", err)
		}
		o.Reason = v.Reason
		return o
	}

	// Room for the video, its result and the measuring.
	if du, err := diskusage.New(work); err == nil && int64(du.Available) < 2*e.Size+shrinkRoom {
		return fail("room", fmt.Errorf("%d bytes free in the work folder, %d needed", du.Available, 2*e.Size+shrinkRoom))
	}
	local := filepath.Join(work, "source"+strings.ToLower(path.Ext(name)))
	defer os.Remove(local) // ignore the error: the work folder goes at the end
	if err := s.shrinkFetch(ctx, t.d, p, local, e.Size, rep); err != nil {
		return fail("fetch", err)
	}
	var faults []repair.Fault
	if t.set.Repair || t.doubled {
		ask.Source, faults = s.mendSource(ctx, local, rep)
		if ctx.Err() != nil {
			return o
		}
	}
	if ask.Must = must; must && ask.Source.Cycle == 0 {
		return fail("doubled", errors.New("no regularly doubled pictures for certain"))
	}
	place, err := os.MkdirTemp(work, "file-")
	if err != nil {
		return fail("room", err)
	}
	defer os.RemoveAll(place) // ignore the error: the work folder goes at the end
	res, err := conv.Convert(ctx, local, name, place, rep, ask)
	if err != nil {
		var f *shrink.Failure
		if errors.As(err, &f) {
			return fail(f.Code, err)
		}
		return fail("other", err)
	}
	o.Faults = faults
	if !res.Converted {
		o.Reason, o.Saving = res.Reason, res.Saving
		if res.Marked != "" {
			o.Marked = s.shrinkMark(ctx, t, p, res.Marked)
		}
		return o
	}
	_ = os.Remove(local) // ignore: only room; the deferred remove tries again

	wanted := res.Target
	rep.SetStep(shrink.StepSave, 0)
	saved, err := s.shrinkSave(ctx, t.d, res.File, path.Join(dir, res.Target), rep)
	if err != nil {
		return fail("save", err)
	}
	res.Renamed(path.Base(saved))
	o.Converted, o.Result, o.After, o.Saving, o.CRF, o.VMAF = true, saved, res.After, res.Saving, res.CRF, res.VMAF
	extrasSaved := true
	for _, x := range res.Extras {
		if _, err := s.shrinkSave(ctx, t.d, x.File, path.Join(dir, x.Name), rep); err != nil {
			extrasSaved = false
			s.log.Warn("shrink: a subtitle beside the result was not saved", "err", err)
		}
	}
	if !extrasSaved {
		o.Error = "extras" // the original stays: it still has those subtitles
		return o
	}
	if !t.delete {
		return o
	}
	rep.SetStep(shrink.StepDelete, -1)
	if err := t.d.Delete(ctx, []string{p}, nil); err != nil {
		return fail("delete", err)
	}
	o.Deleted = true
	s.positionsMoved(t.vault, p, t.vault, saved)
	// The result could not take its name while the original had it (a
	// film.h265.mp4 with H.264 inside): now it can.
	if path.Base(saved) != wanted && strings.EqualFold(wanted, name) && len(res.Extras) == 0 {
		if moved, err := t.d.Rename(ctx, saved, wanted); err == nil {
			s.positionsMoved(t.vault, saved, t.vault, moved)
			o.Result = moved
		}
	}
	return o
}

// shrinkMark gives the original p, measured and not worth converting, the
// name marked with CloudForge's mark (0.35.1): the next look knows it at
// once and fetches nothing. Nothing is written over: a name that is taken
// leaves the original as it was. The places of the players follow. The
// path it has now is the answer, "" when it kept its name.
func (s *Server) shrinkMark(ctx context.Context, t shrinkTask, p, marked string) string {
	moved, err := t.d.Rename(ctx, p, marked)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Info("shrink: a measured video kept its name", "err", err)
		}
		return ""
	}
	s.positionsMoved(t.vault, p, t.vault, moved)
	return moved
}

// shrinkFetch copies the video p into local, past the VFS's cache
// (drive.OpenOnce), at a crawl while a film streams.
func (s *Server) shrinkFetch(ctx context.Context, d *drive.Drive, p, local string, size int64, rep *shrink.Reporter) error {
	rep.SetStep(shrink.StepFetch, 0)
	in, _, err := d.OpenOnce(ctx, p)
	if err != nil {
		return err
	}
	defer in.Close() // read only
	out, err := os.OpenFile(local, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	body := newSharing(s.yield.Reader(ctx, in), size, func(share float64) { rep.SetStep(shrink.StepFetch, share) })
	n, err := io.Copy(out, body)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n != size {
		err = fmt.Errorf("fetched %d of %d bytes", n, size)
	}
	return err
}

// shrinkSave puts a file of the work folder into the vault as target (a
// taken name gets a free one, nothing is written over), at a crawl while
// a film streams, and returns where it went.
func (s *Server) shrinkSave(ctx context.Context, d *drive.Drive, file, target string, rep *shrink.Reporter) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close() // read only
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	body := newSharing(s.yield.Reader(ctx, f), st.Size(), func(share float64) { rep.SetStep(shrink.StepSave, share) })
	return d.Upload(ctx, target, body, st.Size(), time.Now(), drive.UploadKeep)
}

// sharing tells how far a reading is, at most every tick.
type sharing struct {
	r     io.Reader
	size  int64
	done  int64
	last  time.Time
	tell  func(share float64)
	tick  time.Duration
	clock func() time.Time
}

func newSharing(r io.Reader, size int64, tell func(float64)) *sharing {
	return &sharing{r: r, size: size, tell: tell, tick: 250 * time.Millisecond, clock: time.Now}
}

func (c *sharing) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.done += int64(n)
	if now := c.clock(); c.size > 0 && (now.Sub(c.last) >= c.tick || err == io.EOF) {
		c.last = now
		c.tell(min(1, float64(c.done)/float64(c.size)))
	}
	return n, err
}
