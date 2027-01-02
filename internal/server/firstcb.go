// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Taking over the settings of the first CryptBridge's Windows program
// (package firstcb): its cloud sign-ins and vaults go through the import
// of an rclone configuration, so the keys of every vault are checked and
// nothing is taken twice. The old settings file is only read.

import (
	"errors"
	"net/http"

	"github.com/burnersen/CryptCentral/internal/firstcb"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// firstcbPath is where the settings are (a test puts its own file here).
var firstcbPath = firstcb.Path

func (s *Server) readFirst() (*firstcb.File, error) {
	f, err := firstcb.Read(firstcbPath())
	switch {
	case err == nil:
		return f, nil
	case errors.Is(err, firstcb.ErrNotThere):
		return nil, userr.New(http.StatusNotFound, "This computer has no settings of the first CryptBridge.", "They are taken over on the Windows computer and in the Windows account where the first CryptBridge ran.")
	case errors.Is(err, firstcb.ErrOldFormat):
		return nil, userr.New(http.StatusConflict, "These settings were written by an old version of the first CryptBridge.", "Start the first CryptBridge once in version 0.7 or newer: it renews its settings. Then try again.")
	case errors.Is(err, firstcb.ErrOtherUser):
		return nil, userr.Wrap(err, http.StatusConflict, "Windows does not open the settings of the first CryptBridge.", "They open only in the Windows account that wrote them, on the same computer.")
	}
	return nil, userr.Wrap(err, http.StatusConflict, "The settings of the first CryptBridge cannot be read.", "Was the file written by a newer version? The log has the details.")
}

// apiFirst: GET /api/import/first says whether there is something to take
// over, and whether it needs the app password. Nothing is opened yet.
func (s *Server) apiFirst(w http.ResponseWriter, r *http.Request) {
	f, err := firstcb.Read(firstcbPath())
	if errors.Is(err, firstcb.ErrNotThere) {
		writeJSON(w, map[string]any{"found": false})
		return
	}
	if err != nil {
		// The file is there: the page offers it, and the click says why not.
		writeJSON(w, map[string]any{"found": true})
		return
	}
	accounts, vaults := f.Count()
	writeJSON(w, map[string]any{"found": true, "locked": f.Locked(), "accounts": accounts, "vaults": vaults})
}

// apiImportFirst: POST /api/import/first {password} takes the cloud
// connections and vaults over; password is the app password of the first
// CryptBridge, when it has one.
func (s *Server) apiImportFirst(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	f, err := s.readFirst()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	conf, err := f.Conf(req.Password)
	if errors.Is(err, firstcb.ErrWrongPassword) {
		s.fail(w, r, userr.New(http.StatusForbidden, "The app password of the first CryptBridge is not right.", "It is the password the first CryptBridge asks for at its start. Nothing was changed."))
		return
	}
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusConflict, "The settings of the first CryptBridge cannot be read.", "Was the file written by a newer version? The log has the details."))
		return
	}
	res, err := s.app.ImportRclone(r.Context(), conf, false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, res)
}
