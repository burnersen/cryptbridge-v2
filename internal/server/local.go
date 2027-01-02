// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// The bridge to the other programs of this computer (0.67, the user's wish):
// "Show in the file manager" and "Open with another program". Only for the
// owner on the page of the computer itself: from a phone the window would
// open where nobody sits. So these routes are in Handler, never in ownerMux,
// which other devices get too.

import (
	"errors"
	"net/http"

	"github.com/burnersen/CryptCentral/internal/reveal"
	"github.com/burnersen/CryptCentral/internal/userr"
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
	mux.HandleFunc("POST /api/local/find", s.needSession(requireJSON(s.apiFind)))
	mux.HandleFunc("GET /api/openwith", s.needSession(s.apiOpenWith))
	mux.HandleFunc("POST /api/openwith", s.needSession(requireJSON(s.apiSetOpenWith)))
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

// apiFind: POST /api/local/find {path}: what the Explorer opened with the
// program, as the page names it.
func (s *Server) apiFind(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	id, p, dir, err := s.app.Find(req.Path)
	if err != nil {
		s.fail(w, r, fileErr(err))
		return
	}
	writeJSON(w, map[string]any{"vault": id, "path": p, "dir": dir})
}

// The entry in the menu of the Explorer (package openwith).
func (s *Server) apiOpenWith(w http.ResponseWriter, _ *http.Request) {
	if s.opt.OpenWith == nil {
		writeJSON(w, map[string]bool{"supported": false, "enabled": false})
		return
	}
	on, err := s.opt.OpenWith.Enabled()
	if err != nil {
		s.log.Warn("entry of the Explorer unreadable", "err", err)
	}
	writeJSON(w, map[string]bool{"supported": true, "enabled": on})
}

func (s *Server) apiSetOpenWith(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if s.opt.OpenWith == nil {
		s.fail(w, r, userr.New(http.StatusNotFound, "The menu of the Explorer is only there on Windows.", ""))
		return
	}
	if err := s.opt.OpenWith.Set(req.Enabled); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The menu of the Explorer could not be changed.", "The log has the details."))
		return
	}
	s.log.Info("entry of the Explorer changed", "enabled", req.Enabled)
	writeJSON(w, map[string]bool{"supported": true, "enabled": req.Enabled})
}
