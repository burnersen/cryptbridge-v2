// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package firewall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func hide(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }

// Check reads the rules of the program file exe and the networks.
// Reading needs no administrator.
func Check(ctx context.Context, exe string, port int) (Status, error) {
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", checkScript(exe))
	hide(cmd)
	out, err := cmd.Output()
	if err != nil {
		return Status{Supported: true}, fmt.Errorf("reading the firewall: %w", err)
	}
	return parse(string(out), port), nil
}

// Allow makes the rule for port. Windows asks the user first (UAC); a no
// gives ErrDeclined.
func Allow(ctx context.Context, exe string, port int) error {
	dir, err := os.MkdirTemp("", "cryptcentral-firewall-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "allow.ps1")
	if err := os.WriteFile(script, []byte(allowScript(exe, port)), 0o600); err != nil {
		return err
	}
	// Start-Process fails when the user says no (exit 2 here); -PassThru
	// gives the exit code of the elevated script.
	outer := `try { $p = Start-Process -FilePath powershell.exe -Verb RunAs -Wait -PassThru -WindowStyle Hidden -ErrorAction Stop ` +
		`-ArgumentList '-NoProfile','-NonInteractive','-ExecutionPolicy','Bypass','-File',` + quote(`"`+script+`"`) + ` } catch { exit 2 }
exit $p.ExitCode`
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", outer)
	hide(cmd)
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee) && ee.ExitCode() == 2:
		return ErrDeclined
	case err != nil:
		return fmt.Errorf("changing the firewall: %w: %s", err, out)
	}
	return nil
}
