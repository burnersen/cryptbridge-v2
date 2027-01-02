// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// The overviews of films (0.61, the user's wish of 31.12.2026): one picture
// with moments of the whole film in a grid, their times and what one wants
// to know about it. Drawn by package sheet; here is the way from the vault
// and back.
//
// An overview is made once and kept sealed in <data>/sheets, as the preview
// pictures beside it and named like them by size and time, so it follows a
// film that is moved or renamed. One per film, whatever the settings were:
// what is shown when the pointer rests on a film is what is there, nothing
// is made for that. POST /api/overview makes the one of a film when it is
// opened, POST /api/overview/start those of many as a job, on request also as
// files in the vault.
//
// A film in a cloud is read at single places only (drive.Pieces), over
// a few connections at once: what costs is waiting for the cloud, the
// pictures themselves are key frames and take no time.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/jobs"
	"github.com/burnersen/CryptCentral/internal/probe"
	"github.com/burnersen/CryptCentral/internal/sheet"
	"github.com/burnersen/CryptCentral/internal/thumbs"
	"github.com/burnersen/CryptCentral/internal/userr"
)

const (
	// sheetCacheMax: about 20,000 overviews, or 4000 in the highest quality;
	// those looked at longest ago go.
	sheetCacheMax = 2 << 30
	// sheetsAtOnce: films worked on at once, for all pages and jobs, so one
	// opened by hand does not wait for a whole folder.
	sheetsAtOnce = 2
	// shotsAtOnce: pictures of one film at once, each over a connection of
	// its own: most of the time goes into waiting for the cloud.
	shotsAtOnce = 5
	// sheetWait: a film that takes longer than this hangs.
	sheetWait = 10 * time.Minute
	// brighter: how often a black picture is looked for again further on.
	brighter = 3
)

type sheetWork struct {
	once  sync.Once
	cache *thumbs.Cache
	slot  chan struct{}

	// The pictures of the film whose settings are being tried out: a click
	// on "light" must not read the film again.
	mu    sync.Mutex
	film  string
	info  probe.Info
	shots map[string]ffmpeg.Still
}

func (s *Server) sheetWork() *sheetWork {
	t := &s.sheets
	t.once.Do(func() {
		t.cache = thumbs.NewCache(filepath.Join(s.opt.DataDir, "sheets"), sheetCacheMax)
		t.slot = make(chan struct{}, sheetsAtOnce)
	})
	return t
}

func (s *Server) sheetCache() *thumbs.Cache { return s.sheetWork().cache }

func sheetKey(vault string, e drive.Entry) thumbs.Key {
	return thumbs.Key{Vault: vault, Size: e.Size, Mod: e.Modified}
}

// keptSheet is the overview that is there already. Where the film was
// renamed since, its header gets the new name.
func (s *Server) keptSheet(ctx context.Context, vault string, e drive.Entry) (sheet.Sheet, bool) {
	k, err := s.app.Keyring()
	if err != nil {
		return sheet.Sheet{}, false
	}
	raw, ok := s.sheetCache().Get(k, sheetKey(vault, e))
	if !ok || len(raw) == 0 {
		return sheet.Sheet{}, false
	}
	have, err := sheet.Unpack(raw)
	if err != nil || !have.Stale(e.Path) {
		return have, err == nil
	}
	now, png, err := have.Renamed(e.Path)
	if err == nil {
		now.Image, err = s.ffmpeg.WebP(ctx, png, now.Set.WebP())
	}
	if err != nil {
		s.log.Info("overview: the new name is not in it", "err", err)
		return have, true
	}
	if err := s.keepSheet(vault, e, now); err != nil {
		s.log.Warn("overview not kept", "err", err)
	}
	return now, true
}

func (s *Server) keepSheet(vault string, e drive.Entry, made sheet.Sheet) error {
	k, err := s.app.Keyring()
	if err != nil {
		return err
	}
	raw, err := made.Pack()
	if err != nil {
		return err
	}
	s.filmLengths.drop(factsKey(vault, e.Path, e.Size, e.Modified)) // read from this one when asked (lengths.go)
	return s.sheetCache().Put(k, sheetKey(vault, e), raw)
}

