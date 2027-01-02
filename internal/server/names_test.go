// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/burnersen/CryptCentral/internal/cleanname"
)

// The owner keeps a list of words clean names leave out (0.35.1). The page
// gets it and the standard list; the standard list is not kept as a copy,
// too long a list is refused, and clean names follow the list at once.
func TestNameFilterInTheSettings(t *testing.T) {
	p, id := vaultPage(t)
	var got struct {
		NameFilter        *string `json:"nameFilter"`
		NameFilterText    string  `json:"nameFilterText"`
		NameFilterDefault string  `json:"nameFilterDefault"`
		LockMinutes       int     `json:"lockMinutes"`
	}
	read := func() {
		t.Helper()
		got.NameFilter = nil
		code, body := p.get("/api/settings")
		if code != http.StatusOK || json.Unmarshal(body, &got) != nil {
			t.Fatalf("settings: %d %s", code, body)
		}
	}
	read()
	if got.NameFilter != nil || got.NameFilterText != cleanname.FilterText(nil) || got.NameFilterDefault != got.NameFilterText ||
		!strings.Contains(got.NameFilterText, "bluray") || got.LockMinutes != defaultLockMinutes {
		t.Fatalf("standard: %+v", got)
	}
	look := func() string {
		t.Helper()
		out := p.mustPost("/api/files/names/look", map[string]any{"vault": id, "entries": []map[string]any{
			{"path": "Film 2019 German 1080p WEB-DL", "dir": true},
		}})
		return out["names"].(map[string]any)["Film 2019 German 1080p WEB-DL"].(map[string]any)["name"].(string)
	}
	p.mustPost("/api/files/mkdir", map[string]string{"vault": id, "dir": "", "name": "Film 2019 German 1080p WEB-DL"})
	if name := look(); name != "Film.2019.1080p" {
		t.Fatalf("with the standard list: %s", name)
	}

	p.mustPost("/api/settings", map[string]any{"nameFilter": "German,  BluRay\nGERMAN"})
	read()
	if got.NameFilter == nil || *got.NameFilter != "german, bluray" || got.NameFilterText != "german, bluray" {
		t.Fatalf("own list: %+v", got)
	}
	if name := look(); name != "Film.2019.WEB.DL.1080p" {
		t.Fatalf("with the own list: %s", name)
	}
	if again := p.srv.loadPrefs(); again.NameFilter == nil || *again.NameFilter != "german, bluray" {
		t.Fatalf("after a restart: %v", again.NameFilter)
	}

	p.mustPost("/api/settings", map[string]any{"nameFilter": ""}) // no list at all
	if name := look(); name != "Film.2019.German.WEB.DL.1080p" {
		t.Fatalf("without a list: %s", name)
	}
	p.mustPost("/api/settings", map[string]any{"nameFilter": got.NameFilterDefault}) // back to the standard
	read()
	if got.NameFilter != nil || got.NameFilterText != got.NameFilterDefault {
		t.Fatalf("back to the standard: %+v", got)
	}
	if code, _ := p.post("/api/settings", map[string]any{"nameFilter": strings.Repeat("word, ", 2000)}); code != http.StatusBadRequest {
		t.Fatalf("too long: %d", code)
	}
	// Other settings leave the list as it is.
	p.mustPost("/api/settings", map[string]any{"nameFilter": "german"})
	p.mustPost("/api/settings", map[string]any{"lockMinutes": 30})
	read()
	if got.NameFilter == nil || *got.NameFilter != "german" || got.LockMinutes != 30 {
		t.Fatalf("after another setting: %+v", got)
	}
}
