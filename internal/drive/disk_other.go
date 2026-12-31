// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

//go:build !windows

package drive

import (
	"os"
	"strings"
)

// markedHidden: Linux hides by the name.
func markedHidden(e os.DirEntry) bool { return strings.HasPrefix(e.Name(), ".") }
