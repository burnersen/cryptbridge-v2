// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package control

import (
	"io/fs"
	"os"
)

// removeStale removes what is at socket if it is a socket: a crash leaves
// it behind, and a new listener cannot use the path then. Anything else
// there (a file of the user) stays and makes Listen fail.
func removeStale(socket string) {
	if fi, err := os.Lstat(socket); err == nil && fi.Mode().Type() == fs.ModeSocket {
		_ = os.Remove(socket) // ignore: Listen reports it if it is still there
	}
}

func chmod(path string, mode fs.FileMode) error { return os.Chmod(path, mode) }
