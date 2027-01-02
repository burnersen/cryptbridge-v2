// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/mount"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// Drives: a vault shown as a drive letter (Windows) or a folder (Linux).
// The drive mounts the VFS the page uses, so both see the same files and
// share one cache. Connecting opens the vault; closing the vault (other
// profile, new sign-in) disconnects the drive and connects it again.

// DrivesState is what the page needs for the drive dialog.
type DrivesState struct {
	Support    mount.Support `json:"support"`
	Letters    []string      `json:"letters"`    // free drive letters (Windows)
	Installing bool          `json:"installing"` // the WinFsp installer is running
}

// Drives tells whether drives work here and which letters are free.
func (a *App) Drives() (DrivesState, error) {
	if _, err := a.keyringOrErr(); err != nil {
		return DrivesState{}, err
	}
	st := DrivesState{Support: mount.Check(), Installing: a.installing.Load()}
	if st.Support.Letters {
		st.Letters = mount.FreeLetters()
	}
	return st, nil
}

// driveOf returns where the vault is connected now, "" if not.
func (a *App) driveOf(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if m, ok := a.mounts[id]; ok {
		return m.Point
	}
	return ""
}

// Problem is an error the page shows later, in the words of userr.
type Problem struct {
	Msg  string            `json:"msg"`
	Hint string            `json:"hint"`
	Args map[string]string `json:"args,omitempty"`
}

func problemOf(err error) *Problem {
	if ue, ok := userr.As(err); ok {
		return &Problem{Msg: ue.Msg, Hint: ue.Hint, Args: ue.Args}
	}
	return &Problem{Msg: "Something went wrong.", Hint: "The log file has the details."}
}

// driveProblem returns why the vault's drive could not connect by itself
// (on start, or again after the vault was opened anew).
func (a *App) driveProblem(id string) *Problem {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.driveErrs[id]
}

// suggestedPoint is where a drive goes when the page names no place: where
// it was last, else the last free letter (Windows), else a folder of its
// name below the drives folder (Linux).
func (a *App) suggestedPoint(v keyring.Vault, letters bool) string {
	if v.Mount != "" {
		return v.Mount
	}
	if letters {
		if free := mount.FreeLetters(); len(free) > 0 {
			return free[len(free)-1] + ":"
		}
		return ""
	}
	if a.opt.MountDir == "" {
		return ""
	}
	return filepath.Join(a.opt.MountDir, folderName(v.Name))
}

// folderName turns a vault name into a folder name: no separators, no
// leading dot, nothing a shell trips over.
func folderName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(name))
	name = strings.TrimLeft(name, ".")
	if name == "" {
		return "Vault"
	}
	return name
}

// ConnectDrive shows the vault as a drive at point (a letter like "Z:" or
// a folder); "" means where it was last. It returns where it went.
// A vault whose folder is not there (its stick is not plugged in) gives ""
// and no error: its drive connects by itself when the folder comes.
func (a *App) ConnectDrive(id, point string) (string, error) {
	a.mountMu.Lock()
	defer a.mountMu.Unlock()
	at, err := a.connectLocked(id, point)
	if err != nil && userr.Status(err) == http.StatusNotFound && a.isLocal(id) {
		if p := a.pointFor(id, point); p != "" {
			a.mu.Lock()
			*a.run(id) = driveRun{want: true, point: p}
			delete(a.driveErrs, id)
			a.mu.Unlock()
			go a.watchOnce()
			return "", nil
		}
	}
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	*a.run(id) = driveRun{want: true, point: at}
	a.mu.Unlock()
	return at, nil
}

// isLocal: the vault is a folder on this computer.
func (a *App) isLocal(id string) bool {
	k, err := a.keyringOrErr()
	if err != nil {
		return false
	}
	v, ok := findVault(k.Data(), id)
	return ok && v.Location.IsLocal()
}

// pointFor is where a drive goes: point, else where it was last or would go.
func (a *App) pointFor(id, point string) string {
	if point = strings.TrimSpace(point); point != "" {
		return point
	}
	k, err := a.keyringOrErr()
	if err != nil {
		return ""
	}
	v, ok := findVault(k.Data(), id)
	if !ok {
		return ""
	}
	return a.suggestedPoint(v, mount.Check().Letters)
}

