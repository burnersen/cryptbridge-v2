// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"log/slog"
	"os/exec"
	"syscall"
)

// openBrowser opens url in the default browser, through the shell's URL
// handler without cmd.exe (kit S7: no shell with composed text).
func openBrowser(url string, logger *slog.Logger) {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		logger.Warn("open browser", "err", err)
		return
	}
	go cmd.Wait() // reap; the browser lives on its own
}
