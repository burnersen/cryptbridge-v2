// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package access holds the accounts of people who use the page from other
// devices, and what each of them may see, as vault-player has it:
// administrators see everything and may change files, users only watch
// what is ticked for them. Ticks are rules on folders and files of a
// vault: the nearest rule above a path decides, without one it is hidden.
// So a ticked folder brings everything in it along, also what comes later,
// and single subfolders or films can be left out again.
package access

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Account is one person who signs in from another device.
type Account struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Hash    string `json:"hash"` // argon2id of the password, never sent to the page
	Admin   bool   `json:"admin"`
	Rules   []Rule `json:"rules,omitempty"`
	Created int64  `json:"created"`
	// Step is the second step of the sign-in, Must the owner's wish that
	// the account has one: until it is set up the account gets nothing else.
	Step SecondStep `json:"step,omitzero"`
	Must bool       `json:"must,omitempty"`
	// Players are the streaming passwords (player.go).
	Players []Player `json:"players,omitempty"`
	// Passkeys sign in without the password (passkey.go). Cut counts the
	// ones taken back: then every session ends (Stamp).
	Passkeys []Passkey `json:"passkeys,omitempty"`
	Cut      int       `json:"cut,omitempty"`
}

// Clone returns a deep copy.
func (a Account) Clone() Account {
	a.Rules, a.Players, a.Step = slices.Clone(a.Rules), slices.Clone(a.Players), a.Step.Clone()
	a.Passkeys = ClonePasskeys(a.Passkeys)
	return a
}

// NeedsStep reports whether the password alone is not enough.
func (a Account) NeedsStep() bool { return a.Must || a.Step.On() }

// Stamp changes when the password or the second step does: every session
// from before ends.
func (a Account) Stamp() string {
	return a.Hash + "|" + a.Step.Secret + "|" + strconv.Itoa(a.Cut)
}

// Rule ticks (Allow) or leaves out a folder or file of a vault. Path is
// relative to the top of the vault, "" for the whole vault.
type Rule struct {
	Vault string `json:"vault"`
	Path  string `json:"path"`
	Allow bool   `json:"allow"`
}

// Limits of names and passwords.
const (
	MaxName     = 40
	MinPassword = 8
	maxPassword = 1024
)

// Why a name or password is refused; the caller turns them into words.
var (
	ErrName     = errors.New("the name is empty, too long or has characters that are not allowed")
	ErrPassword = errors.New("the password is too short or too long")
)

// CleanName checks the name of an account: 1 to 40 characters, no control
// characters, spaces around removed.
func CleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxName || strings.ContainsFunc(name, unicode.IsControl) ||
		strings.ContainsAny(name, "<>/\\") {
		return "", ErrName
	}
	return name, nil
}

// The cost of a password hash: argon2id as OWASP recommends it for logins
// (19 MiB, 2 passes), cheap enough for a small server, slow for guessing.
const (
	hashTime    = 2
	hashMemory  = 19 * 1024
	hashThreads = 1
	hashLen     = 32
	saltLen     = 16
)

