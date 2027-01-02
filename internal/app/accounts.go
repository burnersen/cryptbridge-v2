// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"sort"
	"strings"

	"github.com/burnersen/CryptCentral/internal/access"
	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// The accounts of people who use the page from other devices (package
// access). They live in the keyring, so they exist only while it is open:
// a locked program lets nobody in from outside. Only the owner of the
// program (the page on this computer, with the master password) manages
// them.

// AccountInfo is what the page may know about an account: never its hash.
type AccountInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Admin   bool   `json:"admin"`
	Vaults  int    `json:"vaults"` // vaults it sees something of
	Created int64  `json:"created"`
	Step    bool   `json:"step"` // has a second step (second.go)
	Must    bool   `json:"must"` // has to have one
	// Players are its streaming passwords.
	Players []PlayerInfo `json:"players"`
}

// Accounts lists the accounts by name.
func (a *App) Accounts() ([]AccountInfo, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return nil, err
	}
	d := k.Data()
	out := []AccountInfo{}
	for _, acc := range d.Accounts {
		n := 0
		for _, v := range d.Vaults {
			if acc.SeesVault(v.ID) {
				n++
			}
		}
		out = append(out, AccountInfo{ID: acc.ID, Name: acc.Name, Admin: acc.Admin, Vaults: n, Created: acc.Created,
			Step: acc.Step.On(), Must: acc.Must, Players: a.Players(acc)})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func accountErr(err error) error {
	switch {
	case errors.Is(err, access.ErrName):
		return userr.New(http.StatusBadRequest, "Choose a name of 1 to 40 characters.", "Without < > / and \\.")
	case errors.Is(err, access.ErrPassword):
		return userr.New(http.StatusBadRequest, "The password needs at least 8 characters.", "Choose one that is easy to type on a TV remote, for example four short words.")
	}
	return userr.Wrap(err, http.StatusInternalServerError, "The keyring could not be saved.", "The log has the details.")
}

func errNoAccount() error {
	return userr.New(http.StatusNotFound, "This account does not exist.", "Reload the page.")
}

// AddAccount makes an account. A new account sees nothing until its
// folders are ticked (administrators see everything).
func (a *App) AddAccount(name, password string, admin bool) (AccountInfo, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return AccountInfo{}, err
	}
	name, err = access.CleanName(name)
	if err != nil {
		return AccountInfo{}, accountErr(err)
	}
	hash, err := access.HashPassword(password)
	if err != nil {
		return AccountInfo{}, accountErr(err)
	}
	acc := access.Account{ID: newID(), Name: name, Hash: hash, Admin: admin, Created: a.now().Unix()}
	err = k.Update(func(d *keyring.Data) error {
		for _, x := range d.Accounts {
			if strings.EqualFold(x.Name, name) {
				return userr.New(http.StatusConflict, "An account of this name exists already.", "Choose another name.")
			}
		}
		d.Accounts = append(d.Accounts, acc)
		return nil
	})
	if err != nil {
		if _, ok := userr.As(err); ok {
			return AccountInfo{}, err
		}
		return AccountInfo{}, accountErr(err)
	}
	a.log.Info("account added", "account", acc.ID, "admin", admin)
	return AccountInfo{ID: acc.ID, Name: acc.Name, Admin: admin, Created: acc.Created}, nil
}

// changeAccount changes the account id in the keyring.
func (a *App) changeAccount(id string, change func(*access.Account) error) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	err = k.Update(func(d *keyring.Data) error {
		for i := range d.Accounts {
			if d.Accounts[i].ID == id {
				return change(&d.Accounts[i])
			}
		}
		return errNoAccount()
	})
	if _, ok := userr.As(err); err != nil && !ok {
		return accountErr(err)
	}
	return err
}

// SetAccountPassword gives an account a new password.
func (a *App) SetAccountPassword(id, password string) error {
	hash, err := access.HashPassword(password)
	if err != nil {
		return accountErr(err)
	}
	return a.changeAccount(id, func(acc *access.Account) error { acc.Hash, acc.Step.Trusted = hash, nil; return nil })
}

// SetAccountAdmin makes an account an administrator or a user.
func (a *App) SetAccountAdmin(id string, admin bool) error {
	return a.changeAccount(id, func(acc *access.Account) error { acc.Admin = admin; return nil })
}

// RenameAccount changes the name an account signs in with.
func (a *App) RenameAccount(id, name string) error {
	name, err := access.CleanName(name)
	if err != nil {
		return accountErr(err)
	}
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	for _, x := range k.Data().Accounts {
		if x.ID != id && strings.EqualFold(x.Name, name) {
			return userr.New(http.StatusConflict, "An account of this name exists already.", "Choose another name.")
		}
	}
	return a.changeAccount(id, func(acc *access.Account) error { acc.Name = name; return nil })
}

// RemoveAccount deletes an account.
func (a *App) RemoveAccount(id string) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	err = k.Update(func(d *keyring.Data) error {
		for i, x := range d.Accounts {
			if x.ID == id {
				d.Accounts = append(d.Accounts[:i], d.Accounts[i+1:]...)
				return nil
			}
		}
		return errNoAccount()
	})
	if _, ok := userr.As(err); err != nil && !ok {
		return accountErr(err)
	}
	if err == nil {
		a.mu.Lock()
		delete(a.libs, id)
		a.mu.Unlock()
		if err := os.Remove(a.accountLibraryPath(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			a.log.Warn("positions of a removed account", "err", err)
		}
		a.log.Info("account removed", "account", id)
	}
	return err
}

// Account returns the account id as it is now.
func (a *App) Account(id string) (access.Account, bool) {
	k, err := a.keyringOrErr()
	if err != nil {
		return access.Account{}, false
	}
	for _, x := range k.Data().Accounts {
		if x.ID == id {
			return x, true
		}
	}
	return access.Account{}, false
}

// SignIn checks name and password of an account.
func (a *App) SignIn(name, password string) (access.Account, bool) {
	k, err := a.keyringOrErr()
	if err != nil {
		return access.Account{}, false
	}
	return access.Find(k.Data().Accounts, name, password)
}

// Tick ticks or unticks a folder or file of a vault for an account.
func (a *App) Tick(id, vault, p string, allow bool) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	if _, ok := findVault(k.Data(), vault); !ok {
		return errNoVault()
	}
	return a.changeAccount(id, func(acc *access.Account) error { acc.Set(vault, p, allow); return nil })
}

// TicksMoved lets the ticks of every account follow a renamed or moved
// folder or file.
func (a *App) TicksMoved(fromVault, from, toVault, to string) {
	if IsDisk(toVault) {
		return // nobody gets a disk by a tick
	}
	k, err := a.keyringOrErr()
	if err != nil {
		return
	}
	changed := false
	for _, x := range k.Data().Accounts {
		if x.Moved(fromVault, from, toVault, to) {
			changed = true
		}
	}
	if !changed {
		return
	}
	err = k.Update(func(d *keyring.Data) error {
		for i := range d.Accounts {
			d.Accounts[i].Moved(fromVault, from, toVault, to)
		}
		return nil
	})
	if err != nil {
		a.log.Warn("ticks could not follow a move", "err", err)
	}
}
