// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/burnersen/CryptCentral/internal/firstcb"
)

func TestSettingsOfTheFirstCryptBridgeAreTakenOver(t *testing.T) {
	p, _ := vaultPage(t)
	file := filepath.Join(t.TempDir(), "settings.dat")
	oldPath, oldOpen := firstcbPath, firstcb.Unprotect
	firstcbPath = func() string { return file }
	// Windows' protection is left out: the "protected" part is the JSON.
	firstcb.Unprotect = func(b []byte) ([]byte, error) { return append([]byte(nil), b...), nil }
	t.Cleanup(func() { firstcbPath, firstcb.Unprotect = oldPath, oldOpen })

	if code, body := p.get("/api/import/first"); code != http.StatusOK || !strings.Contains(string(body), `"found":false`) {
		t.Fatalf("nothing there: %d %s", code, body)
	}
	if code, _ := p.post("/api/import/first", map[string]string{}); code != http.StatusNotFound {
		t.Fatalf("import of nothing: %d", code)
	}

	folder := filepath.Join(t.TempDir(), "Stick")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	settings, err := json.Marshal(map[string]any{
		"accounts": []map[string]any{{"id": "a1", "service": "pcloud", "name": "My pCloud",
			"remote": map[string]string{"type": "pcloud", "token": `{"access_token":"t","token_type":"bearer","expiry":"0001-01-01T00:00:00Z"}`}}},
		"vaults": []map[string]any{{"id": "v1", "name": "Stick", "kind": "local", "config": map[string]any{
			"path": folder, "filenameEncryption": "standard", "directoryNameEncryption": true, "filenameEncoding": "base32", "password": "old key", "password2": "old salt"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append([]byte("CryptBridge-Settings-3\n"), settings...), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, body := p.get("/api/import/first"); code != http.StatusOK || !strings.Contains(string(body), `"found":true`) || !strings.Contains(string(body), `"locked":false`) {
		t.Fatalf("found: %d %s", code, body)
	}
	out := p.mustPost("/api/import/first", map[string]string{})
	clouds, vaults := out["clouds"].([]any), out["vaults"].([]any)
	if len(clouds) != 1 || clouds[0] != "my-pcloud" || len(vaults) != 1 || vaults[0].(map[string]any)["name"] != "Stick" {
		t.Fatalf("taken over: %v", out)
	}
	// The old file is only read.
	if got, _ := os.ReadFile(file); !strings.HasSuffix(string(got), string(settings)) {
		t.Fatal("the settings of the first CryptBridge were changed")
	}
	// A second time takes nothing twice.
	again := p.mustPost("/api/import/first", map[string]string{})
	if len(again["clouds"].([]any)) != 0 || len(again["vaults"].([]any)) != 0 {
		t.Fatalf("second time: %v", again)
	}
}
