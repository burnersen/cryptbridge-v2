// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestFirstSteps(t *testing.T) {
	p, _ := vaultPage(t)
	if code, body := p.get("/api/firststeps"); code != http.StatusOK || !strings.Contains(string(body), `"hidden":false`) || !strings.Contains(string(body), `"sheet":false`) {
		t.Fatalf("new: %d %s", code, body)
	}
	p.mustPost("/api/firststeps", map[string]any{"sheet": true})
	p.mustPost("/api/firststeps", map[string]any{"hidden": true})
	if _, body := p.get("/api/firststeps"); !strings.Contains(string(body), `"hidden":true`) || !strings.Contains(string(body), `"sheet":true`) {
		t.Fatalf("marked: %s", body)
	}
	// Kept in the settings file: a new start reads them.
	if got := p.srv.loadPrefs().FirstSteps; !got.Hidden || !got.Sheet {
		t.Fatalf("after a restart: %+v", got)
	}
	// The menu brings the card back; the sheet stays marked.
	p.mustPost("/api/firststeps", map[string]any{"hidden": false})
	if got := p.srv.loadPrefs().FirstSteps; got.Hidden || !got.Sheet {
		t.Fatalf("shown again: %+v", got)
	}
}