// keptSheets tells of the films of a vault which have an overview (0.63, the
// user's wish: a dot beside its picture). The disk is looked at once, at the
// first film.
func (s *Server) keptSheets(vault string) func(drive.Entry) bool {
	kept := sync.OnceValue(func() func(int64, time.Time) bool {
		k, err := s.app.Keyring()
		if err != nil {
			return func(int64, time.Time) bool { return false } // locked meanwhile
		}
		return s.sheetCache().Kept(k, vault)
	})
	return func(e drive.Entry) bool { return !e.Dir && e.Kind == "video" && kept()(e.Size, e.Modified) }
}

// ---------- making one ----------

// sheetFilm is a film to make an overview of, in a vault or in a work folder.
type sheetFilm struct {
	name string // its path in the vault, for the name and the folder
	size int64
	mod  time.Time
	data io.ReaderAt
	open ffmpeg.Opener
	// another gives a further way to read the film at the same time, once the
	// first picture was read; nil: open serves several at once.
	another func() (open ffmpeg.Opener, done func())
	failed  func() error // the first error of the cloud
}

func shotKey(set sheet.Settings, at float64) string {
	return strconv.Itoa(set.CellWidth()) + "|" + strconv.FormatBool(set.Exact) + "|" + strconv.FormatBool(set.Black) + "|" + strconv.FormatFloat(at, 'f', 3, 64)
}

// tried gives what is kept of the film whose settings are being tried out.
func (t *sheetWork) tried(film string) (info probe.Info, shots map[string]ffmpeg.Still, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if film == "" || t.film != film {
		return probe.Info{}, nil, false
	}
	shots = make(map[string]ffmpeg.Still, len(t.shots))
	for k, v := range t.shots {
		shots[k] = v
	}
	return t.info, shots, true
}

// triedMax: pictures kept of the film being tried out, about 10 MB.
const triedMax = 600

func (t *sheetWork) remember(film string, info probe.Info, shots map[string]ffmpeg.Still) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.film != film || len(t.shots) > triedMax {
		t.film, t.shots = film, map[string]ffmpeg.Still{}
	}
	t.info = info
	for k, v := range shots {
		t.shots[k] = v
	}
}

// sheetInfo is what is inside the film; what the program's own reader does
// not know (AVI, WMV, TS) FFmpeg says.
func (s *Server) sheetInfo(ctx context.Context, f sheetFilm) (probe.Info, error) {
	info, err := probe.File(f.data, f.size, f.name)
	if err != nil {
		s.log.Info("film: header not readable", "err", err)
	}
	info.Size = f.size
	if info.Known && info.Duration > 0 {
		return info, nil
	}
	in, found, err := s.ffmpeg.Inspect(ctx, f.open, f.mod)
	if err != nil {
		return info, err
	}
	if info.Duration <= 0 {
		info.Duration = in.Duration
	}
	if !info.Known && found {
		v := probe.Stream{Type: "video", Codec: in.Codec, Width: in.Width, Height: in.Height, FPS: in.FPS}
		if in.HDR {
			v.HDR = "HDR"
		}
		info.Streams = []probe.Stream{v}
	}
	return info, nil
}

// drawSheet makes the overview of f. trying: the name under which its
// pictures are kept for the next try with other settings; "" keeps nothing.
func (s *Server) drawSheet(ctx context.Context, f sheetFilm, set sheet.Settings, film string, trying bool, tell func(share float64)) (sheet.Sheet, error) {
	ctx, cancel := context.WithTimeout(ctx, sheetWait)
	defer cancel()
	about, list, err := s.sheetShots(ctx, f, set, film, trying, tell)
	if err != nil {
		return sheet.Sheet{}, err
	}
	out, png, err := sheet.Draw(set, about, list)
	if err != nil {
		return out, err
	}
	out.Image, err = s.ffmpeg.WebP(ctx, png, set.WebP())
	return out, err
}

