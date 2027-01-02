// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package openwith

import "testing"

func TestCommandAndPath(t *testing.T) {
	e := Entry{Key: "x", Exe: `C:\My Programs\cc.exe`}
	if got := e.command(); got != `"C:\My Programs\cc.exe" "-open=%1"` {
		t.Fatal(got)
	}
	for in, want := range map[string]string{`D:"`: `D:`, `D:\Films\one, two.mkv`: `D:\Films\one, two.mkv`} {
		if got := Path(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
