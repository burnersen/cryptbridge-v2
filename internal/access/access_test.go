// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package access

import (
	"errors"
	"strings"
	"testing"
)

func TestPasswords(t *testing.T) {
	h, err := HashPassword("a good password")
	if err != nil || !strings.HasPrefix(h, "argon2id$") {
		t.Fatal(h, err)
	}
	if !CheckPassword(h, "a good password") || CheckPassword(h, "a good passwort") || CheckPassword("broken", "x") {
		t.Fatal("check")
	}
	if _, err := HashPassword("short"); !errors.Is(err, ErrPassword) {
		t.Fatal("a short password must be refused")
	}
	accounts := []Account{{Name: "Anna", Hash: h}}
	if a, ok := Find(accounts, " anna ", "a good password"); !ok || a.Name != "Anna" {
		t.Fatal("name is case-insensitive")
	}
	if _, ok := Find(accounts, "Bob", "a good password"); ok {
		t.Fatal("unknown name")
	}
	for _, bad := range []string{"", "  ", "a/b", "<b>", strings.Repeat("x", 41), "tab\there"} {
		if _, err := CleanName(bad); err == nil {
			t.Errorf("name %q accepted", bad)
		}
	}
}

// The ticks of vault-player: a ticked folder brings everything along,
// single things can be left out, the nearest rule decides.
func TestTicks(t *testing.T) {
	a := Account{}
	if a.Allowed("v", "Films/A.mp4") || a.SeesVault("v") {
		t.Fatal("a new account sees nothing")
	}
	a.Set("v", "Films", true)
	a.Set("v", "/Films/Horror/", false)
	a.Set("v", "Films/Horror/Ok.mp4", true)
	for p, want := range map[string]bool{
		"Films": true, "Films/A.mp4": true, "Films/New/later.mp4": true,
		"Films/Horror": false, "Films/Horror/Bad.mp4": false, "Films/Horror/Ok.mp4": true,
		"Filmsx/A.mp4": false, "Music": false, "": false,
	} {
		if a.Allowed("v", p) != want {
			t.Errorf("%q: want %v", p, want)
		}
	}
	if a.Allowed("w", "Films/A.mp4") {
		t.Error("another vault")
	}
	if !a.Reachable("v", "") || !a.Reachable("v", "Films/Horror") || a.Reachable("v", "Music") || !a.SeesVault("v") {
		t.Error("reachable")
	}
	if a.StateOf("v", "") != Partly || a.StateOf("v", "Films") != Partly || a.StateOf("v", "Films/Horror") != Partly ||
		a.StateOf("v", "Films/Horror/Ok.mp4") != Shared || a.StateOf("v", "Music") != Hidden {
		t.Error("states")
	}

	// Ticking a folder again decides for everything in it.
	a.Set("v", "Films", true)
	if len(a.Rules) != 1 || !a.Allowed("v", "Films/Horror/Bad.mp4") || a.StateOf("v", "Films") != Shared {
		t.Fatalf("rules %+v", a.Rules)
	}
	a.Set("v", "Films", false)
	if len(a.Rules) != 0 {
		t.Fatalf("an unticked folder without a tick above needs no rule: %+v", a.Rules)
	}

	// Renaming keeps the ticks.
	a.Set("v", "Films/Old", true)
	if !a.Moved("v", "Films", "w", "Movies") || !a.Allowed("w", "Movies/Old/x.mp4") || a.Allowed("v", "Films/Old/x.mp4") {
		t.Fatalf("moved %+v", a.Rules)
	}
	a.ForgetVault("w")
	if len(a.Rules) != 0 {
		t.Fatal("forget")
	}
	if !(Account{Admin: true}).Allowed("v", "anything") {
		t.Fatal("administrators see everything")
	}
}
