// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

// The update on request (kit S13, package update): the program never looks
// by itself. The owner's page asks with a click, installs with a second
// one, and can bring the version before back. A server's program belongs
// to root: there the page only says what is new, and names the command.

import (
	"errors"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/update"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

// updateReleases is where the releases are (a test puts its own server here).
var updateReleases = update.Releases

// updateClient has time limits for a program of some dozen megabytes.
var updateClient = &http.Client{Timeout: 15 * time.Minute}

// updateWay says how this copy of the program gets a new version: "self"
// (the page installs it), "setup" (a server: sudo cryptbridge-v2-setup
// update) or "hand" (the file cannot be replaced: download it).
func (s *Server) updateWay() string {
	switch {
	case s.opt.Service:
		return "setup"
	case s.opt.Exe == "" || s.opt.Restart == nil || update.AssetName(runtime.GOOS, runtime.GOARCH) == "" || !update.Writable(s.opt.Exe):
		return "hand"
	}
	return "self"
}

// apiUpdate: GET /api/update, without asking anyone: the version, the way,
// whether the version before can come back, how far a download is.
func (s *Server) apiUpdate(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	busy, share := s.updating, s.updateShare
	s.mu.Unlock()
	writeJSON(w, map[string]any{"version": s.opt.Version, "way": s.updateWay(), "busy": busy, "share": share,
		"backup": s.opt.Exe != "" && update.HasBackup(s.opt.Exe)})
}

// apiUpdateCheck: POST /api/update/check asks for the newest release.
func (s *Server) apiUpdateCheck(w http.ResponseWriter, r *http.Request) {
	rel, err := update.Newest(r.Context(), updateClient, updateReleases)
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusBadGateway, "The newest version could not be asked for.", "Check the internet connection and try again. Nothing was changed."))
		return
	}
	writeJSON(w, map[string]any{"latest": rel.Version(), "state": update.Decide(s.opt.Version, rel.Tag), "way": s.updateWay()})
}

// updateFree refuses while work runs: the restart would cut it off.
func (s *Server) updateFree() error {
	if s.jobs.Busy() || s.app.PendingUploads() > 0 {
		return userr.New(http.StatusConflict, "Work is still running.", "The restart would cut it off. Wait until the jobs and uploads are done, then try again.")
	}
	return nil
}

// updateBegin takes the one place for an update or the way back.
func (s *Server) updateBegin() error {
	if s.updateWay() != "self" {
		return userr.New(http.StatusConflict, "This copy of the program cannot replace itself.", "On a server: sudo cryptbridge-v2-setup update. Else download the new version and put it in place of the old one.")
	}
	if err := s.updateFree(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.updating {
		return userr.New(http.StatusConflict, "An update runs already.", "Wait until it is done.")
	}
	s.updating, s.updateShare = true, 0
	return nil
}

func (s *Server) updateEnd() {
	s.mu.Lock()
	s.updating = false
	s.mu.Unlock()
}

// apiUpdateInstall: POST /api/update/install loads the newest release,
// checks it, puts it in place (the old one stays as .bak) and starts it.
func (s *Server) apiUpdateInstall(w http.ResponseWriter, r *http.Request) {
	if err := s.updateBegin(); err != nil {
		s.fail(w, r, err)
		return
	}
	defer s.updateEnd()
	ctx := r.Context()
	rel, err := update.Newest(ctx, updateClient, updateReleases)
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusBadGateway, "The newest version could not be asked for.", "Check the internet connection and try again. Nothing was changed."))
		return
	}
	if update.Decide(s.opt.Version, rel.Tag) != update.Available {
		s.fail(w, r, userr.New(http.StatusConflict, "There is no newer version.", "Nothing was changed."))
		return
	}
	fresh, err := update.Fetch(ctx, updateClient, rel, update.AssetName(runtime.GOOS, runtime.GOARCH), s.opt.Exe, func(done, total int64) {
		if total > 0 {
			s.mu.Lock()
			s.updateShare = float64(done) / float64(total)
			s.mu.Unlock()
		}
	})
	switch {
	case errors.Is(err, update.ErrChecksum):
		s.fail(w, r, userr.Wrap(err, http.StatusBadGateway, "The download of the new version does not match its checksum.", "Nothing was installed. Try again later; if it stays, please report it."))
		return
	case err != nil:
		s.fail(w, r, userr.Wrap(err, http.StatusBadGateway, "The new version could not be loaded and checked.", "Nothing was changed. The log has the details."))
		return
	}
	// Once more, now that the download is done: nothing may have begun.
	if err := s.updateFree(); err != nil {
		_ = os.Remove(fresh) // ignore: the refusal counts; a leftover is written over next time
		s.fail(w, r, err)
		return
	}
	if err := update.Swap(s.opt.Exe, fresh); err != nil {
		_ = os.Remove(fresh) // ignore: same
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The new version could not be put in place.", "The old one runs on. The log has the details."))
		return
	}
	s.log.Info("update installed", "from", s.opt.Version, "to", rel.Version())
	s.restartInto(w, r, rel.Version())
}

// apiUpdateBack: POST /api/update/back brings the version before back (and
// keeps this one as the backup, so the same click undoes it).
func (s *Server) apiUpdateBack(w http.ResponseWriter, r *http.Request) {
	if err := s.updateBegin(); err != nil {
		s.fail(w, r, err)
		return
	}
	defer s.updateEnd()
	if err := update.Restore(s.opt.Exe); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusConflict, "The version before could not be brought back.", "This version runs on. The log has the details."))
		return
	}
	s.log.Info("version before brought back", "from", s.opt.Version)
	s.restartInto(w, r, "")
}

// restartInto starts the file that is in place now and ends this program.
func (s *Server) restartInto(w http.ResponseWriter, r *http.Request, version string) {
	if err := s.opt.Restart(); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The other version is in place, but it could not be started.", "End the program and start it again."))
		return
	}
	writeJSON(w, map[string]any{"ok": true, "version": version})
	s.quitSoon(500 * time.Millisecond) // let the answer reach the page
}
