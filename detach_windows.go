// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package main

import "os/exec"

// detach: Windows has no installation by command (the commands are Linux
// only); a started program runs on by itself there.
func detach(*exec.Cmd) {}
