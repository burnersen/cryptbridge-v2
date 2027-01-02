//go:build !windows

// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"os/exec"
	"syscall"
)

// childPrepare gives a child with children of its own a process group.
func childPrepare(cmd *exec.Cmd, opt childOptions) {
	if opt.Group {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
}

// childStarted gives the child the lowest priority if asked (nice 19).
// kill ends it for good, with the group it leads: a FFmpeg started by a
// killed yt-dlp would record a live stream for ever.
func childStarted(cmd *exec.Cmd, opt childOptions) (kill, cleanup func()) {
	if opt.Idle {
		_ = syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, 19) // ignore: then it runs at normal priority
	}
	return func() {
		if opt.Group {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // ignore: it may have ended a moment ago
		}
		_ = cmd.Process.Kill() // ignore: same
	}, func() {}
}
