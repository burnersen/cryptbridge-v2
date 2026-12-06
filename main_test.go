// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runTool runs the program like a user would, with its files below a
// temporary folder, and returns exit code, stdout and stderr.
func runTool(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv(homeEnv, t.TempDir())
	t.Setenv("NO_COLOR", "1")
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestVersion(t *testing.T) {
	code, out, _ := runTool(t, "-version")
	if code != exitOK || !strings.Contains(out, "vault-player-go dev") {
		t.Fatalf("code %d, output %q", code, out)
	}
}

func TestNoArgumentsIsUsageError(t *testing.T) {
	code, _, errOut := runTool(t)
	if code != exitUsage {
		t.Fatalf("code %d, want %d", code, exitUsage)
	}
	if !strings.Contains(errOut, "Usage:") || !strings.Contains(errOut, "Exit codes:") {
		t.Fatalf("usage not shown: %q", errOut)
	}
}

func TestUnknownFlagIsUsageError(t *testing.T) {
	if code, _, _ := runTool(t, "-nonsense"); code != exitUsage {
		t.Fatalf("code %d, want %d", code, exitUsage)
	}
}

func TestHashesFiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(file, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runTool(t, file)
	if code != exitOK {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	// SHA-256 of "abc"
	if !strings.Contains(out, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad") {
		t.Fatalf("checksum missing: %q", out)
	}
	if !strings.Contains(out, "Settings file created") {
		t.Fatalf("first run should create the settings file: %q", out)
	}
}

// One missing file must not stop the batch, and the batch must fail with a
// message the user can act on.
func TestBatchGoesOnAndFailsAtTheEnd(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.txt")
	if err := os.WriteFile(good, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing.txt")

	code, out, errOut := runTool(t, missing, good)
	if code != exitError {
		t.Fatalf("code %d, want %d", code, exitError)
	}
	if !strings.Contains(out, "good.txt") {
		t.Fatalf("the good file was not processed: %q", out)
	}
	for _, want := range []string{"[ERROR] Cannot open", "does not exist", "Check the name", "1 of 2 file(s) failed"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
}

func TestFinishMapsErrors(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	cases := []struct {
		name string
		err  error
		code int
		want string
	}{
		{"nil", nil, exitOK, ""},
		{"cancelled", context.Canceled, exitCancelled, "Stopped"},
		{"usage", usageError("no file given"), exitUsage, "no file given"},
		{"user", userError(errors.New("EACCES"), "Cannot read x", "Do y"), exitError, "Do y"},
		{"other", errors.New("boom"), exitError, "Details are in the log file"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := finish(newOutput(&stdout, &stderr), logger, "x.log", c.err)
			if code != c.code {
				t.Fatalf("code %d, want %d", code, c.code)
			}
			if !strings.Contains(stdout.String()+stderr.String(), c.want) {
				t.Fatalf("output lacks %q: %q %q", c.want, stdout.String(), stderr.String())
			}
		})
	}
}

// The technical cause must stay reachable for errors.Is, but must not be
// the headline the user reads.
func TestUserErrorKeepsCause(t *testing.T) {
	cause := os.ErrNotExist
	err := userError(cause, "Cannot open x", "Check the name")
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cause lost")
	}
	var stdout, stderr bytes.Buffer
	finish(newOutput(&stdout, &stderr), slog.New(slog.DiscardHandler), "", err)
	if strings.Contains(stderr.String(), "file does not exist") {
		t.Fatalf("technical text shown as headline: %q", stderr.String())
	}
}

func TestCrashBecomesExitCode(t *testing.T) {
	var stdout, stderr bytes.Buffer
	out := newOutput(&stdout, &stderr)
	logger := slog.New(slog.DiscardHandler)
	code := func() (code int) {
		defer catchCrash(out, &logger, &code)
		panic("test")
	}()
	if code != exitError || !strings.Contains(stderr.String(), "internal error") {
		t.Fatalf("code %d, stderr %q", code, stderr.String())
	}
}
