// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Checking and repairing videos (0.46, the user's wish: single files and
// whole folders). What counts as a fault, how it is proved and how it is put
// right without encoding is the package repair; here is the way from the
// vault and back. The page lists the videos (POST /api/files/names/list),
// has them looked at one per request (POST /api/repair/look: only a few
// seconds of each are read from the cloud) and starts the job with what the
// user ticked (POST /api/repair/start). The repaired copy is always a new
// file beside the original; the original goes only when that was ticked, and
// only once the copy is checked and saved. Doubled pictures cannot be taken
// out by copying: these videos go to the job that converts (shrink.go).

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
	"time"

	"github.com/rclone/rclone/lib/diskusage"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/jobs"
	"github.com/burnersen/CryptCentral/internal/repair"
	"github.com/burnersen/CryptCentral/internal/shrink"
	"github.com/burnersen/CryptCentral/internal/userr"
)

const (
	// looksAtOnce: films looked at at the same time, for all pages.
	looksAtOnce = 2
	// repairRoom: what the work folder needs besides the copy.
	repairRoom = 256 << 20
)

// repairWords: what a repaired copy is called, in the language of the page.
var repairWords = []string{"repaired", "repariert"}

func errNoRepair() error {
	return userr.New(http.StatusConflict, "FFmpeg is needed for checking and repairing.", "Download it first.")
}

