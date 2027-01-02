// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Videos and whole folders into MP4s in one go (0.68, the user's wish of
// 01.01.2027). The page lists the chosen videos, asks what each needs (POST
// /api/mp4/look: read from the headers) and starts one job for all (POST
// /api/mp4/start), which goes on with the page closed. One that fails does
// not stop the others; an MP4 that is there already is left alone, nothing
// is written over. An original goes only when asked, and only once its MP4
// is checked (ffmpeg.ToMP4) and saved with everything that belongs to it.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rclone/rclone/lib/diskusage"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/jobs"
	"github.com/burnersen/CryptCentral/internal/probe"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// mp4LookMax: the most videos one look asks for.
const mp4LookMax = 8

// mp4Room: what stays free in the work folder beside the new film.
const mp4Room = 1 << 30

// mp4Looked is what the page shows of one video before a start.
type mp4Looked struct {
	ffmpeg.MP4Plan
	Size   int64  `json:"size"`
	Target string `json:"target"`
	Taken  bool   `json:"taken,omitempty"` // there is a file of that name already
}

// mp4Target is the name of the MP4 of a film. One that is an MP4 itself
// cannot give its name to the new one while it is there.
func mp4Target(name, what string) string {
	target := ffmpeg.NameAs(name, ffmpeg.FormatMP4)
	if !strings.EqualFold(target, name) {
		return target
	}
	word := " (new)"
	switch what {
	case ffmpeg.MP4Sound:
		word = " (AAC)"
	case ffmpeg.MP4Encode:
		word = " (H.264)"
	}
	return strings.TrimSuffix(target, ".mp4") + word + ".mp4"
}

// mp4Plan reads the header of the video p.
func (s *Server) mp4Plan(ctx context.Context, d *drive.Drive, p string) (ffmpeg.MP4Plan, os.FileInfo, error) {
	f, fi, err := d.OpenPieces(ctx, p)
	if err != nil {
		return ffmpeg.MP4Plan{What: ffmpeg.MP4Unread}, nil, err
	}
	defer f.Close() // read only
	info, err := probe.File(f, fi.Size(), p)
	if err != nil {
		if f.Failed() != nil {
			return ffmpeg.MP4Plan{What: ffmpeg.MP4Unread}, fi, err // the cloud, not the film
		}
		info.Known = false // FFmpeg may know more
	}
	plan, err := s.ffmpeg.PlanMP4(ctx, func() (io.ReadSeekCloser, error) { return f.Reader(), nil }, fi.ModTime(), info)
	return plan, fi, err
}

