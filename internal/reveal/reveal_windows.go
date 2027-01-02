// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package reveal

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// Asks: Windows lets one choose the program.
const Asks = true

// Available: there is always a desktop.
func Available() bool { return true }

// Show opens the Explorer with the file or folder marked.
func Show(path string) error {
	args, err := showLine(path)
	if err != nil {
		return err
	}
	return start(filepath.Join(windowsDir(), "explorer.exe"), args)
}

// showLine: the Explorer reads its line itself, the quotes belong around
// the path alone (/select,"C:\a b"), which exec's own quoting cannot do.
func showLine(path string) (string, error) {
	if err := check(path); err != nil {
		return "", err
	}
	if clean := filepath.Clean(path); strings.HasSuffix(clean, `\`) { // a whole drive has nothing around it
		return `"` + clean + `\"`, nil
	}
	return `/select,"` + filepath.Clean(path) + `"`, nil
}

// OpenWith shows the window of Windows in which one chooses the program. It
// takes the rest of the line as the path, without quotes.
func OpenWith(path string) error {
	if err := check(path); err != nil {
		return err
	}
	return start(filepath.Join(windowsDir(), "System32", "rundll32.exe"), "shell32.dll,OpenAs_RunDLL "+filepath.Clean(path))
}

// check: no name of Windows holds a quote; one that does would end ours.
func check(path string) error {
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\"\x00\r\n") {
		return errors.New("not a path of this computer")
	}
	return nil
}

func windowsDir() string {
	if dir, err := windows.GetSystemWindowsDirectory(); err == nil {
		return dir
	}
	return `C:\Windows`
}

func start(exe, line string) error {
	cmd := exec.Command(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + exe + `" ` + line}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // ignore: the Explorer answers 1 also when all went well
	return nil
}