// apiRepairLook: POST /api/repair/look {vault, path}: what is wrong with one
// video. It ends when the page closes its window.
func (s *Server) apiRepairLook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := drive.Clean(req.Path)
	if err != nil || p == "" {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	if !whoOf(r).sees(req.Vault, p) {
		s.fail(w, r, errNotShared())
		return
	}
	if _, ok := s.ffmpeg.ProbePath(); !ok {
		s.fail(w, r, errNoRepair())
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var out struct {
		repair.Report
		Unknown bool `json:"unknown,omitempty"` // a kind of file that is not looked at
		Beside  bool `json:"beside,omitempty"`  // a repaired copy lies beside it already
	}
	if !repair.Known(p) {
		out.Findings, out.Unknown = []repair.Finding{}, true
		writeJSON(w, out)
		return
	}
	e, err := d.Stat(p)
	if err != nil {
		s.fail(w, r, fileErr(err))
		return
	}
	// A folder that is checked again, or whose window was closed on the way,
	// is not read from the cloud once more.
	seen, ok := s.faults.get(faultsKey(req.Vault, p))
	if !ok || seen.size != e.Size || !seen.modified.Equal(e.Modified) {
		select {
		case s.repairLooks <- struct{}{}:
			defer func() { <-s.repairLooks }()
		case <-r.Context().Done():
			return
		}
		report, err := s.repairLook(r.Context(), d, p, true)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		// Only what was found: the report itself holds on to the film.
		seen = repairSeen{e.Size, e.Modified, repair.Report{Findings: report.Findings, Unreadable: report.Unreadable}}
		s.faults.put(faultsKey(req.Vault, p), seen)
	}
	out.Report = seen.report
	taken := (&folderNames{d: d}).taken(path.Dir(p))
	out.Beside = slices.ContainsFunc(repairWords, func(word string) bool { return taken(repair.Name(path.Base(p), word)) })
	writeJSON(w, out)
}

// repairSeen is what a look at a video said, and the state it had.
type repairSeen struct {
	size     int64
	modified time.Time
	report   repair.Report
}

// faultsKey goes by the path, unlike factsKey: a repaired copy often has
// the size and the date of its original.
func faultsKey(vault, p string) string { return vault + "|" + p }

// repairLook looks at the film p. It reads from the cloud only the pieces
// that are needed (drive.OpenPieces), nothing goes into the cache.
func (s *Server) repairLook(ctx context.Context, d *drive.Drive, p string, pictures bool) (repair.Report, error) {
	f, fi, err := d.OpenPieces(ctx, p)
	if err != nil {
		return repair.Report{}, fileErr(err)
	}
	defer f.Close() // read only
	report, err := s.ffmpeg.Look(ctx, ffmpeg.Film{
		Name: path.Base(p), Open: func() (io.ReadSeekCloser, error) { return f.Reader(), nil },
		ModTime: fi.ModTime(), Data: f, Size: fi.Size(), Pictures: pictures,
	})
	if ctx.Err() != nil {
		return report, ctx.Err()
	}
	if failed := f.Failed(); err == nil && failed != nil {
		err = failed // the cloud was the reason, not the film: nothing is proved
	}
	if err != nil {
		return report, userr.Wrap(err, http.StatusBadGateway, "The video could not be looked at.", "The cloud did not answer in time. Try again.")
	}
	return report, nil
}

// repairFile is one video the user ticked, with the faults to put right.
type repairFile struct {
	Path   string         `json:"path"`
	Faults []repair.Fault `json:"faults"`
}

// repairTask is what a job was asked to do.
type repairTask struct {
	d      *drive.Drive
	vault  string
	files  []repairFile
	word   string // of the name of the copies
	delete bool
}

// apiRepairStart: POST /api/repair/start {vault, files, delete, word}: the
// job, and one that converts for the videos with doubled pictures.
func (s *Server) apiRepairStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault  string       `json:"vault"`
		Files  []repairFile `json:"files"`
		Delete bool         `json:"delete"`
		Word   string       `json:"word"`
	}
	if err := readList(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	paths := make([]string, len(req.Files))
	for i, f := range req.Files {
		paths[i] = f.Path
	}
	if err := checkPaths(paths); err != nil {
		s.fail(w, r, err)
		return
	}
	who := whoOf(r)
	var copies []repairFile
	var doubled []string
	for _, f := range req.Files {
		f.Path = drive.MustClean(f.Path)
		if f.Path == "" || !who.sees(req.Vault, f.Path) {
			s.fail(w, r, errNotShared())
			return
		}
		switch {
		case slices.Contains(f.Faults, repair.Doubled):
			doubled = append(doubled, f.Path)
		case len(f.Faults) > 0:
			copies = append(copies, f)
		}
	}
	if len(copies)+len(doubled) == 0 {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	if _, ok := s.ffmpeg.ProbePath(); !ok {
		s.fail(w, r, errNoRepair())
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !slices.Contains(repairWords, req.Word) {
		req.Word = repairWords[0]
	}
	ids := []string{}
	if len(copies) > 0 {
		t := repairTask{d: d, vault: req.Vault, files: copies, word: req.Word, delete: req.Delete}
		info := jobOf(r, jobs.Job{Kind: "repair", Vault: req.Vault, Count: len(copies), Title: path.Base(copies[0].Path)})
		ids = append(ids, s.jobs.StartLive(info, func(ctx context.Context, _ *drive.Progress, steps jobs.Steps, live jobs.Live) error {
			err := s.repairJob(ctx, t, steps, live)
			if err != nil && !errors.Is(err, context.Canceled) {
				s.log.Warn("job failed", "kind", "repair", "err", err)
			}
			return err
		}))
	}
	if len(doubled) > 0 {
		t := shrinkTask{d: d, vault: req.Vault, paths: doubled, set: s.shrinkSettings(), rules: s.nameRules(), delete: req.Delete, doubled: true}
		ids = append(ids, s.startShrink(r, t))
	}
	writeJSON(w, map[string]any{"job": ids[0], "jobs": ids})
}

// repairOutcome is what became of one video.
type repairOutcome struct {
	Name    string         `json:"name"`
	Result  string         `json:"result,omitempty"` // the path of the repaired copy
	Faults  []repair.Fault `json:"faults,omitempty"` // put right
	Error   string         `json:"error,omitempty"`  // look, room, repair, save, delete
	Deleted bool           `json:"deleted,omitempty"`
}

// repairLive is the state of the job for the page.
type repairLive struct {
	File  int             `json:"file"` // 1 for the first
	Files int             `json:"files"`
	Name  string          `json:"name"`
	Done  []repairOutcome `json:"done,omitempty"`
}

// repairJob repairs the videos one after another. One that fails leaves its
// original as it was, and the job goes on with the next.
func (s *Server) repairJob(ctx context.Context, t repairTask, steps jobs.Steps, live jobs.Live) error {
	work, err := s.newWork("repair-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work) // ignore the error: emptied at the next start
	var done []repairOutcome
	tell := func(i int) {
		live(repairLive{File: i + 1, Files: len(t.files), Name: path.Base(t.files[i].Path), Done: slices.Clone(done)})
	}
	failed := 0
	for i, f := range t.files {
		tell(i)
		end := s.sources.begin(t.vault, f.Path)
		o, err := s.repairOne(ctx, t, f, work, steps)
		end(o.Result != "")
		if ctx.Err() != nil && o.Result == "" {
			return ctx.Err() // stopped: the video is not done, nothing to show of it
		}
		if err != nil {
			s.log.Warn("repair: a video was not repaired, or not wholly", "step", o.Error, "err", err)
			if o.Result == "" { // else only its original could not be deleted
				failed++
			}
		}
		done = append(done, o)
		tell(i)
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	switch {
	case failed == 1:
		return userr.New(http.StatusUnprocessableEntity, "One video could not be repaired.", "Its original is unchanged. The log has the details.")
	case failed > 1:
		return userr.New(http.StatusUnprocessableEntity, "{n} videos could not be repaired.", "Their originals are unchanged. The log has the details.").
			With("n", strconv.Itoa(failed))
	}
	return nil
}

// repairOne repairs one video; the outcome says how far it came, the error
// is for the log.
func (s *Server) repairOne(ctx context.Context, t repairTask, f repairFile, work string, steps jobs.Steps) (repairOutcome, error) {
	name, dir := path.Base(f.Path), path.Dir(f.Path)
	o := repairOutcome{Name: name}
	fail := func(code string, err error) (repairOutcome, error) {
		o.Error = code
		return o, err
	}
	done, err := s.ffmpegReady(ctx, steps)
	if err != nil {
		return fail("repair", err)
	}
	defer done()
	steps("look", -1)
	e, err := t.d.Stat(f.Path)
	if err != nil {
		return fail("look", err)
	}
	report, err := s.repairLook(ctx, t.d, f.Path, false)
	if err != nil {
		return fail("look", err)
	}
	if report.Unreadable {
		return fail("look", errors.New("the film cannot be read"))
	}
	faults := slices.DeleteFunc(report.Repairable(), func(x repair.Fault) bool { return !slices.Contains(f.Faults, x) })
	if len(faults) == 0 {
		return o, nil // sound by now: another one was put in its place meanwhile
	}
	if du, err := diskusage.New(work); err == nil && int64(du.Available) < e.Size+repairRoom {
		return fail("room", fmt.Errorf("%d bytes free in the work folder, %d needed", du.Available, e.Size+repairRoom))
	}
	steps("repair", 0)
	local := filepath.Join(work, "film"+strings.ToLower(path.Ext(name)))
	defer os.Remove(local) // ignore the error: the work folder goes at the end
	err = s.ffmpeg.Repair(ctx, ffmpeg.Film{Name: name, Open: s.opener(t.d, f.Path), ModTime: e.Modified}, report, faults, local,
		func(share float64) { steps("repair", share) })
	done() // FFmpeg has ended: the next job may start while this one saves
	if err != nil {
		return fail("repair", err)
	}

	steps("save", 0)
	saved, err := s.saveWorkOf(ctx, t.d, local, path.Join(dir, repair.Name(name, t.word)), e.Modified, steps)
	if err != nil {
		return fail("save", err)
	}
	o.Result, o.Faults = saved, faults
	// Whatever was seen at the place the copy has now was another film.
	defer func() { s.faults.drop(faultsKey(t.vault, o.Result)) }()
	if !t.delete {
		return o, nil
	}
	steps("delete", -1)
	if err := t.d.Delete(ctx, []string{f.Path}, nil); err != nil {
		return fail("delete", err)
	}
	o.Deleted = true
	s.positionsMoved(t.vault, f.Path, t.vault, saved)
	// Its name is free now, and the repaired one takes it.
	if moved, err := t.d.Rename(ctx, saved, name); err == nil {
		s.positionsMoved(t.vault, saved, t.vault, moved)
		o.Result = moved
	}
	return o, nil
}

// mendFilm puts right what is proved to be wrong with a film in the work
// folder (0.44.4 the order of the pictures, 0.46 the rest); which: only
// these faults (nil: all). What cannot be repaired stays as it came.
func (s *Server) mendFilm(ctx context.Context, file string, which []repair.Fault, pictures bool, begin func()) ([]repair.Fault, repair.Report) {
	mended, report, err := s.ffmpeg.Mend(ctx, file, which, pictures, begin)
	switch {
	case ctx.Err() != nil: // the job ends, and says so itself
	case err != nil:
		s.log.Warn("film: not repaired, or not looked at", "faults", report.Proved(), "err", err)
	case len(mended) > 0:
		s.log.Info("film: repaired", "faults", mended)
	}
	return mended, report
}

// beforeConverting are the faults that would go into the result: the ones
// with the times of the pictures. Marks, tracks, length and index are
// written anew by converting.
var beforeConverting = []repair.Fault{repair.Order, repair.Speed, repair.Uneven}

// mendSource looks at a fetched video before it is converted: faults that
// would go into the result are repaired first, and regularly doubled
// pictures are left out by converting (shrink.Source).
func (s *Server) mendSource(ctx context.Context, file string, rep *shrink.Reporter) (src shrink.Source, faults []repair.Fault) {
	rep.SetStep(shrink.StepProbe, -1)
	mended, report := s.mendFilm(ctx, file, beforeConverting, true, func() { rep.SetStep(shrink.StepRepair, -1) })
	src.Repaired = len(mended) > 0
	if x, ok := report.Get(repair.Doubled); ok && x.Sure {
		src.Cycle, src.Rate = x.Cycle, x.From
		mended = append(mended, repair.Doubled)
	}
	return src, mended
}
