// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

// Finding duplicates: the versions of a film are found over folders, their
// length and marks are read, a folder searches only itself, nothing is
// changed by a search, and an account that only watches cannot search.
func TestDoubles(t *testing.T) {
	p, id := vaultPage(t)
	film, err := os.ReadFile("../probe/testdata/hevc-ac3.mp4")
	if err != nil {
		t.Fatal(err)
	}
	p.mustPost("/api/files/mkdir", map[string]string{"vault": id, "dir": "", "name": "Old"})
	for path, body := range map[string]string{
		"datei123.cf.1080p.h265.mp4":  string(film),
		"Old/datei123.1080p.h264.mp4": string(film) + strings.Repeat("\x00", 100), // the larger one
		"Old/datei123.1080p.av1.mkv":  "no film at all",
		"Alone.mp4":                   string(film),
	} {
		if code, out := p.upload(id, path, body, ""); code != http.StatusOK {
			t.Fatalf("%s: %d %v", path, code, out)
		}
	}
	names := func(out map[string]any) (list []string) {
		for _, g := range out["groups"].([]any) {
			for _, f := range g.(map[string]any)["files"].([]any) {
				list = append(list, f.(map[string]any)["path"].(string))
			}
		}
		return list
	}
	var out map[string]any
	// What was uploaded is on its way to the vault for a moment.
	waitFor(t, func() bool {
		out = p.mustPost("/api/doubles", map[string]any{"vault": id, "path": ""})
		return len(names(out)) == 3
	})
	if got := strings.Join(names(out), " "); got != "Old/datei123.1080p.h264.mp4 datei123.cf.1080p.h265.mp4 Old/datei123.1080p.av1.mkv" {
		t.Fatalf("found %s", got)
	}
	if out["partial"] != false || out["more"] != false || out["files"] != float64(4) {
		t.Fatalf("%v", out)
	}
	if got := names(p.mustPost("/api/doubles", map[string]any{"vault": id, "path": "Old"})); len(got) != 2 {
		t.Fatalf("in the folder: %v", got)
	}
	look := p.mustPost("/api/doubles/look", map[string]any{"vault": id, "path": "datei123.cf.1080p.h265.mp4"})
	if look["known"] != true || look["seconds"].(float64) <= 0 || look["marks"] != "48p h265" || look["lines"] != float64(48) {
		t.Fatalf("look: %v", look)
	}
	if look := p.mustPost("/api/doubles/look", map[string]any{"vault": id, "path": "Old/datei123.1080p.av1.mkv"}); look["known"] != false {
		t.Fatalf("no film: %v", look)
	}
	for _, bad := range []string{"", "missing.mp4", "../x.mp4"} {
		if code, _ := p.post("/api/doubles/look", map[string]any{"vault": id, "path": bad}); code < 400 {
			t.Errorf("look %q: %d", bad, code)
		}
	}

	if _, err := p.app.AddAccount("Anna", "four short easy words", false); err != nil {
		t.Fatal(err)
	}
	if _, err := p.app.AddAccount("Admin", "the admin password", true); err != nil {
		t.Fatal(err)
	}
	user, admin := newDevice(t, p, RemoteOptions{}), newDevice(t, p, RemoteOptions{})
	user.post("/api/account/signin", map[string]string{"name": "Anna", "password": "four short easy words"})
	admin.post("/api/account/signin", map[string]string{"name": "Admin", "password": "the admin password"})
	if code, _ := user.post("/api/doubles", map[string]any{"vault": id, "path": ""}); code != http.StatusForbidden {
		t.Errorf("a user may search: %d", code)
	}
	if code, body := admin.post("/api/doubles", map[string]any{"vault": id, "path": ""}); code != http.StatusOK {
		t.Errorf("an administrator may not search: %d %s", code, body)
	}
}
