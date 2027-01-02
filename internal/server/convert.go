// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// A film into an MP4 that browsers play ("MP4 in one click"), or into an MKV
// that keeps every track (0.47, the same job with another format), with the
// FFmpeg of package ffmpeg: downloaded on the first use, after the page
// asked (GET /api/ffmpeg says whether it is there and how big it is). The
// job reads the film from the vault, FFmpeg writes the new film into the work
// folder, and only a finished one goes into the vault, next to the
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
	"strings"
	"sync"
	"time"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/jobs"
	"github.com/burnersen/CryptCentral/internal/probe"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// workDir is where FFmpeg writes; emptied at every start.
func (s *Server) workDir() string { return filepath.Join(s.opt.DataDir, "work") }

func (s *Server) apiFFmpeg(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.ffmpeg.Info())
}

func errNoFFmpeg() error {
	return userr.New(http.StatusNotImplemented, "There is no FFmpeg for this computer.", "Converting works on Windows and on Linux with x86_64 or ARM64.")
}

// apiMP4 starts the job: POST /api/files/mp4 {vault, path, trash, format}.
// "trash" (the name stays for pages of earlier versions) deletes the
// original once the MP4 is there; nothing goes into the trash any more.
func (s *Server) apiMP4(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
		Trash bool   `json:"trash"` // delete the original once the MP4 is there
		Sound string `json:"sound"` // ffmpeg.SoundSurround, SoundStereo, SoundBoth ("": both)

		Format string `json:"format"` // ffmpeg.FormatMP4 ("" too) or FormatMKV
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
	if req.Format == "" {
		req.Format = ffmpeg.FormatMP4
	}
	if !ffmpeg.KnownSound(req.Sound) || (req.Format != ffmpeg.FormatMP4 && req.Format != ffmpeg.FormatMKV) {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	info := jobOf(r, jobs.Job{Kind: req.Format, Vault: req.Vault, Count: 1, Title: path.Base(p)})
	end := s.sources.begin(req.Vault, p)
	id := s.jobs.StartSteps(info, func(ctx context.Context, _ *drive.Progress, steps jobs.Steps) error {
		err := s.repack(ctx, d, req.Vault, p, req.Format, req.Sound, req.Trash, steps)
		end(err == nil)
		if err != nil && !errors.Is(err, context.Canceled) {
			s.log.Warn("job failed", "kind", req.Format, "err", err)
		}
		return err
	})
	writeJSON(w, map[string]string{"job": id})
}

// ffmpegThere downloads FFmpeg when it is not there yet.
func (s *Server) ffmpegThere(ctx context.Context, steps jobs.Steps) error {
	if _, ok := s.ffmpeg.Path(); ok {
		return nil
	}
	steps("download", 0)
	if _, err := s.ffmpeg.Install(ctx, func(done, total int64) { steps("download", float64(done)/float64(total)) }); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return userr.Wrap(err, http.StatusBadGateway, "FFmpeg could not be downloaded.", "Check the internet connection and try again. The log has the details.")
	}
	return nil
}

