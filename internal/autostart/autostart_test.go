// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

//go:build !windows

package autostart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopFileOnAndOffAndMoved(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	e := Entry{Name: "CryptBridge-v2", Exe: `/opt/my "apps"/cryptbridge $v2`}
	if on, err := e.Enabled(); on || err != nil {
		t.Fatalf("fresh: %v %v", on, err)
	}
	if err := e.Set(true); err != nil {
		t.Fatal(err)
	}
	on, target, err := e.state()
	if !on || err != nil || target != e.Exe {
		t.Fatalf("after Set: %v %q %v", on, target, err)
	}
	raw, _ := os.ReadFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "autostart", "cryptbridge-v2.desktop"))
	if !strings.Contains(string(raw), " -autostart\n") {
		t.Fatalf("file: %s", raw)
	}
	moved := Entry{Name: e.Name, Exe: "/home/me/CryptBridge-v2/cryptbridge-v2"}
	if err := moved.Refresh(); err != nil {
		t.Fatal(err)
	}
	if _, target, _ := moved.state(); target != moved.Exe {
		t.Fatalf("not refreshed: %q", target)
	}
	if err := e.Set(false); err != nil {
		t.Fatal(err)
	}
	if on, _ := e.Enabled(); on {
		t.Fatal("still on")
	}
	// Refresh never switches a disabled entry on.
	if err := moved.Refresh(); err != nil {
		t.Fatal(err)
	}
	if on, _ := e.Enabled(); on {
		t.Fatal("Refresh enabled it")
	}
}