// sheetShots takes the pictures of an overview out of the film.
func (s *Server) sheetShots(ctx context.Context, f sheetFilm, set sheet.Settings, film string, trying bool, tell func(share float64)) (sheet.Film, []sheet.Shot, error) {
	t := s.sheetWork()
	info, known, ok := t.tried(film)
	if !ok {
		var err error
		if info, err = s.sheetInfo(ctx, f); err != nil {
			return sheet.Film{}, nil, errors.Join(f.failed(), err)
		}
	}
	times := set.TimesOf(info.Duration)
	if len(times) == 0 {
		times = []float64{0} // its length is not known: at least how it begins
	}
	step := sheet.Step(times, info.Duration)
	shots := make([]*ffmpeg.Still, len(times))
	var todo []int
	for i, at := range times {
		if have, ok := known[shotKey(set, at)]; ok {
			shots[i] = &have
		} else {
			todo = append(todo, i)
		}
	}

	var mu sync.Mutex
	done := len(times) - len(todo)
	hdr := slices.ContainsFunc(info.Streams, func(x probe.Stream) bool { return x.Type == "video" && x.HDR != "" })
	take := func(from *ffmpeg.Stills, i int) error {
		still, err := s.takeShot(ctx, from, set, times[i], step, hdr)
		if err != nil {
			if stop := errors.Join(ctx.Err(), f.failed()); stop != nil {
				return stop
			}
			s.log.Info("overview: no picture at one place", "err", err)
		}
		mu.Lock()
		defer mu.Unlock()
		if err == nil {
			shots[i] = &still
		}
		done++
		if tell != nil {
			tell(float64(done) / float64(len(times)))
		}
		return nil
	}
	if len(todo) > 0 {
		if err := s.takeShots(f, todo, take); err != nil {
			return sheet.Film{}, nil, err
		}
	}

	fresh := map[string]ffmpeg.Still{}
	var list []sheet.Shot
	for i, x := range shots {
		if x == nil {
			continue // the film ends before its header says, or is broken there
		}
		fresh[shotKey(set, times[i])] = *x
		list = append(list, sheet.Shot{At: x.At, JPEG: x.JPEG})
	}
	if len(list) == 0 {
		return sheet.Film{}, nil, ffmpeg.ErrNoFrame
	}
	if trying {
		t.remember(film, info, fresh)
	}
	return sheet.Film{Path: f.name, Size: f.size, Modified: f.mod, Info: info}, list, nil
}

