// CryptCentral (https://github.com/burnersen/CryptCentral)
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
