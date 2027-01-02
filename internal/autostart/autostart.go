// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package autostart starts the program when the user logs in: on Windows
// with a value under HKCU\...\Run, on Linux with a .desktop file in
// ~/.config/autostart (XDG). Only the user's own settings are touched, never
// the whole computer, so no administrator is needed.
//
// The entry starts the program with -autostart: it then waits in the tray
// without opening the browser. When the program file moves (a portable
// copy, an update into another folder), Refresh points the entry at the
// new place.
package autostart

import (
	"os"
	"path/filepath"
)

// Flag is the argument the entry starts the program with.
const Flag = "-autostart"

// Entry is the autostart entry of one program.
type Entry struct {
	Name string // shown in the Windows task manager (Autostart) and as the file name on Linux
	Exe  string // absolute path of the program file
}

// Current returns the entry for the running program file.
func Current(name string) (Entry, error) {
	exe, err := os.Executable()
	if err != nil {
		return Entry{}, err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return Entry{Name: name, Exe: exe}, nil
}

// Refresh rewrites an enabled entry that points elsewhere; a disabled one
// stays disabled.
func (e Entry) Refresh() error {
	on, target, err := e.state()
	if err != nil || !on || target == e.Exe {
		return err
	}
	return e.Set(true)
}

// Enabled reports whether the entry exists, for whatever program path.
func (e Entry) Enabled() (bool, error) {
	on, _, err := e.state()
	return on, err
}
