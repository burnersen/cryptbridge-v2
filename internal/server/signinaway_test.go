// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"net/http"
	"testing"
)

// Without a sign-in of rclone waiting, the page gets no link, and an
// address pasted back is checked before it goes anywhere.
func TestSignInFromAnotherComputer(t *testing.T) {
	p := start(t)
	p.enter()
	p.mustPost("/api/setup", map[string]string{"password": master})

	code, body := p.get("/api/remotes/signinlink")
	var link map[string]string
	if code != http.StatusOK || json.Unmarshal(body, &link) != nil || link["url"] != "" {
		t.Fatalf("link: %d %s", code, body)
	}
	for _, pasted := range []string{"", "https://evil.example.org/?state=x&code=y", "http://127.0.0.1:53682/elsewhere?state=x", "http://127.0.0.1:8080/?state=x"} {
		if code, out := p.post("/api/remotes/return", map[string]string{"url": pasted}); code != http.StatusBadRequest {
			t.Fatalf("%q: %d %v", pasted, code, out)
		}
	}
	// The right form, but no sign-in waits.
	if code, out := p.post("/api/remotes/return", map[string]string{"url": "http://127.0.0.1:53682/?state=x&code=y"}); code != http.StatusConflict {
		t.Fatalf("nothing waits: %d %v", code, out)
	}
}
