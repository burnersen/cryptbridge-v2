// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// The search of the page (internal/drive: search.go, index.go, query.go) and
// the searches a person keeps (0.54), by account as the look is (look.go).

import (
	"compress/gzip"
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/userr"
)

func (s *Server) apiSearch(w http.ResponseWriter, r *http.Request) {
	d, id, p, err := s.vaultAndPath(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	who := whoOf(r)
	if !who.reaches(id, p) {
		s.fail(w, r, errNotShared())
		return
	}
	v := r.URL.Query()
	how := drive.SearchHow{Deep: v.Get("deep") == "1", Sort: v.Get("sort"), Mixed: v.Get("mixed") == "1", All: v.Get("all") == "1", Hidden: v.Get("hidden") == "1", Once: v.Get("once") == "1"}
	if !who.owner {
		how.May = func(p string) bool { return who.reaches(id, p) }
	}
	how.Overview = s.keptSheets(id)
	if strings.TrimSpace(v.Get("q")) == "" { // the field was opened: get ready
		d.WarmSearch()
	}
	ctx, cancel := context.WithTimeout(r.Context(), searchTimeout)
	defer cancel()
	res, err := d.Search(ctx, p, v.Get("q"), how)
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusNotFound, "This folder could not be read.", "It may have been moved or deleted. Go one folder up or read afresh."))
		return
	}
	if !who.owner && !app.IsDisk(id) {
		res.Files = 0 // how much is in the vault is not theirs to know
	}
	if how.All && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		// Thousands of names: a tenth of it on the way to a phone.
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		z := gzip.NewWriter(w)
		defer func() { _ = z.Close() }() // ignore: the connection is gone, as in writeJSON
		w = packed{w, z}
	}
	hits := make([]listEntry, len(res.Hits))
	for i, e := range res.Hits {
		hits[i] = listEntry{Entry: e, Overview: how.Overview(e)}
	}
	writeJSON(w, searchAnswer{res, hits})
}

// searchAnswer: the hits as the rows of a folder, in the place of the plain ones.
type searchAnswer struct {
	drive.SearchResult
	Hits []listEntry `json:"hits"`
}

// packed writes the body of an answer through gzip.
type packed struct {
	http.ResponseWriter
	z *gzip.Writer
}

func (p packed) Write(b []byte) (int, error) { return p.z.Write(b) }

// keptSearch is a search with a name; the query as typed, the buttons of
// the page as words of it.
type keptSearch struct {
	Name  string `json:"name"`
	Query string `json:"q"`
}

const (
	maxKeptSearches = 30
	maxSearchName   = 40
	maxSearchQuery  = 300
)

func (k keptSearch) valid() bool {
	return strings.TrimSpace(k.Name) != "" && utf8.RuneCountInString(k.Name) <= maxSearchName &&
		strings.TrimSpace(k.Query) != "" && utf8.RuneCountInString(k.Query) <= maxSearchQuery
}

// cleanSearches drops what a damaged settings file may hold.
func cleanSearches(m map[string][]keptSearch) map[string][]keptSearch {
	out := map[string][]keptSearch{}
	for id, list := range m {
		for _, k := range list {
			if id != "" && k.valid() && len(out[id]) < maxKeptSearches {
				out[id] = append(out[id], k)
			}
		}
	}
	return out
}

// apiSearches: GET /api/searches, those of who asks.
func (s *Server) apiSearches(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	list := s.prefs.Searches[lookKey(r)]
	s.mu.Unlock()
	if list == nil {
		list = []keptSearch{}
	}
	writeJSON(w, map[string]any{"searches": list})
}

// apiSetSearches: POST /api/searches {searches}, the whole list of who asks.
func (s *Server) apiSetSearches(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Searches []keptSearch `json:"searches"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if len(req.Searches) > maxKeptSearches {
		s.fail(w, r, userr.New(http.StatusBadRequest, "There are too many saved searches.", "Remove one you no longer need."))
		return
	}
	for _, k := range req.Searches {
		if !k.valid() {
			s.fail(w, r, userr.New(http.StatusBadRequest, "This search can not be saved.", "Give it a short name."))
			return
		}
	}
	if err := s.keepSearches(lookKey(r), req.Searches); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The settings could not be saved.", "The log has the details."))
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// keepSearches writes the searches of one person; none: they are forgotten.
func (s *Server) keepSearches(id string, list []keptSearch) error {
	s.mu.Lock()
	p := s.prefs
	// A map of its own: the one in s.prefs is read by other requests.
	all := map[string][]keptSearch{}
	for k, l := range p.Searches {
		if k != id {
			all[k] = l
		}
	}
	_, had := p.Searches[id]
	s.mu.Unlock()
	if len(list) > 0 {
		all[id] = list
	} else if !had {
		return nil
	}
	p.Searches = all
	return s.savePrefs(p)
}

// diskSearch is what the owner chose for the search over the whole computer
// (0.69). On a server the vaults are what one searches, and its memory is
// small: there it waits to be switched on.
func (s *Server) diskSearch() app.DiskSearch {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.prefs.DiskSearch; c != nil {
		return *c
	}
	return app.DiskSearch{On: !s.opt.Service}
}

// apiDiskSearch: GET /api/disks/search: how far the indexes are.
func (s *Server) apiDiskSearch(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, s.app.DiskSearchState())
}

// apiSetDiskSearch: POST /api/disks/search {on, system, network}: the owner.
func (s *Server) apiSetDiskSearch(w http.ResponseWriter, r *http.Request) {
	var c app.DiskSearch
	if err := readJSON(r, &c); err != nil {
		s.fail(w, r, err)
		return
	}
	s.mu.Lock()
	p := s.prefs
	s.mu.Unlock()
	p.DiskSearch = &c
	if err := s.savePrefs(p); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The settings could not be saved.", "The log has the details."))
		return
	}
	s.app.SetDiskSearch(c, s.yield.Streaming)
	writeJSON(w, s.app.DiskSearchState())
}

// apiCheckDisks: POST /api/disks/check: compares the disks with the indexes
// now; also for administrators, who search there too.
func (s *Server) apiCheckDisks(w http.ResponseWriter, _ *http.Request) {
	s.app.CheckDisks()
	writeJSON(w, s.app.DiskSearchState())
}