// HashPassword returns the stored form of a password.
func HashPassword(pw string) (string, error) {
	if utf8.RuneCountInString(pw) < MinPassword || len(pw) > maxPassword {
		return "", ErrPassword
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	sum := argon2.IDKey([]byte(pw), salt, hashTime, hashMemory, hashThreads, hashLen)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("argon2id$%d$%d$%d$%s$%s", hashTime, hashMemory, hashThreads, enc.EncodeToString(salt), enc.EncodeToString(sum)), nil
}

// CheckPassword reports whether pw fits the stored hash.
func CheckPassword(hash, pw string) bool {
	var t, m uint32
	var p uint8
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[0] != "argon2id" {
		return false
	}
	if _, err := fmt.Sscanf(parts[1]+" "+parts[2]+" "+parts[3], "%d %d %d", &t, &m, &p); err != nil || t == 0 || t > 10 || m > 1<<20 || p == 0 {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err1 := enc.DecodeString(parts[4])
	want, err2 := enc.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 || len(pw) > maxPassword {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash is checked against when a name is unknown, so a wrong name
// takes as long as a wrong password.
var dummyHash, _ = HashPassword("not a password of anyone")

// Find returns the account of name (case-insensitive) if pw fits.
func Find(accounts []Account, name, pw string) (Account, bool) {
	if a, ok := ByName(accounts, name); ok {
		return a, CheckPassword(a.Hash, pw)
	}
	CheckPassword(dummyHash, pw)
	return Account{}, false
}

// ByName returns the account of name (case-insensitive).
func ByName(accounts []Account, name string) (Account, bool) {
	name = strings.TrimSpace(name)
	for _, a := range accounts {
		if strings.EqualFold(a.Name, name) {
			return a, true
		}
	}
	return Account{}, false
}

// Clean makes a path of a vault comparable: no leading or trailing
// slash, no dots, "" for the top.
func Clean(p string) string {
	p = path.Clean("/" + strings.ReplaceAll(p, "\\", "/"))
	return strings.TrimPrefix(p, "/")
}

// under reports whether p is base or lies in it.
func under(p, base string) bool {
	return base == "" || p == base || strings.HasPrefix(p, base+"/")
}

// Allowed reports whether the account may see the file or folder p of the
// vault: administrators everything, users what the nearest rule above
// allows.
func (a Account) Allowed(vault, p string) bool {
	if a.Admin {
		return true
	}
	p = Clean(p)
	best, allow := -1, false
	for _, r := range a.Rules {
		if r.Vault != vault || !under(p, r.Path) {
			continue
		}
		if l := len(r.Path); l > best {
			best, allow = l, r.Allow
		}
	}
	return allow
}

// Reachable reports whether the account may go into folder p to reach
// something ticked inside it, although p itself is not ticked.
func (a Account) Reachable(vault, p string) bool {
	if a.Allowed(vault, p) {
		return true
	}
	p = Clean(p)
	for _, r := range a.Rules {
		if r.Vault == vault && r.Allow && r.Path != p && under(r.Path, p) && a.Allowed(vault, r.Path) {
			return true
		}
	}
	return false
}

// SeesVault reports whether anything of the vault is open to the account.
func (a Account) SeesVault(vault string) bool { return a.Reachable(vault, "") }

// State is what the page shows at a folder or file in the list of ticks.
type State string

// The states of a folder or file for an account.
const (
	Shared State = "shared" // ticked, everything in it too
	Partly State = "partly" // something inside is ticked or left out
	Hidden State = "hidden"
)

// StateOf tells how much of p the account sees.
func (a Account) StateOf(vault, p string) State {
	p = Clean(p)
	allowed := a.Allowed(vault, p)
	for _, r := range a.Rules {
		if r.Vault == vault && r.Path != p && under(r.Path, p) && r.Allow != allowed {
			return Partly
		}
	}
	if allowed {
		return Shared
	}
	return Hidden
}

// Set ticks or unticks p for the account. Rules below p are dropped, so p
// decides for everything in it; a rule that changes nothing is not kept.
func (a *Account) Set(vault, p string, allow bool) {
	p = Clean(p)
	kept := a.Rules[:0]
	for _, r := range a.Rules {
		if r.Vault == vault && under(r.Path, p) {
			continue
		}
		kept = append(kept, r)
	}
	a.Rules = kept
	if a.Allowed(vault, p) != allow {
		a.Rules = append(a.Rules, Rule{Vault: vault, Path: p, Allow: allow})
	}
	sort.Slice(a.Rules, func(i, j int) bool {
		if a.Rules[i].Vault != a.Rules[j].Vault {
			return a.Rules[i].Vault < a.Rules[j].Vault
		}
		return a.Rules[i].Path < a.Rules[j].Path
	})
}

// Moved carries the rules of a moved or renamed folder or file along, so
// renaming keeps the ticks. It reports whether a rule changed.
func (a *Account) Moved(fromVault, from, toVault, to string) bool {
	from, to = Clean(from), Clean(to)
	changed := false
	for i, r := range a.Rules {
		if r.Vault != fromVault || from == "" || !under(r.Path, from) {
			continue
		}
		a.Rules[i].Vault = toVault
		a.Rules[i].Path = Clean(to + strings.TrimPrefix(r.Path, from))
		changed = true
	}
	return changed
}

// ForgetVault drops the rules of a vault that was removed.
func (a *Account) ForgetVault(vault string) {
	kept := a.Rules[:0]
	for _, r := range a.Rules {
		if r.Vault != vault {
			kept = append(kept, r)
		}
	}
	a.Rules = kept
}
