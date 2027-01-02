// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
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
