// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import "net/http"

// apiDrives tells whether drives work here and which letters are free.
func (s *Server) apiDrives(w http.ResponseWriter, r *http.Request) {
	st, err := s.app.Drives()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, st)
}

// apiConnectDrive shows a vault as a drive; an empty point means where it
// was last.
func (s *Server) apiConnectDrive(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID    string `json:"id"`
		Point string `json:"point"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	point, err := s.app.ConnectDrive(req.ID, req.Point)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]string{"point": point})
}

func (s *Server) apiDisconnectDrive(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.DisconnectDrive(req.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// apiAutoConnect decides whether the drive connects when the program is
// unlocked.
func (s *Server) apiAutoConnect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
		On bool   `json:"on"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.SetAutoConnect(req.ID, req.On); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// apiInstallWinFsp downloads WinFsp and waits for its installer; Windows
// asks the user for permission in between.
func (s *Server) apiInstallWinFsp(w http.ResponseWriter, r *http.Request) {
	restart, err := s.app.InstallWinFsp(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"restart": restart})
}

// apiUseFolder accepts the folder now at the vault's place as the vault (a
// copy on another stick, or the vault moved to a new disk).
func (s *Server) apiUseFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.UseFolder(req.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
