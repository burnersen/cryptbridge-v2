// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/access"
)

// The owner hears of every try from elsewhere, an account only of its own;
// closing it is for oneself (0.66).
func TestNoticeOfTries(t *testing.T) {
	p, _ := vaultPage(t)
	clock := withClock(p)
	for _, name := range []string{"Anna", "Ben"} {
		if _, err := p.app.AddAccount(name, annaWords, false); err != nil {
			t.Fatal(err)
		}
	}
	server := farServer(t, p, true)
	const home, stranger = "203.0.113.7", "198.51.100.20"
	anna, _ := farDevice(server)
	if code, raw := anna.do(http.MethodPost, "/api/tries", m{}, farFrom(home)); code != http.StatusUnauthorized {
		t.Fatalf("without a sign-in: %d %s", code, raw)
	}
	ben, _ := farDevice(server)
	for d, name := range map[*device]string{anna: "Anna", ben: "Ben"} {
		if code, _ := clock.try(t, d, "/api/account/signin", m{"name": name, "password": annaWords}, home); code != http.StatusOK {
			t.Fatalf("%s: %d", name, code)
		}
	}
	type answer struct {
		Notice *access.TallyNotice
		Names  []string
		Master bool
	}
	ask := func(d *device, body m) (a answer) {
		t.Helper()
		var code int
		var raw []byte
		if d == nil { // the owner at the computer itself
			var got map[string]any
			code, got = p.post("/api/tries", body)
			raw, _ = json.Marshal(got) // it was JSON just now
		} else {
			code, raw = d.do(http.MethodPost, "/api/tries", body, farFrom(home))
		}
		if err := json.Unmarshal(raw, &a); code != http.StatusOK || err != nil {
			t.Fatalf("%d %s: %v", code, raw, err)
		}
		return a
	}
	for range 11 {
		d, _ := farDevice(server)
		clock.try(t, d, "/api/account/signin", m{"name": "Anna", "password": "wrong words here"}, stranger)
		clock.try(t, d, "/api/account/signin", m{"name": "Nobody", "password": "wrong words here"}, stranger)
	}
	if a := ask(nil, m{}); a.Notice == nil || a.Notice.Wrong != 22 || a.Notice.Places != 1 || a.Notice.Own || len(a.Names) != 0 || a.Master {
		t.Errorf("the owner: %+v %+v", a, a.Notice)
	}
	if a := ask(anna, m{}); a.Notice != nil {
		t.Errorf("Anna after 11 tries: %+v", a.Notice)
	}
	// The right one after all that.
	d, _ := farDevice(server)
	if code, _ := clock.try(t, d, "/api/account/signin", m{"name": "Anna", "password": annaWords}, stranger); code != http.StatusOK {
		t.Fatalf("the right password: %d", code)
	}
	for who, d := range map[string]*device{"owner": nil, "Anna": anna} {
		a := ask(d, m{})
		if a.Notice == nil || a.Notice.In == 0 {
			t.Fatalf("%s does not hear that somebody came in: %+v", who, a.Notice)
		}
		if who == "owner" && fmt.Sprint(a.Names) != "[Anna]" {
			t.Errorf("whose password: %v", a.Names)
		}
	}
	if a := ask(ben, m{}); a.Notice != nil {
		t.Errorf("Ben hears of Anna: %+v", a.Notice)
	}
	if a := ask(anna, m{"until": ask(anna, m{}).Notice.Until}); a.Notice != nil {
		t.Errorf("closed, and still there: %+v", a.Notice)
	}
	if a := ask(nil, m{}); a.Notice == nil {
		t.Error("Anna closed the notice of the owner")
	}
}

// A second step that stopped a stranger: the master password is known to them.
func TestNoticeOfAStoppedStranger(t *testing.T) {
	p, _ := vaultPage(t)
	clock := withClock(p)
	server := farServer(t, p, true)
	mine, _ := farDevice(server)
	if code, _ := clock.try(t, mine, "/api/owner/unlock", m{"password": master}, "203.0.113.7"); code != http.StatusOK {
		t.Fatalf("the owner: %d", code)
	}
	_, spare := mine.setUp(master, farFrom("203.0.113.7"))
	d, _ := farDevice(server)
	clock.try(t, d, "/api/owner/unlock", m{"password": master}, "198.51.100.20") // asked for a code, and gone
	clock.move(time.Hour)
	p.mustPost("/api/unlock", m{"password": master}) // the second step signed it out
	_, got := p.post("/api/tries", m{})
	if n, _ := got["notice"].(map[string]any); n == nil || n["coded"] == nil || got["master"] != true {
		t.Fatalf("%v", got)
	}
	// Who types the code after it was no stranger.
	if code, _ := clock.try(t, d, "/api/owner/unlock", m{"password": master, "code": spare[0]}, "198.51.100.20"); code != http.StatusOK {
		t.Fatalf("with the code: %d", code)
	}
	p.mustPost("/api/unlock", m{"password": master})
	if got := p.mustPost("/api/tries", m{}); got["notice"] != nil {
		t.Errorf("one's own way in: %v", got)
	}
}
