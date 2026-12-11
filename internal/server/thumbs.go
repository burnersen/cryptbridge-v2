// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

// The preview pictures of the rows (0.30, package thumbs). The page asks
// for the rows it shows, a few at a time; the server makes a picture once
// and keeps it sealed in <data>/thumbs. Photos are decoded here (two at a
// time), films go through FFmpeg (one at a time, its own place: a long
// conversion never holds them up), and only when FFmpeg is installed: the
// rows never start its download. A picture chosen for a film in the
// cutting bar (POST /api/thumbs/pick) is kept by vault and path in
// <data>/thumb-picks, sealed too, and stays when the cache is emptied.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/drive"
	"github.com/burnersen/cryptbridge-v2/internal/ffmpeg"
	"github.com/burnersen/cryptbridge-v2/internal/keyring"
	"github.com/burnersen/cryptbridge-v2/internal/thumbs"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

// thumbCacheMax: the cache of preview pictures stays below this (the
// oldest looked at go first). About 15 000 pictures.
const thumbCacheMax = 300 << 20

type thumbWork struct {
	once  sync.Once
	cache *thumbs.Cache
	pics  chan struct{} // photos decoded at once
	films chan struct{} // films through FFmpeg at once

	mu    sync.Mutex
	picks map[string]float64 // by keyring.Mac of vault and path
	read  bool
}

func (s *Server) thumbWork() *thumbWork {
	t := &s.thumbs
	t.once.Do(func() {
		t.cache = thumbs.NewCache(filepath.Join(s.opt.DataDir, "thumbs"), thumbCacheMax)
		t.pics = make(chan struct{}, 2)
		t.films = make(chan struct{}, 1)
	})
	return t
}

func (s *Server) picksFile() string { return filepath.Join(s.opt.DataDir, "thumb-picks") }

const picksLabel = "thumb-picks"

// pickOf is the second chosen as the picture of a film, 0 when none.
func (s *Server) pickOf(k *keyring.Keyring, vault, p string) float64 {
	t := s.thumbWork()
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.read {
		t.read = true
		t.picks = map[string]float64{}
		if raw, err := os.ReadFile(s.picksFile()); err == nil {
			if plain, err := k.Unseal(picksLabel, raw); err == nil {
				_ = json.Unmarshal(plain, &t.picks) // ignore: a damaged list is an empty one
			}
		}
	}
	return t.picks[k.Mac(picksLabel, vault, p)]
}

func (s *Server) setPick(k *keyring.Keyring, vault, p string, at float64) error {
	s.pickOf(k, vault, p) // read the list first
	t := s.thumbWork()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.picks[k.Mac(picksLabel, vault, p)] = at
	plain, err := json.Marshal(t.picks)
	if err != nil {
		return err
	}
	sealed, err := k.Seal(picksLabel, plain)
	if err != nil {
		return err
	}
	return os.WriteFile(s.picksFile(), sealed, 0o600)
}

// filmAt: where in a film its picture is taken when none was chosen: a
// tenth in (past the titles), at most two minutes.
func filmAt(duration float64) float64 {
	if duration <= 0 {
		return 5
	}
	at := duration / 10
	if at > 120 {
		at = 120
	}
	if at < 1 {
		at = duration / 2
	}
	return at
}

