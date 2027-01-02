// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package app holds the program together: the keyring, the cloud
// connections, the opened vaults and the list of positions. The server
// (package server) only translates between the page and these methods.
//
// Locked and unlocked: the keyring is opened once with the master password
// and stays open while the program runs, so films keep playing and
// uploads keep running when the page locks itself. Locking is a matter of
// the page (package server): it then needs the master password again.
package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config"

	"github.com/burnersen/CryptCentral/internal/atomicfile"
	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/folderid"
	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/library"
	"github.com/burnersen/CryptCentral/internal/mount"
	"github.com/burnersen/CryptCentral/internal/oldname"
	"github.com/burnersen/CryptCentral/internal/rcloneconf"
	"github.com/burnersen/CryptCentral/internal/tuning"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// Options are the parts of the settings the app needs.
type Options struct {
	DataDir  string // keyring, list of positions, cache
	CacheMax int64  // bytes the cache may use
	MountDir string // Linux: drives go into folders below it
	// DiskRoot is for tests only: this folder is the one disk of "This
	// computer", so none of them ever deletes on a real one.
	DiskRoot string
	// IndexDisks: the search may read the disks of this computer
	// (diskindex.go). Never in a test without a DiskRoot.
	IndexDisks bool
}

// App is the program's state.
type App struct {
	ctx      context.Context
	opt      Options
	log      *slog.Logger
	now      func() time.Time
	mu       sync.Mutex
	ring     *keyring.Keyring
	conf     *rcloneconf.Store
	lib      *library.Library
	open     map[string]*drive.Drive
	whenOpen func() // WhenOpen

	// Drives (drives.go). mountMu keeps connecting and disconnecting one
	// at a time; the maps are under mu.
	mountMu    sync.Mutex
	mounts     map[string]*mount.Mounted
	driveErrs  map[string]*Problem
	installing atomic.Bool
	runs       map[string]*driveRun // watch.go
	closed     bool                 // under mountMu: Close ran, nothing connects again
	watching   sync.Once
	identify   func(path string) (folderid.ID, error)

	stat statusState // status.go: space and counts of the vaults

	asks map[string]*pendingAsk      // asks.go, under mu
	libs map[string]*library.Library // positions of the accounts, by account id, under mu

	// arriving counts, by vault id, the files the page is sending to this
	// computer in pieces before they go into the vault (server: parts.go).
	// Set once at the start, before any request.
	arriving func() map[string]int

	// The search over the disks (diskindex.go): diskMu keeps its changes
	// one at a time, the values are under mu.
	diskMu     sync.Mutex
	diskPoke   chan struct{}
	diskSearch DiskSearch
	diskBusy   func() bool
	searched   []searchedDisk
	skipped    map[string]string // left out, and the kind
	diskWatch  sync.Once
	diskEnd    bool // under diskMu
}

// SetArriving tells the status where to count the files arriving in
// pieces: they count as uploads on their way from the first piece on.
func (a *App) SetArriving(f func() map[string]int) { a.arriving = f }

func (a *App) arrivingNow() map[string]int {
	if a.arriving == nil {
		return nil
	}
	return a.arriving()
}

// New makes the app. ctx lives as long as the program.
func New(ctx context.Context, opt Options, log *slog.Logger) *App {
	return &App{ctx: ctx, opt: opt, log: log, now: time.Now, open: map[string]*drive.Drive{},
		mounts: map[string]*mount.Mounted{}, driveErrs: map[string]*Problem{}, runs: map[string]*driveRun{}, identify: folderid.Of, diskPoke: make(chan struct{}, 1)}
}

// MountDir is the folder the drives go into on Linux ("" elsewhere).
func (a *App) MountDir() string { return a.opt.MountDir }

func (a *App) keyringPath() string { return filepath.Join(a.opt.DataDir, "keyring.json") }
func (a *App) libraryPath() string { return filepath.Join(a.opt.DataDir, "library.bin") }

// CacheDir is where vaults in remotes cache what they read.
func (a *App) CacheDir() string { return filepath.Join(a.opt.DataDir, "cache") }

// HasKeyring reports whether the first start (choosing a master password)
// is done.
func (a *App) HasKeyring() bool { return keyring.Exists(a.keyringPath()) }

// Unlocked reports whether the keyring is open.
func (a *App) Unlocked() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ring != nil
}

