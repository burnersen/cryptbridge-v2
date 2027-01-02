// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package mount

import "errors"

// WinFspInstalled: WinFsp is for Windows only.
func WinFspInstalled() (string, bool) { return "", false }

// InstallWinFsp: WinFsp is for Windows only.
func InstallWinFsp(path string) (bool, error) {
	return false, errors.New("WinFsp is for Windows only")
}