// takeShots takes the pictures todo, the first one alone: with it the
// header and the index of the film are read, which every further one needs.
func (s *Server) takeShots(f sheetFilm, todo []int, take func(*ffmpeg.Stills, int) error) error {
	first, err := s.ffmpeg.OpenStills(f.open, f.mod)
	if err != nil {
		return err
	}
	defer first.Close()
	if err := take(first, todo[0]); err != nil {
		return err
	}
	next := make(chan int, len(todo))
	for _, i := range todo[1:] {
		next <- i
	}
	close(next)
	errs := make([]error, min(shotsAtOnce, len(todo)-1))
	var wg sync.WaitGroup
	for w := range errs {
		from := first
		if w > 0 && f.another != nil {
			open, done := f.another()
			if from, err = s.ffmpeg.OpenStills(open, f.mod); err != nil {
				done()
				errs[w] = err
				continue
			}
			defer done()
			defer from.Close()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				if errs[w] = take(from, i); errs[w] != nil {
					return
				}
			}
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// takeShot takes the picture at second at. A key frame that belongs to the
// picture before it, or lies in the dark, is no use: then the very second,
// or one a little later.
func (s *Server) takeShot(ctx context.Context, from *ffmpeg.Stills, set sheet.Settings, at, step float64, hdr bool) (ffmpeg.Still, error) {
	// after: a picture from further on must not be the same key frame again.
	one := func(at, after float64) (ffmpeg.Still, error) {
		ask := ffmpeg.StillAsk{At: at, Width: set.CellWidth(), Exact: set.Exact, HDR: hdr}
		still, err := from.At(ctx, ask)
		if ask.Exact || ctx.Err() != nil || err == nil && still.At >= at-step/2 && still.At > after {
			return still, err
		}
		ask.Exact = true
		if exact, xerr := from.At(ctx, ask); xerr == nil {
			return exact, nil
		}
		return still, err
	}
	first, err := one(at, -1)
	if err != nil || set.Black || !sheet.Dark(first.JPEG) {
		return first, err
	}
	for i := 1; i <= brighter; i++ {
		still, err := one(at+step*float64(i)/(brighter+2), first.At)
		if err != nil {
			break
		}
		if !sheet.Dark(still.JPEG) {
			return still, nil
		}
	}
	return first, ctx.Err()
}

// vaultSheet makes the overview of the film e of a vault.
func (s *Server) vaultSheet(ctx context.Context, d *drive.Drive, vault string, e drive.Entry, set sheet.Settings, trying bool, tell func(float64)) (made sheet.Sheet, err error) {
	err = s.withFilm(ctx, d, e, func(f sheetFilm) error {
		made, err = s.drawSheet(ctx, f, set, factsKey(vault, e.Path, e.Size, e.Modified), trying, tell)
		return err
	})
	return made, err
}

// largeSheet is the overview of a film drawn anew as a large JPEG for a file
// of the user's own (1.0.4), its pictures taken out of the film once more.
// Nothing of it is kept. It looks as the settings say now, not as have, the
// one the page shows: that may be from before they were changed (1.0.5; the
// user had chosen light and got a dark one).
func (s *Server) largeSheet(ctx context.Context, d *drive.Drive, vault string, e drive.Entry, have sheet.Sheet, quality string) (raw []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, sheetWait)
	defer cancel()
	q := sheet.QualityOf(quality)
	set, err := s.sheetSettingsFor(have.Set.Lang).Large(have, q)
	if err != nil {
		return nil, err
	}
	err = s.withFilm(ctx, d, e, func(f sheetFilm) error {
		about, list, err := s.sheetShots(ctx, f, set, factsKey(vault, e.Path, e.Size, e.Modified), false, nil)
		if err == nil {
			raw, err = sheet.DrawJPEG(set, about, list, q)
		}
		return err
	})
	return raw, err
}

// withFilm opens the film e of a vault for an overview, a few at a time.
func (s *Server) withFilm(ctx context.Context, d *drive.Drive, e drive.Entry, do func(sheetFilm) error) error {
	t := s.sheetWork()
	select {
	case t.slot <- struct{}{}:
		defer func() { <-t.slot }()
	case <-ctx.Done():
		return ctx.Err()
	}
	pieces, _, err := d.OpenPieces(ctx, e.Path)
	if err != nil {
		return err
	}
	defer pieces.Close() // read only
	d.Behind(pieces)
	var hold sync.Once
	var mu sync.Mutex
	all := []*drive.Pieces{pieces}
	f := sheetFilm{
		name: e.Path, size: e.Size, mod: e.Modified, data: pieces,
		open: func() (io.ReadSeekCloser, error) { return pieces.Reader(), nil },
		another: func() (ffmpeg.Opener, func()) {
			hold.Do(pieces.Hold)
			more := pieces.Another()
			mu.Lock()
			all = append(all, more)
			mu.Unlock()
			return func() (io.ReadSeekCloser, error) { return more.Reader(), nil }, func() { _ = more.Close() } // ignore: read only
		},
		failed: func() error {
			mu.Lock()
			defer mu.Unlock()
			for _, p := range all {
				if err := p.Failed(); err != nil {
					return err
				}
			}
			return nil
		},
	}
	return do(f)
}

// sheetErr says to the user why there is no overview.
func sheetErr(err error) error {
	if _, ok := userr.As(err); ok {
		return err
	}
	var failed *ffmpeg.Failed
	switch {
	case errors.Is(err, ffmpeg.ErrNotInstalled):
		return userr.New(http.StatusConflict, "FFmpeg is needed for the overview of a film.", "Download it first.")
	case errors.Is(err, ffmpeg.ErrNoFrame), errors.As(err, &failed):
		return userr.Wrap(err, http.StatusUnprocessableEntity, "There is no picture to be had from this video.", "It may be damaged. The log has the details.")
	case errors.Is(err, os.ErrNotExist):
		return fileErr(err)
	}
	return userr.Wrap(err, http.StatusBadGateway, "The overview could not be made.", "The cloud did not answer in time. Try again.")
}

// ---------- the page ----------

// sheetSettings are the saved settings.
func (s *Server) sheetSettings() sheet.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prefs.Sheet == nil {
		return sheet.Defaults()
	}
	return s.prefs.Sheet.Clean()
}

