// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

// Package reveal hands a file of this computer to its desktop (0.67): shown
// in the file manager, or opened with another program. The page calls it
// only for the owner in front of the computer (internal/server/local.go).
package reveal

import "errors"

// ErrNotSafe: opening this file would start it as a program.
var ErrNotSafe = errors.New("this kind of file is started, not opened")
