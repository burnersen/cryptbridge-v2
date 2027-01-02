// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package tray

import (
	_ "embed"

	"golang.org/x/sys/windows"
)

//go:embed icon.ico
var icon []byte

func desktopSession() bool { return true }

// German reports whether Windows shows its menus in German.
func German() bool {
	lang := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")
	id, _, _ := lang.Call()
	return id&0x3ff == 0x07 // LANG_GERMAN, any country
}
