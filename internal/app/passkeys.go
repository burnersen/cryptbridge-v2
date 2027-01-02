// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"errors"
	"net/http"
	"slices"

	"github.com/burnersen/CryptCentral/internal/access"
	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// Passkeys (0.59, the user's wish): signing in on another device with the
// face, the finger or the device's own code. An empty id is the owner, as in
// second.go. The keyring has to be open: a passkey proves who somebody is,
// it cannot decrypt anything.

// PasskeyInfo is what the page may know about a passkey.
type PasskeyInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Host    string `json:"host"`
	Created int64  `json:"created"`
	Used    int64  `json:"used"` // 0: never
}

func passkeysOf(d *keyring.Data, id string) (list *[]access.Passkey, cut func(), ok bool) {
	if id == "" {
		return &d.OwnerPasskeys, func() {}, true // the server ends the owner's sessions itself
	}
	for i := range d.Accounts {
		if d.Accounts[i].ID == id {
			return &d.Accounts[i].Passkeys, func() { d.Accounts[i].Cut++ }, true
		}
	}
	return nil, nil, false
}

// Passkeys lists the ones of id.
func (a *App) Passkeys(id string) ([]PasskeyInfo, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return nil, err
	}
	d := k.Data()
	list, _, ok := passkeysOf(&d, id)
	if !ok {
		return nil, errNoAccount()
	}
	out := []PasskeyInfo{}
	for _, p := range *list {
		out = append(out, PasskeyInfo{ID: p.ID, Name: p.Name, Host: p.Host, Created: p.Created, Used: p.Used})
	}
	return out, nil
}

// AnyPasskey reports whether somebody can sign in with one at host.
func (a *App) AnyPasskey(host string, owner bool) bool {
	k, err := a.keyringOrErr()
	if err != nil {
		return false
	}
	d := k.Data()
	return owner && len(access.PasskeysFor(d.OwnerPasskeys, host)) > 0 ||
		slices.ContainsFunc(d.Accounts, func(acc access.Account) bool { return len(access.PasskeysFor(acc.Passkeys, host)) > 0 })
}

// AddPasskey keeps a new one for id.
func (a *App) AddPasskey(id string, answer access.PasskeyAnswer, name, challenge, origin, host string) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	err = k.Update(func(d *keyring.Data) error {
		list, _, ok := passkeysOf(d, id)
		if !ok {
			return errNoAccount()
		}
		p, err := access.NewPasskey(*list, answer, name, challenge, origin, host, a.now())
		if err != nil {
			return err
		}
		*list = append(*list, p)
		return nil
	})
	switch {
	case errors.Is(err, access.ErrTooManyPasskeys):
		return userr.New(http.StatusConflict, "There are too many passkeys.", "Delete one that is no longer used.")
	case errors.Is(err, access.ErrPasskey):
		return userr.Wrap(err, http.StatusBadRequest, "This passkey could not be taken.", "Try again. The log has the details.")
	case err != nil:
		return stepErr(err)
	}
	a.log.Info("passkey added", "account", who(id))
	return nil
}

// RemovePasskey takes one back.
func (a *App) RemovePasskey(id, passkey string) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	err = k.Update(func(d *keyring.Data) error {
		list, cut, ok := passkeysOf(d, id)
		if !ok {
			return errNoAccount()
		}
		n := len(*list)
		*list = slices.DeleteFunc(*list, func(p access.Passkey) bool { return p.ID == passkey })
		if len(*list) != n {
			cut()
		}
		return nil
	})
	if err == nil {
		a.log.Info("passkey taken back", "account", who(id))
	}
	return stepErr(err)
}

// SignInPasskey says whose passkey the answer is from ("" the owner);
// access.ErrPasskey when it is nobody's.
func (a *App) SignInPasskey(answer access.PasskeyAnswer, challenge, origin, host string) (id string, err error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return "", err
	}
	err = k.Update(func(d *keyring.Data) error {
		ids := []string{""}
		for _, acc := range d.Accounts {
			ids = append(ids, acc.ID)
		}
		for _, x := range ids {
			list, _, _ := passkeysOf(d, x) // it is one of d
			for i := range *list {
				if (*list)[i].ID == answer.ID {
					id = x
					return (*list)[i].SignIn(answer, challenge, origin, host, a.now())
				}
			}
		}
		return access.ErrPasskey
	})
	return id, err
}
