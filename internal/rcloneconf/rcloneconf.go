// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package rcloneconf is rclone's configuration of cloud connections
// ("remotes"), kept in memory and saved only inside the encrypted keyring.
// There is no rclone.conf on disk: tokens and passwords of the clouds are
// as safe as the keys of the vaults.
//
// rclone reads and writes its configuration through config.Storage. Store
// implements it; when rclone saves (after a login or when it refreshes a
// token), Store hands a copy of all sections to the save function, which
// writes the keyring.
package rcloneconf

import (
	"bufio"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/rclone/rclone/fs/config"
)

// Sections are remotes by name, each with its keys and values.
type Sections map[string]map[string]string

// Clone returns a deep copy.
func (s Sections) Clone() Sections {
	out := make(Sections, len(s))
	for name, kv := range s {
		c := make(map[string]string, len(kv))
		for k, v := range kv {
			c[k] = v
		}
		out[name] = c
	}
	return out
}

// Store implements rclone's config.Storage in memory.
type Store struct {
	mu       sync.RWMutex
	sections Sections
	save     func(Sections) error
}

var _ config.Storage = (*Store)(nil)

// New makes a store with the given sections. save is called with a copy
// whenever rclone saves; it may be nil (tests).
func New(sections Sections, save func(Sections) error) *Store {
	if sections == nil {
		sections = Sections{}
	}
	s := &Store{sections: sections.Clone(), save: save}
	ApplyFixed(s.sections)          // saved with rclone's next save
	forgetMegaPasswords(s.sections) // also
	return s
}

// ApplyFixed sets the fixed settings of the services (services.go) in
// every section, also in those made before a setting was fixed. It
// reports whether it changed anything.
func ApplyFixed(sections Sections) bool {
	changed := false
	for _, kv := range sections {
		for k, v := range ServiceOf(kv["type"]).fixed {
			if kv[k] != v {
				kv[k] = v
				changed = true
			}
		}
	}
	return changed
}

// Install makes s rclone's configuration for the whole process.
func Install(s *Store) { config.SetData(s) }

// Snapshot returns a copy of all sections.
func (s *Store) Snapshot() Sections {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sections.Clone()
}

// Replace puts new sections in place, for example after an import.
func (s *Store) Replace(sections Sections) {
	s.mu.Lock()
	s.sections = sections.Clone()
	s.mu.Unlock()
}

func (s *Store) GetSectionList() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.sections))
	for name := range s.sections {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func (s *Store) HasSection(section string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.sections[section]
	return ok
}

func (s *Store) DeleteSection(section string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sections, section)
}

func (s *Store) GetKeyList(section string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.sections[section]))
	for k := range s.sections[section] {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (s *Store) GetValue(section, key string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.sections[section][key]
	return v, ok
}

func (s *Store) SetValue(section, key, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sections[section] == nil {
		s.sections[section] = map[string]string{}
	}
	s.sections[section][key] = value
}

func (s *Store) DeleteKey(section, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sections[section][key]; !ok {
		return false
	}
	delete(s.sections[section], key)
	return true
}

// MoveSection puts the keys of section from in place of section to and
// removes from: a new sign-in made under a spare name takes the place of
// the old one in one step.
func (s *Store) MoveSection(from, to string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kv, ok := s.sections[from]
	if !ok {
		return
	}
	s.sections[to] = kv
	delete(s.sections, from)
}

// Load does nothing: the sections come from the keyring.
func (s *Store) Load() error { return nil }

// Save hands a copy to the save function (the keyring).
// A MEGA password still there is dropped once rclone kept a session.
func (s *Store) Save() error {
	s.mu.Lock()
	forgetMegaPasswords(s.sections)
	s.mu.Unlock()
	if s.save == nil {
		return nil
	}
	return s.save(s.Snapshot())
}

// Serialize writes the sections in the format of rclone.conf.
func (s *Store) Serialize() (string, error) {
	return Format(s.Snapshot()), nil
}

// Format writes sections in the format of rclone.conf, sorted.
func Format(sections Sections) string {
	var b strings.Builder
	names := make([]string, 0, len(sections))
	for name := range sections {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(&b, "[%s]\n", name)
		keys := make([]string, 0, len(sections[name]))
		for k := range sections[name] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "%s = %s\n", k, sections[name][k])
		}
		b.WriteString("\n")
	}
	return b.String()
}

// ErrEncryptedConfig: rclone.conf can be encrypted with a configuration
// password. Such a file is unreadable without it.
var ErrEncryptedConfig = errors.New("the rclone configuration is encrypted")

// Parse reads text in the format of rclone.conf.
func Parse(text string) (Sections, error) {
	out := Sections{}
	var current string
	sc := bufio.NewScanner(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024) // tokens can be long
	line := 0
	for sc.Scan() {
		line++
		l := strings.TrimSpace(sc.Text())
		switch {
		case l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, ";"):
			continue
		case strings.HasPrefix(l, "RCLONE_ENCRYPT_V0:"):
			return nil, ErrEncryptedConfig
		case strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]"):
			current = strings.TrimSpace(l[1 : len(l)-1])
			if current == "" {
				return nil, fmt.Errorf("line %d: a section without a name", line)
			}
			if out[current] == nil {
				out[current] = map[string]string{}
			}
		default:
			k, v, ok := strings.Cut(l, "=")
			if !ok || current == "" {
				return nil, fmt.Errorf("line %d: not key = value inside a [section]", line)
			}
			out[current][strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	for name, kv := range out {
		if kv["type"] == "" {
			return nil, fmt.Errorf("remote %q has no type", name)
		}
	}
	return out, nil
}

// Remote is what the page may know about a remote: never a token or
// password.
type Remote struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// List returns the remotes of the store that are not crypt vaults
// themselves (those become vaults of the program, see SplitCrypt).
func (s *Store) List() []Remote {
	snap := s.Snapshot()
	out := []Remote{}
	for name, kv := range snap {
		if kv["type"] == "crypt" {
			continue
		}
		out = append(out, Remote{Name: name, Type: kv["type"]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
