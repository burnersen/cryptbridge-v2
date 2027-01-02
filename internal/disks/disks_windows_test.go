// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package disks

import "testing"

// The drive Windows runs from is there with its room, and so is the folder
// of the user, on its own drive.
func TestList(t *testing.T) {
	var home, c bool
	for _, p := range List(func(string) bool { return false }) {
		if p.Root == "" || !Exists(p.Root) {
			t.Errorf("%+v", p)
		}
		home = home || p.Kind == Home
		if p.Path == `C:\` {
			c = p.Kind == Fixed && p.Name == "C:" && p.Total > 0 && p.Free > 0 && !p.Slow && !p.Unplugs && p.Serial != ""
		}
	}
	if !home || !c {
		t.Fatalf("home %v, C: %v", home, c)
	}
	for _, p := range List(func(m string) bool { return m == `C:\` }) {
		if p.Path == `C:\` {
			t.Fatal("a drive of this program is shown")
		}
	}
	if Exists("/") || Exists(`c:\x`) || Exists("") {
		t.Fatal("these are no drives")
	}
}
