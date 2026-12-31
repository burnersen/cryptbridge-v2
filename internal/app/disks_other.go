// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

//go:build !windows

package app

import (
	"os"
	"path/filepath"
)

// hiddenPlaces are what "This computer" never shows nor touches: the folder
// of the program (keyring, sign-ins, what the cache holds decrypted), the
// keys of the user, and what looks like files but is the running system.
func (a *App) hiddenPlaces() []string {
	out := []string{a.opt.DataDir, "/proc", "/sys", "/dev"}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, ".ssh"), filepath.Join(home, ".gnupg"))
	}
	return out
}
