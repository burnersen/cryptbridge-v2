// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

//go:build !windows

package main

import (
	"log/slog"
	"os/exec"
	"runtime"
)

// openBrowser opens url in the default browser (xdg-open on Linux, open on
// macOS). Without a desktop it fails quietly: the address is on screen.
func openBrowser(url string, logger *slog.Logger) {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	cmd := exec.Command(name, url)
	if err := cmd.Start(); err != nil {
		logger.Warn("open browser", "err", err)
		return
	}
	go cmd.Wait() // reap; the browser lives on its own
}