// apiOverviewSettings: GET /api/overview/settings, for the owner and administrators.
func (s *Server) apiOverviewSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"settings": s.sheetSettings(), "facts": sheet.Facts,
		"maxCols": sheet.MaxCols, "maxRows": sheet.MaxRows, "maxCells": sheet.MaxCells})
}

// apiSetOverviewSettings: POST /api/overview/settings {settings}.
func (s *Server) apiSetOverviewSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Settings sheet.Settings `json:"settings"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	set := req.Settings.Clean()
	if err := s.setSheetSettings(set); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]any{"settings": set})
}

func (s *Server) setSheetSettings(set sheet.Settings) error {
	s.mu.Lock()
	p := s.prefs
	s.mu.Unlock()
	p.Sheet = &set
	if err := s.savePrefs(p); err != nil {
		return userr.Wrap(err, http.StatusInternalServerError, "The settings could not be saved.", "The log has the details.")
	}
	return nil
}

// sheetAsked finds the film of a request; ok is false when the answer was
// given already.
func (s *Server) sheetAsked(w http.ResponseWriter, r *http.Request, vault, file string) (*drive.Drive, drive.Entry, bool) {
	p, err := drive.Clean(file)
	if err != nil || p == "" {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return nil, drive.Entry{}, false
	}
	if !whoOf(r).sees(vault, p) {
		s.fail(w, r, errNotShared())
		return nil, drive.Entry{}, false
	}
	d, err := s.app.Drive(vault)
	if err != nil {
		s.fail(w, r, err)
		return nil, drive.Entry{}, false
	}
	e, err := d.Stat(p)
	if err != nil {
		s.fail(w, r, fileErr(err))
		return nil, drive.Entry{}, false
	}
	if e.Kind != "video" {
		s.fail(w, r, userr.New(http.StatusBadRequest, "This is not a video.", "Choose a video."))
		return nil, drive.Entry{}, false
	}
	return d, e, true
}

// writeSheet answers with an overview; have is the stamp of the one the page
// shows already: then it only hears that this is still the one.
func writeSheet(w http.ResponseWriter, made sheet.Sheet, have string) {
	w.Header().Set("Cache-Control", "no-store")
	sum := sha256.Sum256(made.Image)
	stamp := hex.EncodeToString(sum[:8])
	if have == stamp {
		writeJSON(w, map[string]any{"same": true})
		return
	}
	writeJSON(w, map[string]any{"stamp": stamp, "w": made.W, "h": made.H, "cells": made.Cells, "lines": made.Lines, "image": base64.StdEncoding.EncodeToString(made.Image)})
}

// mayChange: the owner and administrators, not those who only watch.
func mayChange(w who) bool { return w.owner || w.account.Admin }

// apiOverview: POST /api/overview {vault, path, make, anew, lang, have}: the overview of a film.
// Without make only one that is there ({none: true} else); with it it is
// made, anew also when there is one, then also as a file if the settings say
// so. lang are the words in it: the language
// of the page.
func (s *Server) apiOverview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
		Make  bool   `json:"make"`
		Anew  bool   `json:"anew"`
		Lang  string `json:"lang"`
		Have  string `json:"have"` // the stamp of the one the page has
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	d, e, ok := s.sheetAsked(w, r, req.Vault, req.Path)
	if !ok {
		return
	}
	if !req.Anew || !mayChange(whoOf(r)) {
		if have, ok := s.keptSheet(r.Context(), req.Vault, e); ok {
			writeSheet(w, have, req.Have)
			return
		}
	}
	if !req.Make {
		writeJSON(w, map[string]any{"none": true})
		return
	}
	set := s.sheetSettingsFor(req.Lang)
	made, err := s.vaultSheet(r.Context(), d, req.Vault, e, set, false, nil)
	if err != nil {
		if r.Context().Err() == nil {
			s.fail(w, r, sheetErr(err))
		}
		return // else the window was closed
	}
	if err := s.keepSheet(req.Vault, e, made); err != nil {
		s.log.Warn("overview not kept", "err", err)
	}
	d.Announce() // the dot of the film, on every page that is open
	if req.Anew && mayChange(whoOf(r)) && set.Save != "" {
		if err := s.saveSheet(context.WithoutCancel(r.Context()), d, set.FileOf(e.Path), made); err != nil {
			s.fail(w, r, fileErr(err))
			return
		}
	}
	writeSheet(w, made, "")
}

// sheetSettingsFor are the saved settings with the words of the page that asks.
func (s *Server) sheetSettingsFor(lang string) sheet.Settings {
	set := s.sheetSettings()
	if lang != "" {
		set.Lang = lang
	}
	return set.Clean()
}

// apiOverviewPreview: POST /api/overview/preview {vault, path, settings}: how the
// overview would look. Nothing of it is kept but its pictures, in memory.
func (s *Server) apiOverviewPreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault    string         `json:"vault"`
		Path     string         `json:"path"`
		Settings sheet.Settings `json:"settings"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	d, e, ok := s.sheetAsked(w, r, req.Vault, req.Path)
	if !ok {
		return
	}
	made, err := s.vaultSheet(r.Context(), d, req.Vault, e, req.Settings.Clean(), true, nil)
	if err != nil {
		if r.Context().Err() == nil {
			s.fail(w, r, sheetErr(err))
		}
		return
	}
	writeSheet(w, made, "")
}

