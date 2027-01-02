// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import "os/exec"

// detach: Windows has no installation by command (the commands are Linux
// only); a started program runs on by itself there.
func detach(*exec.Cmd) {}
