// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"io"
	"net/http"
	"testing"
)

// A bookmark asks for the icons without the key; nothing else gets through.
func TestIconsWithoutTheKey(t *testing.T) {
	p, _ := vaultPage(t)
	get := func(path string) (int, string, []byte) {
		resp, err := http.Get(p.base + path) // a client without the cookie
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header.Get("Content-Type"), body
	}
	for path, ctype := range map[string]string{"/favicon.ico": "image/x-icon", "/apple-touch-icon.png": "image/png", "/assets/icon-192.png": "image/png"} {
		if code, got, body := get(path); code != http.StatusOK || got != ctype || len(body) < 100 {
			t.Errorf("%s: %d %s %d bytes", path, code, got, len(body))
		}
	}
	for _, path := range []string{"/assets/app.js", "/api/state", "/favicon.ico?x=1"} {
		if code, _, _ := get(path); code == http.StatusOK {
			t.Errorf("%s without the key: %d", path, code)
		}
	}
	// The address for other devices (a server behind its proxy) too.
	d := newDevice(t, p, RemoteOptions{Hosts: []string{"vault.example.org"}})
	for _, path := range []string{"/favicon.ico", "/apple-touch-icon.png"} {
		if code, body := d.get(path); code != http.StatusOK || len(body) < 100 {
			t.Errorf("other device %s: %d", path, code)
		}
	}
}
