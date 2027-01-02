// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// The preview pictures of the rows (0.30, package thumbs). The page asks
// for the rows it shows, a few at a time; the server makes a picture once
// and keeps it sealed in <data>/thumbs. Photos are decoded here, films go
// through FFmpeg (places of their own: a long conversion never holds them
// up), up to four of each at a time since 0.40: most of the time goes into
// waiting for the cloud. Films only when FFmpeg is installed: the
// rows never start its download. A picture chosen for a film in the
// cutting bar (POST /api/thumbs/pick) is kept by vault and path in
// <data>/thumb-picks, sealed too, and stays when the cache is emptied.
//
// Rows in view come first, across every page and device (0.30.2, the
// user's server: the rest of a list asked by one page held the one place
// of the films while another page waited for the rows it shows). A
// request for the rest of a list (bg=1) waits until no request for a row
// in view waits or works, only quietAtOnce at a time, and gives way at once when
// one comes (503, the page asks again later). A stopped request stops
// reading the file (ctxReader), so its place is free at once.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/burnersen/CryptCentral/internal/cleanname"
	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/probe"
	"github.com/burnersen/CryptCentral/internal/thumbs"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// thumbCacheMax: the cache of preview pictures stays below this (the
// oldest looked at go first). About 15 000 pictures.
const thumbCacheMax = 300 << 20

// quietAtOnce: requests for the rest of a list worked on at once.
const quietAtOnce = 3

type thumbWork struct {
	once  sync.Once
	cache *thumbs.Cache
	pics  *gate         // photos decoded at once
	films *gate         // films through FFmpeg at once
	quiet chan struct{} // requests for the rest of a list at once, of all pages
	front atomic.Int32  // requests for rows in view waiting or working

	mu    sync.Mutex
	stops map[*int]context.CancelFunc // under mu: requests for the rest of a list on their way
	picks map[string]float64          // by keyring.Mac of vault and path
	read  bool
}

func (s *Server) thumbWork() *thumbWork {
	t := &s.thumbs
	t.once.Do(func() {
		t.cache = thumbs.NewCache(filepath.Join(s.opt.DataDir, "thumbs"), thumbCacheMax)
		places := min(4, max(2, runtime.NumCPU()))
		t.pics = newGate(places)
		t.films = newGate(places)
		t.quiet = make(chan struct{}, quietAtOnce)
		t.stops = map[*int]context.CancelFunc{}
	})
	return t
}

// inFront marks a request for a row in view until done is called: the
// requests for the rest of a list stop and wait.
func (t *thumbWork) inFront() (done func()) {
	t.front.Add(1)
	t.mu.Lock()
	for _, stop := range t.stops {
		stop()
	}
	t.mu.Unlock()
	return func() { t.front.Add(-1) }
}

// quietTurn waits for the turn of a request for the rest of a list: no
// more such requests than quietAtOnce, no request for a row in view, a free place in slot.
// ctx of the turn ends when a request for a row in view comes; done gives
// everything back. ok is false when the page went on or the turn was
// taken away while waiting.
func (t *thumbWork) quietTurn(parent context.Context, slot *gate) (ctx context.Context, done func(), ok bool) {
	select {
	case t.quiet <- struct{}{}:
	case <-parent.Done():
		return nil, nil, false
	}
	ctx, cancel := context.WithCancel(parent)
	id := new(int)
	t.mu.Lock()
	t.stops[id] = cancel
	t.mu.Unlock()
	leave := func() {
		t.mu.Lock()
		delete(t.stops, id)
		t.mu.Unlock()
		cancel()
		<-t.quiet
	}
	for t.front.Load() > 0 {
		select {
		case <-time.After(150 * time.Millisecond):
		case <-ctx.Done():
			leave()
			return nil, nil, false
		}
	}
	if !slot.enter(ctx) {
		leave()
		return nil, nil, false
	}
	return ctx, func() { slot.leave(); leave() }, true
}

