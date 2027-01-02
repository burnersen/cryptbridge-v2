// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package openwith puts "Open with CryptCentral" into the menu of the
// Windows Explorer, for files, folders and drives (0.70, the user's wish: a
// switch in the settings, off until the owner turns it on). Only keys of the
// user's own registry (HKCU), so no administrator is needed.
//
// The entry starts the program with -open=PATH: one that runs already gets
// a page that goes there, else it starts and its page does (serve.go,
// pageAt). -open=PATH is one argument, so a path is never taken for a flag
// or a command.
package openwith

import "strings"

// Flag is the argument the path comes with.
const Flag = "open"

// Entry is the entry of one program.
type Entry struct {
	Key  string // its name in the registry, the same in every version
	Text string // what the menu says
	Exe  string // absolute path of the program file
}

// Path is the path in the value of the flag. Windows hands over "D:\" with
// its last quotation mark, because \" is one to the rules of a command line.
func Path(value string) string { return strings.TrimSuffix(value, "\"") }

func (e Entry) command() string { return "\"" + e.Exe + "\" \"-" + Flag + "=%1\"" }

// Refresh rewrites an entry that points to another file (the program was
// moved); one that is off stays off.
func (e Entry) Refresh() error {
	on, command, err := e.state()
	if err != nil || !on || command == e.command() {
		return err
	}
	return e.Set(true)
}

// Enabled reports whether the entry is there, for whatever program file.
func (e Entry) Enabled() (bool, error) {
	on, _, err := e.state()
	return on, err
}
