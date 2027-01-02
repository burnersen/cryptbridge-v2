// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package oldname is the one place that knows what the program was called
// before 1.0.0: CryptBridge-v2. Everything a version before 1.0.0 left
// behind is read under its old name and kept under the new one from then
// on: folders and settings (move.go), the sealed files of the program
// (package keyring), the check file of a vault (package vault), the cookies
// of a browser (package server) and what the page keeps there (look.js). On
// a server linux/setup.sh moves the rest.
//
// Nothing new is ever written under these names. Once nobody updates from a
// version before 1.0.0 any more, this package can go with everything that
// uses it.
package oldname

const (
	// Name was the name people read, ID the one of files and commands.
	Name = "CryptBridge-v2"
	ID   = "cryptbridge-v2"

	// Env named the folder of a portable copy, as CRYPTCENTRAL_HOME does.
	Env = "CRYPTBRIDGE_V2_HOME"

	// Key stood in front of the label when the key of a sealed file was
	// worked out from the one of the keyring.
	Key = ID + "/"

	// Export is how an export file named its format.
	Export = ID + "-export"

	// CheckFile is the check file of a vault, as the first CryptBridge
	// made it too.
	CheckFile = ".cryptbridge-vault"

	// Cookie was in front of the names of all cookies.
	Cookie = "cb2_"

	// DesktopMark is the mark of the entry in the start menu of a Linux
	// desktop that the program installed itself.
	DesktopMark = "X-CryptBridge-v2-Installed=true"
)
