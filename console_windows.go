// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32                  = syscall.NewLazyDLL("kernel32.dll")
	user32                    = syscall.NewLazyDLL("user32.dll")
	procAttachConsole         = kernel32.NewProc("AttachConsole")
	procGetConsoleWindow      = kernel32.NewProc("GetConsoleWindow")
	procMessageBox            = user32.NewProc("MessageBoxW")
	procGetConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
	procGetConsoleMode        = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode        = kernel32.NewProc("SetConsoleMode")
)

// prepareConsole finds where output goes. The release is a Windows program
// without a console window (-H windowsgui): started from a terminal it
// writes into that terminal; started by double-click or at log-in there
// is no console, and errors are shown in a message window instead.
// A build without -H windowsgui (go build) has its own console as before.
func prepareConsole() (stdout, stderr io.Writer, noConsole bool) {
	if w, _, _ := procGetConsoleWindow.Call(); w != 0 {
		return os.Stdout, os.Stderr, false
	}
	// Started by a program that reads the output through a pipe (the update
	// starts the new file once with -version and reads what it says): the
	// pipe is there although no console is.
	if st, err := os.Stdout.Stat(); err == nil && st.Mode()&os.ModeNamedPipe != 0 {
		return os.Stdout, os.Stderr, false
	}
	const attachParentProcess = ^uintptr(0) // (DWORD)-1
	if r, _, _ := procAttachConsole.Call(attachParentProcess); r != 0 {
		if con, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stdout, os.Stderr = con, con
			return con, con, false
		}
	}
	return io.Discard, io.Discard, true
}

// showErrorWindow shows text in a message window with an error sign.
func showErrorWindow(title, text string) {
	if text == "" {
		text = "Something went wrong. The log file has the details."
	}
	t, err1 := syscall.UTF16PtrFromString(text)
	c, err2 := syscall.UTF16PtrFromString(title)
	if err1 != nil || err2 != nil {
		return
	}
	const mbIconError = 0x10
	procMessageBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), mbIconError)
}

// launchedByDoubleClick: the console belongs to this process alone, so it was
// opened for it (Explorer, drag and drop) and closes when the program ends.
func launchedByDoubleClick() bool {
	var pids [4]uint32
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return n == 1
}

func waitForEnter(in io.Reader, out io.Writer, limit time.Duration) {
	fmt.Fprint(out, "\nPress Enter to close this window (closes by itself in one minute)...")
	done := make(chan struct{})
	go func() {
		bufio.NewReader(in).ReadString('\n') // any input or end of input ends the wait
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
	}
}

// enableColorConsole switches on ANSI colours in the classic Windows console.
// Windows Terminal has them on already; if switching fails, no colours.
func enableColorConsole() bool {
	const enableVirtualTerminalProcessing = 0x0004
	h := syscall.Handle(os.Stdout.Fd())
	var mode uint32
	if r, _, _ := procGetConsoleMode.Call(uintptr(h), uintptr(unsafe.Pointer(&mode))); r == 0 {
		return false
	}
	r, _, _ := procSetConsoleMode.Call(uintptr(h), uintptr(mode|enableVirtualTerminalProcessing))
	return r != 0
}
