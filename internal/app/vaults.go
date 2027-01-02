// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/rclone/rclone/fs"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/mount"
	"github.com/burnersen/CryptCentral/internal/recycle"
	"github.com/burnersen/CryptCentral/internal/tuning"
	"github.com/burnersen/CryptCentral/internal/userr"
	"github.com/burnersen/CryptCentral/internal/vault"
)

// VaultInfo is what the page may know about a vault: never its keys.
type VaultInfo struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Where    string         `json:"where"`
	Location vault.Location `json:"location"`
	Crypt    vault.Crypt    `json:"crypt"`
	Profile  string         `json:"profile"`
	Custom   *tuning.Values `json:"custom,omitempty"`
	HasSalt  bool           `json:"hasSalt"`
	// Plain: an ordinary folder without encryption (folders.go); Trash:
	// what is deleted in it goes into the trash of this computer.
	Plain bool `json:"plain,omitempty"`
	Trash bool `json:"trash,omitempty"`
	// Drive is where the vault is connected as a drive now ("" if not);
	// Mount is where it was last, or where it would go.
	Drive        string   `json:"drive"`
	Mount        string   `json:"mount"`
	AutoConnect  bool     `json:"autoConnect"`
	DriveProblem *Problem `json:"driveProblem,omitempty"` // why it did not connect by itself
	// DriveState is connected, reconnecting, waiting, problem or "" (watch.go).
	DriveState   string `json:"driveState"`
	DriveTry     int    `json:"driveTry,omitempty"`     // failed attempts in a row
	DriveWaiting string `json:"driveWaiting,omitempty"` // the folder the drive waits for
}

func infoOf(v keyring.Vault) VaultInfo {
	return VaultInfo{ID: v.ID, Name: v.Name, Where: v.Location.String(), Location: v.Location,
		Crypt: v.Crypt, Profile: v.Profile, Custom: v.Custom, HasSalt: v.Keys.Salt != "",
		Plain: v.Plain, Mount: v.Mount, AutoConnect: v.AutoConnect}
}

// withDrive adds what the app knows about the vault's drive.
func (a *App) withDrive(info VaultInfo, v keyring.Vault, letters bool) VaultInfo {
	if v.Plain {
		info.Trash = recycle.Has(v.Location.CleanPath())
		return info
	}
	info.Drive = a.driveOf(v.ID)
	if info.Drive != "" {
		info.Mount = info.Drive
	} else {
		info.Mount = a.suggestedPoint(v, letters)
	}
	info.DriveProblem = a.driveProblem(v.ID)
	info.DriveState, info.DriveTry, info.DriveWaiting = a.driveStateOf(v.ID)
	return info
}