// ---------- many at once ----------

type sheetTask struct {
	d     *drive.Drive
	vault string
	paths []string
	set   sheet.Settings
	again bool // also those that have one that looks the same
}

// sheetFailed is a film without an overview, and why.
type sheetFailed struct {
	Name string `json:"name"`
	Msg  string `json:"msg"`
}

// sheetLive is the state of the job for the page.
type sheetLive struct {
	File    int           `json:"file"` // 1 for the first
	Files   int           `json:"files"`
	Name    string        `json:"name"`
	Made    int           `json:"made"`
	Skipped int           `json:"skipped,omitempty"`
	Failed  []sheetFailed `json:"failed,omitempty"` // the first of them
	Bad     int           `json:"bad,omitempty"`    // all of them
}

// failedShown: so many films that failed are named.
const failedShown = 20

// apiOverviewStart: POST /api/overview/start {vault, paths, settings, again}: the
// job. The settings are kept for the next time.
func (s *Server) apiOverviewStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault    string         `json:"vault"`
		Paths    []string       `json:"paths"`
		Settings sheet.Settings `json:"settings"`
		Again    bool           `json:"again"`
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
	set := req.Settings.Clean()
	if err := s.setSheetSettings(set); err != nil {
		s.fail(w, r, err)
		return
	}
	t := sheetTask{d: d, vault: req.Vault, paths: paths, set: set, again: req.Again}
	info := jobOf(r, jobs.Job{Kind: "overview", Vault: req.Vault, Count: len(paths), Title: path.Base(paths[0])})
	id := s.jobs.StartLive(info, func(ctx context.Context, _ *drive.Progress, steps jobs.Steps, live jobs.Live) error {
		err := s.sheetJob(ctx, t, steps, live)
		if err != nil && !errors.Is(err, context.Canceled) {
			s.log.Warn("job failed", "kind", "overview", "err", err)
		}
		return err
	})
	writeJSON(w, map[string]string{"job": id})
}

