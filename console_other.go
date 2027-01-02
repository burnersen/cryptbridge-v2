// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package main

import (
	"io"
	"os"
	"time"
)

// Outside Windows output goes to the terminal; a program started from the
// desktop menu or at log-in writes its errors into the log file only.
func prepareConsole() (stdout, stderr io.Writer, noConsole bool) {
	return os.Stdout, os.Stderr, false
}

func showErrorWindow(title, text string) {}

// Outside Windows a program is started from a terminal that stays open.
func launchedByDoubleClick() bool { return false }

func waitForEnter(io.Reader, io.Writer, time.Duration) {}

func enableColorConsole() bool { return true }
