// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package library

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/keyring"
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
	if err := l2.HideAll(); err != nil {
		t.Fatal(err)
	}
	if got := l2.Continue(10); len(got) != 0 {
		t.Fatalf("after HideAll: %+v", got)
	}
	l3, _ := Load(path, k)
	if got := l3.Continue(10); len(got) != 0 {
		t.Fatalf("HideAll not kept: %+v", got)
	}
	if it, _ := l3.Get("v", "Films/Started.mp4"); it.Position != 600 || !it.Started() {
		t.Fatal("HideAll must keep the positions")
	}
	if it, _ := l3.Get("v", "Films/Peeked.mp4"); it.Started() {
		t.Fatal("a look into a film is not a start")
	}
	if it, _ := l3.Get("v", "Films/Almost done.mp4"); !it.Seen || !it.Started() {
		t.Fatal("a film watched to the end")
	}
	l2.Set("v", "Films/Again.mp4", 300, 6000, now.Add(4*time.Minute))
	if got := l2.Continue(10); len(got) != 1 {
		t.Fatalf("a film started after HideAll: %+v", got)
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

func TestPositionsFollowAMove(t *testing.T) {
	dir := t.TempDir()
	k, err := keyring.Create(filepath.Join(dir, "k.json"), "master password")
	if err != nil {
		t.Fatal(err)
	}
	l, _ := Load(filepath.Join(dir, "library.bin"), k)
	now := time.Now()
	l.Set("v", "Films/a.mp4", 100, 1000, now)
	l.Set("v", "Films/Sub/b.mp4", 200, 1000, now)
	l.Set("v", "Films2/c.mp4", 300, 1000, now)
	if err := l.Moved("v", "Films", "w", "Old/Films"); err != nil {
		t.Fatal(err)
	}
	if it, ok := l.Get("w", "Old/Films/Sub/b.mp4"); !ok || it.Position != 200 {
		t.Fatalf("b: %+v %v", it, ok)
	}
	if _, ok := l.Get("w", "Old/Films/a.mp4"); !ok {
		t.Fatal("a did not follow")
	}
	if _, ok := l.Get("v", "Films2/c.mp4"); !ok {
		t.Fatal("a folder with the same start moved too")
	}
	if _, ok := l.Get("v", "Films/a.mp4"); ok {
		t.Fatal("the old place is still there")
	}
}

// slowSealer stands for a disk that takes long to write (a film filling the
// cache): Seal waits until release is closed.
type slowSealer struct {
	started chan struct{}
	release chan struct{}
}

func (s *slowSealer) Seal(_ string, plain []byte) ([]byte, error) {
	select {
	case s.started <- struct{}{}:
	default:
	}
	<-s.release
	return plain, nil
}

func (s *slowSealer) Unseal(_ string, data []byte) ([]byte, error) { return data, nil }

// Opening a film reads its position: that must not wait for a slow write
// of the list (the films stayed at "Opening …" on a busy server).
func TestReadingDoesNotWaitForTheDisk(t *testing.T) {
	s := &slowSealer{started: make(chan struct{}, 1), release: make(chan struct{})}
	l, err := Load(filepath.Join(t.TempDir(), "library.bin"), s)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- l.Set("v", "a.mp4", 100, 1000, time.Now()) }()
	<-s.started
	got := make(chan Item, 1)
	go func() { it, _ := l.Get("v", "a.mp4"); got <- it }()
	select {
	case it := <-got:
		if it.Position != 100 {
			t.Errorf("position %v, want 100", it.Position)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Get waited for the write")
	}
	if len(l.Continue(10)) != 1 {
		t.Error("Continue should see the new position")
	}
	close(s.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
