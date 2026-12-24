// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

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

	"github.com/burnersen/cryptbridge-v2/internal/drive"
	"github.com/burnersen/cryptbridge-v2/internal/ffmpeg"
	"github.com/burnersen/cryptbridge-v2/internal/jobs"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

// maxParts is the most parts one cut may have.
const maxParts = 200

type cutRequest struct {
	Vault  string        `json:"vault"`
	Path   string        `json:"path"`
	Parts  []ffmpeg.Part `json:"parts"`  // what stays, in the order of the film
	Join   bool          `json:"join"`   // one file instead of one per part
	Format string        `json:"format"` // "", mp4 or mkv; "" is the format of the original
	Trash  bool          `json:"trash"`  // delete the original once the cut is there (the name stays for older pages)
}

// checkParts refuses parts that are too short, out of order or overlap.
func checkParts(parts []ffmpeg.Part) error {
	if len(parts) == 0 || len(parts) > maxParts {
		return userr.New(http.StatusBadRequest, "Mark at least one part first.", "Play to the start of a part, mark it, then play to its end.")
	}
	last := 0.0
	for _, p := range parts {
		if p.Start < last || p.End-p.Start < ffmpeg.MinPart || p.End > 1e7 {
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
	info := jobOf(r, jobs.Job{Kind: "cut", Vault: req.Vault, Count: 1, Title: path.Base(p)})
	id := s.jobs.StartSteps(info, func(ctx context.Context, _ *drive.Progress, steps jobs.Steps) error {
		err := s.cutFilm(ctx, d, p, req, steps)
		if err != nil && !errors.Is(err, context.Canceled) {
			s.log.Warn("job failed", "kind", "cut", "err", err)
		}
		return err
	})
	writeJSON(w, map[string]string{"job": id})
}

// cutFilm is the job.
func (s *Server) cutFilm(ctx context.Context, d *drive.Drive, p string, req cutRequest, steps jobs.Steps) error {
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
	open := func() (io.ReadSeekCloser, error) {
		f, _, err := d.OpenFile(p)
		return f, err
	}
	files, err := s.ffmpeg.Cut(ctx, open, fi.ModTime(), film, req.Parts, req.Join, req.Format, work, steps)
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
	names := ffmpeg.CutNames(path.Base(p), req.Format, len(files))
	for i, f := range files {
		steps("save", 0)
		if _, err := s.saveWork(ctx, d, f, path.Join(path.Dir(p), names[i]), steps); err != nil {
			return err
		}
	}
	if req.Trash {
		steps("delete", -1)
		if err := d.Delete(ctx, []string{p}, nil); err != nil {
			return userr.Wrap(err, http.StatusBadGateway, "The cut is there, but the original could not be deleted.", "Delete it yourself.")
		}
	}
	return nil
}
