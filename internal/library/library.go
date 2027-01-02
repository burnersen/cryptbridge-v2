// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package library remembers where films and music stopped, for "continue
// watching". The list holds file names, which can be as private as the
// files themselves, so it is stored encrypted with a key of the keyring.
package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/burnersen/CryptCentral/internal/atomicfile"
)

const (
	// SeenShare: past 90 % a film counts as seen and leaves "continue
	// watching" (the credits are rarely watched). Same as vault-player.
	SeenShare = 0.9
	// minPosition: a film stopped in its first 10 seconds was only looked
	// into, not started.
	minPosition = 10.0
	// maxItems keeps the file small; the oldest positions go first.
	maxItems = 2000
	label    = "library"
)

// Item is the position in one file.
type Item struct {
	Vault    string    `json:"vault"`
	Path     string    `json:"path"`
	Position float64   `json:"position"` // seconds
	Duration float64   `json:"duration"` // seconds, 0 if unknown
	Seen     bool      `json:"seen"`
	Hidden   bool      `json:"hidden"` // taken out of "continue watching" by the user
	Updated  time.Time `json:"updated"`
}

// Started reports whether the file was watched beyond a look into it:
// the list of a folder marks it (0.29.14).
func (it Item) Started() bool { return it.Seen || it.Position >= minPosition }

// Sealer encrypts and decrypts the file (the keyring).
type Sealer interface {
	Seal(label string, plain []byte) ([]byte, error)
	Unseal(label string, data []byte) ([]byte, error)
}

// Library is the list of positions.
//
// mu guards the list in memory only. Writing the file (encrypt, fsync)
// can take seconds on a busy disk, for example while a film fills the
// cache, so it happens under wmu, outside mu: opening a film reads a
// position and must never wait for the disk.
type Library struct {
	mu     sync.Mutex
	path   string
	sealer Sealer
	items  map[string]Item
	gen    uint64 // changes of the list, under mu

	wmu   sync.Mutex
	saved uint64 // the gen last written, under wmu
}

func key(vault, path string) string { return vault + "\x00" + path }

// Load reads the list; a missing file is an empty list. A file that does
// not open (made with another master password) is set aside, never lost.
func Load(path string, sealer Sealer) (*Library, error) {
	l := &Library{path: path, sealer: sealer, items: map[string]Item{}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the list of positions: %w", err)
	}
	plain, err := sealer.Unseal(label, raw)
	if err != nil {
		aside := path + ".unreadable-" + time.Now().Format("20060102-150405")
		if err := os.Rename(path, aside); err != nil {
			return nil, fmt.Errorf("set the unreadable list of positions aside: %w", err)
		}
		return l, nil
	}
	var items []Item
	if err := json.Unmarshal(plain, &items); err != nil {
		return nil, fmt.Errorf("the list of positions is damaged: %w", err)
	}
	for _, it := range items {
		l.items[key(it.Vault, it.Path)] = it
	}
	return l, nil
}

// Set stores a position and saves the list.
func (l *Library) Set(vault, path string, position, duration float64, now time.Time) error {
	l.mu.Lock()
	it := Item{Vault: vault, Path: path, Position: position, Duration: duration, Updated: now}
	it.Seen = duration > 0 && position >= SeenShare*duration
	l.items[key(vault, path)] = it
	l.gen++
	l.mu.Unlock()
	return l.persist()
}

// Get returns the position of a file.
func (l *Library) Get(vault, path string) (Item, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	it, ok := l.items[key(vault, path)]
	return it, ok
}

// Hide takes a file out of "continue watching"; its position stays.
func (l *Library) Hide(vault, path string) error {
	l.mu.Lock()
	it, ok := l.items[key(vault, path)]
	if !ok {
		l.mu.Unlock()
		return nil
	}
	it.Hidden = true
	l.items[key(vault, path)] = it
	l.gen++
	l.mu.Unlock()
	return l.persist()
}

// HideAll empties "continue watching" (0.29.14); every position stays,
// so a film started again goes on where it stopped and the list shows the
// files started from now on.
func (l *Library) HideAll() error {
	l.mu.Lock()
	for k, it := range l.items {
		if !it.Hidden {
			it.Hidden = true
			l.items[k] = it
		}
	}
	l.gen++
	l.mu.Unlock()
	return l.persist()
}

// Moved carries the positions of a file, or of all files in a folder, to
// their new place (after a rename or a move).
func (l *Library) Moved(fromVault, from, toVault, to string) error {
	l.mu.Lock()
	changed := false
	for k, it := range l.items {
		if it.Vault != fromVault {
			continue
		}
		var rest string
		switch {
		case it.Path == from:
		case strings.HasPrefix(it.Path, from+"/"):
			rest = it.Path[len(from):]
		default:
			continue
		}
		delete(l.items, k)
		it.Vault, it.Path = toVault, to+rest
		l.items[key(it.Vault, it.Path)] = it
		changed = true
	}
	if changed {
		l.gen++
	}
	l.mu.Unlock()
	if !changed {
		return nil
	}
	return l.persist()
}

// ForgetVault removes all positions of a vault (when it is removed).
func (l *Library) ForgetVault(vault string) error {
	l.mu.Lock()
	for k, it := range l.items {
		if it.Vault == vault {
			delete(l.items, k)
		}
	}
	l.gen++
	l.mu.Unlock()
	return l.persist()
}

// Continue returns the files started and not finished, newest first.
func (l *Library) Continue(limit int) []Item {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Item
	for _, it := range l.items {
		if !it.Seen && !it.Hidden && it.Position >= minPosition {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// persist writes the list encrypted, outside mu. Changes that came while
// another write ran are written once by the next one; a caller whose
// change is already on disk returns at once.
func (l *Library) persist() error {
	l.wmu.Lock()
	defer l.wmu.Unlock()
	plain, gen, err := l.snapshot()
	if err != nil || gen <= l.saved {
		return err
	}
	sealed, err := l.sealer.Seal(label, plain)
	if err != nil {
		return err
	}
	if err := atomicfile.Write(l.path, sealed, 0o600); err != nil {
		return err
	}
	l.saved = gen
	return nil
}

// snapshot returns the list as JSON with its gen, dropping the oldest
// entries beyond maxItems.
func (l *Library) snapshot() ([]byte, uint64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	items := make([]Item, 0, len(l.items))
	for _, it := range l.items {
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Updated.After(items[j].Updated) })
	if len(items) > maxItems {
		for _, it := range items[maxItems:] {
			delete(l.items, key(it.Vault, it.Path))
		}
		items = items[:maxItems]
	}
	plain, err := json.Marshal(items)
	return plain, l.gen, err
}
