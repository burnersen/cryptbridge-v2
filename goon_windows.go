// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/burnersen/CryptCentral/internal/oldname"
)

// goOnAs starts the program file exe with the arguments of this start; it
// waits until this process, which ends then, is gone.
func goOnAs(exe string, args []string) error {
	out := []string{afterUpdateFlag + "=" + strconv.Itoa(os.Getpid())}
	for _, a := range args {
		if !strings.HasPrefix(strings.TrimLeft(a, "-"), "after-update") {
			out = append(out, a)
		}
	}
	cmd := exec.Command(exe, out...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// moveShortcuts points the shortcuts of this user (desktop, start menu, task
// bar) from the program file of before to the one of today. Windows would
// look for a renamed file itself, but not find this one: the update had put
// it in the place of another.
func moveShortcuts(from, to string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", shortcutScript)
	cmd.Env = append(os.Environ(), "CC_FROM="+from, "CC_TO="+to, "CC_OLD_NAME="+oldname.Name, "CC_NAME="+appName)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

// A shortcut one named oneself keeps its name; one with the old name in it
// gets the one of today, unless there is such a file already.
const shortcutScript = `$ErrorActionPreference = 'Stop'
$shell = New-Object -ComObject WScript.Shell
$places = @([Environment]::GetFolderPath('Desktop'), [Environment]::GetFolderPath('Programs'),
  (Join-Path ([Environment]::GetFolderPath('ApplicationData')) 'Microsoft\Internet Explorer\Quick Launch'))
$failed = 0
foreach ($place in $places) {
  if (-not $place -or -not (Test-Path -LiteralPath $place)) { continue }
  foreach ($file in Get-ChildItem -LiteralPath $place -Filter *.lnk -Recurse -File -ErrorAction SilentlyContinue) {
    try {
      $link = $shell.CreateShortcut($file.FullName)
      if ($link.TargetPath -ne $env:CC_FROM) { continue }
      $link.TargetPath = $env:CC_TO
      if ($link.IconLocation -like ($env:CC_FROM + ',*')) { $link.IconLocation = $env:CC_TO + ',0' }
      $link.Save()
      $name = $file.Name -replace [regex]::Escape($env:CC_OLD_NAME), $env:CC_NAME
      if ($name -ne $file.Name -and -not (Test-Path -LiteralPath (Join-Path $file.DirectoryName $name))) {
        Rename-Item -LiteralPath $file.FullName -NewName $name
      }
    } catch { $failed = 1 }
  }
}
exit $failed
`