// Setup chooses the master password at the first start.
func (a *App) Setup(password string) error {
	k, err := keyring.Create(a.keyringPath(), password)
	switch {
	case errors.Is(err, keyring.ErrShortPassword):
		return userr.New(http.StatusBadRequest, "The master password is too short.", "Use at least 8 characters, better a sentence you can remember.")
	case errors.Is(err, keyring.ErrExists):
		return userr.New(http.StatusConflict, "A master password exists already.", "Reload the page and unlock with it.")
	case err != nil:
		return userr.Wrap(err, http.StatusInternalServerError, "The keyring could not be saved.", "Check that the program may write to its data folder. The log has the details.")
	}
	return a.opened(k)
}

// Unlock opens the keyring, or, when it is open already (the page was
// locked), checks the password against it.
func (a *App) Unlock(password string) error {
	a.mu.Lock()
	ring := a.ring
	a.mu.Unlock()
	if ring != nil {
		if !ring.CheckPassword(password) {
			return errWrongMaster()
		}
		return nil
	}
	k, err := keyring.Open(a.keyringPath(), password)
	switch {
	case errors.Is(err, keyring.ErrWrongPassword):
		return errWrongMaster()
	case errors.Is(err, keyring.ErrMissing):
		return userr.New(http.StatusConflict, "There is no master password yet.", "Reload the page to choose one.")
	case err != nil:
		return userr.Wrap(err, http.StatusInternalServerError, "The keyring could not be opened.", "The log has the details. A copy of the previous state is next to it as keyring.json.bak.")
	}
	return a.opened(k)
}

func errWrongMaster() error {
	return userr.New(http.StatusUnauthorized, "Wrong master password.", "Check the keyboard layout and Caps Lock.")
}

// opened installs the keyring: its cloud connections become rclone's
// configuration, the list of positions is read.
func (a *App) opened(k *keyring.Keyring) error {
	conf := rcloneconf.New(k.Data().Remotes, func(s rcloneconf.Sections) error {
		// rclone saves after a login and when it refreshes a token.
		return k.Update(func(d *keyring.Data) error { d.Remotes = s; return nil })
	})
	rcloneconf.Install(conf)
	if err := config.SetCacheDir(a.CacheDir()); err != nil {
		a.log.Warn("cache folder", "err", err)
	}
	lib, err := library.Load(a.libraryPath(), k)
	if err != nil {
		return userr.Wrap(err, http.StatusInternalServerError, "The list of positions could not be read.", "The log has the details.")
	}
	if err := a.moveMounts(k); err != nil {
		a.log.Warn("folders of the drives keep their old place", "err", err)
	}
	a.mu.Lock()
	a.ring, a.conf, a.lib = k, conf, lib
	a.mu.Unlock()
	a.log.Info("keyring opened", "vaults", len(k.Data().Vaults), "remotes", len(k.Data().Remotes))
	a.watching.Do(func() { go a.watch() })
	a.diskWatch.Do(func() { go a.watchDiskSearch() })
	go a.autoConnect(k.Data())
	a.mu.Lock()
	then := a.whenOpen
	a.mu.Unlock()
	if then != nil {
		go then()
	}
	return nil
}

// moveMounts: on Linux a vault remembers the folder it was last a drive in.
// Those below the folder of before 1.0.0 (~/CryptBridge-v2) go to the one
// of today, where the program moved it.
func (a *App) moveMounts(k *keyring.Keyring) error {
	if a.opt.MountDir == "" || filepath.Base(a.opt.MountDir) == oldname.Name {
		return nil
	}
	old := filepath.Join(filepath.Dir(a.opt.MountDir), oldname.Name) + string(filepath.Separator)
	moved := func(v keyring.Vault) (string, bool) {
		rest, ok := strings.CutPrefix(v.Mount, old)
		return filepath.Join(a.opt.MountDir, rest), ok
	}
	if !slices.ContainsFunc(k.Data().Vaults, func(v keyring.Vault) bool { _, ok := moved(v); return ok }) {
		return nil
	}
	return k.Update(func(d *keyring.Data) error {
		for i := range d.Vaults {
			if now, ok := moved(d.Vaults[i]); ok {
				d.Vaults[i].Mount = now
			}
		}
		return nil
	})
}

// WhenOpen sets what is called (beside everything else) once the keyring is
// open; at once when it is open already.
func (a *App) WhenOpen(fn func()) {
	a.mu.Lock()
	a.whenOpen = fn
	open := a.ring != nil
	a.mu.Unlock()
	if open {
		go fn()
	}
}

// keyringOrErr returns the open keyring or the error for a locked app.
// Keyring is the open keyring (for the seals of the program's own files,
// such as the preview pictures), or an error while locked.
func (a *App) Keyring() (*keyring.Keyring, error) { return a.keyringOrErr() }

