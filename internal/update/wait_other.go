// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package update

import (
	"errors"
	"fmt"
	"syscall"
	"time"
)

// WaitForExit waits until the process pid has ended, at most timeout.
func WaitForExit(pid int, timeout time.Duration) error {
	end := time.Now().Add(timeout)
	for {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("the old version (process %d) still runs after %s", pid, timeout)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
