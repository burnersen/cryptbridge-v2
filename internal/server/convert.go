// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

// A film into an MP4 that browsers play ("MP4 in one click"), with the
// FFmpeg of package ffmpeg: downloaded on the first use, after the page
// asked (GET /api/ffmpeg says whether it is there and how big it is). The
// job reads the film from the vault, FFmpeg writes the MP4 into the work
// folder, and only a finished MP4 goes into the vault, next to the
// original, under a free name. The original stays, or goes into the trash
// when the user ticked it. Whatever goes wrong, nothing half done stays.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/drive"
	"github.com/burnersen/cryptbridge-v2/internal/ffmpeg"
	"github.com/burnersen/cryptbridge-v2/internal/jobs"
	"github.com/burnersen/cryptbridge-v2/internal/probe"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

// workDir is where FFmpeg writes; emptied at every start.
func (s *Server) workDir() string { return filepath.Join(s.opt.DataDir, "work") }

func (s *Server) apiFFmpeg(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.ffmpeg.Info())
}

func errNoFFmpeg() error {
	return userr.New(http.StatusNotImplemented, "There is no FFmpeg for this computer.", "Converting works on Windows and on Linux with x86_64 or ARM64.")
}

// apiMP4 starts the job: POST /api/files/mp4 {vault, path, trash}.
func (s *Server) apiMP4(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
		Trash bool   `json:"trash"` // the original into the trash once the MP4 is there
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
	if !s.ffmpeg.Info().Available {
		s.fail(w, r, errNoFFmpeg())
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	label := s.vaultLabel(req.Vault)
	info := jobs.Job{Kind: "mp4", Vault: req.Vault, Count: 1, Title: path.Base(p)}
	id := s.jobs.StartSteps(info, func(ctx context.Context, _ *drive.Progress, steps jobs.Steps) error {
		err := s.makeMP4(ctx, d, p, req.Trash, label, steps)
		if err != nil && !errors.Is(err, context.Canceled) {
			s.log.Warn("job failed", "kind", "mp4", "err", err)
		}
		return err
	})
	writeJSON(w, map[string]string{"job": id})
}

// makeMP4 is the job. One FFmpeg at a time: a second job waits.
func (s *Server) makeMP4(ctx context.Context, d *drive.Drive, p string, trash bool, label string, steps jobs.Steps) error {
	if _, ok := s.ffmpeg.Path(); !ok {
		steps("download", 0)
		_, err := s.ffmpeg.Install(ctx, func(done, total int64) { steps("download", float64(done)/float64(total)) })
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return userr.Wrap(err, http.StatusBadGateway, "FFmpeg could not be downloaded.", "Check the internet connection and try again. The log has the details.")
		}
	}
	steps("wait", -1)
	select {
	case s.convertSlot <- struct{}{}:
		defer func() { <-s.convertSlot }()
	case <-ctx.Done():
		return ctx.Err()
	}

	f, fi, err := d.OpenFile(p)
	if err != nil {
		return err // fileErr explains it
	}
	film, err := probe.File(f, fi.Size(), p)
	_ = f.Close() // ignore: read only
	if err != nil {
		s.log.Info("mp4: header not readable, converting all sound", "err", err)
		film.Known = false
	}
	if err := os.MkdirAll(s.workDir(), 0o700); err != nil {
		return err
	}
	work, err := os.MkdirTemp(s.workDir(), "mp4-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work) // ignore the error: emptied at the next start
	out := filepath.Join(work, "film.mp4")
	steps("convert", 0)
	open := func() (io.ReadSeekCloser, error) {
		f, _, err := d.OpenFile(p)
		return f, err
	}
	err = s.ffmpeg.Remux(ctx, open, fi.ModTime(), film, out, func(share float64) { steps("convert", share) })
	if err != nil {
		var failed *ffmpeg.Failed
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.As(err, &failed):
			return userr.Wrap(err, http.StatusUnprocessableEntity, "FFmpeg could not make an MP4 of this film.", "The original is unchanged. The log has what FFmpeg said.")
		}
		return err
	}

	steps("save", 0)
	mp4, err := os.Open(out)
	if err != nil {
		return err
	}
	defer mp4.Close() // read only
	st, err := mp4.Stat()
	if err != nil {
		return err
	}
	body := &counting{r: mp4, size: st.Size(), steps: steps}
	if _, err := d.Upload(ctx, path.Join(path.Dir(p), ffmpeg.MP4Name(path.Base(p))), body, st.Size(), time.Now(), drive.UploadKeep); err != nil {
		return err
	}
	if trash {
		steps("trash", -1)
		if err := d.Trash(ctx, []string{p}, label, nil); err != nil {
			return userr.Wrap(err, http.StatusBadGateway, "The MP4 is there, but the original could not go into the trash.", "Move it into the trash yourself.")
		}
	}
	return nil
}

// counting tells the share of the MP4 saved so far.
type counting struct {
	r     io.Reader
	size  int64
	done  int64
	steps jobs.Steps
}

func (c *counting) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.done += int64(n)
	if c.size > 0 {
		c.steps("save", float64(c.done)/float64(c.size))
	}
	return n, err
}
