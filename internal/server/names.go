// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"net/http"

	"github.com/burnersen/CryptCentral/internal/cleanname"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// maxNameFilter: the longest filter list the settings take, in bytes.
const maxNameFilter = 8 << 10

// nameRules are the rules of clean names (0.35.1, the user's wish): the
// filter list of the settings, CloudForge's when none was saved. Clean names and
// the names of converted videos follow them.
func (s *Server) nameRules() cleanname.Rules {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cleanname.RulesOf(s.prefs.NameFilter)
}

// cleanNameFilter puts the filter list of the settings in its form: the
// words in lower case, each once, split by ", "; the standard list becomes
// nil again, so it follows CloudForge's when that changes.
func cleanNameFilter(filter *string) (*string, error) {
	if filter == nil {
		return nil, nil
	}
	if len(*filter) > maxNameFilter {
		return nil, userr.New(http.StatusBadRequest, "The list of words is too long.", "Keep it under 8000 characters.")
	}
	text := cleanname.FilterText(filter)
	if text == cleanname.FilterText(nil) {
		return nil, nil
	}
	return &text, nil
}

// settingsView is what GET /api/settings gives: the saved settings and the
// filter list as the page shows it, with the standard list for "Back to
// the standard".
type settingsView struct {
	prefs
	NameFilterText    string `json:"nameFilterText"`
	NameFilterDefault string `json:"nameFilterDefault"`
}

func settingsOf(p prefs) settingsView {
	return settingsView{prefs: p, NameFilterText: cleanname.FilterText(p.NameFilter), NameFilterDefault: cleanname.FilterText(nil)}
}

// The word list alone, for the window of the clean names (0.50, the
// user's wish: administrators clean names, so they may change the words
// too): GET /api/files/names/words gives {text, default}, POST {text}
// saves it. Nothing else of the settings goes in or out here.
func (s *Server) apiNameWords(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	filter := s.prefs.NameFilter
	s.mu.Unlock()
	writeJSON(w, map[string]string{"text": cleanname.FilterText(filter), "default": cleanname.FilterText(nil)})
}

func (s *Server) apiSetNameWords(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text *string `json:"text"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if req.Text == nil { // a list left out is not an empty one
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	filter, err := cleanNameFilter(req.Text)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.mu.Lock()
	p := s.prefs
	s.mu.Unlock()
	p.NameFilter = filter
	if err := s.savePrefs(p); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The settings could not be saved.", "The log has the details."))
		return
	}
	s.log.Info("word list of the clean names saved", "by", whoOf(r).account.Name)
	writeJSON(w, map[string]string{"text": cleanname.FilterText(filter)})
}
