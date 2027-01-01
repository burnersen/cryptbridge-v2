// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package main

// The program's side of the update on the page (internal/update, kit S13):
// which file runs, how it is started anew, and the wait of the new process
// for the old one.

import (
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/openwith"
	"github.com/burnersen/cryptbridge-v2/internal/update"
)

const afterUpdateFlag = "-after-update"

// ownFile is the file of the running program; "" when it cannot be found
// (the page then offers no update).
func ownFile(logger *slog.Logger) string {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		logger.Warn("own file not found: no update from the page", "err", err)
		return ""
	}
	return exe
}

// restartArgs are the arguments of the start after an update: the ones of
// this start, the wait for this process, and no second page in the browser
// (the open one goes on).
func restartArgs(args []string, pid int) []string {
	out := []string{afterUpdateFlag + "=" + strconv.Itoa(pid), "-no-browser"}
	for _, a := range args {
		name := strings.TrimLeft(a, "-")
		if strings.HasPrefix(name, "after-update") || name == "no-browser" || strings.HasPrefix(name, openwith.Flag+"=") {
			continue
		}
		out = append(out, a)
	}
	return out
}

// restartSelf starts the file that is in the program's place now, directly
// (never through cmd.exe, which opens a console window). exe is the path
// from the start of this process, not os.Executable of now: after the swap
// Linux follows the running file to its new name, the backup. The caller
// ends this process then; the new one waits for that.
func restartSelf(exe string) error {
	cmd := exec.Command(exe, restartArgs(os.Args[1:], os.Getpid())...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// waitForOld waits for the process this one replaces: it still holds the
// port and the drives. If it stays, the start goes on and says so itself
// ("the program runs already").
func waitForOld(pid int, logger *slog.Logger) {
	if pid <= 0 {
		return
	}
	if err := update.WaitForExit(pid, 2*time.Minute); err != nil {
		logger.Warn("start after an update", "err", err)
	}
}
