// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package access

import (
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
)

// Streaming passwords (0.55, the user's wish): a video player such as
// Infuse cannot ask for a code, and it sends its password with every
// request, so a password that works only once would end the film. Every
// player gets one of its own instead: made by the program, shown once, only
// for WebDAV and only for reading, taken back one by one. As soon as an
// account has a second step, its own password no longer works for players,
// or the second step could be walked around there.

const (
	playerLetters = "abcdefghjkmnpqrstuvwxyz" // no i, l, o: easy to read off a screen
	playerLength  = 16                        // 72 bits: a fast hash is enough
	// MaxPlayers is how many streaming passwords an account may have.
	MaxPlayers = 20
	maxGone    = 20
)

// ErrTooMany: the account has MaxPlayers streaming passwords already.
var ErrTooMany = errors.New("too many streaming passwords")

// Player is one streaming password.
type Player struct {
	ID      string `json:"id"`
	Name    string `json:"name"` // "Apple TV"
	Hash    string `json:"hash"` // SHA-256 of the password
	Created int64  `json:"created"`
	Expires int64  `json:"expires,omitempty"` // 0: never
	Used    int64  `json:"used,omitempty"`    // the day it was last used
	// Gone marks one that was taken back. It is kept for a while to tell
	// a player that goes on asking with it from someone who guesses:
	// counting it would only slow down the home of its owner.
	Gone bool `json:"gone,omitempty"`
}

// Works reports whether the password is good at the time now.
func (p Player) Works(now time.Time) bool {
	return !p.Gone && (p.Expires == 0 || now.Unix() < p.Expires)
}

// AddPlayer makes a streaming password and returns it as it is shown, once.
func (a *Account) AddPlayer(id, name string, days int, now time.Time) (string, error) {
	name, err := CleanName(name)
	if err != nil {
		return "", err
	}
	if len(a.ListPlayers()) >= MaxPlayers {
		return "", ErrTooMany
	}
	var b strings.Builder
	for i := range playerLength {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(playerLetters))))
		if err != nil {
			return "", fmt.Errorf("make a password: %w", err)
		}
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(playerLetters[n.Int64()])
	}
	p := Player{ID: id, Name: name, Hash: hashOf(playerWord(b.String())), Created: now.Unix()}
	if days > 0 {
		p.Expires = now.AddDate(0, 0, days).Unix()
	}
	a.Players = append(a.Players, p)
	return b.String(), nil
}

// playerWord is a typed streaming password without its dashes; "" when it
// cannot be one.
func playerWord(pw string) string {
	if len(pw) > 4*playerLength {
		return ""
	}
	pw = strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(pw))
	if len(pw) != playerLength || strings.Trim(pw, playerLetters) != "" {
		return ""
	}
	return pw
}

// Player finds the streaming password pw, also one that no longer works.
func (a Account) Player(pw string) (Player, bool) {
	word := playerWord(pw)
	if word == "" {
		return Player{}, false
	}
	h := hashOf(word)
	for _, p := range a.Players {
		if subtle.ConstantTimeCompare([]byte(p.Hash), []byte(h)) == 1 {
			return p, true
		}
	}
	return Player{}, false
}

// PlayerByID finds a streaming password by its id.
func (a Account) PlayerByID(id string) (Player, bool) {
	for _, p := range a.Players {
		if p.ID == id {
			return p, true
		}
	}
	return Player{}, false
}

// ListPlayers are the streaming passwords that were not taken back.
func (a Account) ListPlayers() []Player {
	return slices.DeleteFunc(slices.Clone(a.Players), func(p Player) bool { return p.Gone })
}

// RemovePlayer takes a streaming password back.
func (a *Account) RemovePlayer(id string) bool {
	found, gone := false, 0
	for i := range a.Players {
		if a.Players[i].ID == id && !a.Players[i].Gone {
			a.Players[i].Gone, found = true, true
		}
		if a.Players[i].Gone {
			gone++
		}
	}
	a.Players = slices.DeleteFunc(a.Players, func(p Player) bool {
		if p.Gone && gone > maxGone { // the oldest go
			gone--
			return true
		}
		return false
	})
	return found
}
