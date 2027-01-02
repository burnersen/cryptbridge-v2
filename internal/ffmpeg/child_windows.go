//go:build windows

// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"os/exec"
	"sync"
	"syscall"
	"unsafe"
)

const (
	chCreateNoWindow    = 0x08000000
	chIdlePriorityClass = 0x00000040

	chJobExtendedLimitInformation = 9
	chJobLimitKillOnJobClose      = 0x00002000
	chProcessSetQuota             = 0x0100
	chProcessTerminate            = 0x0001
)

var (
	chKernel32        = syscall.NewLazyDLL("kernel32.dll")
	chCreateJobObject = chKernel32.NewProc("CreateJobObjectW")
	chSetJobInfo      = chKernel32.NewProc("SetInformationJobObject")
	chAssignToJob     = chKernel32.NewProc("AssignProcessToJobObject")
	chTerminateJob    = chKernel32.NewProc("TerminateJobObject")
)

// chJobLimits is JOBOBJECT_EXTENDED_LIMIT_INFORMATION of 64 bit Windows
// (144 bytes; TestChildStructSizes).
type chJobLimits struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
	IoCounters              [6]uint64
	ProcessMemoryLimit      uintptr
	JobMemoryLimit          uintptr
	PeakProcessMemoryUsed   uintptr
	PeakJobMemoryUsed       uintptr
}

// childJob is one job object for the whole program. Its handle is never
// closed: Windows closes it when this program ends, also after a crash, and
// then ends every child in it (kill on job close). Windows itself keeps the
// children of an ended program running.
var childJob = sync.OnceValue(newChildJob)

// newChildJob makes a job object that ends what is in it when its handle
// is closed; 0 when Windows does not give one.
func newChildJob() syscall.Handle {
	h, _, _ := chCreateJobObject.Call(0, 0)
	if h == 0 {
		return 0
	}
	limits := chJobLimits{LimitFlags: chJobLimitKillOnJobClose}
	if r, _, _ := chSetJobInfo.Call(h, chJobExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits)); r == 0 {
		_ = syscall.CloseHandle(syscall.Handle(h)) // ignore: cleanup after an error
		return 0
	}
	return syscall.Handle(h)
}

// childPrepare: no console window, and the lowest priority if asked.
func childPrepare(cmd *exec.Cmd, opt childOptions) {
	flags := uint32(chCreateNoWindow)
	if opt.Idle {
		flags |= chIdlePriorityClass
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags}
}

// childStarted puts the child into the job object, one with children of its
// own into one of its own: yt-dlp.exe unpacks itself and starts itself once
// more, and ending only the first would leave the other loading. Without a
// job object (very old Windows, or this program is in a job that forbids
// it) the child still runs, it only does not end with this program.
func childStarted(cmd *exec.Cmd, opt childOptions) (kill, cleanup func()) {
	kill, cleanup = func() { _ = cmd.Process.Kill() }, func() {} // ignore: it may have ended a moment ago
	newJob := childJob
	if opt.Group {
		newJob = newChildJob
	}
	job := newJob()
	if job == 0 {
		return kill, cleanup
	}
	if opt.Group {
		cleanup = func() { _ = syscall.CloseHandle(job) } // ignore: closing ends what is left, which is the point
	}
	p, err := syscall.OpenProcess(chProcessSetQuota|chProcessTerminate, false, uint32(cmd.Process.Pid))
	if err != nil {
		return kill, cleanup
	}
	defer syscall.CloseHandle(p) // ignore: closing a handle after use
	r, _, _ := chAssignToJob.Call(uintptr(job), uintptr(p))
	if r != 0 && opt.Group {
		return func() { chTerminateJob.Call(uintptr(job), 1) }, cleanup // ignore: it may have ended a moment ago
	}
	return kill, cleanup
}
