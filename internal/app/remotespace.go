// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rclone/rclone/fs"

	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// Per cloud connection: the space of the account and a name of the user's
// own, as the accounts of the old CryptBridge had them
// (windows/internal/engine/accounts.go).

// maxLabel is the longest own name of a connection, in characters.
const maxLabel = 60 // the text of SetRemoteLabel names it too

// SetRemoteLabel gives a connection a name of the user's own; an empty
// label shows the connection's name again.
func (a *App) SetRemoteLabel(name, label string) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	if section, ok := a.confNow().Snapshot()[name]; !ok || section["type"] == "crypt" {
		return errNoRemote()
	}
	label = strings.Join(strings.Fields(label), " ")
	if utf8.RuneCountInString(label) > maxLabel || strings.ContainsFunc(label, unicode.IsControl) {
		return userr.New(http.StatusBadRequest, "The name is too long.", "At most {n} characters.").With("n", "60")
	}
	err = k.Update(func(d *keyring.Data) error {
		if label == "" {
			delete(d.Labels, name)
			return nil
		}
		if d.Labels == nil {
			d.Labels = map[string]string{}
		}
		d.Labels[name] = label
		return nil
	})
	if err != nil {
		return userr.Wrap(err, http.StatusInternalServerError, "The keyring could not be saved.", "The log has the details.")
	}
	return nil
}

// RemoteSpace asks the cloud of a connection how much space the account
// has. The answer is kept for a while (spaceEvery), like the space of the
// vaults. A failure says whether the cloud refuses the sign-in.
func (a *App) RemoteSpace(ctx context.Context, name string) (*Space, error) {
	if _, err := a.keyringOrErr(); err != nil {
		return nil, err
	}
	if section, ok := a.confNow().Snapshot()[name]; !ok || section["type"] == "crypt" || a.asking(name) {
		return nil, errNoRemote()
	}
	key := "remote:" + name
	a.stat.mu.Lock()
	a.stat.init()
	if sp := a.stat.space[key]; sp != nil && a.now().Sub(sp.At) < spaceEvery {
		cp := *sp
		a.stat.mu.Unlock()
		return &cp, nil
	}
	a.stat.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, spaceTimeout)
	defer cancel()
	f, err := fs.NewFs(ctx, name+":")
	if err != nil {
		a.log.Info("space of a connection", "name", name, "err", err)
		return nil, spaceErr(err)
	}
	sp := &Space{Total: -1, Used: -1, Free: -1, At: a.now()}
	if about := f.Features().About; about != nil {
		u, err := about(ctx)
		if err != nil {
			a.log.Info("space of a connection", "name", name, "err", err)
			return nil, spaceErr(err)
		}
		sp.Total, sp.Used, sp.Free = orUnknown(u.Total), orUnknown(u.Used), orUnknown(u.Free)
		if sp.Free < 0 && sp.Total >= 0 && sp.Used >= 0 {
			sp.Free = sp.Total - sp.Used
		}
	}
	a.stat.mu.Lock()
	a.stat.space[key] = sp
	a.stat.mu.Unlock()
	cp := *sp
	return &cp, nil
}

func orUnknown(p *int64) int64 {
	if p == nil {
		return -1
	}
	return *p
}

func spaceErr(err error) error {
	return userr.Wrap(err, http.StatusBadGateway, "The cloud did not answer.", "If it no longer accepts the sign-in, sign in again. The log has the details.")
}
