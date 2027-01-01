// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

// The bridge to the other programs of this computer (0.67, the user's wish):
// "Show in the file manager" and "Open with another program". Only for the
// owner on the page of the computer itself: from a phone the window would
// open where nobody sits. So these routes are in Handler, never in ownerMux,
// which other devices get too.

import (
	"errors"
	"net/http"

	"github.com/burnersen/cryptbridge-v2/internal/reveal"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

// localDesktop is what the page may offer: "ask" (Windows asks for the
// program), "default" (the one the desktop has for it), "": no desktop here.
func (s *Server) localDesktop() string {
	switch {
	case s.opt.Service || !reveal.Available():
		return ""
	case reveal.Asks:
		return "ask"
	}
	return "default"
}

// localMux puts the routes of the computer itself before those of the owner.
func (s *Server) localMux(next http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/local", s.needSession(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]string{"desktop": s.localDesktop()})
	}))
	mux.HandleFunc("POST /api/local/show", s.needSession(requireJSON(s.apiLocal(func(p string) error { return s.reveal.show(p) }))))
	mux.HandleFunc("POST /api/local/open", s.needSession(requireJSON(s.apiLocal(func(p string) error { return s.reveal.open(p) }))))
	mux.Handle("/", next)
	return securityHeaders(mux)
}

// revealer is replaced in the tests, which open no windows.
type revealer struct{ show, open func(path string) error }

// apiLocal: POST /api/local/show and /api/local/open {vault, path}.
func (s *Server) apiLocal(do func(path string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Vault string `json:"vault"`
			Path  string `json:"path"`
		}
		if err := readJSON(r, &req); err != nil {
			s.fail(w, r, err)
			return
		}
		p, err := s.app.LocalPath(req.Vault, req.Path)
		if err != nil {
			s.fail(w, r, fileErr(err))
			return
		}
		if err := do(p); errors.Is(err, reveal.ErrNotSafe) {
			s.fail(w, r, userr.Wrap(err, http.StatusForbidden, "This file is not opened from here.", "It would be started as a program. Open it in the file manager."))
			return
		} else if err != nil {
			s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The other program did not start.", "The log has the details."))
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	}
}
