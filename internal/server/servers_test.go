// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestRescueFile(t *testing.T) {
	p, _ := vaultPage(t)
	code, body := p.get("/api/rescue")
	if code != http.StatusOK || !strings.HasPrefix(string(body), "<!DOCTYPE html>") || !strings.Contains(string(body), "CryptBridge Rescue") {
		t.Fatalf("rescue: %d, %d bytes", code, len(body))
	}
}

func TestOtherServers(t *testing.T) {
	p, _ := vaultPage(t)
	if code, body := p.get("/api/servers"); code != http.StatusOK || !strings.Contains(string(body), `"servers":[]`) {
		t.Fatalf("empty: %d %s", code, body)
	}
	out := p.mustPost("/api/servers", map[string]any{"servers": []map[string]string{
		{"name": "  My   server ", "url": "https://vault.example.org"},
		{"name": "", "url": "http://192.168.1.20:47824/?t=secret#x"},
	}})
	list := out["servers"].([]any)
	first, second := list[0].(map[string]any), list[1].(map[string]any)
	if first["name"] != "My server" || first["url"] != "https://vault.example.org/" || second["name"] != "192.168.1.20" || second["url"] != "http://192.168.1.20:47824/" {
		t.Fatalf("saved: %v", list)
	}
	// Kept in the settings file: a new start reads them.
	if got := p.srv.loadPrefs().Servers; len(got) != 2 || got[0].Name != "My server" {
		t.Fatalf("after a restart: %v", got)
	}
	for _, bad := range []string{"javascript:alert(1)", "ftp://example.org/", "https://user:pw@example.org/", "https://", "example.org", "https://vault.example.org"} {
		list := []map[string]string{{"name": "My server", "url": "https://vault.example.org"}, {"name": "x", "url": bad}}
		if code, _ := p.post("/api/servers", map[string]any{"servers": list}); code != http.StatusBadRequest {
			t.Errorf("%q: %d", bad, code)
		}
	}
	if code, _ := p.post("/api/servers", map[string]any{"servers": []map[string]string{{"name": strings.Repeat("n", 61), "url": "https://a.example.org"}}}); code != http.StatusBadRequest {
		t.Errorf("long name: %d", code)
	}
	p.mustPost("/api/servers", map[string]any{"servers": []map[string]string{}})
	if code, body := p.get("/api/servers"); code != http.StatusOK || !strings.Contains(string(body), `"servers":[]`) {
		t.Fatalf("emptied: %d %s", code, body)
	}
}

func TestProblemReport(t *testing.T) {
	p, _ := vaultPage(t)
	code, body := p.get("/api/report")
	if code != http.StatusOK || !strings.Contains(string(body), "CryptBridge-v2 problem report") || !strings.Contains(string(body), "apiReport") {
		t.Fatalf("report: %d %s", code, body)
	}
}
