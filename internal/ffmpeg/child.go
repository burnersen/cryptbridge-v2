// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

// Building block "child process" (kit 03-error-handling.md F18, 08-security.md
// S7). Files: child.go, child_windows.go, child_other.go, child_test.go.
//
// runChild starts another program and keeps it in hand:
//
//   - an argument list, never a shell (S7);
//   - Windows: no console window pops up, and the child is in a job object,
//     so it ends with this program, even after a crash;
//   - with Idle the child runs at the lowest priority, so the PC stays usable;
//   - a watchdog stops a child that gives no sign of life (no output) for
//     Silence, so a batch goes on instead of hanging;
//   - on a cancel or the watchdog it stops cleanly first (Stop, for FFmpeg
//     a "q" on stdin), and only after Grace for good;
//   - an exit code from 0xC0000000 up is Windows ending or refusing the
//     program, not an error in the input (explainExitCode).
//
// Adapted from NVENCForge (watchdog, idle priority, graceful "q") and
// CryptBridge (job object).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// errSilent: the watchdog stopped a child that gave no sign of life.
var errSilent = errors.New("the program gave no sign of life")

type childOptions struct {
	Stdout, Stderr io.Writer     // where the output goes (nil: discarded); both count as a sign of life
	Silence        time.Duration // watchdog: stop after this long without output; 0 = no watchdog
	Grace          time.Duration // after Stop, wait this long before the hard end; 0 = 10 seconds
	Stop           func(stdin io.Writer) error
	Idle           bool // lowest priority
	// Group: the child starts programs of its own (yt-dlp starts FFmpeg, on
	// Windows also itself once more), and the hard end reaches them too.
	Group bool
	// Alive is asked before the watchdog ends a silent child: true, it works
	// all the same (its file grows).
	Alive func() bool
	Dir   string
	Env   []string // nil: the environment of this program
}

// ffmpegStop is the clean stop for FFmpeg: it finishes the file it writes.
func ffmpegStop(stdin io.Writer) error {
	_, err := io.WriteString(stdin, "q")
	return err
}

// runChild runs program with args until it ends, ctx is cancelled or the
// watchdog fires. The error names the program; errors.Is works with
// context.Canceled, context.DeadlineExceeded and errSilent.
func runChild(ctx context.Context, opt childOptions, program string, args ...string) error {
	name := filepath.Base(program)
	cmd := exec.Command(program, args...)
	cmd.Dir, cmd.Env = opt.Dir, opt.Env
	// After the end, wait at most this long for the output pipes: a grandchild
	// that keeps them open must not hold up the batch.
	cmd.WaitDelay = 5 * time.Second
	act := &childActivity{last: time.Now()}
	cmd.Stdout = act.writer(opt.Stdout)
	cmd.Stderr = act.writer(opt.Stderr)
	var stdin io.WriteCloser
	if opt.Stop != nil {
		var err error
		if stdin, err = cmd.StdinPipe(); err != nil {
			return fmt.Errorf("start %s: %w", name, err)
		}
	}
	childPrepare(cmd, opt)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", name, err)
	}
	kill, cleanup := childStarted(cmd, opt)
	defer cleanup()

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	tick := time.Second
	if opt.Silence > 0 && opt.Silence/4 < tick {
		tick = max(opt.Silence/4, 10*time.Millisecond)
	}
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return childResult(name, err)
		case <-ctx.Done():
			return childStop(kill, stdin, opt, done, fmt.Errorf("%s stopped: %w", name, ctx.Err()))
		case <-ticker.C:
			if opt.Silence > 0 && act.silentFor() > opt.Silence {
				if opt.Alive != nil && opt.Alive() {
					act.noted()
					continue
				}
				return childStop(kill, stdin, opt, done, fmt.Errorf("%s stopped after %s without output: %w", name, opt.Silence, errSilent))
			}
		}
	}
}

// childStop asks the child to stop, waits Grace, then ends it for good.
func childStop(kill func(), stdin io.WriteCloser, opt childOptions, done <-chan error, reason error) error {
	grace := opt.Grace
	if grace <= 0 {
		grace = 10 * time.Second
	}
	if opt.Stop != nil && stdin != nil {
		_ = opt.Stop(stdin) // ignore: if the child does not read any more, the hard end follows
		_ = stdin.Close()   // ignore: same
	} else {
		grace = 0
	}
	select {
	case <-done:
		return reason
	case <-time.After(grace):
	}
	kill()
	<-done
	return reason
}

func childResult(name string, err error) error {
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if why := explainExitCode(exit.ExitCode()); why != "" {
			return fmt.Errorf("%s: %s: %w", name, why, err)
		}
		return fmt.Errorf("%s ended with exit code %d: %w", name, exit.ExitCode(), err)
	}
	return fmt.Errorf("%s: %w", name, err)
}

// explainExitCode explains the codes Windows gives a process it ended or
// refused (NTSTATUS, from 0xC0000000 up). For any other code it returns "":
// that is the program's own answer. A re-download never helps with these:
// the same file fails the same way.
func explainExitCode(code int) string {
	status := uint32(code)
	if status < 0xC0000000 {
		return ""
	}
	why := map[uint32]string{
		0xC0000005: "it crashed (access violation)",
		0xC00000FD: "it crashed (stack overflow)",
		0xC0000135: "a DLL it needs is missing",
		0xC0000139: "a function it needs is missing in a Windows DLL; often this Windows is too old for the program",
		0xC000013A: "it was ended with Ctrl+C or by closing its window",
		0xC0000142: "a DLL could not start (often: no desktop or not enough memory)",
		0xC0000409: "it stopped itself after a serious error",
	}[status]
	if why == "" {
		why = "Windows ended it"
	}
	return fmt.Sprintf("Windows did not let it run: %s (status 0x%08X)", why, status)
}

// childActivity records when the child last wrote something.
type childActivity struct {
	mu   sync.Mutex
	last time.Time
}

func (a *childActivity) writer(w io.Writer) io.Writer {
	if w == nil {
		w = io.Discard
	}
	return childActivityWriter{a, w}
}

func (a *childActivity) silentFor() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Since(a.last)
}

func (a *childActivity) noted() {
	a.mu.Lock()
	a.last = time.Now()
	a.mu.Unlock()
}

type childActivityWriter struct {
	a *childActivity
	w io.Writer
}

func (c childActivityWriter) Write(p []byte) (int, error) {
	c.a.noted()
	return c.w.Write(p)
}

// RunTool runs another helper program of this program (yt-dlp) the way
// FFmpeg runs: no window, its children end with it, lowest priority, and
// it is stopped after silence without a line of output, unless alive (may
// be nil) says that it works all the same. env (may be nil) is added to the
// environment of this program.
func RunTool(ctx context.Context, stdout, stderr io.Writer, silence time.Duration, alive func() bool, dir string, env []string, program string, args ...string) error {
	if env != nil {
		env = append(os.Environ(), env...)
	}
	return runChild(ctx, childOptions{Stdout: stdout, Stderr: stderr, Silence: silence, Alive: alive, Idle: true, Group: true, Dir: dir, Env: env}, program, args...)
}

// Adopt makes a child that another package started (CloudForge's core)
// end with this program: on Windows it goes into the job object of
// FFmpeg's children; elsewhere nothing changes.
func Adopt(cmd *exec.Cmd) { childStarted(cmd, childOptions{}) }
