// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"errors"
	"net/http"

	"github.com/burnersen/CryptCentral/internal/rcloneconf"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// A browser sign-in of a cloud for a program on another computer (a
// server): the page gets the cloud's sign-in page and hands back the
// address the browser was sent to (rcloneconf/signinlink.go).

func (s *Server) apiSignInLink(w http.ResponseWriter, r *http.Request) {
	u, err := rcloneconf.SignInLink(r.Context())
	if err != nil {
		writeJSON(w, map[string]string{"url": ""}) // not yet, or over: the page asks again
		return
	}
	writeJSON(w, map[string]string{"url": u})
}

func (s *Server) apiSignInReturn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	err := rcloneconf.FinishSignIn(r.Context(), req.URL)
	switch {
	case errors.Is(err, rcloneconf.ErrNotReturn):
		s.fail(w, r, userr.New(http.StatusBadRequest, "This is not the address the cloud sent the browser back to.",
			"Copy the whole address from the address bar of the page that did not load: it starts with http://127.0.0.1:53682/ or http://localhost:53682/."))
	case err != nil:
		s.fail(w, r, userr.New(http.StatusConflict, "No sign-in waits right now.", "Start the sign-in again."))
	default:
		writeJSON(w, map[string]bool{"ok": true})
	}
}