func (a *App) connectLocked(id, point string) (string, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return "", err
	}
	v, ok := findVault(k.Data(), id)
	if !ok {
		return "", errNoVault()
	}
	if v.Plain {
		return "", userr.New(http.StatusBadRequest, "This is an ordinary folder.", "Every program opens it already, it needs no drive.")
	}
	if at := a.driveOf(id); at != "" {
		return at, nil
	}
	sup := mount.Check()
	if !sup.OK {
		return "", errNoDrives(sup)
	}
	point = strings.TrimSpace(point)
	if point == "" {
		point = a.suggestedPoint(v, sup.Letters)
	}
	if point == "" {
		return "", userr.New(http.StatusConflict, "No drive letter is free.", "Disconnect a drive or a network drive, then try again.")
	}
	if v.Location.IsLocal() {
		// The vault may be open from before its stick went.
		if gone, replaced := a.placeGone(v); gone {
			a.closeLost(v, replaced)
			if replaced {
				return "", errReplacedFolder(v.Location.CleanPath())
			}
			return "", errFolderMissing(v.Location.CleanPath())
		}
	}
	d, err := a.Drive(id)
	if err != nil {
		return "", err
	}
	m, err := mount.Mount(d.VFS(), point, v.Name)
	if err != nil {
		a.log.Warn("drive: connect", "vault", id, "at", point, "err", err)
		return "", errMount(err, point)
	}
	a.mu.Lock()
	a.mounts[id] = m
	delete(a.driveErrs, id)
	a.mu.Unlock()
	if err := k.Update(func(d *keyring.Data) error {
		for i := range d.Vaults {
			if d.Vaults[i].ID == id {
				d.Vaults[i].Mount = m.Point
			}
		}
		return nil
	}); err != nil {
		a.log.Warn("drive: remember the place", "vault", id, "err", err) // works anyway, only not remembered
	}
	go a.watchDrive(id, m)
	a.log.Info("drive connected", "vault", id, "at", m.Point)
	return m.Point, nil
}

// watchDrive forgets a drive that ends outside the program (Explorer's
// "Disconnect", fusermount -u, a crash of WinFsp). The watcher connects it
// again (watch.go).
func (a *App) watchDrive(id string, m *mount.Mounted) {
	<-m.Done()
	a.mu.Lock()
	ours := a.mounts[id] == m
	if ours {
		delete(a.mounts, id)
	}
	a.mu.Unlock()
	if ours && m.Err() != nil {
		a.log.Warn("drive ended", "vault", id, "at", m.Point, "err", m.Err())
	}
}

// DisconnectDrive removes the vault's drive. The vault stays open for the
// page; writes that have not been uploaded go on.
func (a *App) DisconnectDrive(id string) error {
	if _, err := a.keyringOrErr(); err != nil {
		return err
	}
	a.mountMu.Lock()
	defer a.mountMu.Unlock()
	if err := a.disconnectLocked(id); err != nil {
		return err
	}
	a.mu.Lock()
	delete(a.runs, id)
	delete(a.driveErrs, id)
	a.mu.Unlock()
	return nil
}

func (a *App) disconnectLocked(id string) error {
	a.mu.Lock()
	m, ok := a.mounts[id]
	a.mu.Unlock()
	if !ok {
		return nil
	}
	if err := m.Unmount(); err != nil {
		a.log.Warn("drive: disconnect", "vault", id, "at", m.Point, "err", err)
		return userr.Wrap(err, http.StatusConflict, "The drive could not be disconnected.", "Close the files and folders opened from it, then try again.")
	}
	a.mu.Lock()
	if a.mounts[id] == m {
		delete(a.mounts, id)
	}
	a.mu.Unlock()
	a.log.Info("drive disconnected", "vault", id, "at", m.Point)
	return nil
}

// SetAutoConnect decides whether the vault's drive connects when the
// program is unlocked.
func (a *App) SetAutoConnect(id string, on bool) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	return k.Update(func(d *keyring.Data) error {
		for i := range d.Vaults {
			if d.Vaults[i].ID == id {
				d.Vaults[i].AutoConnect = on
				return nil
			}
		}
		return errNoVault()
	})
}