// gate gives a few places, the newest waiting request first (0.30.2):
// the page asks for the rows the user looks at now, so a request that
// waits longer is for rows scrolled away, even when the stop of the page
// never reached the program (a proxy in between may keep the request).
type gate struct {
	mu      sync.Mutex
	free    int
	waiting []chan struct{} // the newest last
}

func newGate(places int) *gate { return &gate{free: places} }

// enter waits for a place; false when ctx ended first.
func (g *gate) enter(ctx context.Context) bool {
	g.mu.Lock()
	if g.free > 0 {
		g.free--
		g.mu.Unlock()
		return true
	}
	turn := make(chan struct{})
	g.waiting = append(g.waiting, turn)
	g.mu.Unlock()
	select {
	case <-turn:
		return true
	case <-ctx.Done():
	}
	g.mu.Lock()
	for i, w := range g.waiting {
		if w == turn {
			g.waiting = append(g.waiting[:i], g.waiting[i+1:]...)
			g.mu.Unlock()
			return false
		}
	}
	g.mu.Unlock()
	g.leave() // the place came meanwhile: the next one gets it
	return false
}

// leave gives the place to the newest waiting request.
func (g *gate) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if n := len(g.waiting); n > 0 {
		turn := g.waiting[n-1]
		g.waiting = g.waiting[:n-1]
		close(turn)
		return
	}
	g.free++
}

// ctxReader stops reading once ctx ends: the cloud is not read on for a
// picture nobody waits for.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func (s *Server) picksFile() string { return filepath.Join(s.opt.DataDir, "thumb-picks") }

const picksLabel = "thumb-picks"

// pickKey names the chosen moment of a film by its size and time, as the
// pictures (0.30.5): it moves with the film. Until 0.30.4 it was named by
// path; an old name of a choice still counts (oldPicks).
func pickKey(k *keyring.Keyring, vault string, e drive.Entry) string {
	return k.Mac(picksLabel, "file", vault, strconv.FormatInt(e.Size, 10), strconv.FormatInt(e.Modified.UnixNano(), 10))
}

// oldPicks are the names a choice may have from before: that of 0.30.5 to
// 0.73 (by size and time, under the old name of the program) and the one by
// path until 0.30.4.
func oldPicks(k *keyring.Keyring, vault, p string, e drive.Entry) []string {
	return []string{
		k.OldMac(picksLabel, "file", vault, strconv.FormatInt(e.Size, 10), strconv.FormatInt(e.Modified.UnixNano(), 10)),
		k.OldMac(picksLabel, vault, p),
	}
}

// pickOf is the second chosen as the picture of a film, 0 when none.
func (s *Server) pickOf(k *keyring.Keyring, vault, p string, e drive.Entry) float64 {
	t := s.thumbWork()
	t.mu.Lock()
	defer t.mu.Unlock()
	s.readPicks(k)
	if at, ok := t.picks[pickKey(k, vault, e)]; ok {
		return at
	}
	for _, name := range oldPicks(k, vault, p, e) {
		if at, ok := t.picks[name]; ok {
			return at
		}
	}
	return 0
}

// readPicks reads the list of chosen moments once (under t.mu).
func (s *Server) readPicks(k *keyring.Keyring) {
	t := &s.thumbs
	if !t.read {
		t.read = true
		t.picks = map[string]float64{}
		if raw, err := os.ReadFile(s.picksFile()); err == nil {
			if plain, err := k.Unseal(picksLabel, raw); err == nil {
				_ = json.Unmarshal(plain, &t.picks) // ignore: a damaged list is an empty one
			}
		}
	}
}

