// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"net/http"

	"github.com/burnersen/cryptbridge-v2/internal/cleanname"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

// maxNameFilter: the longest filter list the settings take, in bytes.
const maxNameFilter = 8 << 10

// nameRules are the rules of clean names (0.35.1, the user's wish): the
// owner's filter list, CloudForge's when none was saved. Clean names and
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
