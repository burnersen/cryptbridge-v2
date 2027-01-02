// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"net/http"
	"testing"

	"github.com/burnersen/CryptCentral/internal/userr"
)

func TestAccountsInTheKeyring(t *testing.T) {
	a, _, vaultID, _ := testApp(t)
	acc, err := a.AddAccount(" Anna ", "four short easy words", false)
	if err != nil || acc.Name != "Anna" {
		t.Fatal(acc, err)
	}
	if _, err := a.AddAccount("anna", "another password", false); userr.Status(err) != http.StatusConflict {
		t.Fatalf("same name: %v", err)
	}
	if _, err := a.AddAccount("Bob", "short", false); userr.Status(err) != http.StatusBadRequest {
		t.Fatalf("short password: %v", err)
	}
	if _, ok := a.SignIn("ANNA", "four short easy words"); !ok {
		t.Fatal("sign in")
	}
	if _, ok := a.SignIn("Anna", "wrong words"); ok {
		t.Fatal("wrong password")
	}

	if err := a.Tick(acc.ID, vaultID, "Films", true); err != nil {
		t.Fatal(err)
	}
	if err := a.Tick(acc.ID, "nothere", "Films", true); userr.Status(err) != http.StatusNotFound {
		t.Fatalf("unknown vault: %v", err)
	}
	a.TicksMoved(vaultID, "Films", vaultID, "Movies")
	got, _ := a.Account(acc.ID)
	if !got.Allowed(vaultID, "Movies/x.mp4") || got.Allowed(vaultID, "Films/x.mp4") {
		t.Fatalf("ticks after the move: %+v", got.Rules)
	}
	list, _ := a.Accounts()
	if len(list) != 1 || list[0].Vaults != 1 {
		t.Fatalf("list %+v", list)
	}

	if err := a.SetAccountPassword(acc.ID, "a new password here"); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.SignIn("Anna", "a new password here"); !ok {
		t.Fatal("new password")
	}
	if err := a.RenameAccount(acc.ID, "Anna B"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetAccountAdmin(acc.ID, true); err != nil {
		t.Fatal(err)
	}

	// Removing the vault takes its ticks along.
	if err := a.RemoveVault(vaultID); err != nil {
		t.Fatal(err)
	}
	got, _ = a.Account(acc.ID)
	if len(got.Rules) != 0 || !got.Admin || got.Name != "Anna B" {
		t.Fatalf("after removing the vault: %+v", got)
	}
	if err := a.RemoveAccount(acc.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.RemoveAccount(acc.ID); userr.Status(err) != http.StatusNotFound {
		t.Fatal(err)
	}
}
