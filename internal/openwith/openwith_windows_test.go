// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package openwith

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestEntryComesAndGoes(t *testing.T) {
	old := root
	root = `Software\CryptCentral-test`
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
	e := Entry{Key: "CryptCentral", Text: "Open", Exe: `C:\a\cc.exe`}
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
	moved.Exe = `D:\b\cc.exe`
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
