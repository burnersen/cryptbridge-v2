// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package openwith

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestEntryComesAndGoes(t *testing.T) {
	old := root
	root = `Software\CryptBridge-v2-test`
	t.Cleanup(func() {
		for _, k := range kinds {
			_ = registry.DeleteKey(registry.CURRENT_USER, root+`\`+k+`\shell`) // ignore: what is left is of this test
			_ = registry.DeleteKey(registry.CURRENT_USER, root+`\`+k)
		}
		_ = registry.DeleteKey(registry.CURRENT_USER, root)
		root = old
	})
	is := func(e Entry, want bool) {
		t.Helper()
		if on, err := e.Enabled(); err != nil || on != want {
			t.Fatalf("%v %v, want %v", on, err, want)
		}
	}
	e := Entry{Key: "CryptBridge-v2", Text: "Open", Exe: `C:\a\cb2.exe`}
	is(e, false)
	if err := e.Refresh(); err != nil {
		t.Fatal(err)
	}
	is(e, false) // off stays off
	if err := e.Set(true); err != nil {
		t.Fatal(err)
	}
	is(e, true)
	moved := e
	moved.Exe = `D:\b\cb2.exe`
	if err := moved.Refresh(); err != nil {
		t.Fatal(err)
	}
	if _, cmd, _ := moved.state(); cmd != moved.command() {
		t.Fatal(cmd)
	}
	for range 2 { // taking away what is gone is no error
		if err := e.Set(false); err != nil {
			t.Fatal(err)
		}
		is(e, false)
	}
}