// sheetJob makes the overviews one after another; one that fails does not
// stop the others.
func (s *Server) sheetJob(ctx context.Context, t sheetTask, steps jobs.Steps, live jobs.Live) error {
	if err := s.ffmpegThere(ctx, steps); err != nil {
		return err
	}
	defer t.d.Announce()
	now := sheetLive{Files: len(t.paths)}
	for i, p := range t.paths {
		now.File, now.Name = i+1, path.Base(p)
		tell := func(share float64) { steps("overview", (float64(i)+share)/float64(len(t.paths))) }
		live(now)
		tell(0)
		made, err := s.sheetOne(ctx, t, p, tell)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			s.log.Warn("overview: not made", "err", err)
			now.Bad++
			if len(now.Failed) < failedShown {
				msg := "The overview could not be made."
				if u, ok := userr.As(sheetErr(err)); ok {
					msg = u.Msg
				}
				now.Failed = append(slices.Clone(now.Failed), sheetFailed{now.Name, msg})
			}
		case made:
			now.Made++
		default:
			now.Skipped++
		}
		live(now)
	}
	if now.Bad > 0 && now.Bad == len(t.paths) {
		return userr.New(http.StatusUnprocessableEntity, "No overview could be made.", "The videos are unchanged. The log has the details.")
	}
	return nil
}

// sheetOne makes the overview of one film; one with other settings gives way
// (the user's wish: a new grid takes the place of the old one). false: it had
// just this one already.
func (s *Server) sheetOne(ctx context.Context, t sheetTask, p string, tell func(float64)) (bool, error) {
	e, err := t.d.Stat(p)
	if err != nil {
		return false, err
	}
	if e.Dir || e.Kind != "video" {
		return false, nil
	}
	have, there := s.keptSheet(ctx, t.vault, e)
	made := !there || t.again || !have.Set.SameLook(t.set)
	if made {
		if have, err = s.vaultSheet(ctx, t.d, t.vault, e, t.set, false, tell); err != nil {
			return false, err
		}
		if err := s.keepSheet(t.vault, e, have); err != nil {
			s.log.Warn("overview not kept", "err", err)
		}
	}
	if t.set.Save == "" {
		return made, nil
	}
	target := t.set.FileOf(p)
	if !made {
		// The file may still be one of an older grid.
		if file, err := t.d.Stat(target); err == nil && file.Size == int64(len(have.Image)) {
			return false, nil
		}
	}
	return true, s.saveSheet(ctx, t.d, target, have)
}

// saveSheet puts the overview into the vault as a file. One of this name is
// an older one of the same film.
func (s *Server) saveSheet(ctx context.Context, d *drive.Drive, target string, made sheet.Sheet) error {
	return putSheet(ctx, d, target, made.Image)
}

func putSheet(ctx context.Context, d *drive.Drive, target string, raw []byte) error {
	_, err := d.Upload(ctx, target, bytes.NewReader(raw), int64(len(raw)), time.Now(), drive.UploadReplace)
	return err
}

