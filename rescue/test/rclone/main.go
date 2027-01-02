// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// A small rclone for the tests of the rescue file: the real rclone code of
// exactly the version the program is built with (go.mod), with only what
// the tests use: the commands obscure and copy, local folders and crypt.
//
//	go build -o /tmp/rclone-mini ./rescue/test/rclone
//	CRYPTCENTRAL_TEST_RCLONE=/tmp/rclone-mini node --test rescue/test/crypt.test.mjs
package main

import (
	_ "github.com/rclone/rclone/backend/crypt"
	_ "github.com/rclone/rclone/backend/local"
	"github.com/rclone/rclone/cmd"
	_ "github.com/rclone/rclone/cmd/copy"
	_ "github.com/rclone/rclone/cmd/obscure"
)

func main() { cmd.Main() }
