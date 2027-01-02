// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"io"
	"strings"
	"testing"
)

// The real drive C, only read: its top, a folder in it, a file, and what
// Windows hides stays hidden.
func TestDriveC(t *testing.T) {
	a := freshApp(t)
	d, err := a.Drive("disk-c")
	if err != nil {
		t.Fatal(err)
	}
	names := func(dir string) map[string]bool {
		t.Helper()
		list, err := d.List(dir)
		if err != nil {
			t.Fatalf("%q: %v", dir, err)
		}
		out := map[string]bool{}
		for _, e := range list {
			out[strings.ToLower(e.Name)] = true
		}
		return out
	}
	if top := names(""); !top["windows"] || !top["users"] || top["programdata"] || top["$recycle.bin"] || top["system volume information"] {
		t.Fatalf("the top: %v", top)
	}
	hidden := map[string]bool{}
	all, err := d.ListAll("")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range all {
		if e.Hidden {
			hidden[strings.ToLower(e.Name)] = true
		}
	}
	if !hidden["programdata"] || hidden["windows"] || hidden["$recycle.bin"] || hidden["system volume information"] {
		t.Fatalf("hidden at the top: %v", hidden)
	}
	if !names("Windows")["system32"] {
		t.Fatal("no System32 in Windows")
	}
	f, _, err := d.OpenFile("Windows/System32/drivers/etc/hosts")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if text, err := io.ReadAll(f); err != nil || len(text) == 0 {
		t.Fatalf("%d %v", len(text), err)
	}
	if name := a.DiskName("disk-c"); name != "C:" {
		t.Fatalf("name: %q", name)
	}
}
