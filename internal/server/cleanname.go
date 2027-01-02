// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Clean names (0.34, the user's wish): the page lists what was chosen
// (with everything inside a folder if asked), asks for the clean name of
// each (a video is looked into: the program's own reader for MP4 and
// Matroska, FFmpeg for the rest), shows old and new, and only then renames,
// as a job. The rules are in internal/cleanname (CloudForge's package
// namen); nothing is ever written over.

import (
	"context"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/burnersen/CryptCentral/internal/cleanname"
	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/jobs"
	"github.com/burnersen/CryptCentral/internal/probe"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// cleanListMax: the most entries one list of clean names holds.
const cleanListMax = 5000

// cleanEntry is an entry the page shows in the list of clean names.
type cleanEntry struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Dir   bool   `json:"dir"`
	Video bool   `json:"video"`
}

// apiCleanList: POST /api/files/names/list {vault, paths, deep, inside}:
// the chosen entries, with deep all below the chosen folders too, with
// inside what lies right in them (converting, shrink.js: a folder stands
// for its videos).
func (s *Server) apiCleanList(w http.ResponseWriter, r *http.Request) {
	var req struct {
		pathsRequest
		Deep   bool `json:"deep"`
		Inside bool `json:"inside"`
	}
	if err := readList(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := checkPaths(req.Paths); err != nil {
		s.fail(w, r, err)
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	who := whoOf(r)
	var out []cleanEntry
	truncated := false
	add := func(e drive.Entry) bool {
		if strings.HasPrefix(e.Name, ".") || d.Internal(e.Path) || !who.sees(req.Vault, e.Path) {
			return true
		}
		if len(out) >= cleanListMax {
			truncated = true
			return false
		}
		out = append(out, cleanEntry{Path: e.Path, Name: e.Name, Dir: e.Dir, Video: !e.Dir && cleanname.IsVideo(e.Name)})
		return true
	}
	lists := map[string]map[string]drive.Entry{}
	for _, p := range req.Paths {
		p = drive.MustClean(p)
		dir := path.Dir(p)
		if dir == "." {
			dir = ""
		}
		at, ok := lists[dir]
		if !ok { // once per folder, not once per chosen file (thousands of hits of a search, 0.58)
			list, err := d.List(dir)
			if err != nil {
				s.fail(w, r, fileErr(err))
				return
			}
			at = make(map[string]drive.Entry, len(list))
			for _, e := range list {
				at[e.Path] = e
			}
			lists[dir] = at
		}
		if e, ok := at[p]; ok {
			if !add(e) {
				break
			}
			switch {
			case e.Dir && req.Deep:
				truncated = s.cleanWalk(r.Context(), d, e.Path, add) || truncated
			case e.Dir && req.Inside:
				truncated = s.cleanInside(d, e.Path, add) || truncated
			}
		}
	}
	if out == nil {
		out = []cleanEntry{}
	}
	writeJSON(w, map[string]any{"entries": out, "truncated": truncated})
}

// cleanListsAtOnce: folders read at once below a chosen one; one after the
// other took long on a cloud (0.40).
const cleanListsAtOnce = 6

// cleanWalk hands every entry below dir to add, one depth after the other,
// until add says enough; true when it stopped early.
func (s *Server) cleanWalk(ctx context.Context, d *drive.Drive, dir string, add func(drive.Entry) bool) bool {
	level := []string{dir}
	for len(level) > 0 {
		if ctx.Err() != nil {
			return true
		}
		lists := make([][]drive.Entry, len(level))
		inParallel(len(level), cleanListsAtOnce, func(i int) {
			if ctx.Err() == nil {
				lists[i], _ = d.List(level[i]) // ignore: a folder that vanished meanwhile
			}
		})
		var next []string
		for _, list := range lists {
			for _, e := range list {
				if !add(e) {
					return true
				}
				if e.Dir && !strings.HasPrefix(e.Name, ".") {
					next = append(next, e.Path)
				}
			}
		}
		level = next
	}
	return ctx.Err() != nil
}

// inParallel calls do with 0 to n-1, at most atOnce at the same time.
func inParallel(n, atOnce int, do func(i int)) {
	slot := make(chan struct{}, atOnce)
	var wg sync.WaitGroup
	for i := range n {
		slot <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slot }()
			do(i)
		}()
	}
	wg.Wait()
}

