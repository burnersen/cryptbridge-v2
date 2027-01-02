// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"errors"
	"net/http"
	"time"

	"github.com/burnersen/CryptCentral/internal/folderid"
	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// The watcher of the drives, as in CryptBridge: every second it looks
// at every vault whose drive should be there.
//
//   - A drive that ended without being disconnected (WinFsp or FUSE gave
//     up, the cloud did not answer when it was opened) is connected again,
//     with growing pauses: 2 s, 5 s, 15 s, 30 s, then every minute.
//   - A vault on a USB stick waits for its folder and connects as soon as
//     the stick is plugged in. When the stick goes, its drive is closed at
//     once, and the opened vault with it: nothing may be written to the
//     place where the folder was.
//   - The folder must be the one the vault was last opened in (package
//     folderid). A copy on another stick, or a folder put in the place of
//     the vault, is not opened until the user says so (UseFolder).

// reconnectDelays are the pauses before each new attempt; the last repeats.
var reconnectDelays = []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute}

// watchEvery is how often the watcher looks.
const watchEvery = time.Second

// Drive states as the page shows them.
const (
	DriveOff          = ""             // not wanted
	DriveConnected    = "connected"    // there
	DriveReconnecting = "reconnecting" // lost or not reached; the next attempt comes by itself
	DriveWaiting      = "waiting"      // the folder of the vault is not there (stick not plugged in)
	DriveProblem      = "problem"      // did not connect; the user has to act
)

// driveRun is what the watcher knows about the drive of a vault.
type driveRun struct {
	want    bool      // the drive should be there: connected by the user or on start
	point   string    // where it goes
	try     int       // failed attempts in a row
	next    time.Time // no attempt before
	waiting string    // the folder that is not there
}

func (a *App) run(id string) *driveRun {
	r, ok := a.runs[id]
	if !ok {
		r = &driveRun{}
		a.runs[id] = r
	}
	return r
}

// DriveStateOf is the state of the vault's drive, the attempts made and
// the folder it waits for.
func (a *App) driveStateOf(id string) (state string, try int, waiting string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.runs[id]
	switch {
	case a.mounts[id] != nil:
		return DriveConnected, 0, ""
	case r != nil && r.want && r.waiting != "":
		return DriveWaiting, 0, r.waiting
	case r != nil && r.want:
		return DriveReconnecting, r.try, ""
	case a.driveErrs[id] != nil:
		return DriveProblem, 0, ""
	}
	return DriveOff, 0, ""
}

// watch runs the watcher until the program ends.
func (a *App) watch() {
	t := time.NewTicker(watchEvery)
	defer t.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-t.C:
		}
		a.watchOnce()
	}
}

// watchOnce looks at every vault once.
func (a *App) watchOnce() {
	k, err := a.keyringOrErr()
	if err != nil {
		return
	}
	a.mountMu.Lock()
	defer a.mountMu.Unlock()
	if a.closed {
		return
	}
	known := map[string]bool{}
	for _, v := range k.Data().Vaults {
		known[v.ID] = true
		a.watchVault(v)
	}
	a.mu.Lock()
	for id := range a.runs {
		if !known[id] {
			delete(a.runs, id)
		}
	}
	a.mu.Unlock()
}

func (a *App) watchVault(v keyring.Vault) {
	a.mu.Lock()
	_, mounted := a.mounts[v.ID]
	_, opened := a.open[v.ID]
	r := *a.run(v.ID)
	a.mu.Unlock()
	local := v.Location.IsLocal()

	if local && (mounted || opened) {
		if gone, replaced := a.placeGone(v); gone {
			a.closeLost(v, replaced)
			return
		}
	}
	if !r.want {
		return
	}
	if mounted {
		if r.try > 0 || r.waiting != "" {
			a.mu.Lock()
			*a.run(v.ID) = driveRun{want: true, point: r.point}
			delete(a.driveErrs, v.ID)
			a.mu.Unlock()
		}
		return
	}
	if local {
		_, err := a.identify(v.Location.CleanPath())
		missing := errors.Is(err, folderid.ErrMissing)
		a.mu.Lock()
		run := a.run(v.ID)
		if missing {
			run.waiting = v.Location.CleanPath()
			delete(a.driveErrs, v.ID)
		} else {
			run.waiting = ""
		}
		a.mu.Unlock()
		if missing {
			return
		}
		if r.waiting != "" {
			r.next = time.Time{} // the stick came: at once
		}
	}
	if a.now().Before(r.next) {
		return
	}
	point, err := a.connectLocked(v.ID, r.point)
	a.mu.Lock()
	defer a.mu.Unlock()
	run := a.run(v.ID)
	switch {
	case err == nil:
		if run.try > 0 {
			a.log.Info("drive connected again", "vault", v.ID, "at", point, "attempts", run.try)
		}
		*run = driveRun{want: true, point: point}
	case retryable(err):
		delay := reconnectDelays[min(run.try, len(reconnectDelays)-1)]
		run.try++
		run.next = a.now().Add(delay)
		a.driveErrs[v.ID] = problemOf(err)
		a.log.Warn("drive: attempt failed, trying again", "vault", v.ID, "attempt", run.try, "in", delay, "err", err)
	default:
		run.want = false
		a.driveErrs[v.ID] = problemOf(err)
		a.log.Warn("drive: did not connect", "vault", v.ID, "err", err)
	}
}

// retryable: errors that may go away by themselves (no internet, the cloud
// does not answer, the drive system hiccupped). Errors the user must
// resolve (a letter in use, a copy of the vault) are not retried.
func retryable(err error) bool {
	return userr.Status(err) >= http.StatusInternalServerError
}