func (a *App) keyringOrErr() (*keyring.Keyring, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ring == nil {
		return nil, userr.New(http.StatusUnauthorized, "The program is locked.", "Unlock it with the master password.")
	}
	return a.ring, nil
}

// ChangeMaster sets a new master password after checking the old one.
func (a *App) ChangeMaster(old, next string) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	if !k.CheckPassword(old) {
		return errWrongMaster()
	}
	err = k.ChangePassword(next)
	if errors.Is(err, keyring.ErrShortPassword) {
		return userr.New(http.StatusBadRequest, "The master password is too short.", "Use at least 8 characters, better a sentence you can remember.")
	}
	if err != nil {
		return userr.Wrap(err, http.StatusInternalServerError, "The keyring could not be saved.", "The old master password still works. The log has the details.")
	}
	a.log.Info("master password changed")
	if s, _, err := a.step(""); err == nil && len(s.Trusted) > 0 {
		if err := a.ForgetDevices(""); err != nil {
			a.log.Warn("remembered devices could not be forgotten", "err", err)
		}
	}
	return nil
}

// ResetMaster moves the keyring aside, for a forgotten master password.
// Only possible while locked: whoever knows the password changes it instead.
func (a *App) ResetMaster() error {
	a.mu.Lock()
	open := a.ring != nil
	a.mu.Unlock()
	if open {
		return userr.New(http.StatusConflict, "The program is unlocked.", "Change the master password in the settings instead.")
	}
	aside, err := keyring.Reset(a.keyringPath(), a.now())
	if err != nil {
		return userr.Wrap(err, http.StatusInternalServerError, "The keyring could not be moved aside.", "The log has the details.")
	}
	a.log.Warn("keyring reset by the user", "kept", aside)
	return nil
}

// Close removes the drives and ends all opened vaults (waits briefly for
// running writes).
func (a *App) Close() {
	a.endDiskSearch()
	a.mountMu.Lock()
	a.closed = true
	a.mu.Lock()
	ids := make([]string, 0, len(a.mounts))
	for id := range a.mounts {
		ids = append(ids, id)
	}
	a.mu.Unlock()
	for _, id := range ids {
		if err := a.disconnectLocked(id); err != nil {
			a.log.Warn("drive left behind at the end", "vault", id, "err", err)
		}
	}
	a.mountMu.Unlock()
	a.mu.Lock()
	drives := a.open
	a.open = map[string]*drive.Drive{}
	a.mu.Unlock()
	for _, d := range drives {
		d.Close()
	}
}

// Library is the list of positions, or an error while locked.
func (a *App) Library() (*library.Library, error) {
	if _, err := a.keyringOrErr(); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lib, nil
}

