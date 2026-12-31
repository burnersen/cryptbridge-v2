// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package drive

import (
	"os"
	"syscall"
)

// markedHidden are the names in the folder dir Windows marks as hidden. The
// marks come with the listing: no file is asked for its own.
func markedHidden(dir string) map[string]bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := map[string]bool{}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		if a, ok := info.Sys().(*syscall.Win32FileAttributeData); ok && a.FileAttributes&syscall.FILE_ATTRIBUTE_HIDDEN != 0 {
			out[e.Name()] = true
		}
	}
	return out
}
