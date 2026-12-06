// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func guardedMux(t *testing.T) (*webGuard, http.Handler) {
	t.Helper()
	g, err := newWebGuard("kittemplate", 8765)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("page")) })                        // ignore: test handler
	mux.HandleFunc("/api/delete", requireJSON(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("done")) })) // ignore: test handler
	return g, g.wrap(mux)
}

func call(h http.Handler, method, target, host string, cookie *http.Cookie, contentType string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader("{}"))
	r.Host = host
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestGuardKeyIsRandomAndLongEnough(t *testing.T) {
	a, _ := newWebGuard("x", 1) // ignore: crypto/rand does not fail here
	b, _ := newWebGuard("x", 1) // ignore: same
	if len(a.key) != 2*guardKeyBytes || a.key == b.key {
		t.Fatal("the key must be 32 random bytes, new each time")
	}
}

func TestGuardListensOnLoopbackOnly(t *testing.T) {
	if guardListenAddr(8765) != "127.0.0.1:8765" {
		t.Fatal(guardListenAddr(8765))
	}
}

func TestGuardRefusesForeignHostEvenWithKey(t *testing.T) {
	g, h := guardedMux(t)
	if w := call(h, "GET", "/?t="+g.key, "evil.example:8765", nil, ""); w.Code != http.StatusForbidden {
		t.Fatalf("foreign host: %d", w.Code)
	}
}

func TestGuardRefusesWithoutKey(t *testing.T) {
	_, h := guardedMux(t)
	for _, target := range []string{"/", "/api/delete", "/?t=wrong"} {
		if w := call(h, "GET", target, "127.0.0.1:8765", nil, ""); w.Code != http.StatusForbidden {
			t.Errorf("%s without key: %d", target, w.Code)
		}
	}
}

func TestGuardKeyInAddressBecomesCookie(t *testing.T) {
	g, h := guardedMux(t)
	w := call(h, "GET", "/?t="+g.key, "localhost:8765", nil, "")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("want a redirect to the bare address, got %d %q", w.Code, w.Header().Get("Location"))
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "kittemplate_8765" || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie: %+v", cookies)
	}
	if w := call(h, "GET", "/", "127.0.0.1:8765", cookies[0], ""); w.Code != http.StatusOK {
		t.Fatalf("with the cookie: %d", w.Code)
	}
}

func TestChangingRequestsNeedPOSTWithJSON(t *testing.T) {
	g, h := guardedMux(t)
	c := &http.Cookie{Name: g.cookie, Value: g.key}
	if w := call(h, "GET", "/api/delete", "127.0.0.1:8765", c, ""); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", w.Code)
	}
	if w := call(h, "POST", "/api/delete", "127.0.0.1:8765", c, "application/x-www-form-urlencoded"); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("a form: %d", w.Code)
	}
	if w := call(h, "POST", "/api/delete", "127.0.0.1:8765", c, "application/json; charset=utf-8"); w.Code != http.StatusOK {
		t.Errorf("JSON: %d", w.Code)
	}
}