// ffmpegReady downloads FFmpeg when it is not there yet and waits for its
// turn: one FFmpeg at a time, a second job waits. The caller calls done
// as soon as FFmpeg has ended, before saving into the vault, so that the
// next job's FFmpeg runs while this one uploads; done may be called again
// (deferred for the ways out by an error).
func (s *Server) ffmpegReady(ctx context.Context, steps jobs.Steps) (done func(), err error) {
	if err := s.ffmpegThere(ctx, steps); err != nil {
		return nil, err
	}
	steps("wait", -1)
	select {
	case s.convertSlot <- struct{}{}:
		var once sync.Once
		return func() { once.Do(func() { <-s.convertSlot }) }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// probeFilm reads what is inside the film at p; a header that cannot be
// read gives a film whose tracks are unknown.
func (s *Server) probeFilm(d *drive.Drive, p string) (probe.Info, os.FileInfo, error) {
	f, fi, err := d.OpenFile(p)
	if err != nil {
		return probe.Info{}, nil, err // fileErr explains it
	}
	film, err := probe.File(f, fi.Size(), p)
	_ = f.Close() // ignore: read only
	if err != nil {
		s.log.Info("film: header not readable", "err", err)
		film.Known = false
	}
	return film, fi, nil
}

// orderLost says whether the film at p stutters everywhere because the
// order of its pictures got lost (ffmpeg.OrderLost). It reads some seconds
// at the start of the film; without FFmpeg it is not known.
func (s *Server) orderLost(ctx context.Context, d *drive.Drive, p string) bool {
	if _, ok := s.ffmpeg.Path(); !ok {
		return false
	}
	lost, err := s.ffmpeg.OrderLost(ctx, func() (io.ReadSeekCloser, error) {
		f, _, err := d.OpenFile(p)
		return f, err
	}, time.Time{})
	if err != nil {
		s.log.Info("film: order of the pictures not looked at", "err", err)
	}
	return lost
}

// newWork makes a folder of its own in the work folder.
func (s *Server) newWork(prefix string) (string, error) {
	if err := os.MkdirAll(s.workDir(), 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(s.workDir(), prefix)
}

// saveWork puts the finished file of the work folder into the vault as
// target (a taken name gets a free one) and gives the path it has there.
func (s *Server) saveWork(ctx context.Context, d *drive.Drive, file, target string, steps jobs.Steps) (string, error) {
	return s.saveWorkOf(ctx, d, file, target, time.Now(), steps)
}

// saveWorkOf is saveWork with the date the file gets.
func (s *Server) saveWorkOf(ctx context.Context, d *drive.Drive, file, target string, modified time.Time, steps jobs.Steps) (string, error) {
	return s.saveWorkAs(ctx, d, file, target, modified, drive.UploadKeep, steps)
}

// saveWorkAs also says what happens when the name is taken.
func (s *Server) saveWorkAs(ctx context.Context, d *drive.Drive, file, target string, modified time.Time, mode drive.UploadMode, steps jobs.Steps) (string, error) {
	if s.beforeSave != nil {
		s.beforeSave()
	}
	if s.saving != nil {
		if err := s.saving(); err != nil {
			return "", err
		}
	}
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close() // read only
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	body := &counting{r: d.GiveWay(ctx, f), size: st.Size(), steps: steps}
	return d.Upload(ctx, target, body, st.Size(), modified, mode)
}

// repack is the job.
func (s *Server) repack(ctx context.Context, d *drive.Drive, vault, p, format, sound string, trash bool, steps jobs.Steps) error {
	done, err := s.ffmpegReady(ctx, steps)
	if err != nil {
		return err
	}
	defer done()
	film, fi, err := s.probeFilm(d, p)
	if err != nil {
		return err
	}
	work, err := s.newWork(format + "-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work) // ignore the error: emptied at the next start
	out := filepath.Join(work, "film."+format)
	steps("convert", 0)
	err = s.ffmpeg.Remux(ctx, openerOf(d, p), fi.ModTime(), film, format, sound, out, func(share float64) { steps("convert", share) })
	done() // FFmpeg has ended: the next job may start while this one saves
	if err != nil {
		var failed *ffmpeg.Failed
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.As(err, &failed) && format == ffmpeg.FormatMKV:
			return userr.Wrap(err, http.StatusUnprocessableEntity, "FFmpeg could not make an MKV of this film.", "The original is unchanged. The log has what FFmpeg said.")
		case errors.As(err, &failed):
			return userr.Wrap(err, http.StatusUnprocessableEntity, "FFmpeg could not make an MP4 of this film.", "The original is unchanged. The log has what FFmpeg said.")
		}
		return err
	}

	steps("save", 0)
	wanted := ffmpeg.NameAs(path.Base(p), format)
	saved, err := s.saveWork(ctx, d, out, path.Join(path.Dir(p), wanted), steps)
	if err != nil {
		return err
	}
	if trash {
		steps("delete", -1)
		if err := d.Delete(ctx, []string{p}, nil); err != nil {
			return userr.Wrap(err, http.StatusBadGateway, "The new film is there, but the original could not be deleted.", "Delete it yourself.")
		}
		// A film made anew in its own format could not take its name while the original had it.
		if path.Base(saved) != wanted && strings.EqualFold(wanted, path.Base(p)) {
			if moved, err := d.Rename(ctx, saved, wanted); err == nil {
				s.positionsMoved(vault, saved, vault, moved)
			}
		}
	}
	return nil
}

// counting tells the share of the film saved so far.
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
