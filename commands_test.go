// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/app"
	"github.com/burnersen/cryptbridge-v2/internal/control"
)

func TestCommandsAreParsed(t *testing.T) {
	opts, err := parseFlags([]string{"-debug", "vault", "on", "My films"}, io.Discard)
	if err != nil || strings.Join(opts.command, "|") != "vault|on|My films" || !opts.debug {
		t.Fatalf("%+v %v", opts, err)
	}
	if _, err := parseFlags([]string{"film.mkv"}, io.Discard); err == nil {
		t.Fatal("an unknown word was taken as a command")
	}
	if wantsTray([]string{"tray"}) || wantsTray([]string{"menu"}) || !wantsTray([]string{"-debug"}) {
		t.Fatal("the program's own tray must stay away from commands")
	}
}

func TestSetupUserIsRead(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings")
	os.WriteFile(file, []byte("# Managed by CryptBridge-v2: the answers\nCB2_USER=anna\nCB2_HOST=vault.example.org\nCB2_WEB=caddy\n"), 0o644)
	if got := setupUser(file); got != "anna" {
		t.Fatalf("user %q", got)
	}
	if got := setupUser(filepath.Join(t.TempDir(), "none")); got != "" {
		t.Fatalf("no setup: %q", got)
	}
}

func TestTrafficLineAndNumbers(t *testing.T) {
	c := &cli{}
	st := control.Status{Unlocked: true, Vaults: []control.Vault{
		{VaultStatus: app.VaultStatus{Uploads: app.Uploads{Writing: 2, Waiting: 3},
			Transfers: []app.Transfer{{Speed: 3_100_000}, {Speed: 1_100_000}}}},
		{VaultStatus: app.VaultStatus{Downloads: []app.Transfer{{Speed: 18_000_000}}}},
	}}
	if got := c.trafficLine(st); got != "↑ 4.2 MB/s, 2 files on the way, 3 waiting   ↓ 18.0 MB/s" {
		t.Fatalf("line %q", got)
	}
	c.de = true
	if got := c.trafficLine(st); got != "↑ 4,2 MB/s, 2 Dateien unterwegs, 3 wartend   ↓ 18,0 MB/s" {
		t.Fatalf("German line %q", got)
	}
	if got := c.trafficLine(control.Status{Unlocked: true}); got != "nichts unterwegs" {
		t.Fatalf("quiet %q", got)
	}
	c.de = false
	for b, want := range map[int64]string{0: "0 B", 999: "999 B", 1500: "1.5 kB", 2_400_000_000: "2.4 GB"} {
		if got := c.size(b); got != want {
			t.Errorf("size %d: %q, want %q", b, got, want)
		}
	}
	if got := pad("Ä long name of a vault", 8); got != "Ä long …" {
		t.Fatalf("pad %q", got)
	}
	if got := pad("Films", 8); got != "Films   " {
		t.Fatalf("pad %q", got)
	}
}

// The commands reach the running program through its door, and explain
// what is wrong when they cannot do something.
func TestCommandsTalkToTheRunningProgram(t *testing.T) {
	if !control.Supported() {
		t.Skip("no control door on this system")
	}
	// A short home: the socket path holds at most 107 bytes.
	home, err := os.MkdirTemp("", "cb2")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	t.Setenv(homeEnv, home)
	t.Setenv("LANG", "en_US.UTF-8")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	port := freePort(t)
	ini := "port=" + strconv.Itoa(port) + "\nopenBrowser=false\ncacheMaxGB=1\n"
	if err := os.WriteFile(filepath.Join(home, appName+".ini"), []byte(ini), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	done := make(chan int, 1)
	go func() {
		done <- runWith(ctx, []string{"-no-browser"}, io.Discard, io.Discard, func(running) { close(started) })
	}()
	select {
	case <-started:
	case <-time.After(30 * time.Second):
		t.Fatal("the program did not start")
	}

	cmd := func(answers string, args ...string) (int, string) {
		t.Helper()
		stdin = strings.NewReader(answers)
		defer func() { stdin = os.Stdin }()
		var out bytes.Buffer
		code := runWith(context.Background(), args, &out, &out, nil)
		return code, out.String()
	}
	if code, out := cmd("", "status"); code != exitOK || !strings.Contains(out, "waiting for a master password") || !strings.Contains(out, "Streaming: not set up") {
		t.Fatalf("status: %d %q", code, out)
	}
	if code, out := cmd("", "streaming", "off"); code != exitError || !strings.Contains(out, "There is no access for other devices to switch.") {
		t.Fatalf("streaming: %d %q", code, out)
	}
	if code, out := cmd("", "vault", "on", "Films"); code != exitError || !strings.Contains(out, "There is no vault yet.") {
		t.Fatalf("vault: %d %q", code, out)
	}
	if code, _ := cmd("", "streaming", "maybe"); code != exitUsage {
		t.Fatalf("usage: %d", code)
	}
	// The menu: shown once, then ended with 0.
	if code, out := cmd("0\n", "menu"); code != exitOK || !strings.Contains(out, "1) Traffic, live") || !strings.Contains(out, "0) End") {
		t.Fatalf("menu: %d %q", code, out)
	}
	// German, with the texts of the program translated.
	t.Setenv("LANG", "de_DE.UTF-8")
	if code, out := cmd("", "streaming", "on"); code != exitError || !strings.Contains(out, "Es gibt keinen Zugang für andere Geräte") {
		t.Fatalf("German: %d %q", code, out)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("the program did not end")
	}
	// Ended: nobody at the door any more.
	t.Setenv("LANG", "en_US.UTF-8")
	if code, out := cmd("", "status"); code != exitError || !strings.Contains(out, "does not run") {
		t.Fatalf("after the end: %d %q", code, out)
	}
	if _, err := os.Stat(control.SocketPath(filepath.Join(home, "data"))); !os.IsNotExist(err) {
		t.Fatalf("the socket stayed: %v", err)
	}
}

func TestConfirmTakesYesAndJa(t *testing.T) {
	for answer, want := range map[string]bool{"y\n": true, "j\n": true, "Ja\n": true, "n\n": false, "\n": false, "": false} {
		c := &cli{stdout: io.Discard, in: bufio.NewReader(strings.NewReader(answer))}
		if got := c.confirm("Remove?", false); got != want {
			t.Errorf("%q: %v", answer, got)
		}
	}
}

func TestServerStartOnlyRefusedInATerminal(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings")
	os.WriteFile(file, []byte("CB2_USER=anna\n"), 0o644)
	// The service starts with flags and without a terminal: never refused.
	if err := serverStartRefused([]string{"-no-browser", "-no-tray"}, file); err != nil {
		t.Fatal(err)
	}
	// No server setup: a plain start is a plain start.
	if err := serverStartRefused(nil, filepath.Join(t.TempDir(), "none")); err != nil {
		t.Fatal(err)
	}
}