// apiThumb: GET /api/thumb?vault=&path= gives the preview picture of a
// file as a JPEG, or 204 No Content when there is none (not a photo or a
// film, FFmpeg missing, locked). Never kept by the browser on disk.
func (s *Server) apiThumb(w http.ResponseWriter, r *http.Request) {
	d, id, p, err := s.vaultAndPath(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !whoOf(r).sees(id, p) {
		s.fail(w, r, errNotShared())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	k, err := s.app.Keyring()
	if err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	e, err := d.Stat(p)
	if err != nil || e.Dir {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	film := e.Kind == "video"
	if !film && !thumbs.IsPicture(e.Name) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	key := thumbs.Key{Vault: id, Dir: path.Dir("/" + p)[1:], Name: e.Name, Size: e.Size, Mod: e.Modified}
	if film {
		key.At = s.pickOf(k, id, p)
	}
	t := s.thumbWork()
	if jpg, ok := t.cache.Get(k, key); ok {
		writeThumb(w, jpg)
		return
	}
	if film {
		if _, ok := s.ffmpeg.Path(); !ok {
			w.WriteHeader(http.StatusNoContent) // not kept: once FFmpeg is there, the picture comes
			return
		}
	}
	slot := t.pics
	if film {
		slot = t.films
	}
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
	case <-r.Context().Done():
		return // the page went on: the row is not shown any more
	}
	// Made by another request meanwhile?
	if jpg, ok := t.cache.Get(k, key); ok {
		writeThumb(w, jpg)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	jpg, err := s.makeThumb(ctx, d, p, e, key.At)
	if (errors.Is(err, thumbs.ErrNoPicture) || errors.Is(err, ffmpeg.ErrNoFrame)) && ctx.Err() == nil { // a stopped request proves nothing
		if err := t.cache.Put(k, key, nil); err != nil {
			s.log.Warn("preview picture not kept", "err", err)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		if ctx.Err() == nil {
			s.log.Info("preview picture not made", "err", err)
		}
		w.WriteHeader(http.StatusNoContent) // not kept: a hiccup of the cloud may pass
		return
	}
	if err := t.cache.Put(k, key, jpg); err != nil {
		s.log.Warn("preview picture not kept", "err", err)
	}
	writeThumb(w, jpg)
}

func writeThumb(w http.ResponseWriter, jpg []byte) {
	if len(jpg) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Content-Length", strconv.Itoa(len(jpg)))
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(jpg) // ignore: the page went away
}

// makeThumb makes the picture of a photo or a film.
func (s *Server) makeThumb(ctx context.Context, d *drive.Drive, p string, e drive.Entry, at float64) ([]byte, error) {
	if e.Kind != "video" {
		f, _, err := d.OpenFile(p)
		if err != nil {
			return nil, err
		}
		defer f.Close() // read only
		jpg, err := thumbs.FromPicture(f, e.Name)
		if errors.Is(err, thumbs.ErrNoPicture) {
			// Too big or a kind Go does not read: FFmpeg, where it is there.
			if _, ok := s.ffmpeg.Path(); ok {
				if j, err := s.ffmpeg.Frame(ctx, s.opener(d, p), e.Modified, 0, thumbs.Size); err == nil {
					return j, nil
				}
			}
		}
		return jpg, err
	}
	if at <= 0 {
		film, _, err := s.probeFilm(d, p)
		if err != nil {
			return nil, err
		}
		at = filmAt(film.Duration)
	}
	jpg, err := s.ffmpeg.Frame(ctx, s.opener(d, p), e.Modified, at, thumbs.Size)
	if errors.Is(err, ffmpeg.ErrNoFrame) && at > 0 {
		jpg, err = s.ffmpeg.Frame(ctx, s.opener(d, p), e.Modified, 0, thumbs.Size)
	}
	var failed *ffmpeg.Failed
	if errors.As(err, &failed) && ctx.Err() == nil {
		return nil, ffmpeg.ErrNoFrame // FFmpeg cannot read it: not tried again until it changes
	}
	return jpg, err
}

// apiThumbsClear: POST /api/thumbs/clear {vault, path} forgets the
// pictures of one folder; without vault every picture.
func (s *Server) apiThumbsClear(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if req.Vault == "" && !whoOf(r).owner {
		s.fail(w, r, errNotShared())
		return
	}
	t := s.thumbWork()
	var err error
	if req.Vault == "" {
		err = t.cache.DropAll()
	} else {
		k, kerr := s.app.Keyring()
		if kerr != nil {
			s.fail(w, r, kerr)
			return
		}
		p, cerr := drive.Clean(req.Path)
		if cerr != nil {
			s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
			return
		}
		err = t.cache.DropFolder(k, req.Vault, p)
	}
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The preview pictures could not be removed.", "The log has the details."))
		return
	}
	s.log.Info("preview pictures removed", "all", req.Vault == "")
	writeJSON(w, map[string]any{"ok": true, "used": t.cache.Used()})
}

// apiThumbsUsed: GET /api/thumbs gives the size of the cache.
func (s *Server) apiThumbsUsed(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"used": s.thumbWork().cache.Used()})
}

// apiThumbPick: POST /api/thumbs/pick {vault, path, at} makes the picture
// of a film from second at (chosen under the film while cutting).
func (s *Server) apiThumbPick(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string  `json:"vault"`
		Path  string  `json:"path"`
		At    float64 `json:"at"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := drive.Clean(req.Path)
	if err == nil && !whoOf(r).sees(req.Vault, p) {
		s.fail(w, r, errNotShared())
		return
	}
	if err != nil || req.At < 0 {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	k, err := s.app.Keyring()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	e, err := d.Stat(p)
	if err != nil || e.Kind != "video" {
		s.fail(w, r, userr.New(http.StatusNotFound, "This file was not found.", "It may have been moved or deleted. Read the folder afresh."))
		return
	}
	if _, ok := s.ffmpeg.Path(); !ok {
		s.fail(w, r, userr.New(http.StatusConflict, "FFmpeg is needed for the picture of a film.", "Install it with the check of a film or \"Make an MP4\"."))
		return
	}
	at := req.At
	if at == 0 {
		at = 0.001 // 0 means "not chosen"
	}
	t := s.thumbWork()
	select {
	case t.films <- struct{}{}:
		defer func() { <-t.films }()
	case <-r.Context().Done():
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	jpg, err := s.makeThumb(ctx, d, p, e, at)
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusUnprocessableEntity, "No picture at this point of the film.", "Choose another point."))
		return
	}
	key := thumbs.Key{Vault: req.Vault, Dir: path.Dir("/" + p)[1:], Name: e.Name, Size: e.Size, Mod: e.Modified, At: at}
	if err := t.cache.Put(k, key, jpg); err != nil {
		s.log.Warn("preview picture not kept", "err", err)
	}
	if err := s.setPick(k, req.Vault, p, at); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The choice could not be saved.", "The log has the details."))
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}
