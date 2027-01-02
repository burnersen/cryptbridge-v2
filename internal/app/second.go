// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"

	"github.com/burnersen/CryptCentral/internal/access"
	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// The second step of the sign-in and the streaming passwords (0.55). An
// empty id is the owner everywhere here, as in the preferences.

// PlayerInfo is what the page may know about a streaming password.
type PlayerInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Created int64  `json:"created"`
	Expires int64  `json:"expires"` // 0: never
	Used    int64  `json:"used"`    // the day it was last used, 0: never
	Ended   bool   `json:"ended"`   // its time is over
}

// Players lists the streaming passwords of an account.
func (a *App) Players(acc access.Account) []PlayerInfo {
	out := []PlayerInfo{}
	for _, p := range acc.ListPlayers() {
		out = append(out, PlayerInfo{ID: p.ID, Name: p.Name, Created: p.Created, Expires: p.Expires, Used: p.Used, Ended: !p.Works(a.now())})
	}
	return out
}

// StepInfo is the second step of an account or the owner.
type StepInfo struct {
	On         bool `json:"on"`
	Must       bool `json:"must"`       // the owner wants it
	Spare      int  `json:"spare"`      // spare codes left
	Remembered int  `json:"remembered"` // devices that are not asked for a code
}

func (a *App) step(id string) (access.SecondStep, bool, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return access.SecondStep{}, false, err
	}
	if id == "" {
		return k.Data().OwnerStep, false, nil
	}
	acc, ok := a.Account(id)
	if !ok {
		return access.SecondStep{}, false, errNoAccount()
	}
	return acc.Step, acc.Must, nil
}

// StepInfo says how the second step of id stands.
func (a *App) StepInfo(id string) (StepInfo, error) {
	s, must, err := a.step(id)
	return StepInfo{On: s.On(), Must: must, Spare: len(s.Spare), Remembered: s.Remembered(a.now())}, err
}

// changeStep changes the second step of id. An error of change comes back
// as it is, and nothing is saved.
func (a *App) changeStep(id string, change func(*access.SecondStep) error) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	return k.Update(func(d *keyring.Data) error {
		if id == "" {
			return change(&d.OwnerStep)
		}
		for i := range d.Accounts {
			if d.Accounts[i].ID == id {
				return change(&d.Accounts[i].Step)
			}
		}
		return errNoAccount()
	})
}

func stepErr(err error) error {
	if _, ok := userr.As(err); ok || err == nil {
		return err
	}
	return accountErr(err)
}

// CheckCode takes a code of the second step of id: access.ErrNeedsCode,
// access.ErrWrongCode, or nil. A code that was right is used up.
func (a *App) CheckCode(id, code string) error {
	return a.changeStep(id, func(s *access.SecondStep) error { return s.Check(code, a.now()) })
}

// KnowsDevice reports whether the device with this token need not type a
// code.
func (a *App) KnowsDevice(id, token string) bool {
	s, _, err := a.step(id)
	return err == nil && s.Knows(token, a.now())
}

// TrustDevice remembers a device for access.TrustTime and gives the token
// for its cookie.
func (a *App) TrustDevice(id string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	err := a.changeStep(id, func(s *access.SecondStep) error {
		if s.On() {
			s.Trust(token, a.now())
		}
		return nil
	})
	return token, stepErr(err)
}

// KnownMac signs the cookie of the browsers id signed in with before; nil:
// not possible now (locked). It changes with the password, the second step and
// with everything else that signs the other devices out.
func (a *App) KnownMac(id string) func(parts ...string) string {
	k, err := a.keyringOrErr()
	if err != nil {
		return nil
	}
	stamp := k.Data().OwnerStep.Secret // the key of the keyring changes with the master password
	if id != "" {
		acc, ok := a.Account(id)
		if !ok {
			return nil
		}
		stamp = acc.Stamp()
	}
	return func(parts ...string) string { return k.Mac("known devices", append([]string{stamp}, parts...)...) }
}

// AccountID is the id of the account with this name.
func (a *App) AccountID(name string) (string, bool) {
	k, err := a.keyringOrErr()
	if err != nil {
		return "", false
	}
	acc, ok := access.ByName(k.Data().Accounts, name)
	return acc.ID, ok
}

// ForgetDevices asks every device for a code again.
func (a *App) ForgetDevices(id string) error {
	return stepErr(a.changeStep(id, func(s *access.SecondStep) error { s.Trusted = nil; return nil }))
}

// StartStep switches the second step on when code fits secret, and gives
// the spare codes; access.ErrWrongCode when it does not fit.
func (a *App) StartStep(id, secret, code string) ([]string, error) {
	var codes []string
	err := a.changeStep(id, func(s *access.SecondStep) error {
		if s.On() {
			return userr.New(http.StatusConflict, "This was changed on another page.", "Reload the page.")
		}
		next, spare, err := access.StartStep(secret, code, a.now())
		*s, codes = next, spare
		return err
	})
	if err == nil {
		a.log.Info("second step switched on", "account", who(id))
	}
	if errors.Is(err, access.ErrWrongCode) {
		return nil, err
	}
	return codes, stepErr(err)
}

