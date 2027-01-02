// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"
)

// another is a second browser on the same computer: no key, no cookies.
func (p *page) another() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, Timeout: 30 * time.Second}
}

func (p *page) knock(c *http.Client, origin, password string) (int, string) {
	p.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, p.base+"/door", strings.NewReader(url.Values{"password": {password}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept-Language", "en")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := c.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func TestDoorBeforeTheFirstMasterPassword(t *testing.T) {
	p := start(t)
	c := p.another()
	resp, err := c.Get(p.base + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || strings.Contains(string(body), "<form") {
		t.Fatalf("without a master password the door must not ask: %d %s", resp.StatusCode, body)
	}
	if code, body := p.knock(c, p.base, "anything at all"); strings.Contains(body, "<form") || code != http.StatusForbidden {
		t.Fatalf("posting before the setup: %d", code)
	}
}

func TestDoorOpensAnotherBrowser(t *testing.T) {
	p := start(t)
	p.enter()
	if code, _ := p.post("/api/setup", map[string]string{"password": master}); code != http.StatusOK {
		t.Fatalf("setup: %d", code)
	}
	c := p.another()

	resp, err := c.Get(p.base + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), `action="/door"`) {
		t.Fatalf("the door must ask for the master password: %d %s", resp.StatusCode, body)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "script") {
		t.Fatalf("door CSP: %q", csp)
	}

	// Another site in the same browser posts the form: refused, no key.
	if _, body := p.knock(c, "http://evil.example", master); !strings.Contains(body, "must be sent from this page") {
		t.Fatalf("a form of another site went through: %s", body)
	}
	if _, body := p.knock(c, "", master); !strings.Contains(body, "must be sent from this page") {
		t.Fatalf("a form without Origin went through: %s", body)
	}
	if _, body := p.knock(c, "null", master); !strings.Contains(body, "must be sent from this page") {
		t.Fatalf("a form with Origin null and no Sec-Fetch-Site went through: %s", body)
	}
	if code, _ := apiState(t, c, p.base); code != http.StatusForbidden {
		t.Fatalf("refused forms must not let in: %d", code)
	}

	// Wrong password: the door again, with the reason.
	if _, body := p.knock(c, p.base, "wrong password!"); !strings.Contains(body, "Wrong master password") {
		t.Fatalf("wrong password: %s", body)
	}

	// The right one: key and session, the page is open.
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if code, _ := p.knock(c, p.base, master); code != http.StatusSeeOther {
		t.Fatalf("right password: %d", code)
	}
	c.CheckRedirect = nil
	code, state := apiState(t, c, p.base)
	if code != http.StatusOK || !strings.Contains(state, `"unlocked":true`) {
		t.Fatalf("after the door: %d %s", code, state)
	}
}

func TestDoorBrakes(t *testing.T) {
	p := start(t)
	p.enter()
	p.post("/api/setup", map[string]string{"password": master})
	c := p.another()
	for i := 0; i < 5; i++ {
		p.knock(c, p.base, "wrong password!")
	}
	if _, body := p.knock(c, p.base, master); !strings.Contains(body, "Too many wrong tries") {
		t.Fatalf("the brake must hold the right password back too: %s", body)
	}
}

func apiState(t *testing.T, c *http.Client, base string) (int, string) {
	t.Helper()
	resp, err := c.Get(base + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}