// placeGone tells whether the folder of an opened local vault is gone
// (its stick was pulled) or was replaced by another folder.
func (a *App) placeGone(v keyring.Vault) (gone, replaced bool) {
	id, err := a.identify(v.Location.CleanPath())
	switch {
	case errors.Is(err, folderid.ErrMissing):
		return true, false
	case err != nil:
		return false, false // cannot tell; keep it
	case id.Comparable && v.Folder != nil && !v.Folder.Same(id):
		return true, true
	}
	return false, false
}

// closeLost closes the drive and the opened vault whose folder is gone, at
// once: every write would land where the folder was. Files that wait for
// their upload stay in the cache and go into the vault when it is opened
// again. A missing folder is waited for; a replaced one is not opened
// again by itself.
func (a *App) closeLost(v keyring.Vault, replaced bool) {
	a.mu.Lock()
	m, mounted := a.mounts[v.ID]
	a.mu.Unlock()
	point := ""
	if mounted {
		point = m.Point
		if err := a.disconnectLocked(v.ID); err != nil {
			a.log.Warn("drive: disconnect after its folder went", "vault", v.ID, "err", err)
		}
	}
	a.mu.Lock()
	d, opened := a.open[v.ID]
	delete(a.open, v.ID)
	a.mu.Unlock()
	if opened {
		d.Abandon()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	run := a.run(v.ID)
	if mounted {
		run.want, run.point = true, point
	}
	if replaced {
		run.want = false
		a.driveErrs[v.ID] = problemOf(errReplacedFolder(v.Location.CleanPath()))
		a.log.Warn("vault closed: its folder was replaced", "vault", v.ID, "folder", v.Location.CleanPath())
		return
	}
	run.waiting = v.Location.CleanPath()
	run.try, run.next = 0, time.Time{}
	a.log.Warn("vault closed: its folder is gone", "vault", v.ID, "folder", v.Location.CleanPath())
}

// checkPlace makes sure the folder of a local vault is there and is the
// one the vault was last opened in, before the vault is opened. It returns
// the ID to remember after the vault opened, if there is a new one.
func (a *App) checkPlace(v keyring.Vault) (*folderid.ID, error) {
	if !v.Location.IsLocal() {
		return nil, nil
	}
	path := v.Location.CleanPath()
	id, err := a.identify(path)
	switch {
	case errors.Is(err, folderid.ErrMissing):
		return nil, errFolderMissing(path)
	case v.Plain:
		return nil, nil // whatever folder is there now is the one meant
	case err != nil:
		return nil, nil // rclone says what is wrong when it reads
	case !id.Comparable:
		return nil, nil
	case v.Folder == nil:
		return &id, nil
	case !v.Folder.Same(id):
		return nil, errOtherFolder(path)
	}
	return nil, nil
}

// rememberPlace keeps the ID of the folder a local vault was opened in.
func (a *App) rememberPlace(k *keyring.Keyring, vaultID string, id folderid.ID) {
	err := k.Update(func(d *keyring.Data) error {
		for i := range d.Vaults {
			if d.Vaults[i].ID == vaultID {
				d.Vaults[i].Folder = &id
			}
		}
		return nil
	})
	if err != nil {
		a.log.Warn("remember the folder of the vault", "vault", vaultID, "err", err)
	}
}

// UseFolder accepts the folder now at the vault's place as the vault, after
// the user looked (a copy on another stick, or the vault moved to a new
// disk). The keys are checked as always when it opens.
func (a *App) UseFolder(vaultID string) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	v, ok := findVault(k.Data(), vaultID)
	if !ok {
		return errNoVault()
	}
	if !v.Location.IsLocal() {
		return nil
	}
	id, err := a.identify(v.Location.CleanPath())
	if errors.Is(err, folderid.ErrMissing) {
		return errFolderMissing(v.Location.CleanPath())
	}
	if err != nil {
		return userr.Wrap(err, http.StatusInternalServerError, "The folder could not be read.", "The log has the details.")
	}
	err = k.Update(func(d *keyring.Data) error {
		for i := range d.Vaults {
			if d.Vaults[i].ID == vaultID {
				d.Vaults[i].Folder = nil
				if id.Comparable {
					d.Vaults[i].Folder = &id
				}
				return nil
			}
		}
		return errNoVault()
	})
	if err != nil {
		return err
	}
	a.mu.Lock()
	delete(a.driveErrs, vaultID)
	if r := a.runs[vaultID]; r != nil && r.point != "" {
		r.want, r.try, r.next = true, 0, time.Time{}
	}
	a.mu.Unlock()
	a.log.Info("vault: another folder accepted", "vault", vaultID, "folder", v.Location.CleanPath())
	go a.watchOnce()
	return nil
}

func errFolderMissing(path string) error {
	return userr.New(http.StatusNotFound, "The folder {path} is not there.", "Is its drive or stick plugged in? A drive of this vault connects by itself when the folder comes.").With("path", path)
}

// errOtherFolder: the page offers "Use this folder" with its message.
func errOtherFolder(path string) error {
	return userr.New(http.StatusConflict, "This is not the folder the vault was last opened in.",
		"{path} holds a copy of the vault, or the vault was moved there. Nothing was opened, so the copies do not drift apart. If you want to work with this folder from now on, choose Use this folder.").With("path", path)
}

func errReplacedFolder(path string) error {
	return userr.New(http.StatusConflict, "The folder {path} was moved or replaced while the vault was open.",
		"The vault was closed to protect it. Put the vault folder back in its place, or choose Use this folder.").With("path", path)
}