// cleanInside hands what lies right in dir to add, until add says enough;
// true when it stopped early.
func (s *Server) cleanInside(d *drive.Drive, dir string, add func(drive.Entry) bool) bool {
	list, err := d.List(dir)
	if err != nil {
		return false // a folder that vanished meanwhile
	}
	for _, e := range list {
		if !add(e) {
			return true
		}
	}
	return false
}

// cleanName is the clean name of one entry for the page.
type cleanName struct {
	Name  string `json:"name"`
	Look  string `json:"look,omitempty"` // video: "read" (looked into), "unread", "ffmpeg" (FFmpeg is missing)
	Taken bool   `json:"taken,omitempty"`
}

// cleanLooksAtOnce: videos of one request looked into at the same time.
const cleanLooksAtOnce = 4

// apiCleanNames: POST /api/files/names/look {vault, entries}: the clean
// name of each entry. The page asks a few videos at a time, the rest at once.
func (s *Server) apiCleanNames(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault   string       `json:"vault"`
		Entries []cleanEntry `json:"entries"`
	}
	if err := readList(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	paths := make([]string, len(req.Entries))
	for i, e := range req.Entries {
		paths[i] = e.Path
	}
	if err := checkPaths(paths); err != nil {
		s.fail(w, r, err)
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	who := whoOf(r)
	rules := s.nameRules()
	out := map[string]cleanName{}
	videos := make([]cleanName, len(req.Entries)) // looked into side by side, below
	inParallel(len(req.Entries), cleanLooksAtOnce, func(i int) {
		e := req.Entries[i]
		p := drive.MustClean(e.Path)
		if !e.Dir && cleanname.IsVideo(path.Base(p)) && who.sees(req.Vault, p) {
			videos[i] = s.cleanVideoName(r.Context(), d, req.Vault, p, rules)
		}
	})
	listed := map[string]map[string]string{} // folder -> lower-case name -> path
	for i, e := range req.Entries {
		p := drive.MustClean(e.Path)
		if !who.sees(req.Vault, p) {
			s.fail(w, r, errNotShared())
			return
		}
		name := path.Base(p)
		var c cleanName
		switch {
		case e.Dir || !cleanname.IsVideo(name):
			c.Name = cleanname.Plain(name, e.Dir, rules)
		default:
			c = videos[i]
		}
		dir := path.Dir(p)
		if dir == "." {
			dir = ""
		}
		if _, ok := listed[dir]; !ok {
			listed[dir] = map[string]string{}
			if list, err := d.List(dir); err == nil {
				for _, x := range list {
					listed[dir][strings.ToLower(x.Name)] = x.Path
				}
			}
		}
		if other, ok := listed[dir][strings.ToLower(c.Name)]; ok && other != p {
			c.Taken = true
		}
		out[p] = c
	}
	writeJSON(w, map[string]any{"names": out})
}

// cleanVideoName looks into a video for its clean name after the rules.
// What was found is kept: the list is often read twice, and the
// preview pictures read the same headers.
func (s *Server) cleanVideoName(ctx context.Context, d *drive.Drive, vault, p string, rules cleanname.Rules) cleanName {
	name := path.Base(p)
	f, fi, err := d.OpenPieces(ctx, p)
	if err != nil {
		return cleanName{Name: cleanname.Video(name, cleanname.Facts{}, rules), Look: "unread"}
	}
	defer f.Close() // read only
	key := factsKey(vault, p, fi.Size(), fi.ModTime())
	if facts, ok := s.facts.get(key); ok {
		return cleanName{Name: cleanname.Video(name, facts, rules), Look: "read"}
	}
	info, perr := probe.File(f, fi.Size(), p)
	if facts, ok := cleanname.FromProbe(info); ok && perr == nil {
		s.facts.put(key, facts)
		return cleanName{Name: cleanname.Video(name, facts, rules), Look: "read"}
	}
	if _, ok := s.ffmpeg.Path(); !ok {
		return cleanName{Name: cleanname.Video(name, cleanname.Facts{}, rules), Look: "ffmpeg"}
	}
	in, found, err := s.ffmpeg.Inspect(ctx, func() (io.ReadSeekCloser, error) { return f.Reader(), nil }, fi.ModTime())
	if err == nil && found {
		facts := cleanname.Facts{
			Codec: in.Codec, Breite: in.Width, Hoehe: in.Height,
			HDRBekannt: in.HDRKnown, HDR: in.HDR, Behaelter: cleanname.Container(in.Format, name),
		}
		s.facts.put(key, facts)
		return cleanName{Name: cleanname.Video(name, facts, rules), Look: "read"}
	}
	if err != nil && ctx.Err() == nil {
		s.log.Info("clean name: FFmpeg could not read a video", "err", err)
	}
	return cleanName{Name: cleanname.Video(name, cleanname.Facts{}, rules), Look: "unread"}
}

// kept keeps what a look into a video said, in memory only: what its headers
// say (codec, size, HDR; factsKey), or its faults (repair.go).
type kept[V any] struct {
	mu sync.Mutex
	m  map[string]V
}

// maxKept: more and the list starts anew.
const maxKept = 20000

// factsKey: the state of a file is its size and time, not its name; the
// ending counts, as the container is judged with it.
func factsKey(vault, p string, size int64, mod time.Time) string {
	return strings.Join([]string{vault, strings.ToLower(path.Ext(p)), strconv.FormatInt(size, 10), strconv.FormatInt(mod.UnixNano(), 10)}, "|")
}

func (k *kept[V]) get(key string) (V, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.m[key]
	return v, ok
}

func (k *kept[V]) put(key string, v V) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil || len(k.m) >= maxKept {
		k.m = map[string]V{}
	}
	k.m[key] = v
}

