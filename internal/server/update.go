// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// The update on request (kit S13, package update): the program never looks
// by itself. The owner's page asks with a click, installs with a second
// one, and can bring the version before back. A server's program belongs
// to root: there the page asks the helper of the setup (linux/setup.sh,
// install_update_helper) by putting an empty file into the one folder it
// may write to; systemd then runs the setup as root, which loads, checks
// and swaps the program and restarts the service. A server set up before
// that helper only says what is new, and names the command.

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/burnersen/CryptCentral/internal/update"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// updateReleases is where the releases are (a test puts its own server here).
var updateReleases = update.Releases

// updateClient has time limits for a program of some dozen megabytes.
var updateClient = &http.Client{Timeout: 15 * time.Minute}

// updateHelperDir is where the setup of a server keeps the folder for
// requests and the outcome of the last one (a test puts its own here).
var updateHelperDir = "/var/lib/cryptcentral"

// started tells one run of the program from the next: the page waits for
// another number after an update.
var started = time.Now().UnixNano()

// helperReady reports whether the setup of this server installed the
// helper: its folder for requests is there.
func helperReady() bool {
	st, err := os.Stat(filepath.Join(updateHelperDir, "requests"))
	return err == nil && st.IsDir()
}

// updateWay says how this copy of the program gets a new version: "self"
// (the page installs it), "helper" (a server: the page asks the setup),
// "setup" (a server without the helper: its terminal) or "hand" (the
// file cannot be replaced: download it).
func (s *Server) updateWay() string {
	switch {
	case s.opt.Service && helperReady():
		return "helper"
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
		"backup": s.opt.Exe != "" && update.HasBackup(s.opt.Exe), "started": strconv.FormatInt(started, 10), "failed": s.helperFailed()})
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

// updateFree refuses while work runs that the restart would cut off, and says
// what it is (0.59: the user saw "work is running" and found nothing). With
// anyway the user has read that and wants it all the same. Files from a
// drive are no reason: they go on by themselves afterwards.
func (s *Server) updateFree(anyway bool) error {
	jobs, files := s.jobs.Busy(), s.app.PageUploads()
	if anyway || len(jobs) == 0 && files == 0 {
		if n := len(jobs) + s.app.PendingUploads(); n > 0 {
			s.log.Info("another version while something is on its way", "jobs", len(jobs), "uploads", s.app.PendingUploads())
		}
		return nil
	}
	var err *userr.Error
	switch {
	case len(jobs) == 1:
		err = userr.New(http.StatusConflict, "Still running: {title}.", "The restart would cut it off. Wait until it is done (menu, Running tasks), or go on anyway.").With("title", jobs[0].Title)
	case len(jobs) > 1:
		err = userr.New(http.StatusConflict, "Still running: {title} and {n} more.", "The restart would cut it off. Wait until it is done (menu, Running tasks), or go on anyway.").With("title", jobs[0].Title).With("n", strconv.Itoa(len(jobs)-1))
	default:
		err = userr.New(http.StatusConflict, "Files a page is uploading just now: {n}.", "The restart would cut it off. Wait until it is done (menu, Running tasks), or go on anyway.").With("n", strconv.Itoa(files))
	}
	return err.With("anyway", "1") // the page offers it
}

// wantsAnyway reads whether the user goes on although something runs.
func wantsAnyway(r *http.Request) (bool, error) {
	var req struct {
		Anyway bool `json:"anyway"`
	}
	err := readJSON(r, &req)
	return req.Anyway, err
}

// updateBegin takes the one place for an update or the way back.
func (s *Server) updateBegin(anyway bool) error {
	if s.updateWay() != "self" {
		return userr.New(http.StatusConflict, "This copy of the program cannot replace itself.", "On a server: sudo cryptcentral-setup update. Else download the new version and put it in place of the old one.")
	}
	if err := s.updateFree(anyway); err != nil {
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

// askHelper asks the setup of the server for what ("update" or "back").
// The file says only that it is there; the answer to the page comes at
// once, the restart follows when the setup is done.
func (s *Server) askHelper(w http.ResponseWriter, r *http.Request, what, version string, anyway bool) {
	if err := s.updateFree(anyway); err != nil {
		s.fail(w, r, err)
		return
	}
	asked := time.Now().Unix()
	f, err := os.OpenFile(filepath.Join(updateHelperDir, "requests", what), os.O_WRONLY|os.O_CREATE, 0o600)
	if err == nil {
		err = f.Close()
	}
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The setup of this server could not be asked.", "In its terminal: sudo cryptcentral-setup update"))
		return
	}
	s.mu.Lock()
	s.helperAsked = asked
	s.mu.Unlock()
	s.log.Info("asked the setup of the server", "for", what, "from", s.opt.Version)
	writeJSON(w, map[string]any{"ok": true, "version": version})
}

// helperFailed is the reason the setup gave when what the page asked for
// did not work, "" while it works or after it did (then the program is
// started anew, and this run ends).
func (s *Server) helperFailed() string {
	s.mu.Lock()
	asked := s.helperAsked
	s.mu.Unlock()
	if asked == 0 {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(updateHelperDir, "result"))
	if err != nil {
		return ""
	}
	// "TIME ok" or "TIME failed REASON", written by the setup.
	parts := strings.SplitN(strings.TrimSpace(string(raw)), " ", 3)
	at, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || at < asked || len(parts) < 2 || parts[1] != "failed" {
		return ""
	}
	if len(parts) == 3 && parts[2] != "" {
		return parts[2]
	}
	return "unknown" // the page then points to the log of the setup
}

// apiUpdateInstall: POST /api/update/install loads the newest release,
// checks it, puts it in place (the old one stays as .bak) and starts it.
func (s *Server) apiUpdateInstall(w http.ResponseWriter, r *http.Request) {
	anyway, err := wantsAnyway(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.updateWay() == "helper" {
		rel, err := update.Newest(r.Context(), updateClient, updateReleases)
		if err != nil {
			s.fail(w, r, userr.Wrap(err, http.StatusBadGateway, "The newest version could not be asked for.", "Check the internet connection and try again. Nothing was changed."))
			return
		}
		if update.Decide(s.opt.Version, rel.Tag) != update.Available {
			s.fail(w, r, userr.New(http.StatusConflict, "There is no newer version.", "Nothing was changed."))
			return
		}
		s.askHelper(w, r, "update", rel.Version(), anyway)
		return
	}
	if err := s.updateBegin(anyway); err != nil {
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
	if err := s.updateFree(anyway); err != nil {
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
	anyway, err := wantsAnyway(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.updateWay() == "helper" {
		if !update.HasBackup(s.opt.Exe) {
			s.fail(w, r, userr.New(http.StatusConflict, "There is no version from before an update.", "Nothing was changed."))
			return
		}
		s.askHelper(w, r, "back", "", anyway)
		return
	}
	if err := s.updateBegin(anyway); err != nil {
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
