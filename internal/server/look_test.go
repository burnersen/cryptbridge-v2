// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestLook(t *testing.T) {
	p, _ := vaultPage(t)
	if code, body := p.get("/api/look"); code != http.StatusOK || !strings.Contains(string(body), `"saved":false`) {
		t.Fatalf("nothing chosen yet: %d %s", code, body)
	}
	mine := map[string]string{"theme": "dark", "accent": "#2e7d32", "bar": "dark", "corners": "square", "tiles": "large", "actions": "left", "folders": "mixed"}
	p.mustPost("/api/look", map[string]any{"look": mine})
	if _, body := p.get("/api/look"); !strings.Contains(string(body), `"accent":"#2e7d32"`) || !strings.Contains(string(body), `"saved":true`) {
		t.Fatalf("kept: %s", body)
	}
	// Kept in the settings file: a new start reads it.
	if got := p.srv.loadPrefs().Looks[ownerLook]; got.Corners != "square" || got.Tiles != "large" {
		t.Fatalf("after a restart: %+v", got)
	}
	for _, bad := range []map[string]string{
		{"theme": "pink"}, {"accent": "red"}, {"accent": "#2E7D32"}, {"accent": "#12345"}, {"accent": "url(x)"},
		{"bar": "light"}, {"corners": "round"}, {"tiles": "huge"}, {"actions": "top"}, {"folders": "bottom"}, {"names": "fast"},
	} {
		if code, _ := p.post("/api/look", map[string]any{"look": bad}); code != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, code)
		}
	}
	for pace, want := range map[int]int{-11: http.StatusBadRequest, 11: http.StatusBadRequest, -10: http.StatusOK, 10: http.StatusOK} {
		if code, _ := p.post("/api/look", map[string]any{"look": map[string]any{"pace": pace}}); code != want {
			t.Errorf("pace %d: %d", pace, code)
		}
	}
	// Back to the standard is a choice too.
	p.mustPost("/api/look", map[string]any{"look": map[string]string{}})
	if _, body := p.get("/api/look"); !strings.Contains(string(body), `"accent":""`) || !strings.Contains(string(body), `"saved":true`) {
		t.Fatalf("standard: %s", body)
	}
	// What a damaged settings file holds does not reach the page.
	if got := cleanLooks(map[string]look{"a": {Accent: "x"}, "": {}, "b": {Theme: "dark"}}); len(got) != 1 || got["b"].Theme != "dark" {
		t.Fatalf("cleaned: %v", got)
	}
}