// Vaults lists the known vaults, sorted by name.
func (a *App) Vaults() ([]VaultInfo, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return nil, err
	}
	out := []VaultInfo{}
	letters := mount.Check().Letters
	for _, v := range k.Data().Vaults {
		out = append(out, a.withDrive(infoOf(v), v, letters))
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// VaultSpec is what the page sends to check, add or create a vault.
type VaultSpec struct {
	Name     string         `json:"name"`
	Location vault.Location `json:"location"`
	Crypt    vault.Crypt    `json:"crypt"`
	Keys     vault.Keys     `json:"keys"`
	Profile  string         `json:"profile"`
	plain    bool           // only from AddFolder
}

func (s *VaultSpec) check() error {
	s.Name = strings.TrimSpace(s.Name)
	if s.Crypt == (vault.Crypt{}) {
		s.Crypt = vault.DefaultCrypt()
	}
	if s.Profile == "" {
		s.Profile = tuning.Films
	}
	if err := s.Location.Validate(); err != nil {
		return userr.Wrap(err, http.StatusBadRequest, "Choose the folder of the vault.", "A folder on this computer needs its full path, like P:\\Vault or /home/me/Vault.")
	}
	if err := s.Crypt.Validate(); err != nil {
		return userr.Wrap(err, http.StatusBadRequest, "The encryption settings are not valid.", "Leave them as they are unless the vault was made with other settings.")
	}
	if !tuning.Known(s.Profile) {
		return userr.New(http.StatusBadRequest, "Unknown profile.", "Choose one of the list.")
	}
	return nil
}

// Inspection is the answer to "check": what is in the folder.
type Inspection struct {
	Verification vault.Verification `json:"verification"`
	Candidates   []vault.Candidate  `json:"candidates"` // vaults found below the folder
}

// Inspect checks the keys against the folder and looks for vaults below
// it, without writing anything.
func (a *App) Inspect(ctx context.Context, s VaultSpec) (Inspection, error) {
	var res Inspection
	if _, err := a.keyringOrErr(); err != nil {
		return res, err
	}
	if err := s.check(); err != nil {
		return res, err
	}
	if err := a.remoteKnown(s.Location); err != nil {
		return res, err
	}
	v, err := vault.Verify(ctx, s.Location, s.Crypt, s.Keys)
	if err != nil {
		return res, rcloneErr(err, s.Location.String())
	}
	res.Verification = v
	if v.Verdict == vault.VerdictNotVault || v.Verdict == vault.VerdictMismatch {
		// Maybe the vault is a folder further down.
		if found, err := vault.Detect(ctx, s.Location); err == nil {
			res.Candidates = found
		}
	}
	return res, nil
}

// AddVault adds an existing vault after checking its keys. A vault that
// cannot be proven (nothing in it says whether the keys fit) needs
// confirm: the page asks the user first.
func (a *App) AddVault(ctx context.Context, s VaultSpec, confirm bool) (VaultInfo, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return VaultInfo{}, err
	}
	if err := s.check(); err != nil {
		return VaultInfo{}, err
	}
	if err := a.remoteKnown(s.Location); err != nil {
		return VaultInfo{}, err
	}
	if s.Keys.Password == "" {
		return VaultInfo{}, userr.New(http.StatusBadRequest, "Enter the password of the vault.", "It is on the emergency sheet of the vault.")
	}
	v, err := vault.Verify(ctx, s.Location, s.Crypt, s.Keys)
	if err != nil {
		return VaultInfo{}, rcloneErr(err, s.Location.String())
	}
	switch v.Verdict {
	case vault.VerdictMatch:
	case vault.VerdictEmpty:
		return VaultInfo{}, userr.New(http.StatusConflict, "This folder is empty: there is no vault in it yet.", "Use \"Create a new vault\" to make one here.")
	case vault.VerdictMismatch:
		return VaultInfo{}, userr.New(http.StatusConflict, "Password or salt do not fit this vault.", "Check both, also upper and lower case. Nothing was written.")
	case vault.VerdictNotVault:
		return VaultInfo{}, userr.New(http.StatusConflict, "This folder holds ordinary files, not a vault.", "Choose the folder of the vault itself.")
	case vault.VerdictUnverifiable:
		if !confirm {
			return VaultInfo{}, userr.New(http.StatusPreconditionRequired, "Nothing in this folder can prove the keys.", "Add it only if you are sure that password and salt are right.")
		}
	}
	added, err := a.saveNewVault(k, s)
	if err != nil {
		return VaultInfo{}, err
	}
	a.log.Info("vault added", "vault", added.ID, "where", s.Location.String(), "verdict", v.Verdict)
	return added, nil
}

// CreateVault makes a new vault in an empty folder and adds it.
func (a *App) CreateVault(ctx context.Context, s VaultSpec) (VaultInfo, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return VaultInfo{}, err
	}
	if err := s.check(); err != nil {
		return VaultInfo{}, err
	}
	if err := a.remoteKnown(s.Location); err != nil {
		return VaultInfo{}, err
	}
	err = vault.Create(ctx, s.Location, s.Crypt, s.Keys)
	switch {
	case errors.Is(err, vault.ErrNotEmpty):
		return VaultInfo{}, userr.New(http.StatusConflict, "A new vault needs an empty folder.", "This folder holds something. Nothing was written. Choose an empty or new folder, or add the vault that is there.")
	case errors.Is(err, vault.ErrTopLevel):
		return VaultInfo{}, userr.New(http.StatusBadRequest, "The top of a drive cannot hold a vault.", "Choose or name a folder below it.")
	case errors.Is(err, vault.ErrNoPassword):
		return VaultInfo{}, userr.New(http.StatusBadRequest, "Enter a password for the vault.", "Write it down together with the salt: without both, nobody can open the vault again.")
	case errors.Is(err, vault.ErrNotConfirmed):
		return VaultInfo{}, userr.Wrap(err, http.StatusInternalServerError, "The new vault did not open with its keys.", "Nothing else was touched. The log has the details.")
	case err != nil:
		return VaultInfo{}, rcloneErr(err, s.Location.String())
	}
	added, err := a.saveNewVault(k, s)
	if err != nil {
		return VaultInfo{}, err
	}
	a.log.Info("vault created", "vault", added.ID, "where", s.Location.String())
	return added, nil
}

func (a *App) saveNewVault(k *keyring.Keyring, s VaultSpec) (VaultInfo, error) {
	nv := keyring.Vault{ID: newID(), Name: s.Name, Location: s.Location, Crypt: s.Crypt, Keys: s.Keys,
		Plain: s.plain, Profile: s.Profile, Added: a.now()}
	if nv.Name == "" {
		nv.Name = lastPart(s.Location.CleanPath())
	}
	err := k.Update(func(d *keyring.Data) error {
		for _, v := range d.Vaults {
			if v.Location == nv.Location {
				return userr.New(http.StatusConflict, "This vault is in the list already.", "It is called {name}.").With("name", v.Name)
			}
		}
		d.Vaults = append(d.Vaults, nv)
		return nil
	})
	if err != nil {
		if _, ok := userr.As(err); ok {
			return VaultInfo{}, err
		}
		return VaultInfo{}, userr.Wrap(err, http.StatusInternalServerError, "The keyring could not be saved.", "The log has the details.")
	}
	return infoOf(nv), nil
}

