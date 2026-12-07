//go:build !windows

// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package ffmpeg

import (
	"os/exec"
	"syscall"
)

func childPrepare(*exec.Cmd, bool) {}

// childStarted gives the child the lowest priority if asked (nice 19).
func childStarted(cmd *exec.Cmd, idle bool) {
	if idle {
		_ = syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, 19) // ignore: then it runs at normal priority
	}
}
