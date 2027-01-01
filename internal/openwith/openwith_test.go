// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package openwith

import "testing"

func TestCommandAndPath(t *testing.T) {
	e := Entry{Key: "x", Exe: `C:\My Programs\cb2.exe`}
	if got := e.command(); got != `"C:\My Programs\cb2.exe" "-open=%1"` {
		t.Fatal(got)
	}
	for in, want := range map[string]string{`D:"`: `D:`, `D:\Films\one, two.mkv`: `D:\Films\one, two.mkv`} {
		if got := Path(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