// VaultChange is what can be changed about a known vault.
type VaultChange struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Profile string         `json:"profile"`
	Custom  *tuning.Values `json:"custom"`
}

// UpdateVault renames a vault or changes its profile. A changed profile
// takes effect when the vault is opened next, so it is closed now.
func (a *App) UpdateVault(c VaultChange) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return userr.New(http.StatusBadRequest, "The name must not be empty.", "")
	}
	if !tuning.Known(c.Profile) {
		return userr.New(http.StatusBadRequest, "Unknown profile.", "Choose one of the list.")
	}
	if c.Profile == tuning.Custom {
		if c.Custom == nil {
			return userr.New(http.StatusBadRequest, "Enter your own values.", "")
		}
		c.Custom.Tidy()
		if err := c.Custom.Check(); err != nil {
			return err
		}
	}
	changedProfile := false
	err = k.Update(func(d *keyring.Data) error {
		for i := range d.Vaults {
			if d.Vaults[i].ID != c.ID {
				continue
			}
			v := &d.Vaults[i]
			changedProfile = v.Profile != c.Profile || c.Profile == tuning.Custom
			v.Name, v.Profile = c.Name, c.Profile
			if c.Profile == tuning.Custom {
				custom := *c.Custom
				v.Custom = &custom
			}
			return nil
		}
		return errNoVault()
	})
	if err != nil {
		return err
	}
	if changedProfile {
		a.reconnect(c.ID, a.closeDrive(c.ID))
	}
	return nil
}

// RemoveVault takes a vault out of the list. Its files are not touched.
func (a *App) RemoveVault(id string) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	err = k.Update(func(d *keyring.Data) error {
		for i, v := range d.Vaults {
			if v.ID == id {
				d.Vaults = append(d.Vaults[:i], d.Vaults[i+1:]...)
				for j := range d.Accounts {
					d.Accounts[j].ForgetVault(id)
				}
				return nil
			}
		}
		return errNoVault()
	})
	if err != nil {
		return err
	}
	a.closeDrive(id)
	if err := os.Remove(a.indexPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		a.log.Warn("the index of a removed vault stays", "err", err)
	}
	a.mu.Lock()
	delete(a.driveErrs, id)
	a.mu.Unlock()
	for _, lib := range a.Libraries() {
		if err := lib.ForgetVault(id); err != nil {
			a.log.Warn("forget positions", "err", err)
		}
	}
	a.log.Info("vault removed from the list", "vault", id)
	return nil
}

// Sheet is the emergency sheet of a vault: everything needed to open it
// without this program.
type Sheet struct {
	Name     string         `json:"name"`
	Where    string         `json:"where"`
	Crypt    vault.Crypt    `json:"crypt"`
	Keys     vault.Keys     `json:"keys"`
	Location vault.Location `json:"location"`
	Made     time.Time      `json:"made"`
}

// Sheet returns the keys of a vault after the master password was given
// again: an unlocked program left alone must not show them to anybody.
func (a *App) Sheet(id, master string) (Sheet, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return Sheet{}, err
	}
	if !k.CheckPassword(master) {
		return Sheet{}, errWrongMaster()
	}
	v, ok := findVault(k.Data(), id)
	if !ok {
		return Sheet{}, errNoVault()
	}
	if v.Plain {
		return Sheet{}, userr.New(http.StatusBadRequest, "This is an ordinary folder.", "It has no password, so it needs no emergency sheet.")
	}
	a.log.Info("emergency sheet shown", "vault", id)
	return Sheet{Name: v.Name, Where: v.Location.String(), Crypt: v.Crypt, Keys: v.Keys, Location: v.Location, Made: a.now()}, nil
}

// openVaultFs opens the decrypted vault for a drive.
func openVaultFs(ctx context.Context, v keyring.Vault) (fs.Fs, error) {
	if v.Plain {
		f, err := drive.LocalFolder(ctx, v.Location.CleanPath())
		if err != nil {
			return nil, rcloneErr(err, v.Location.String())
		}
		return f, nil
	}
	f, err := vault.Open(ctx, "vault-"+v.ID, v.Location, v.Crypt, v.Keys)
	if err != nil {
		return nil, rcloneErr(err, v.Location.String())
	}
	return f, nil
}

func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand does not fail on the supported systems; a time based
		// id is still unique within one keyring.
		return hex.EncodeToString([]byte(time.Now().Format("150405.000000")))
	}
	return hex.EncodeToString(b)
}

func lastPart(p string) string {
	p = strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	if p == "" {
		return "Vault"
	}
	return p
}