func (s *Server) setPick(k *keyring.Keyring, vault, p string, e drive.Entry, at float64) error {
	t := s.thumbWork()
	t.mu.Lock()
	defer t.mu.Unlock()
	s.readPicks(k)
	for _, name := range oldPicks(k, vault, p, e) {
		delete(t.picks, name)
	}
	t.picks[pickKey(k, vault, e)] = at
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

// quickFrom: from this second on the key frame before the chosen second
// is good enough as the picture of a film. Earlier it could be the first
// picture of the film, which is often black.
const quickFrom = 15

// gapOf is the time between two key frames of the picture, 0 when the
// header does not say it.
func gapOf(info probe.Info) float64 {
	for _, st := range info.Streams {
		if st.Type == "video" {
			return st.Keyframes
		}
	}
	return 0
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
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		later(w, r)
		return
	}
	if err != nil || e.Dir {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	film := e.Kind == "video"
	if !film && !thumbs.IsPicture(e.Name) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	key := thumbs.Key{Vault: id, Size: e.Size, Mod: e.Modified}
	if film {
		key.At = s.pickOf(k, id, p, e)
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
	turn := r.Context()
	quiet := r.URL.Query().Get("bg") == "1"
	if quiet {
		c, done, ok := t.quietTurn(r.Context(), slot)
		if !ok {
			busy(w, r)
			return
		}
		defer done()
		turn = c
	} else {
		defer t.inFront()()
		if !slot.enter(r.Context()) {
			return // the page went on: the row is not shown any more
		}
		defer slot.leave()
	}
	// Made by another request meanwhile?
	if jpg, ok := t.cache.Get(k, key); ok {
		writeThumb(w, jpg)
		return
	}
	ctx, cancel := context.WithTimeout(turn, 45*time.Second)
	defer cancel()
	jpg, err := s.makeThumb(ctx, d, id, p, e, key.At)
	if quiet && turn.Err() != nil {
		busy(w, r) // gave way to a row in view
		return
	}
	if (errors.Is(err, thumbs.ErrNoPicture) || errors.Is(err, ffmpeg.ErrNoFrame)) && ctx.Err() == nil { // a stopped request proves nothing
		if err := t.cache.Put(k, key, nil); err != nil {
			s.log.Warn("preview picture not kept", "err", err)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		if turn.Err() == nil {
			s.log.Info("preview picture not made", "err", err)
		}
		later(w, r) // not kept: a hiccup of the cloud may pass
		return
	}
	if err := t.cache.Put(k, key, jpg); err != nil {
		s.log.Warn("preview picture not kept", "err", err)
	}
	writeThumb(w, jpg)
}

// busy: a request for the rest of a list gave way; the page asks again.
func busy(w http.ResponseWriter, r *http.Request) {
	if r.Context().Err() != nil {
		return // the page went on
	}
	w.Header().Set("Retry-After", "1")
	http.Error(w, "busy with the rows in view", http.StatusServiceUnavailable)
}

// later: the cloud did not give the picture this time (0.40). 204 would
// say that the file has none, and the page did not ask again until it was
// loaded anew; so it asks once more after a while.
func later(w http.ResponseWriter, r *http.Request) {
	if r.Context().Err() != nil {
		return // the page went on
	}
	w.Header().Set("Retry-After", "5")
	http.Error(w, "the cloud did not answer", http.StatusServiceUnavailable)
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
func (s *Server) makeThumb(ctx context.Context, d *drive.Drive, vault, p string, e drive.Entry, at float64) ([]byte, error) {
	if e.Kind != "video" {
		f, _, err := d.OpenFile(p)
		if err != nil {
			return nil, err
		}
		defer f.Close() // read only
		jpg, err := thumbs.FromPicture(ctxReader{ctx, f}, e.Name)
		if errors.Is(err, thumbs.ErrNoPicture) {
			// Too big or a kind Go does not read: FFmpeg, where it is there.
			if _, ok := s.ffmpeg.Path(); ok {
				if j, err := s.ffmpeg.Frame(ctx, s.opener(d, p), e.Modified, 0, thumbs.Size, false); err == nil {
					return j, nil
				}
			}
		}
		return jpg, err
	}
	return s.filmFrame(ctx, d, vault, p, e, at)
}

// filmFrame gives the picture of a film at second at, or at the place
// filmAt chooses (0). Only the places needed are read, straight from the
// cloud (drive.Pieces); the program's own reader and FFmpeg share them.
// ErrNoFrame says the film gives none; an error of the cloud on the way is
// given as such, so it never counts as "no picture".
func (s *Server) filmFrame(ctx context.Context, d *drive.Drive, vault, p string, e drive.Entry, at float64) ([]byte, error) {
	film, _, err := d.OpenPieces(ctx, p)
	if err != nil {
		return nil, err
	}
	defer film.Close() // read only
	d.Behind(film)
	open := func() (io.ReadSeekCloser, error) { return film.Reader(), nil }
	type try struct {
		at    float64
		quick bool
	}
	tries := []try{{at, false}, {0, false}}
	if at <= 0 {
		info, err := probe.File(film, e.Size, p)
		if err != nil {
			s.log.Info("film: header not readable", "err", err)
		} else if facts, ok := cleanname.FromProbe(info); ok {
			s.facts.put(factsKey(vault, p, e.Size, e.Modified), facts) // for the clean names
		}
		at = filmAt(info.Duration)
		tries = []try{{at, false}, {0, false}}
		if at >= quickFrom || gapOf(info) > 0 && gapOf(info) <= at {
			tries = append([]try{{at, true}}, tries...)
		}
	}
	for _, t := range tries {
		if err := errors.Join(ctx.Err(), film.Failed()); err != nil {
			return nil, err
		}
		jpg, err := s.ffmpeg.Frame(ctx, open, e.Modified, t.at, thumbs.Size, t.quick)
		if err == nil {
			return jpg, nil
		}
		var failed *ffmpeg.Failed
		if !errors.Is(err, ffmpeg.ErrNoFrame) && !errors.As(err, &failed) {
			return nil, err
		}
	}
	if err := errors.Join(ctx.Err(), film.Failed()); err != nil {
		return nil, err
	}
	return nil, ffmpeg.ErrNoFrame // not tried again until it changes
}

// apiThumbsClear: POST /api/thumbs/clear {vault, path} forgets the
// pictures of one folder; without vault every picture.
func (s *Server) apiThumbsClear(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
		// Sheets: the overviews of films instead (overview.go), all of them.
		// They took longer to make, so they never go with the small pictures.
		Sheets bool `json:"sheets"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if (req.Vault == "" || req.Sheets) && !whoOf(r).owner {
		s.fail(w, r, errNotShared())
		return
	}
	t := s.thumbWork()
	var err error
	if req.Sheets {
		err = s.sheetCache().DropAll()
	} else if req.Vault == "" {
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
		if !whoOf(r).reaches(req.Vault, p) {
			s.fail(w, r, errNotShared())
			return
		}
		d, derr := s.app.Drive(req.Vault)
		if derr != nil {
			s.fail(w, r, derr)
			return
		}
		// The pictures are named by size and time (0.30.5): the files of
		// the folder say which.
		list, lerr := d.List(p)
		if lerr != nil {
			s.fail(w, r, lerr)
			return
		}
		var keys []thumbs.Key
		for _, e := range list {
			if !e.Dir {
				keys = append(keys, thumbs.Key{Vault: req.Vault, Size: e.Size, Mod: e.Modified})
			}
		}
		err = t.cache.Drop(k, keys)
	}
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The preview pictures could not be removed.", "The log has the details."))
		return
	}
	s.log.Info("preview pictures removed", "all", req.Vault == "", "overviews", req.Sheets)
	writeJSON(w, map[string]any{"ok": true, "used": t.cache.Used()})
}

// apiThumbsUsed: GET /api/thumbs gives the size of the cache, and of the
// one of the overviews.
func (s *Server) apiThumbsUsed(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"used": s.thumbWork().cache.Used(), "sheets": s.sheetCache().Used()})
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
	if !t.films.enter(r.Context()) {
		return
	}
	defer t.films.leave()
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	jpg, err := s.makeThumb(ctx, d, req.Vault, p, e, at)
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusUnprocessableEntity, "No picture at this point of the film.", "Choose another point."))
		return
	}
	key := thumbs.Key{Vault: req.Vault, Size: e.Size, Mod: e.Modified, At: at}
	if err := t.cache.Put(k, key, jpg); err != nil {
		s.log.Warn("preview picture not kept", "err", err)
	}
	if err := s.setPick(k, req.Vault, p, e, at); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The choice could not be saved.", "The log has the details."))
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}
