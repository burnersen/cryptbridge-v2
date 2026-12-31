// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package app

import (
	"os"
	"path/filepath"
)

// hiddenPlaces are what "This computer" never shows nor touches: the folder
// of the program (keyring, sign-ins, what the cache holds decrypted) and
// the keys of the user.
func (a *App) hiddenPlaces() []string {
	out := []string{a.opt.DataDir}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, ".ssh"), filepath.Join(home, ".gnupg"))
	}
	return out
}
