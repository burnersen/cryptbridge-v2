// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Cutting a film without loss, as in vault-player: the page marks parts on
// a bar under the film and sends the parts that stay. FFmpeg copies them
// (nothing is encoded anew) into the work folder; only finished files go
// into the vault, next to the original, as NAME-cut.EXT. The original
// stays, or goes into the trash when the user ticked it.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/jobs"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// maxParts is the most parts one cut may have.
const maxParts = 200

type cutRequest struct {
	Vault  string        `json:"vault"`
	Path   string        `json:"path"`
	Parts  []ffmpeg.Part `json:"parts"`  // what stays, in the order of the film
	Join   bool          `json:"join"`   // one file instead of one per part
	Format string        `json:"format"` // "", mp4 or mkv; "" is the format of the original
	Look   bool          `json:"look"`   // only say what becomes of the subtitles (ffmpeg.CutPlan)
	Trash  bool          `json:"trash"`  // delete the original once the cut is there (the name stays for older pages)
}

// checkParts refuses parts that are too short, out of order or overlap.
func checkParts(parts []ffmpeg.Part) error {
	if len(parts) == 0 || len(parts) > maxParts {
		return userr.New(http.StatusBadRequest, "Mark at least one part first.", "Play to the start of a part, mark it, then play to its end.")
	}
	last := 0.0
	for _, p := range parts {
		if p.Start < last || p.End-p.Start < ffmpeg.MinPart-1e-6 || p.End > 1e7 {
			return userr.New(http.StatusBadRequest, "The parts do not fit.", "Every part needs an end after its start, and parts must not overlap.")
		}
		last = p.End
	}
	return nil
}