// apiMP4Look: POST /api/mp4/look {vault, paths}.
func (s *Server) apiMP4Look(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string   `json:"vault"`
		Paths []string `json:"paths"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := checkPaths(req.Paths); err != nil || len(req.Paths) > mp4LookMax {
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
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names := folderNames{d: d}
	out := map[string]mp4Looked{}
	for _, p := range req.Paths {
		p = drive.MustClean(p)
		plan, fi, err := s.mp4Plan(r.Context(), d, p)
		if err != nil && r.Context().Err() == nil {
			s.log.Info("mp4: a video could not be read", "err", err)
		}
		l := mp4Looked{MP4Plan: plan, Target: mp4Target(path.Base(p), plan.What)}
		if fi != nil {
			l.Size = fi.Size()
		}
		l.Taken = names.taken(path.Dir(p))(l.Target)
		out[p] = l
	}
	writeJSON(w, map[string]any{"looked": out})
}

// mp4Task is what a job was asked to do.
type mp4Task struct {
	d      *drive.Drive
	vault  string
	paths  []string
	sound  string
	delete bool
	encode map[string]bool // films with an old picture that may be encoded
}

// apiMP4Start: POST /api/mp4/start {vault, paths, sound, delete, encode}.
// encode are the paths of the films whose picture is to be encoded: that
// takes long and is never done without having been asked for.
func (s *Server) apiMP4Start(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault  string   `json:"vault"`
		Paths  []string `json:"paths"`
		Sound  string   `json:"sound"`
		Delete bool     `json:"delete"`
		Encode []string `json:"encode"`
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
	t := mp4Task{vault: req.Vault, sound: req.Sound, delete: req.Delete, encode: map[string]bool{}}
	for _, p := range req.Paths {
		p = drive.MustClean(p)
		if p == "" || !who.sees(req.Vault, p) {
			s.fail(w, r, errNotShared())
			return
		}
		t.paths = append(t.paths, p)
	}
	for _, p := range req.Encode {
		t.encode[drive.MustClean(p)] = true
	}
	if !ffmpeg.KnownSound(req.Sound) {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	if !s.ffmpeg.Info().Available {
		s.fail(w, r, errNoFFmpeg())
		return
	}
	var err error
	if t.d, err = s.app.Drive(req.Vault); err != nil {
		s.fail(w, r, err)
		return
	}
	info := jobOf(r, jobs.Job{Kind: "mp4", Vault: t.vault, Count: len(t.paths), Title: path.Base(t.paths[0])})
	id := s.jobs.StartLive(info, func(ctx context.Context, _ *drive.Progress, steps jobs.Steps, live jobs.Live) error {
		err := s.mp4Job(ctx, t, steps, live)
		if err != nil && !errors.Is(err, context.Canceled) {
			s.log.Warn("job failed", "kind", "mp4", "err", err)
		}
		return err
	})
	writeJSON(w, map[string]string{"job": id})
}

// mp4Outcome is what became of one video.
type mp4Outcome struct {
	Name    string `json:"name"`
	What    string `json:"what,omitempty"`    // ffmpeg.MP4Repack ...
	Result  string `json:"result,omitempty"`  // the path of the MP4
	Skipped string `json:"skipped,omitempty"` // taken, encode
	Beside  int    `json:"beside,omitempty"`  // subtitles saved beside it
	Kept    bool   `json:"kept,omitempty"`    // the original stays: it has subtitles that could not be taken along
	Deleted bool   `json:"deleted,omitempty"`
	Error   string `json:"error,omitempty"` // look, room, convert, check, save, subs, delete
}

// mp4Live is the state of the job for the page.
type mp4Live struct {
	File  int          `json:"file"` // 1 for the first
	Files int          `json:"files"`
	Name  string       `json:"name"`
	Done  []mp4Outcome `json:"done,omitempty"`
}

// mp4Job makes the MP4s one after another.
func (s *Server) mp4Job(ctx context.Context, t mp4Task, steps jobs.Steps, live jobs.Live) error {
	if err := s.ffmpegThere(ctx, steps); err != nil {
		return err
	}
	work, err := s.newWork("mp4-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work) // ignore the error: emptied at the next start
	var done []mp4Outcome
	failed := 0
	for i, p := range t.paths {
		tell := func() {
			live(mp4Live{File: i + 1, Files: len(t.paths), Name: path.Base(p), Done: slices.Clone(done)})
		}
		tell()
		end := s.sources.begin(t.vault, p)
		o, err := s.mp4One(ctx, t, p, work, steps)
		end(o.Error == "" && o.Result != "")
		if ctx.Err() != nil && o.Result == "" {
			return ctx.Err() // stopped: the video is not done, nothing to show of it
		}
		if err != nil {
			s.log.Warn("mp4: a video was not converted, or not wholly", "step", o.Error, "err", err)
			if o.Result == "" {
				failed++
			}
		}
		done = append(done, o)
		tell()
		if ctx.Err() != nil {
			return ctx.Err()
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

// mp4Turn waits for FFmpeg: packing anew is quick and takes turns with the
// other quick jobs, encoding takes long and with the other long ones.
func (s *Server) mp4Turn(ctx context.Context, what string, steps jobs.Steps) (done func(), err error) {
	if what != ffmpeg.MP4Encode {
		return s.ffmpegReady(ctx, steps)
	}
	steps("wait", -1)
	select {
	case s.shrinkSlot <- struct{}{}:
		return func() { <-s.shrinkSlot }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// mp4One makes the MP4 of one video; the outcome says how far it came, the
// error is for the log.
func (s *Server) mp4One(ctx context.Context, t mp4Task, p, work string, steps jobs.Steps) (mp4Outcome, error) {
	name, dir := path.Base(p), path.Dir(p)
	if dir == "." {
		dir = ""
	}
	o := mp4Outcome{Name: name}
	fail := func(code string, err error) (mp4Outcome, error) {
		o.Error = code
		return o, err
	}
	steps("look", -1)
	plan, fi, err := s.mp4Plan(ctx, t.d, p)
	if err != nil {
		return fail("look", err)
	}
	o.What = plan.What
	if plan.What == ffmpeg.MP4Unread {
		return fail("look", errors.New("no film in it that can be read"))
	}
	if plan.What == ffmpeg.MP4Encode && !t.encode[p] {
		o.Skipped = "encode"
		return o, nil
	}
	target := mp4Target(name, plan.What)
	// Asked only now: the film before may have made it.
	if (&folderNames{d: t.d}).taken(dir)(target) {
		o.Skipped = "taken"
		return o, nil
	}
	if du, err := diskusage.New(work); err == nil && int64(du.Available) < fi.Size()+mp4Room {
		return fail("room", fmt.Errorf("%d bytes free in the work folder, %d needed", du.Available, fi.Size()+mp4Room))
	}
	place, err := os.MkdirTemp(work, "file-")
	if err != nil {
		return fail("room", err)
	}
	defer os.RemoveAll(place) // ignore the error: the work folder goes at the end

	done, err := s.mp4Turn(ctx, plan.What, steps)
	if err != nil {
		return fail("convert", err)
	}
	out := filepath.Join(place, "film.mp4")
	steps("convert", 0)
	subs, err := s.ffmpeg.ToMP4(ctx, openerOf(t.d, p), fi.ModTime(), plan, t.sound, out, func(share float64) { steps("convert", share) })
	done()
	if errors.Is(err, ffmpeg.ErrNotWhole) {
		return fail("check", err)
	} else if err != nil {
		return fail("convert", err)
	}

	steps("save", 0)
	saved, err := s.saveWork(ctx, t.d, out, path.Join(dir, target), steps)
	if err != nil {
		return fail("save", err)
	}
	o.Result = saved
	stem := strings.TrimSuffix(saved, path.Ext(saved))
	for _, sub := range subs {
		if _, err := s.saveWork(ctx, t.d, sub.File, stem+sub.Ending, steps); err != nil {
			return fail("subs", err) // the original stays: it has them
		}
		o.Beside++
	}
	if !t.delete {
		return o, nil
	}
	if plan.Lost > 0 {
		o.Kept = true
		return o, nil
	}
	steps("delete", -1)
	if err := t.d.Delete(ctx, []string{p}, nil); err != nil {
		return fail("delete", err)
	}
	o.Deleted = true
	s.positionsMoved(t.vault, p, t.vault, saved)
	// An MP4 made of an MP4 takes its name, now that it is free.
	if path.Base(saved) != name && strings.EqualFold(path.Ext(name), ".mp4") && o.Beside == 0 {
		if moved, err := t.d.Rename(ctx, saved, name); err == nil {
			s.positionsMoved(t.vault, saved, t.vault, moved)
			o.Result = moved
		}
	}
	return o, nil
}
