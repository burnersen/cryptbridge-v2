// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A browser with the cookies of 0.73 comes in and has the new ones then.
func TestCookiesOfBeforeTheRename(t *testing.T) {
	g, err := loadGuard(t.TempDir()+"/page.key", 47823)
	if err != nil {
		t.Fatal(err)
	}
	no := func(*http.Request) bool { return false }
	page := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(themeCookie); err != nil || c.Value != "dark" {
			t.Errorf("theme: %v %v", c, err)
		}
		if _, err := r.Cookie(sessionCookie); err == nil {
			t.Error("a session of before counts")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	door := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }
	h := renewCookies(g.wrap(page, door, no), no)
	ask := func(cookies map[string]string) *http.Response {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:47823/", nil)
		for n, v := range cookies {
			r.AddCookie(&http.Cookie{Name: n, Value: v})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Result()
	}
	old := map[string]string{"cb2_47823": g.key, "cb2_theme": "dark", "cb2_session": "x", "cb2_device_owner": "token"}
	res := ask(old)
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("status %d", res.StatusCode)
	}
	now := map[string]string{}
	gone := 0
	for _, c := range res.Cookies() {
		if c.MaxAge < 0 {
			gone++
			continue
		}
		now[c.Name] = c.Value
		if c.HttpOnly == (c.Name == themeCookie) {
			t.Errorf("%s: HttpOnly %v", c.Name, c.HttpOnly)
		}
	}
	if gone != len(old) || len(now) != 3 || now["cc_47823"] != g.key || now["cc_device_owner"] != "token" {
		t.Fatalf("%d gone, now %v", gone, now)
	}
	if res := ask(now); res.StatusCode != http.StatusNoContent || len(res.Cookies()) != 0 {
		t.Fatalf("with the new ones: %d %v", res.StatusCode, res.Cookies())
	}
	if res := ask(map[string]string{"cb2_47823": "wrong"}); res.StatusCode != http.StatusForbidden {
		t.Fatalf("a wrong key: %d", res.StatusCode)
	}
}
