// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package mount

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// WinFspInstalled finds WinFsp through its registry key, and checks that
// its library for this processor is there.
func WinFspInstalled() (string, bool) {
	dll := "winfsp-x64.dll"
	if isARM64 {
		dll = "winfsp-a64.dll"
	}
	for _, keyPath := range []string{`SOFTWARE\WOW6432Node\WinFsp`, `SOFTWARE\WinFsp`} {
		key, err := registry.OpenKey(registry.LOCAL_MACHINE, keyPath, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		dir, _, err := key.GetStringValue("InstallDir")
		key.Close()
		if err != nil || dir == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "bin", dll)); err == nil {
			return dir, true
		}
	}
	return "", false
}

// Exit codes of msiexec.
const (
	msiUserCancelled  = 1602
	msiRebootRequired = 3010
)

// InstallWinFsp starts the installer at path, checked again right before,
// and waits for it. Windows asks the user for permission.
func InstallWinFsp(path string) (restart bool, err error) {
	if sum, err := fileSHA256(path); err != nil || sum != winFspSHA256 {
		return false, errors.New("the WinFsp installer is not the one the program downloaded")
	}
	system, err := windows.GetSystemDirectory() // not the PATH, which others can change
	if err != nil {
		return false, err
	}
	err = exec.Command(filepath.Join(system, "msiexec.exe"), "/i", path).Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return false, nil
	case errors.As(err, &exit) && exit.ExitCode() == msiRebootRequired:
		return true, nil
	case errors.As(err, &exit) && exit.ExitCode() == msiUserCancelled:
		return false, ErrWinFspCancelled
	case errors.As(err, &exit):
		return false, fmt.Errorf("the WinFsp installer ended with code %d", exit.ExitCode())
	}
	return false, err
}
