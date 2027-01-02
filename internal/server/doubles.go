// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Files that are there more than once (0.51, the user's wish: the same film
// in several versions takes room in a cloud). The names decide what is shown
// together (cleanname.Alike); how long the films of a group are tells the
// same film from two that only share a name ("Folge 1" of two seasons). This
// only looks: what goes, the user ticks, and it goes the way of every
// deletion (/api/files/delete).
//
// Always one vault (or folder) at a time: a file seen through two vaults
// can be one and the same, and then deleting the second would take both.

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/burnersen/CryptCentral/internal/cleanname"
	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/probe"
	"github.com/burnersen/CryptCentral/internal/userr"
)

const (
	// doublesTime: the longest a cloud is read for one search.
	doublesTime = 5 * time.Minute
	// doublesMax: more groups than anyone goes through in one sitting; what
	// takes the most room comes first.
	doublesMax = 500
)

// apiDoubles: POST /api/doubles {vault, path}: what is there more than
// once in a folder and all below it.
func (s *Server) apiDoubles(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	dir, err := drive.Clean(req.Path)
	if err != nil {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	who := whoOf(r)
	if !who.reaches(req.Vault, dir) {
		s.fail(w, r, errNotShared())
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), doublesTime)
	defer cancel()
	var mu sync.Mutex // a cloud without one listing for all answers folder by folder, several at once
	var files []drive.Entry
	partial, err := d.AllFiles(ctx, dir, func(e drive.Entry) {
		if who.sees(req.Vault, e.Path) {
			mu.Lock()
			files = append(files, e)
			mu.Unlock()
		}
	})
	if err != nil {
		s.fail(w, r, fileErr(err))
		return
	}
	mu.Lock()
	defer mu.Unlock()
	groups := cleanname.Alike(files, s.nameRules())
	more := len(groups) > doublesMax
	if more {
		groups = groups[:doublesMax]
	}
	writeJSON(w, map[string]any{"groups": groups, "files": len(files), "partial": partial, "more": more})
}

// filmLook is what tells one version of a film from another.
type filmLook struct {
	Known   bool    `json:"known"`             // the header could be read
	Seconds float64 `json:"seconds,omitempty"` // how long it is
	Lines   int     `json:"lines,omitempty"`   // the shorter side of the picture
	Marks   string  `json:"marks,omitempty"`   // "1080p hdr h265"
}

// apiDoublesLook: POST /api/doubles/look {vault, path}: how long one
// video is and what is inside, from its header (a few MB of the cloud).
func (s *Server) apiDoublesLook(w http.ResponseWriter, r *http.Request) {
	vault, p, ok := s.readFile(w, r)
	if !ok {
		return
	}
	d, err := s.app.Drive(vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	look, err := s.lookAtFilm(r.Context(), d, vault, p, false)
	if err != nil {
		s.fail(w, r, fileErr(err))
		return
	}
	writeJSON(w, look)
}

// lookAtFilm reads the header of a video. behind: work in the background, a
// player goes first.
func (s *Server) lookAtFilm(ctx context.Context, d *drive.Drive, vault, p string, behind bool) (filmLook, error) {
	f, fi, err := d.OpenPieces(ctx, p)
	if err != nil {
		return filmLook{}, err
	}
	defer f.Close() // read only
	if behind {
		d.Behind(f)
	}
	key := factsKey(vault, p, fi.Size(), fi.ModTime())
	if look, ok := s.lengths.get(key); ok {
		return look, nil
	}
	var look filmLook
	info, err := probe.File(f, fi.Size(), p)
	if facts, ok := cleanname.FromProbe(info); ok && err == nil {
		look = filmLook{Known: true, Seconds: info.Duration, Lines: min(facts.Breite, facts.Hoehe), Marks: cleanname.Marks(facts)}
	}
	if f.Failed() == nil { // a hiccup of the cloud says nothing about the file
		s.lengths.put(key, look)
	}
	return look, nil
}
