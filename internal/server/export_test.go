// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"net/http"
	"strings"
	"testing"
)

// TestExportThroughThePage: the master password guards the export, the
// file's own password opens it, and a wrong one does not lock the page.
func TestExportThroughThePage(t *testing.T) {
	p, id := vaultPage(t)
	if code, _ := p.post("/api/vaults/export", map[string]any{"ids": []string{id}, "master": "wrong", "password": "file password 1"}); code != http.StatusUnauthorized {
		t.Fatalf("wrong master password: %d", code)
	}
	p.srv.brake.succeeded() // no waiting in the test
	out := p.mustPost("/api/vaults/export", map[string]any{"ids": []string{id}, "master": master, "password": "file password 1"})
	name, _ := out["name"].(string)
	file, _ := out["content"].(string)
	if !strings.HasSuffix(name, ".cb2export") || file == "" {
		t.Fatalf("export: %v", out)
	}
	if strings.Contains(file, "vault password") {
		t.Fatal("the keys of the vault are in the clear")
	}
	if code, _ := p.post("/api/vaults/import/peek", map[string]string{"file": file, "password": "not it at all"}); code != http.StatusForbidden {
		t.Fatalf("wrong file password: %d, want 403", code)
	}
	peek := p.mustPost("/api/vaults/import/peek", map[string]string{"file": file, "password": "file password 1"})
	vaults, _ := peek["vaults"].([]any)
	if len(vaults) != 1 {
		t.Fatalf("peek: %v", peek)
	}
	if v := vaults[0].(map[string]any); v["name"] != "Films" || v["known"] != true {
		t.Fatalf("peek entry: %v", v)
	}
}
