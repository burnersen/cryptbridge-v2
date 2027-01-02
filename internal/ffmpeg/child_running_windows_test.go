// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import "syscall"

// running says whether a process still works.
func running(pid int) bool {
	const synchronize = 0x00100000
	p, err := syscall.OpenProcess(synchronize, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(p) // ignore: closing a handle after use
	r, err := syscall.WaitForSingleObject(p, 0)
	return err == nil && r == syscall.WAIT_TIMEOUT
}