// autoConnect connects the drives marked for it, after the keyring opened.
// A drive that fails is noted for the page; the others go on.
// The watcher connects them, and tries again when the cloud does not
// answer yet (no internet right after the start of the computer).
func (a *App) autoConnect(d keyring.Data) {
	a.mu.Lock()
	for _, v := range d.Vaults {
		if !v.AutoConnect {
			continue
		}
		if p := a.suggestedPoint(v, mount.Check().Letters); p != "" {
			*a.run(v.ID) = driveRun{want: true, point: p}
		}
	}
	a.mu.Unlock()
	a.watchOnce()
}

// reconnect connects a drive again after its vault was closed and opened
// anew (other profile, new sign-in).
func (a *App) reconnect(id, point string) {
	if point == "" {
		return
	}
	go func() {
		if _, err := a.ConnectDrive(id, point); err != nil {
			a.mu.Lock()
			a.driveErrs[id] = problemOf(err)
			a.mu.Unlock()
			a.log.Warn("drive: connect again", "vault", id, "err", err)
		}
	}()
}

// InstallWinFsp downloads the pinned WinFsp installer and starts it; it
// returns when the installer ends. restart: Windows wants a restart.
func (a *App) InstallWinFsp(ctx context.Context) (restart bool, err error) {
	if _, err := a.keyringOrErr(); err != nil {
		return false, err
	}
	if !a.installing.CompareAndSwap(false, true) {
		return false, userr.New(http.StatusConflict, "The WinFsp installer is running already.", "Finish it in its window.")
	}
	defer a.installing.Store(false)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	path, err := mount.DownloadWinFsp(ctx, filepath.Join(a.opt.DataDir, "downloads"))
	if err != nil {
		a.log.Warn("winfsp: download", "err", err)
		return false, userr.Wrap(err, http.StatusBadGateway, "WinFsp could not be downloaded.", "Check the internet connection and try again, or install WinFsp from winfsp.dev yourself. The log has the details.")
	}
	restart, err = mount.InstallWinFsp(path)
	switch {
	case errors.Is(err, mount.ErrWinFspCancelled):
		return false, userr.New(http.StatusConflict, "The WinFsp installation was cancelled.", "Start it again when you want to use drives.")
	case err != nil:
		a.log.Warn("winfsp: install", "err", err)
		return false, userr.Wrap(err, http.StatusInternalServerError, "WinFsp could not be installed.", "The log has the details. You can also install WinFsp from winfsp.dev yourself.")
	}
	a.log.Info("winfsp installed", "restart", restart)
	return restart, nil
}

func errNoDrives(s mount.Support) error {
	switch s.Missing {
	case mount.MissingWinFsp:
		return userr.New(http.StatusConflict, "WinFsp is missing.", "Windows needs WinFsp to show a vault as a drive. Install it in the drive dialog.")
	case mount.MissingFuse:
		return userr.New(http.StatusConflict, "FUSE is missing.", "Install the package fuse3, for example: sudo apt install fuse3")
	default:
		return userr.New(http.StatusConflict, "This version of the program cannot connect drives.", "Use the page, or a version for Windows or Linux.")
	}
}

func errMount(err error, point string) error {
	switch {
	case errors.Is(err, mount.ErrLetterInUse):
		return userr.Wrap(err, http.StatusConflict, "The drive letter {point} is in use.", "Choose another letter.").With("point", point)
	case errors.Is(err, mount.ErrBadLetter):
		return userr.Wrap(err, http.StatusBadRequest, "Choose a drive letter from D to Z.", "")
	case errors.Is(err, mount.ErrNotEmpty):
		return userr.Wrap(err, http.StatusConflict, "The folder {point} is not empty.", "A drive needs an empty folder, or one that does not exist yet.").With("point", point)
	case errors.Is(err, mount.ErrNotAbsolute):
		return userr.Wrap(err, http.StatusBadRequest, "Enter the full path of the folder.", "For example /home/me/Vaults/Films.")
	default:
		return userr.Wrap(err, http.StatusInternalServerError, "The drive could not be connected.", "The log has the details.")
	}
}
