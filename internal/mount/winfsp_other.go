// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

//go:build !windows

package mount

import "errors"

// WinFspInstalled: WinFsp is for Windows only.
func WinFspInstalled() (string, bool) { return "", false }

// InstallWinFsp: WinFsp is for Windows only.
func InstallWinFsp(path string) (bool, error) {
	return false, errors.New("WinFsp is for Windows only")
}