func (k *kept[V]) drop(key string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.m, key)
}

// apiCleanApply: POST /api/files/names/apply {vault, renames}: renames
// as a job, the deepest first; names that are taken stay as they were.
func (s *Server) apiCleanApply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault   string           `json:"vault"`
		Renames []drive.Renaming `json:"renames"`
	}
	if err := readList(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	paths := make([]string, len(req.Renames))
	for i, x := range req.Renames {
		paths[i] = x.Path
	}
	if err := checkPaths(paths); err != nil {
		s.fail(w, r, err)
		return
	}
	who := whoOf(r)
	for _, p := range paths {
		if !who.sees(req.Vault, p) {
			s.fail(w, r, errNotShared())
			return
		}
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.startJob(w, r, jobs.Job{Kind: "rename", Vault: req.Vault}, paths, func(ctx context.Context, prog *drive.Progress) error {
		out := d.RenameMany(ctx, req.Renames, prog, func(from, to string) { s.positionsMoved(req.Vault, from, req.Vault, to) })
		taken, failed := 0, 0
		for _, o := range out {
			switch {
			case o.Taken:
				taken++
			case o.Err != nil && ctx.Err() == nil:
				failed++
				s.log.Warn("clean name: not renamed", "err", o.Err)
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch kept := taken + failed; {
		case kept == 1:
			return userr.New(http.StatusConflict, "One entry kept its name.", "Its new name was taken already, or the cloud refused it. Nothing was written over.")
		case kept > 1:
			return userr.New(http.StatusConflict, "{n} entries kept their names.", "Their new name was taken already, or the cloud refused it. Nothing was written over.").
				With("n", strconv.Itoa(kept))
		}
		return nil
	})
}
