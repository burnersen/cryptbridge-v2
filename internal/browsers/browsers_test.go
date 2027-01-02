// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package browsers

import "testing"

func TestExeOf(t *testing.T) {
	for in, want := range map[string]string{
		`"C:\Program Files\Mozilla Firefox\firefox.exe" -osint -url "%1"`:                `C:\Program Files\Mozilla Firefox\firefox.exe`,
		`"C:\Program Files\BraveSoftware\Brave-Browser\Application\brave.exe"`:           `C:\Program Files\BraveSoftware\Brave-Browser\Application\brave.exe`,
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe --single-argument`: `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`  "C:\x.exe"`:        `C:\x.exe`,
		`"broken`:             "",
		"/usr/bin/firefox %u": "/usr/bin/firefox",
	} {
		if got := exeOf(in); got != want {
			t.Errorf("exeOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTidy(t *testing.T) {
	got := tidy([]Browser{
		{ID: "chromium", Name: "Chromium", exe: "/a"},
		{ID: "FIREFOX.EXE", Name: "Firefox", exe: "/b"},
		{ID: "Firefox-308046B0AF4A39CB", Name: "firefox", exe: "/c"}, // the same name twice: once
		{ID: "x", Name: "No program"},                                // no program: left out
	})
	if len(got) != 2 || got[0].Name != "Chromium" || got[1].ID != "FIREFOX.EXE" {
		t.Fatalf("tidy: %+v", got)
	}
}

func TestDefaultIsKnown(t *testing.T) {
	if !Known(Default) || Known("no such browser") {
		t.Fatal("Known")
	}
}