// apiCut starts the job: POST /api/files/cut.
func (s *Server) apiCut(w http.ResponseWriter, r *http.Request) {
	var req cutRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := drive.Clean(req.Path)
	if err != nil || p == "" || (req.Format != "" && req.Format != "mp4" && req.Format != "mkv") {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	if err := checkParts(req.Parts); err != nil {
		s.fail(w, r, err)
		return
	}
	if !whoOf(r).sees(req.Vault, p) {
		s.fail(w, r, errNotShared())
		return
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
	if req.Format == "" {
		req.Format = ffmpeg.CutFormat(p)
	}
	if req.Look {
		film, fi, err := s.probeFilm(d, p)
		if err != nil {
			s.fail(w, r, userr.Wrap(err, http.StatusNotFound, "This file was not found.", "It may have been moved or deleted. Read the folder afresh."))
			return
		}
		plan, err := s.ffmpeg.PlanCut(r.Context(), openerOf(d, p), fi.ModTime(), film, req.Format)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, plan)
		return
	}
	info := jobOf(r, jobs.Job{Kind: "cut", Vault: req.Vault, Count: 1, Title: path.Base(p)})
	end := s.sources.begin(req.Vault, p)
	id := s.jobs.StartLive(info, func(ctx context.Context, _ *drive.Progress, steps jobs.Steps, live jobs.Live) error {
		err := s.cutFilm(ctx, d, p, req, steps, live)
		end(err == nil)
		if err != nil && !errors.Is(err, context.Canceled) {
			s.log.Warn("job failed", "kind", "cut", "err", err)
		}
		return err
	})
	writeJSON(w, map[string]string{"job": id})
}

// apiCutKeys says where parts from these starts would really begin, before
// anything is cut: POST /api/files/cut/keys {vault, path, starts}. Without
// FFmpeg on this computer yet the answer is empty: the page then shows
// nothing, and the cut fetches it.
func (s *Server) apiCutKeys(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault  string    `json:"vault"`
		Path   string    `json:"path"`
		Starts []float64 `json:"starts"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := drive.Clean(req.Path)
	if err != nil || p == "" || len(req.Starts) > maxParts || slices.ContainsFunc(req.Starts, func(at float64) bool { return at < 0 || at > 1e7 }) {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	if !whoOf(r).sees(req.Vault, p) {
		s.fail(w, r, errNotShared())
		return
	}
	var out struct {
		Keys []ffmpeg.KeyTimes `json:"keys"`
	}
	if _, ok := s.ffmpeg.Path(); !ok || len(req.Starts) == 0 {
		writeJSON(w, out)
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Only a few places of the film are read, straight from the cloud.
	f, fi, err := d.OpenPieces(r.Context(), p)
	if err != nil {
		s.fail(w, r, fileErr(err))
		return
	}
	defer f.Close() // read only
	d.Behind(f)
	out.Keys, err = s.ffmpeg.KeyTimes(r.Context(), func() (io.ReadSeekCloser, error) { return f.Reader(), nil }, fi.ModTime(), req.Starts)
	if err != nil {
		if r.Context().Err() == nil {
			s.fail(w, r, userr.Wrap(err, http.StatusBadGateway, "The video could not be looked at.", "The cloud did not answer in time. Try again."))
		}
		return
	}
	writeJSON(w, out)
}

// cutLive is what a cut says beside its step.
type cutLive struct {
	MKV  bool `json:"mkv"`  // the film did not fit into an MP4
	Subs int  `json:"subs"` // subtitles saved beside the film
	// Stayed: gaps between two parts that lie between two key frames, so
	// they could not be left out.
	Stayed int `json:"stayed"`
}

// openerOf opens the film for a job: a player that waits goes first.
func openerOf(d *drive.Drive, p string) ffmpeg.Opener {
	return func() (io.ReadSeekCloser, error) {
		f, _, err := d.OpenBehind(p)
		return f, err
	}
}

// cutFilm is the job.
func (s *Server) cutFilm(ctx context.Context, d *drive.Drive, p string, req cutRequest, steps jobs.Steps, live jobs.Live) error {
	done, err := s.ffmpegReady(ctx, steps)
	if err != nil {
		return err
	}
	defer done()
	film, fi, err := s.probeFilm(d, p)
	if err != nil {
		return err
	}
	work, err := s.newWork("cut-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work) // ignore the error: emptied at the next start
	steps("cut", 0)
	cut, err := s.ffmpeg.Cut(ctx, openerOf(d, p), fi.ModTime(), film, req.Parts, req.Join, req.Format, work, steps)
	done() // FFmpeg has ended: the next job may start while this one saves
	if err != nil {
		var failed *ffmpeg.Failed
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.As(err, &failed):
			return userr.Wrap(err, http.StatusUnprocessableEntity, "FFmpeg could not cut this film.", "The original is unchanged. Try MKV as the format. The log has what FFmpeg said.")
		}
		return err
	}
	said := cutLive{MKV: req.Format == ffmpeg.FormatMP4 && cut.Format == ffmpeg.FormatMKV, Stayed: cut.Stayed}
	live(said)
	names := ffmpeg.CutNames(path.Base(p), cut.Format, len(cut.Pieces))
	for i, piece := range cut.Pieces {
		// The film and its subtitles get the same name, or players do not
		// find them.
		ext := path.Ext(names[i])
		endings := []string{ext}
		for _, sub := range piece.Subs {
			endings = append(endings, sub.Ending)
		}
		stem, err := d.FreeStem(ctx, path.Dir(p), strings.TrimSuffix(names[i], ext), endings)
		if err != nil {
			return err
		}
		steps("save", 0)
		saved, err := s.saveWork(ctx, d, piece.File, path.Join(path.Dir(p), stem+ext), steps)
		if err != nil {
			return err
		}
		for _, sub := range piece.Subs {
			if _, err := s.saveWork(ctx, d, sub.File, strings.TrimSuffix(saved, ext)+sub.Ending, steps); err != nil {
				return err
			}
			said.Subs++
			live(said)
		}
	}
	if req.Trash && cut.Left {
		return userr.New(http.StatusUnprocessableEntity, "The cut is there, but without the subtitles.", "They could not be taken out of the film, so the original stays.")
	}
	if req.Trash {
		steps("delete", -1)
		if err := d.Delete(ctx, []string{p}, nil); err != nil {
			return userr.Wrap(err, http.StatusBadGateway, "The cut is there, but the original could not be deleted.", "Delete it yourself.")
		}
	}
	return nil
}
