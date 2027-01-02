// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/burnersen/CryptCentral/internal/app"
)

func TestUnlockUnattended(t *testing.T) {
	dir := t.TempDir()
	creds := filepath.Join(dir, "creds")
	if err := os.Mkdir(creds, 0o700); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	var stdout, stderr bytes.Buffer
	out := &output{stdout: &stdout, stderr: &stderr}
	open := func() *app.App {
		a := app.New(context.Background(), app.Options{DataDir: filepath.Join(dir, "data"), CacheMax: 1 << 30, MountDir: filepath.Join(dir, "drives")}, log)
		t.Cleanup(a.Close)
		return a
	}

	// No service: nothing happens.
	t.Setenv("CREDENTIALS_DIRECTORY", "")
	if a := open(); unlockUnattended(a, log, out) || a.Unlocked() {
		t.Fatal("unlocked without a service")
	}
	// A service without the credential: the page asks as usual.
	t.Setenv("CREDENTIALS_DIRECTORY", creds)
	if a := open(); unlockUnattended(a, log, out) || a.Unlocked() {
		t.Fatal("unlocked without a credential")
	}
	// The first start makes the keyring with it, every later one opens it.
	if err := os.WriteFile(filepath.Join(creds, "master"), []byte("a long master password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		a := open()
		if !unlockUnattended(a, log, out) || !a.Unlocked() {
			t.Fatalf("start %d: not unlocked (%s)", i, stderr.String())
		}
		a.Close()
	}
	// A changed master password: a service, still locked, with a warning.
	if err := os.WriteFile(filepath.Join(creds, "master"), []byte("another master password"), 0o600); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if a := open(); !unlockUnattended(a, log, out) || a.Unlocked() || !bytes.Contains(stderr.Bytes(), []byte("cryptcentral-setup master")) {
		t.Fatalf("wrong credential: unlocked=%v, %q", a.Unlocked(), stderr.String())
	}
}
