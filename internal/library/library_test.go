// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package library

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/burnersen/vault-player-go/internal/keyring"
)

func TestContinueWatching(t *testing.T) {
	dir := t.TempDir()
	k, err := keyring.Create(filepath.Join(dir, "k.json"), "master password")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "library.bin")
	l, _ := Load(path, k)
	now := time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)
	l.Set("v", "Films/Started.mp4", 600, 6000, now)
	l.Set("v", "Films/Almost done.mp4", 5500, 6000, now.Add(time.Minute))
	l.Set("v", "Films/Peeked.mp4", 5, 6000, now.Add(2*time.Minute))
	l.Set("v", "Films/Newer.mp4", 100, 0, now.Add(3*time.Minute))

	l2, err := Load(path, k)
	if err != nil {
		t.Fatal(err)
	}
	got := l2.Continue(10)
	if len(got) != 2 || got[0].Path != "Films/Newer.mp4" || got[1].Path != "Films/Started.mp4" {
		t.Fatalf("continue: %+v", got)
	}
	l2.Hide("v", "Films/Newer.mp4")
	if got := l2.Continue(10); len(got) != 1 {
		t.Fatalf("after hide: %+v", got)
	}
	if it, _ := l2.Get("v", "Films/Newer.mp4"); it.Position != 100 {
		t.Fatal("hiding must keep the position")
	}
	l2.ForgetVault("v")
	if got := l2.Continue(10); len(got) != 0 {
		t.Fatal("ForgetVault")
	}
}

// Promise: file names of the vaults are never readable on disk.
func TestNamesAreEncryptedOnDisk(t *testing.T) {
	dir := t.TempDir()
	k, _ := keyring.Create(filepath.Join(dir, "k.json"), "master password")
	path := filepath.Join(dir, "library.bin")
	l, _ := Load(path, k)
	l.Set("v", "Films/Secret Name.mp4", 600, 6000, time.Now())
	raw, _ := os.ReadFile(path)
	if bytes.Contains(raw, []byte("Secret Name")) {
		t.Fatal("file name readable on disk")
	}
}
