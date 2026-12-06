// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

//go:build cmount

package mount

// rclone's WinFsp mount needs no cgo on Windows: cgofuse loads
// winfsp-x64.dll or winfsp-a64.dll when the drive is mounted.
import _ "github.com/rclone/rclone/cmd/cmount"
