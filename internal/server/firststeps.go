// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// The card "First steps" on the owner's start page (0.32): what a new
// user does first, ticked off by itself where the program can see it
// (a vault, a drive, an own cloud app, accounts). Only two things need a
// mark of their own: that the emergency sheet was shown, and that the
// card was closed. The card only points to the dialogs that exist.

import (
	"net/http"

	"github.com/burnersen/CryptCentral/internal/userr"
)

// firstSteps is kept in the settings file.
type firstSteps struct {
	Hidden bool `json:"hidden,omitempty"` // closed with its X; the menu brings it back
	Sheet  bool `json:"sheet,omitempty"`  // an emergency sheet was shown once
}

// apiFirstSteps: GET /api/firststeps, the owner only.
func (s *Server) apiFirstSteps(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	f := s.prefs.FirstSteps
	s.mu.Unlock()
	accounts := 0
	if list, err := s.app.Accounts(); err == nil {
		accounts = len(list)
	}
	writeJSON(w, map[string]any{"hidden": f.Hidden, "sheet": f.Sheet, "accounts": accounts})
}

// apiSetFirstSteps: POST /api/firststeps {hidden?, sheet?}, the owner only.
func (s *Server) apiSetFirstSteps(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Hidden *bool `json:"hidden"`
		Sheet  *bool `json:"sheet"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	s.mu.Lock()
	p := s.prefs
	s.mu.Unlock()
	if req.Hidden != nil {
		p.FirstSteps.Hidden = *req.Hidden
	}
	if req.Sheet != nil {
		p.FirstSteps.Sheet = *req.Sheet
	}
	if err := s.savePrefs(p); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The settings could not be saved.", "The log has the details."))
		return
	}
	writeJSON(w, map[string]any{"hidden": p.FirstSteps.Hidden, "sheet": p.FirstSteps.Sheet})
}
