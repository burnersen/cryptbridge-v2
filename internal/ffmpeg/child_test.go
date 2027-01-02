// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The child in these tests is this test program again, started with
// KIT_CHILD_HELPER=<role>; TestChildHelper then plays the role and ends.
func TestChildHelper(t *testing.T) {
	role := os.Getenv("KIT_CHILD_HELPER")
	if role == "" {
		t.Skip("only runs as the child of the other tests")
	}
	switch role {
	case "ok":
		fmt.Println("hello from the child")
		os.Exit(0)
	case "exit3":
		os.Exit(3)
	case "silent":
		fmt.Println("one line, then nothing")
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "waits-for-q":
		fmt.Println("working")
		in := bufio.NewReader(os.Stdin)
		for {
			b, err := in.ReadByte()
			if err != nil || b == 'q' {
				fmt.Println("finished cleanly")
				os.Exit(0)
			}
		}
	case "parent": // starts a child of its own and says its number
		c := exec.Command(os.Args[0], "-test.run=^TestChildHelper$")
		c.Env = append(os.Environ(), "KIT_CHILD_HELPER=deaf")
		if err := c.Start(); err != nil {
			os.Exit(1)
		}
		fmt.Printf("grandchild %d\n", c.Process.Pid)
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "deaf":
		fmt.Println("working, not listening")
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	os.Exit(99)
}

func helper(role string) (childOptions, string, []string) {
	return childOptions{Env: append(os.Environ(), "KIT_CHILD_HELPER="+role)}, os.Args[0], []string{"-test.run=^TestChildHelper$"}
}

func TestRunChildPassesTheOutput(t *testing.T) {
	opt, prog, args := helper("ok")
	var out bytes.Buffer
	opt.Stdout = &out
	if err := runChild(context.Background(), opt, prog, args...); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "hello from the child") {
		t.Fatalf("output: %q", out.String())
	}
}

func TestRunChildNamesTheExitCode(t *testing.T) {
	opt, prog, args := helper("exit3")
	err := runChild(context.Background(), opt, prog, args...)
	if err == nil || !strings.Contains(err.Error(), "exit code 3") {
		t.Fatalf("want exit code 3 in the error, got %v", err)
	}
}

func TestWatchdogStopsASilentChild(t *testing.T) {
	opt, prog, args := helper("silent")
	opt.Silence = 300 * time.Millisecond
	start := time.Now()
	err := runChild(context.Background(), opt, prog, args...)
	if !errors.Is(err, errSilent) {
		t.Fatalf("want errSilent, got %v", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("the watchdog took %s", d)
	}
}

// A child that says nothing, but works: its file grows.
func TestWatchdogAsksWhetherItWorks(t *testing.T) {
	opt, prog, args := helper("silent")
	opt.Silence = 200 * time.Millisecond
	asked := 0
	opt.Alive = func() bool { asked++; return asked < 3 }
	if err := runChild(context.Background(), opt, prog, args...); !errors.Is(err, errSilent) || asked != 3 {
		t.Fatalf("asked %d times, %v", asked, err)
	}
}

// yt-dlp starts FFmpeg for a live stream; ending only yt-dlp would leave
// it recording for ever.
func TestStopReachesTheChildrenOfTheChild(t *testing.T) {
	opt, prog, args := helper("parent")
	var out syncBuffer
	opt.Stdout, opt.Group = &out, true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	said := regexp.MustCompile(`grandchild (\d+)\r?\n`)
	go func() {
		for !said.MatchString(out.String()) {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	if err := runChild(ctx, opt, prog, args...); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(said.FindStringSubmatch(out.String())[1])
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); running(pid); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the grandchild goes on")
		}
	}
}

func TestCancelStopsCleanlyFirst(t *testing.T) {
	opt, prog, args := helper("waits-for-q")
	var out syncBuffer
	opt.Stdout = &out
	opt.Stop = ffmpegStop
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for !strings.Contains(out.String(), "working") {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	err := runChild(ctx, opt, prog, args...)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if !strings.Contains(out.String(), "finished cleanly") {
		t.Fatalf("the child was not asked to stop: %q", out.String())
	}
}

func TestChildThatDoesNotListenEndsAfterGrace(t *testing.T) {
	opt, prog, args := helper("deaf")
	var out syncBuffer
	opt.Stdout = &out
	opt.Stop = ffmpegStop
	opt.Grace = 300 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for !strings.Contains(out.String(), "working") {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	start := time.Now()
	if err := runChild(ctx, opt, prog, args...); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("the hard end took %s", d)
	}
}

func TestExplainExitCode(t *testing.T) {
	for code, want := range map[int]string{
		0:          "",
		1:          "",
		255:        "",
		0xC0000139: "too old",
		0xC0000135: "DLL it needs is missing",
		0xC0000005: "access violation",
		0xC0001234: "status 0xC0001234",
	} {
		got := explainExitCode(code)
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("explainExitCode(%#x) = %q, want %q", code, got, want)
		}
	}
}

// syncBuffer is a bytes.Buffer that the child's output goroutine and the
// test may use at the same time.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}
