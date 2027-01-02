// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package keyring

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/vault"
)

const pw = "master password 1"

func TestCreateOpenUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keyring.json")
	k, err := Create(path, pw)
	if err != nil {
		t.Fatal(err)
	}
	err = k.Update(func(d *Data) error {
		d.Vaults = append(d.Vaults, Vault{ID: "a", Name: "Films", Keys: vault.Keys{Password: "secret-vault-pw", Salt: "secret-salt"}})
		d.Remotes["pcloud"] = map[string]string{"type": "pcloud", "token": "secret-token"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	k2, err := Open(path, pw)
	if err != nil {
		t.Fatal(err)
	}
	d := k2.Data()
	if len(d.Vaults) != 1 || d.Vaults[0].Keys.Salt != "secret-salt" || d.Remotes["pcloud"]["token"] != "secret-token" {
		t.Fatalf("data did not survive: %+v", d)
	}
	if _, err := Open(path, "wrong password"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password: got %v", err)
	}
	if _, err := Create(path, pw); !errors.Is(err, ErrExists) {
		t.Fatalf("second create: got %v", err)
	}
}

// Promise: no key, salt, token or the master password is readable in the file.
func TestNothingSecretIsReadableOnDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keyring.json")
	k, _ := Create(path, pw)
	k.Update(func(d *Data) error {
		d.Vaults = append(d.Vaults, Vault{Keys: vault.Keys{Password: "secret-vault-pw", Salt: "secret-salt"}})
		return nil
	})
	k.Update(func(d *Data) error { return nil }) // makes the .bak
	for _, f := range []string{path, path + ".bak"} {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"secret-vault-pw", "secret-salt", pw} {
			if bytes.Contains(raw, []byte(secret)) {
				t.Errorf("%s contains %q", filepath.Base(f), secret)
			}
		}
	}
}

func TestFailedUpdateKeepsOldData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keyring.json")
	k, _ := Create(path, pw)
	k.Update(func(d *Data) error { d.Vaults = []Vault{{ID: "keep"}}; return nil })
	boom := errors.New("boom")
	if err := k.Update(func(d *Data) error { d.Vaults = nil; return boom }); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if len(k.Data().Vaults) != 1 {
		t.Fatal("a failed change must not touch the data")
	}
}

func TestChangePasswordAndCheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keyring.json")
	k, _ := Create(path, pw)
	if !k.CheckPassword(pw) || k.CheckPassword("nope nope") {
		t.Fatal("CheckPassword")
	}
	if err := k.ChangePassword("short"); !errors.Is(err, ErrShortPassword) {
		t.Fatal(err)
	}
	if err := k.ChangePassword("new master password"); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path, pw); !errors.Is(err, ErrWrongPassword) {
		t.Fatal("old password still opens")
	}
	if _, err := Open(path, "new master password"); err != nil {
		t.Fatal(err)
	}
}

func TestSealSeparatesLabels(t *testing.T) {
	k, _ := Create(filepath.Join(t.TempDir(), "k.json"), pw)
	box, err := k.Seal("library", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := k.Unseal("library", box); err != nil || string(got) != "hello" {
		t.Fatal(got, err)
	}
	if _, err := k.Unseal("other", box); err == nil {
		t.Fatal("a sealed box must not open with another label")
	}
}

func TestShortPasswordAndReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keyring.json")
	if _, err := Create(path, "1234567"); !errors.Is(err, ErrShortPassword) {
		t.Fatal(err)
	}
	Create(path, pw)
	aside, err := Reset(path, time.Date(2026, 12, 6, 14, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if Exists(path) || !Exists(aside) {
		t.Fatal("reset must move the file aside, not delete it")
	}
}
