// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package main

import (
	"os"
	"syscall"
)

// goOnAs puts the program file exe into the place of this process: the same
// process, the same terminal. It only comes back when that failed.
func goOnAs(exe string, args []string) error {
	return syscall.Exec(exe, append([]string{exe}, args...), os.Environ())
}

// moveShortcuts: on a Linux desktop the start menu is moveStartMenu's.
func moveShortcuts(_, _ string) error { return nil }