// NewSpareCodes replaces the spare codes.
func (a *App) NewSpareCodes(id string) ([]string, error) {
	var codes []string
	err := a.changeStep(id, func(s *access.SecondStep) (err error) {
		if !s.On() {
			return userr.New(http.StatusConflict, "This was changed on another page.", "Reload the page.")
		}
		codes, err = s.NewSpare()
		return err
	})
	return codes, stepErr(err)
}

// EndStep switches the second step off.
func (a *App) EndStep(id string) error {
	err := a.changeStep(id, func(s *access.SecondStep) error { *s = access.SecondStep{}; return nil })
	if err == nil {
		a.log.Info("second step switched off", "account", who(id))
	}
	return stepErr(err)
}

func who(id string) string {
	if id == "" {
		return "owner"
	}
	return id
}

// SetMustStep makes the second step a duty for an account: until it is set
// up, the account gets in only to set it up.
func (a *App) SetMustStep(id string, must bool) error {
	return a.changeAccount(id, func(acc *access.Account) error { acc.Must = must; return nil })
}

// AddPlayer makes a streaming password for an account; days 0: for good.
func (a *App) AddPlayer(id, name string, days int) (string, error) {
	var pw string
	err := a.changeAccount(id, func(acc *access.Account) (err error) {
		pw, err = acc.AddPlayer(newID(), name, days, a.now())
		switch {
		case errors.Is(err, access.ErrTooMany):
			return userr.New(http.StatusConflict, "There are too many streaming passwords.", "Delete one that is no longer used.")
		case errors.Is(err, access.ErrName):
			return accountErr(err)
		}
		return err
	})
	if err != nil {
		return "", err
	}
	a.log.Info("streaming password made", "account", id, "days", days)
	return pw, nil
}

// RemovePlayer takes a streaming password back; its player is out at once.
func (a *App) RemovePlayer(id, player string) error {
	err := a.changeAccount(id, func(acc *access.Account) error { acc.RemovePlayer(player); return nil })
	if err == nil {
		a.log.Info("streaming password taken back", "account", id)
	}
	return err
}

// PlayerVerdict is what a video player gets for its name and password.
type PlayerVerdict int

const (
	// PlayerWrong: a wrong name or password.
	PlayerWrong PlayerVerdict = iota
	// PlayerOK: welcome; with a streaming password only for reading.
	PlayerOK
	// PlayerNeedsOwn: not wrong, but it does not count here any more: the
	// account's own password beside a second step, or a streaming password
	// that ran out or was taken back.
	PlayerNeedsOwn
)

// StreamingPassword checks whether password is a streaming password of name;
// player is its id. It is quick, and nobody can guess one: no line (gate.go).
func (a *App) StreamingPassword(name, password string) (acc access.Account, player string, v PlayerVerdict) {
	k, err := a.keyringOrErr()
	if err != nil {
		return access.Account{}, "", PlayerWrong
	}
	x, _ := access.ByName(k.Data().Accounts, name)
	p, ok := x.Player(password)
	switch {
	case !ok:
		return access.Account{}, "", PlayerWrong
	case !p.Works(a.now()):
		return x, p.ID, PlayerNeedsOwn
	}
	a.playerUsed(x.ID, p)
	return x, p.ID, PlayerOK
}

// PlayerState changes when another password may be right for name.
func (a *App) PlayerState(name string) string {
	k, err := a.keyringOrErr()
	if err != nil {
		return ""
	}
	x, ok := access.ByName(k.Data().Accounts, name)
	if !ok {
		return ""
	}
	state := x.ID + "|" + x.Hash
	for _, p := range x.Players {
		state += "|" + p.Hash
	}
	return state
}

// SignInPlayer checks what a video player sent. player is the id of the
// streaming password, "" for the account's own password.
func (a *App) SignInPlayer(name, password string) (acc access.Account, player string, v PlayerVerdict) {
	if acc, player, v = a.StreamingPassword(name, password); v != PlayerWrong {
		return acc, player, v
	}
	k, err := a.keyringOrErr()
	if err != nil {
		return access.Account{}, "", PlayerWrong
	}
	acc, ok := access.Find(k.Data().Accounts, name, password)
	switch {
	case !ok:
		return access.Account{}, "", PlayerWrong
	case acc.NeedsStep():
		return acc, "", PlayerNeedsOwn
	}
	return acc, "", PlayerOK
}

// playerUsed notes the day a streaming password was used, so its owner sees
// which ones are still needed. Once a day only: it writes the keyring.
func (a *App) playerUsed(id string, p access.Player) {
	now := a.now()
	if now.Unix()-p.Used < 24*60*60 {
		return
	}
	go func() {
		err := a.changeAccount(id, func(acc *access.Account) error {
			for i := range acc.Players {
				if acc.Players[i].ID == p.ID {
					acc.Players[i].Used = now.Unix()
				}
			}
			return nil
		})
		if err != nil {
			a.log.Warn("day of a streaming password", "err", err)
		}
	}()
}
