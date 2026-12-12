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
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/burnersen/cryptbridge-v2/internal/control"
	"github.com/burnersen/cryptbridge-v2/linux"
)

func TestSetupIsBuiltIn(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("linux", "setup.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(linux.Setup, want) {
		t.Fatal("the built-in setup is not linux/setup.sh")
	}
	if c, _ := parseFlags([]string{"setup", "move", "f.tar"}, io.Discard); strings.Join(c.command, " ") != "setup move f.tar" {
		t.Fatalf("setup must pass its words on: %q", c.command)
	}
	for _, word := range []string{"setup-script", "install", "uninstall"} {
		if _, err := parseFlags([]string{word}, io.Discard); err != nil {
			t.Fatalf("%s: %v", word, err)
		}
	}
}

func TestBuiltInSetupRuns(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if runtime.GOOS == "windows" || err != nil {
		t.Skip("no bash here")
	}
	script := filepath.Join(t.TempDir(), "cryptbridge-v2-setup.sh")
	if err := os.WriteFile(script, linux.Setup, 0o700); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bash, script, "help").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "./cryptbridge-v2 setup move FILE") {
		t.Fatalf("help of the built-in setup: %v\n%s", err, out)
	}
	// What the setup starts the script with: the program file, and the SSH
	// port that sudo would drop.
	line := setupCommandLine(script, "/home/me/cryptbridge-v2", 1000, "192.0.2.1 50000 192.0.2.2 2222", []string{"move", "f.tar"})
	want := "sudo env CB2_BINARY=/home/me/cryptbridge-v2 CB2_SSH_PORT=2222 bash " + script + " move f.tar"
	if got := strings.Join(line, " "); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if got := strings.Join(setupCommandLine(script, "/x", 0, "", nil), " "); got != "env CB2_BINARY=/x bash "+script {
		t.Fatalf("as root: %s", got)
	}
}

func TestWhichSetupRuns(t *testing.T) {
	for _, c := range []struct {
		exe, installed string
		builtIn        bool
	}{
		{"/home/me/cryptbridge-v2", "", true},
		{"/home/me/cryptbridge-v2", setupInstalled, true}, // a new download updates
		{binInstalled, "", true},
		{binInstalled, setupInstalled, false},
	} {
		if got := useBuiltInSetup(c.exe, c.installed); got != c.builtIn {
			t.Errorf("%s with %q: built in %v", c.exe, c.installed, got)
		}
	}
}

func TestDownloadIsMovedIntoPlace(t *testing.T) {
	dir := t.TempDir()
	download := filepath.Join(dir, "Downloads", "cryptbridge-v2")
	bin := filepath.Join(dir, ".local", "bin", "cryptbridge-v2")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string { b, _ := os.ReadFile(path); return string(b) }
	write(download, "new")
	moved, err := placeProgram(download, bin)
	if err != nil || moved != download || read(bin) != "new" {
		t.Fatalf("first install: %q %v %q", moved, err, read(bin))
	}
	if _, err := os.Stat(download); !os.IsNotExist(err) {
		t.Fatal("the download stayed behind")
	}
	if fi, _ := os.Stat(bin); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o755 {
		t.Fatalf("not startable: %v", fi.Mode())
	}
	// A newer download: the one of before stays as .bak.
	write(download, "newer")
	if _, err := placeProgram(download, bin); err != nil || read(bin) != "newer" || read(bin+".bak") != "new" {
		t.Fatalf("second install: %v %q %q", err, read(bin), read(bin+".bak"))
	}
	// Started from its place: nothing moves.
	if moved, err := placeProgram(bin, bin); err != nil || moved != "" || read(bin) != "newer" {
		t.Fatalf("in place: %q %v", moved, err)
	}
}

func TestStartMenuEntry(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // the home of os.UserHomeDir on Windows
	t.Setenv("XDG_DATA_HOME", "")
	p, err := desktopInstallPlaces()
	if err != nil {
		t.Fatal(err)
	}
	if p.Bin != filepath.Join(home, ".local", "bin", "cryptbridge-v2") ||
		p.Entry != filepath.Join(home, ".local", "share", "applications", "cryptbridge-v2.desktop") {
		t.Fatalf("%+v", p)
	}
	p.Bin = `/home/a "b"/$x/cryptbridge-v2`
	entry := startMenuEntry(p)
	for _, want := range []string{"[Desktop Entry]\n", "Type=Application\n", "Name=CryptBridge-v2\n",
		`Exec="/home/a \"b\"/\$x/cryptbridge-v2"` + "\n", "Icon=" + p.Icon + "\n", "Terminal=false\n", installMark + "\n"} {
		if !strings.Contains(entry, want) {
			t.Errorf("missing %q in\n%s", want, entry)
		}
	}
	if err := writeStartMenu(p); err != nil {
		t.Fatal(err)
	}
	icon, err := os.ReadFile(p.Icon)
	if err != nil || !bytes.HasPrefix(icon, []byte("\x89PNG")) {
		t.Fatalf("icon: %v", err)
	}
	other := filepath.Join(home, "data")
	t.Setenv("XDG_DATA_HOME", other)
	if p, _ := desktopInstallPlaces(); !strings.HasPrefix(p.Entry, other) || !strings.HasPrefix(p.Icon, other) {
		t.Fatalf("XDG_DATA_HOME not followed: %+v", p)
	}
}

func TestDesktopUninstall(t *testing.T) {
	if !control.Supported() || installedSetup() != "" || setupUser(setupSettings) != "" {
		t.Skip("not on a desktop without a server setup")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	p, _ := desktopInstallPlaces()
	if err := os.MkdirAll(filepath.Dir(p.Bin), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{p.Bin, p.Bin + ".bak"} {
		if err := os.WriteFile(f, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeStartMenu(p); err != nil {
		t.Fatal(err)
	}
	keyring := filepath.Join(home, ".config", "cryptbridge-v2", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(keyring), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyring, []byte("stays"), 0o600); err != nil {
		t.Fatal(err)
	}
	cli := func(answer string) *cli {
		return &cli{ctx: context.Background(), stdout: io.Discard, in: bufio.NewReader(strings.NewReader(answer)),
			client: control.Dial(filepath.Join(home, "none.sock"))}
	}
	if err := cli("n\n").uninstall(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.Bin); err != nil {
		t.Fatal("a no removed the program")
	}
	if err := cli("y\n").uninstall(); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{p.Bin, p.Bin + ".bak", p.Entry, p.Icon} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s stayed", f)
		}
	}
	if _, err := os.Stat(keyring); err != nil {
		t.Fatal("the settings must stay")
	}
	if err := cli("y\n").uninstall(); err == nil {
		t.Fatal("uninstalling twice must say that nothing is installed")
	}
}
