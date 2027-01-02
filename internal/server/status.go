// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// The status of the vaults (uploads, space, size) and ending the program
// while uploads run. Ending then is safe, but the files wait on this
// computer until the program runs again (rclone uploads what it finds in
// its cache at the next start), so the page asks first: end now, end once
// the uploads are done, or stay.

import (
	"net/http"
	"strconv"
	"time"

	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// quitCheckEvery is how often a waiting end looks at the uploads.
const quitCheckEvery = 2 * time.Second

func (s *Server) apiStatus(w http.ResponseWriter, r *http.Request) {
	st := s.app.Status()
	s.mu.Lock()
	quitting, asked := s.quitting, s.quitAsked
	s.mu.Unlock()
	writeJSON(w, map[string]any{"status": st, "quitting": quitting, "quitAsked": asked})
}

func (s *Server) apiCount(w http.ResponseWriter, r *http.Request) {
	var req idRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.CountSize(req.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiCountStop(w http.ResponseWriter, r *http.Request) {
	var req idRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	s.app.CancelCount(req.ID)
	writeJSON(w, map[string]bool{"ok": true})
}

// apiQuit ends the program. While files wait for their upload it answers
// 409 with their number, unless the page says "now" (end anyway) or
// "whenDone" (end once they are in their vaults), or "stay" (take back a
// waiting end).
func (s *Server) apiQuit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode string `json:"mode"` // "", "now", "whenDone", "stay"
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	s.mu.Lock()
	s.quitAsked = false
	if req.Mode == "stay" {
		s.quitting = false
		s.mu.Unlock()
		writeJSON(w, map[string]bool{"ok": true})
		return
	}
	s.mu.Unlock()
	n := s.app.PendingUploads()
	switch {
	case n == 0 || req.Mode == "now":
		if n > 0 {
			s.log.Warn("ended while uploads waited; they go on at the next start", "files", n)
		}
		writeJSON(w, map[string]bool{"ok": true})
		s.quitSoon(300 * time.Millisecond) // let the answer reach the page
	case req.Mode == "whenDone":
		s.quitWhenDone()
		writeJSON(w, map[string]bool{"ok": true, "waiting": true})
	default:
		if n == 1 {
			s.fail(w, r, userr.New(http.StatusConflict, "1 file is still on its way into your vaults.",
				"A file from a drive goes on at the next start if you end now. One uploaded on the page must be chosen again, it then goes on where it stopped. Better wait."))
			return
		}
		s.fail(w, r, userr.New(http.StatusConflict, "{n} files are still on their way into your vaults.",
			"Files from a drive go on at the next start if you end now. Those uploaded on the page must be chosen again, they then go on where they stopped. Better wait.").With("n", strconv.Itoa(n)))
	}
}

func (s *Server) quitSoon(after time.Duration) {
	if s.opt.Quit == nil {
		return
	}
	go func() {
		time.Sleep(after)
		s.opt.Quit()
	}()
}

// quitWhenDone ends the program once no file waits for its upload.
func (s *Server) quitWhenDone() {
	s.mu.Lock()
	if s.quitting {
		s.mu.Unlock()
		return
	}
	s.quitting = true
	s.mu.Unlock()
	s.log.Info("ending once the uploads are done")
	go func() {
		t := time.NewTicker(quitCheckEvery)
		defer t.Stop()
		for range t.C {
			s.mu.Lock()
			still := s.quitting
			s.mu.Unlock()
			if !still {
				s.log.Info("ending taken back")
				return
			}
			if s.app.PendingUploads() == 0 {
				s.quitSoon(0)
				return
			}
		}
	}()
}

// RequestQuit is the tray's "End": at once when nothing waits for its
// upload; else the page is asked to show the question (it reports true
// then, and the caller opens the page).
func (s *Server) RequestQuit() (ask bool) {
	if s.app.PendingUploads() == 0 {
		s.quitSoon(0)
		return false
	}
	s.mu.Lock()
	s.quitAsked = true
	s.mu.Unlock()
	return true
}

// Status is the status of the vaults, for the tray.
func (s *Server) Status() app.Status { return s.app.Status() }
