// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Playing what the browser cannot play by itself (0.29), with FFmpeg
// (package ffmpeg, live.go), on the stream address of the film:
//
//   - /stream/TOKEN/NAME?live=1&a=N&t=SEC: the film with sound track N,
//     from second SEC on, as a fragmented MP4 made while it plays: the
//     picture copied, a sound the browser cannot play (AC-3, E-AC-3, DTS)
//     as AAC. A jump of the player asks again with another t.
//   - /stream/TOKEN/NAME?sub=N: subtitle track N of the film as WebVTT.
//
// The token of the stream is the key, as for the film itself.

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// maxLive films play through FFmpeg at once; more would slow every one.
const maxLive = 4

// apiFFmpegInstall downloads FFmpeg now (the player asks for it before it
// plays a film through it). {"probe": true} also gets ffprobe where an
// FFmpeg of 0.34 or earlier has none (converting needs it, shrink.go).
func (s *Server) apiFFmpegInstall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Probe bool `json:"probe"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.ffmpeg.Info().Available {
		s.fail(w, r, errNoFFmpeg())
		return
	}
	_, there := s.ffmpeg.Path()
	_, probe := s.ffmpeg.ProbePath()
	if !there || (req.Probe && !probe) {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
		defer cancel()
		install := s.ffmpeg.Install
		if req.Probe {
			install = s.ffmpeg.InstallProbe
		}
		if _, err := install(ctx, nil); err != nil {
			s.fail(w, r, userr.Wrap(err, http.StatusBadGateway, "FFmpeg could not be downloaded.", "Check the internet connection and try again. The log has the details."))
			return
		}
	}
	writeJSON(w, s.ffmpeg.Info())
}

// serveLive answers the two kinds of stream address above; it reports
// false when the request is a plain one.
func (s *Server) serveLive(w http.ResponseWriter, r *http.Request, vault string, d *drive.Drive, p string) bool {
	q := r.URL.Query()
	switch {
	case q.Get("sub") != "":
		n, err := strconv.Atoi(q.Get("sub"))
		if err != nil || n < 0 {
			http.Error(w, "not valid", http.StatusBadRequest)
			return true
		}
		start, err := strconv.ParseFloat(q.Get("t"), 64)
		if q.Get("t") == "" {
			start, err = 0, nil
		}
		if err != nil || start < 0 {
			http.Error(w, "not valid", http.StatusBadRequest)
			return true
		}
		dur, err := strconv.ParseFloat(q.Get("d"), 64)
		if q.Get("d") == "" {
			dur, err = 0, nil
		}
		if err != nil || dur < 0 {
			http.Error(w, "not valid", http.StatusBadRequest)
			return true
		}
		s.serveSubtitle(w, r, vault, d, p, n, start, dur)
		return true
	case q.Get("live") == "1" && q.Get("kf") == "1":
		start, err := strconv.ParseFloat(q.Get("t"), 64)
		if err != nil || start < 0 {
			http.Error(w, "not valid", http.StatusBadRequest)
			return true
		}
		s.serveKeyframe(w, r, d, p, start)
		return true
	case q.Get("live") == "1":
		n, err1 := strconv.Atoi(q.Get("a"))
		start, err2 := strconv.ParseFloat(q.Get("t"), 64)
		if err1 != nil || err2 != nil || n < 0 || start < 0 {
			http.Error(w, "not valid", http.StatusBadRequest)
			return true
		}
		s.serveSound(w, r, d, p, n, start)
		return true
	}
	return false
}

func (s *Server) opener(d *drive.Drive, p string) ffmpeg.Opener {
	return func() (io.ReadSeekCloser, error) {
		f, _, err := d.OpenFile(p)
		return f, err
	}
}

func (s *Server) serveSound(w http.ResponseWriter, r *http.Request, d *drive.Drive, p string, n int, start float64) {
	if _, ok := s.ffmpeg.Path(); !ok {
		http.Error(w, "FFmpeg is not installed", http.StatusServiceUnavailable)
		return
	}
	select {
	case s.liveSlot <- struct{}{}:
		defer func() { <-s.liveSlot }()
	default:
		http.Error(w, "too many films at once", http.StatusServiceUnavailable)
		return
	}
	film, fi, err := s.probeFilm(d, p)
	if err != nil {
		http.Error(w, "The file could not be opened.", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "video/mp4")
	h.Set("Cache-Control", "no-store")
	h.Set("Accept-Ranges", "none")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if err := s.ffmpeg.Sound(r.Context(), s.opener(d, p), fi.ModTime(), film, n, start, w); err != nil {
		s.log.Warn("film through FFmpeg", "err", err)
	}
}

// serveKeyframe says where the live film from second start really begins
// (the key frame before it), so the page counts its time right.
func (s *Server) serveKeyframe(w http.ResponseWriter, r *http.Request, d *drive.Drive, p string, start float64) {
	f, fi, err := d.OpenFile(p)
	if err != nil {
		http.Error(w, "The file could not be opened.", http.StatusNotFound)
		return
	}
	_ = f.Close() // ignore: read only, only its time was wanted
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	at, err := s.ffmpeg.Keyframe(ctx, s.opener(d, p), fi.ModTime(), start)
	if err != nil {
		s.log.Warn("key frame through FFmpeg", "err", err)
		http.Error(w, "no key frame", http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]float64{"at": at})
}

func (s *Server) serveSubtitle(w http.ResponseWriter, r *http.Request, vault string, d *drive.Drive, p string, n int, start, dur float64) {
	if _, ok := s.ffmpeg.Path(); !ok {
		http.Error(w, "FFmpeg is not installed", http.StatusServiceUnavailable)
		return
	}
	f, fi, err := d.OpenFile(p)
	if err != nil {
		http.Error(w, "The file could not be opened.", http.StatusNotFound)
		return
	}
	_ = f.Close() // ignore: read only, only its size and time were wanted
	h := w.Header()
	h.Set("Content-Type", "text/vtt; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	key := subKey{vault: vault, path: p, n: n, size: fi.Size(), mod: fi.ModTime().UnixNano()}
	if vtt, ok := s.subs.get(key); ok {
		h.Set("X-Complete", "1") // the page needs no other part
		_, _ = w.Write(vtt)      // ignore: the player went on
		return
	}
	select {
	case s.liveSlot <- struct{}{}:
		defer func() { <-s.liveSlot }()
	default:
		http.Error(w, "too many films at once", http.StatusServiceUnavailable)
		return
	}
	// Every cue goes out as soon as FFmpeg has it; read from the start, the
	// whole track is kept for the next time.
	var all bytes.Buffer
	out := io.Writer(&flushWriter{w: w, rc: http.NewResponseController(w)})
	whole := start == 0 && dur == 0
	if whole {
		out = io.MultiWriter(out, &all)
	}
	err = s.ffmpeg.Subtitle(r.Context(), s.opener(d, p), fi.ModTime(), n, start, dur, out)
	if err != nil {
		if r.Context().Err() == nil {
			s.log.Warn("subtitles through FFmpeg", "err", err)
		}
		return
	}
	if whole && all.Len() > 0 {
		s.subs.put(key, all.Bytes())
	}
}

// flushWriter sends every write at once.
type flushWriter struct {
	w  io.Writer
	rc *http.ResponseController
}

func (f *flushWriter) Write(b []byte) (int, error) {
	n, err := f.w.Write(b)
	if err == nil {
		_ = f.rc.Flush() // ignore: a writer that cannot flush sends at the end
	}
	return n, err
}

// subCache keeps the last subtitles read: FFmpeg reads the whole film for
// them, the next film of the evening may want them again.
type subKey struct {
	vault, path string
	n           int
	size, mod   int64
}

type subCache struct {
	mu   sync.Mutex
	keys []subKey
	vtt  map[subKey][]byte
}

const subCacheSize = 16

func (c *subCache) get(k subKey) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.vtt[k]
	return b, ok
}

func (c *subCache) put(k subKey, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.vtt == nil {
		c.vtt = map[subKey][]byte{}
	}
	if _, ok := c.vtt[k]; ok {
		return
	}
	if len(c.keys) >= subCacheSize {
		delete(c.vtt, c.keys[0])
		c.keys = c.keys[1:]
	}
	c.keys = append(c.keys, k)
	c.vtt[k] = b
}
