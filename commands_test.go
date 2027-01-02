// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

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

	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/control"
	"github.com/burnersen/CryptCentral/internal/rcloneconf"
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
	os.WriteFile(file, []byte("# Managed by CryptCentral: the answers\nCC_USER=anna\nCC_HOST=vault.example.org\nCC_WEB=caddy\n"), 0o644)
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
	home, err := os.MkdirTemp("", "cc")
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
	if code, out := cmd("", "uploads"); code != exitError || !strings.Contains(out, "The program is locked.") {
		t.Fatalf("uploads while locked: %d %q", code, out)
	}
	if code, out := cmd("", "import", filepath.Join(home, "none.conf"), "Films"); code != exitError || !strings.Contains(out, "cannot be read") {
		t.Fatalf("import of a missing file: %d %q", code, out)
	}
	if code, out := cmd("[x]\ntype = local\n", "import", "-", "Films"); code != exitError || !strings.Contains(out, "no configuration of a vault of the first CryptBridge") {
		t.Fatalf("import of no vault: %d %q", code, out)
	}
	if code, _ := cmd("", "import"); code != exitUsage {
		t.Fatalf("import without a file: %d", code)
	}
	if code, _ := cmd("", "streaming", "maybe"); code != exitUsage {
		t.Fatalf("usage: %d", code)
	}
	if code, out := cmd("", "2fa"); code != exitError || !strings.Contains(out, "The program is locked.") {
		t.Fatalf("2fa while locked: %d %q", code, out)
	}
	if code, _ := cmd("", "2fa", "off"); code != exitUsage {
		t.Fatalf("2fa off without a name: %d", code)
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
	os.WriteFile(file, []byte("CC_USER=anna\n"), 0o644)
	// The service starts with flags and without a terminal: never refused.
	if err := serverStartRefused([]string{"-no-browser", "-no-tray"}, file); err != nil {
		t.Fatal(err)
	}
	// No server setup: a plain start is a plain start.
	if err := serverStartRefused(nil, filepath.Join(t.TempDir(), "none")); err != nil {
		t.Fatal(err)
	}
}

// A vault of the first CryptBridge: [cbcloud] and [cbvault] get the names
// they have here.
func TestFirstCryptBridgeNames(t *testing.T) {
	conf := "# Managed by CryptBridge\n[cbcloud]\ntype = pcloud\ntoken = {\"access_token\":\"x\"}\n\n" +
		"[cbvault]\ntype = crypt\nremote = cbcloud:/Vault\npassword = abc\n"
	got, err := firstCryptBridgeNames(conf, "My films")
	if err != nil {
		t.Fatal(err)
	}
	s, err := rcloneconf.Parse(got)
	if err != nil || s["pcloud"]["token"] != `{"access_token":"x"}` || s["My films"]["remote"] != "pcloud:/Vault" ||
		s["My films"]["password"] != "abc" || len(s) != 2 {
		t.Fatalf("%v %v\n%s", s, err, got)
	}
	// A vault called as its cloud: the cloud gets another name.
	if got, _ := firstCryptBridgeNames(conf, "pcloud"); !strings.Contains(got, "[pcloud-cloud]") || !strings.Contains(got, "remote = pcloud-cloud:/Vault") {
		t.Fatalf("same name: %s", got)
	}
	for _, bad := range []string{"[x]\ntype = local\n", "[cbvault]\ntype = crypt\nremote = other:/V\n\n[cbcloud]\ntype = local\n"} {
		if _, err := firstCryptBridgeNames(bad, "V"); err == nil {
			t.Errorf("taken: %q", bad)
		}
	}
	if _, err := firstCryptBridgeNames(conf, " [x] "); err == nil {
		t.Error("a name with brackets was taken")
	}
}

func TestRestartArgsAfterAnUpdate(t *testing.T) {
	got := restartArgs([]string{"-debug", "--no-browser", "-after-update=7", `-open=D:\Film.mkv`, "-no-tray"}, 4711)
	want := []string{"-after-update=4711", "-no-browser", "-debug", "-no-tray"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("%v", got)
	}
	opts, err := parseFlags(got, io.Discard)
	if err != nil || opts.afterUpdate != 4711 || !opts.noBrowser || !opts.debug {
		t.Fatalf("%+v %v", opts, err)
	}
}