// LibraryOf returns the positions of an account ("" the owner's): every
// person who watches from another device goes on where they stopped.
func (a *App) LibraryOf(account string) (*library.Library, error) {
	if account == "" {
		return a.Library()
	}
	k, err := a.keyringOrErr()
	if err != nil {
		return nil, err
	}
	if _, ok := a.Account(account); !ok {
		return nil, errNoAccount()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if l := a.libs[account]; l != nil {
		return l, nil
	}
	l, err := library.Load(a.accountLibraryPath(account), k)
	if err != nil {
		return nil, userr.Wrap(err, http.StatusInternalServerError, "The list of positions could not be read.", "The log has the details.")
	}
	if a.libs == nil {
		a.libs = map[string]*library.Library{}
	}
	a.libs[account] = l
	return l, nil
}

func (a *App) accountLibraryPath(account string) string {
	return filepath.Join(a.opt.DataDir, "library-"+account+".bin")
}

// Libraries returns the positions of the owner and of every account, so
// a move or a removed vault reaches all of them.
func (a *App) Libraries() []*library.Library {
	var out []*library.Library
	if l, err := a.Library(); err == nil {
		out = append(out, l)
	}
	k, err := a.keyringOrErr()
	if err != nil {
		return out
	}
	for _, acc := range k.Data().Accounts {
		if l, err := a.LibraryOf(acc.ID); err == nil {
			out = append(out, l)
		}
	}
	return out
}

// Drive returns the opened vault, opening it on first use.
func (a *App) Drive(id string) (*drive.Drive, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	d, ok := a.open[id]
	a.mu.Unlock()
	if ok {
		return d, nil
	}
	v, ok := findVault(k.Data(), id)
	if IsDisk(id) {
		v, ok = a.diskOf(id)
	}
	if !ok {
		return nil, errNoVault()
	}
	place, err := a.checkPlace(v)
	if err != nil {
		return nil, err
	}
	open := openVaultFs
	if IsDisk(id) {
		open = a.openDisk
	}
	f, err := open(a.ctx, v)
	if err != nil {
		return nil, err
	}
	notifies := f.Features().ChangeNotify != nil
	opt := tuning.Of(v.Profile, v.Custom).VFS(!v.Location.IsLocal(), notifies, a.opt.CacheMax)
	d, err = drive.Open(a.ctx, f, opt)
	if err != nil {
		return nil, userr.Wrap(err, http.StatusInternalServerError, "The vault could not be opened.", "The log has the details.")
	}
	if !IsDisk(id) {
		d.KeepIndex(a.indexStore(k, id))
	}
	a.mu.Lock()
	if existing, ok := a.open[id]; ok {
		a.mu.Unlock()
		d.Close() // another request opened it meanwhile
		return existing, nil
	}
	a.open[id] = d
	a.mu.Unlock()
	if place != nil {
		a.rememberPlace(k, id, *place)
	}
	a.log.Info("vault opened", "vault", id, "where", v.Location.String())
	if v.Plain {
		return d, nil // its trash folders are those of the computer
	}
	go func() {
		// Deleting is for good: trash folders left in the vault (of file
		// managers, of the first CryptBridge) go (0.29.13, drive/notrash.go).
		gone, err := d.DropTrashes(a.ctx)
		if err != nil {
			a.log.Warn("trash folders or the old check file could not be removed", "vault", id, "err", err)
		}
		if len(gone) > 0 {
			a.log.Info("trash folders or the old check file removed", "vault", id, "names", strings.Join(gone, " "))
		}
	}()
	return d, nil
}

// indexPath is where the index of the search of a vault is kept.
func (a *App) indexPath(id string) string { return filepath.Join(a.opt.DataDir, "index", id+".bin") }

// indexStore keeps the index of a vault on the disk, sealed by the keyring:
// the names of the files are as secret as the files.
func (a *App) indexStore(k *keyring.Keyring, id string) drive.IndexStore {
	label := "index:" + id
	return drive.IndexStore{
		Load: func() ([]byte, error) {
			sealed, err := os.ReadFile(a.indexPath(id))
			if err != nil {
				return nil, err
			}
			return k.Unseal(label, sealed)
		},
		Save: func(plain []byte) error {
			sealed, err := k.Seal(label, plain)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(a.indexPath(id)), 0o700); err != nil {
				return err
			}
			return atomicfile.Write(a.indexPath(id), sealed, 0o600)
		},
	}
}

// closeDrive ends an opened vault, after its settings changed or it was
// removed. Its drive goes first; the place it had is returned, so the
// caller can connect it again (reconnect).
func (a *App) closeDrive(id string) (drivePoint string) {
	a.mountMu.Lock()
	defer a.mountMu.Unlock()
	return a.closeDriveLocked(id)
}

func (a *App) closeDriveLocked(id string) (drivePoint string) {
	drivePoint = a.driveOf(id)
	if drivePoint != "" {
		if err := a.disconnectLocked(id); err != nil {
			a.log.Warn("drive: disconnect before closing the vault", "vault", id, "err", err)
		}
	}
	a.mu.Lock()
	d, ok := a.open[id]
	delete(a.open, id)
	a.mu.Unlock()
	if ok {
		d.Close()
	}
	return drivePoint
}

func errNoVault() error {
	return userr.New(http.StatusNotFound, "This vault is not known.", "Reload the page.")
}

func findVault(d keyring.Data, id string) (keyring.Vault, bool) {
	for _, v := range d.Vaults {
		if v.ID == id {
			return v, true
		}
	}
	return keyring.Vault{}, false
}

// rcloneErr explains errors of rclone that the user can act on.
func rcloneErr(err error, where string) error {
	switch {
	case errors.Is(err, fs.ErrorDirNotFound):
		return userr.Wrap(err, http.StatusNotFound, "The folder was not found.", "Check that the drive or the cloud app is running and the folder still exists: {where}").With("where", where)
	case errors.Is(err, fs.ErrorNotFoundInConfigFile):
		return userr.Wrap(err, http.StatusNotFound, "The cloud connection of this vault is missing.", "Add the connection again under Cloud connections.")
	default:
		return userr.Wrap(err, http.StatusBadGateway, "The folder could not be read.", "Check the connection and that the folder is reachable: {where}. The log has the details.").With("where", where)
	}
}