// apiOverviewSave: POST /api/overview/save {vault, path, quality}: the
// overview as a large JPEG beside its film (1.0.2, the user's wish), for the
// owner and administrators. quality: small, high or the one between.
func (s *Server) apiOverviewSave(w http.ResponseWriter, r *http.Request) {
	// Goes on when the window is closed meanwhile.
	ctx := context.WithoutCancel(r.Context())
	d, e, have, raw, ok := s.sheetToSave(ctx, w, r)
	if !ok {
		return
	}
	target, second := have.Set.JPEGOf(e.Path, d.MaxName())
	dir, name := path.Split(target)
	stem := strings.TrimSuffix(name, ".jpg")
	free, err := d.FreeStem(ctx, path.Clean(dir), stem, []string{".jpg"})
	if err == nil {
		if free != stem && !s.isOverview(d, target, sheet.Mark(e.Path)) {
			target = second // a picture of the user's own stays
		}
		err = putSheet(ctx, d, target, raw)
	}
	if err != nil {
		s.fail(w, r, fileErr(err))
		return
	}
	writeJSON(w, map[string]any{"name": path.Base(target), "size": len(raw)})
}

// isOverview: the file at p is an overview saved before, with this mark.
func (s *Server) isOverview(d *drive.Drive, p string, mark []byte) bool {
	f, _, err := d.OpenFile(p)
	if err != nil {
		return false
	}
	defer f.Close() // read only
	begin := make([]byte, len(mark))
	_, err = io.ReadFull(f, begin)
	return err == nil && bytes.Equal(begin, mark)
}

// apiOverviewPicture: POST /api/overview/picture {vault, path, quality}: the same
// JPEG for the device that asks, for everyone who sees the film.
func (s *Server) apiOverviewPicture(w http.ResponseWriter, r *http.Request) {
	d, e, have, raw, ok := s.sheetToSave(r.Context(), w, r)
	if !ok {
		return
	}
	name, _ := have.Set.JPEGOf(e.Path, d.MaxName())
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]string{"name": path.Base(name), "image": base64.StdEncoding.EncodeToString(raw)})
}

// sheetToSave reads the request and draws the large picture; ok is false
// when the answer was given already.
func (s *Server) sheetToSave(ctx context.Context, w http.ResponseWriter, r *http.Request) (d *drive.Drive, e drive.Entry, have sheet.Sheet, raw []byte, ok bool) {
	var req struct {
		Vault   string `json:"vault"`
		Path    string `json:"path"`
		Quality string `json:"quality"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if d, e, ok = s.sheetAsked(w, r, req.Vault, req.Path); !ok {
		return
	}
	if have, ok = s.keptSheet(ctx, req.Vault, e); !ok {
		s.fail(w, r, userr.New(http.StatusNotFound, "This video has no overview any more.", "Open it again, then it is made anew."))
		return
	}
	raw, err := s.largeSheet(ctx, d, req.Vault, e, have, req.Quality)
	if err != nil {
		if ctx.Err() == nil {
			s.fail(w, r, sheetErr(err))
		}
		return d, e, have, nil, false // else the window was closed
	}
	return d, e, have, raw, true
}

// sheetOfLoaded makes the overview of a video that was just loaded and lies
// in the vault as saved; file is the copy in the work folder, so nothing is
// read back from the cloud. It is an extra: a failure is only noted.
func (s *Server) sheetOfLoaded(ctx context.Context, d *drive.Drive, vault, file, saved string, steps jobs.Steps) {
	err := func() error {
		e, err := d.Stat(saved)
		if err != nil || e.Kind != "video" {
			return err
		}
		if err := s.ffmpegThere(ctx, steps); err != nil {
			return err
		}
		data, err := os.Open(file)
		if err != nil {
			return err
		}
		defer data.Close() // read only
		set := s.sheetSettings()
		made, err := s.drawSheet(ctx, sheetFilm{name: saved, size: e.Size, mod: e.Modified, data: data,
			open:   func() (io.ReadSeekCloser, error) { return os.Open(file) },
			failed: func() error { return nil }}, set, "", false, func(share float64) { steps("overview", share) })
		if err != nil {
			return err
		}
		if err := s.keepSheet(vault, e, made); err != nil {
			return err
		}
		d.Announce()
		if set.Save == "" {
			return nil
		}
		return s.saveSheet(ctx, d, set.FileOf(saved), made)
	}()
	if err != nil && ctx.Err() == nil {
		s.log.Warn("overview of a loaded video not made", "err", err)
	}
}
