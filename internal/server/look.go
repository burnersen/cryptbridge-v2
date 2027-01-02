// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// The look of the page (theme, accent colour, top bar, corners, preview
// pictures): everyone chooses their own, the owner and every account.
// It is kept here, by account, so every device a person signs in on looks
// the same; a device may also keep a look of its own (then it never asks).
// The size of the whole page stays with the device: screens differ.

import (
	"net/http"
	"regexp"

	"github.com/burnersen/CryptCentral/internal/userr"
)

// look is what one person chose. The empty value of every field is the
// look the program comes with.
type look struct {
	Theme   string `json:"theme"`   // "", light, dark, black
	Accent  string `json:"accent"`  // "" or #rrggbb
	Bar     string `json:"bar"`     // "" (the accent colour) or dark
	Corners string `json:"corners"` // "" (round), soft, square
	Tiles   string `json:"tiles"`   // the size of the tiles before 0.30 (one view since): kept, not used
	Thumbs  string `json:"thumbs"`  // "" (preview pictures in the rows), off (0.30)
	Actions string `json:"actions"` // "" (bottom), left, right: the bar of a selection (0.28.1)
	Folders string `json:"folders"` // "" (on top), mixed: among the files (0.28.2)
	Resume  string `json:"resume"`  // "" (shown), hidden: no "continue watching" on the start page (0.29.14)
	Rows    string `json:"rows"`    // "" (normal), small, large, huge: the rows and their preview pictures (0.30.1)
	Hidden  string `json:"hidden"`  // "" (left out), show: the hidden files of "This computer" (0.62)
	Recent  string `json:"recent"`  // "" (shown), hidden: the folders used last are not kept and not shown (0.67)
	Names   string `json:"names"`   // "" (a name too long for a phone moves through once), loop (to and fro all the time, 0.73.2), still (0.73)
	Pace    int    `json:"pace"`    // how fast it moves, -10 to 10, 0 is the standard (0.73.1)
}

// ownerLook is the key of the owner's look in prefs.Looks; accounts are
// kept by their id (random letters and digits, never this word).
const ownerLook = "owner"

var accentColour = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// valid reports whether every field holds a value the page knows.
func (l look) valid() bool {
	in := func(v string, allowed ...string) bool {
		for _, a := range allowed {
			if v == a {
				return true
			}
		}
		return v == ""
	}
	return in(l.Theme, "light", "dark", "black") && (l.Accent == "" || accentColour.MatchString(l.Accent)) &&
		in(l.Bar, "dark") && in(l.Corners, "soft", "square") && in(l.Tiles, "small", "large") && in(l.Actions, "left", "right") && in(l.Folders, "mixed") &&
		in(l.Resume, "hidden") && in(l.Thumbs, "off") && in(l.Rows, "small", "large", "huge") &&
		in(l.Hidden, "show") && in(l.Recent, "hidden") && in(l.Names, "loop", "still") && l.Pace >= -10 && l.Pace <= 10
}

// cleanLooks drops what a damaged settings file may hold.
func cleanLooks(m map[string]look) map[string]look {
	out := map[string]look{}
	for id, l := range m {
		if id != "" && l.valid() {
			out[id] = l
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func lookKey(r *http.Request) string {
	if id := whoOf(r).accountID(); id != "" {
		return id
	}
	return ownerLook
}

// apiLook: GET /api/look, the look of who asks.
func (s *Server) apiLook(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	l, saved := s.prefs.Looks[lookKey(r)]
	s.mu.Unlock()
	// saved: false until this person chose a look once; a device then
	// brings the look it has, instead of losing it to the standard.
	writeJSON(w, map[string]any{"look": l, "saved": saved})
}

// apiSetLook: POST /api/look {look}, everyone for themselves.
func (s *Server) apiSetLook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Look look `json:"look"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if !req.Look.valid() {
		s.fail(w, r, userr.New(http.StatusBadRequest, "This look is not known.", "Choose it again under Appearance."))
		return
	}
	s.mu.Lock()
	p := s.prefs
	// A map of its own: the one in s.prefs is read by other requests.
	looks := map[string]look{}
	for id, l := range p.Looks {
		looks[id] = l
	}
	s.mu.Unlock()
	looks[lookKey(r)] = req.Look // the standard too: it is a choice
	p.Looks = looks
	if err := s.savePrefs(p); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The settings could not be saved.", "The log has the details."))
		return
	}
	writeJSON(w, map[string]any{"look": req.Look, "saved": true})
}

// forgetLook drops the look of an account that is gone.
func (s *Server) forgetLook(id string) {
	s.mu.Lock()
	p := s.prefs
	_, has := p.Looks[id]
	looks := map[string]look{}
	for k, l := range p.Looks {
		if k != id {
			looks[k] = l
		}
	}
	s.mu.Unlock()
	if !has {
		return
	}
	p.Looks = looks
	if err := s.savePrefs(p); err != nil {
		s.log.Warn("the look of a removed account stays in the settings", "err", err)
	}
}
