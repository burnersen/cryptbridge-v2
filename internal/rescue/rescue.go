// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

// Package rescue carries CryptBridge-Rescue.html: one file that opens a
// vault in any web browser, without this program and without rclone. With
// it and the emergency sheet, a user gets back to the files even if
// CryptBridge-v2 is gone one day. It is the rescue file of the first
// CryptBridge: the vaults are the same.
//
// The file is built from the folder "rescue" of the repository
// (node rescue/build.mjs) and kept here ready-made, so that the Go build
// needs no other tool. A check in CI makes sure it matches its sources.
package rescue

import _ "embed"

// FileName is the name the rescue file is saved under.
const FileName = "CryptBridge-Rescue.html"

//go:embed CryptBridge-Rescue.html
var page []byte

// Page returns the rescue file.
func Page() []byte { return page }
