// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

//go:build !windows && !linux

package folderid

import (
	"fmt"
	"os"
)

// Elsewhere only whether the folder is there.
func of(path string) (ID, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return ID{}, err
	}
	if !fi.IsDir() {
		return ID{}, fmt.Errorf("%s is a file, not a folder", path)
	}
	return ID{}, nil
}
