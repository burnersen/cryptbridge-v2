// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"

	_ "github.com/rclone/rclone/backend/crypt"
	_ "github.com/rclone/rclone/backend/local"

	"github.com/burnersen/CryptCentral/internal/folderid"
	"github.com/burnersen/CryptCentral/internal/userr"
	"github.com/burnersen/CryptCentral/internal/vault"
)

// stick stands in for the IDs of folders: a test says which volume the
// folder is on now, as if another stick was plugged in.
type stick struct {
	mu     sync.Mutex
	volume string
}

func (s *stick) of(path string) (folderid.ID, error) {
	if _, err := os.Stat(path); err != nil {
		return folderid.ID{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return folderid.ID{Volume: s.volume, Comparable: true}, nil
}

func (s *stick) plug(volume string) { s.mu.Lock(); s.volume = volume; s.mu.Unlock() }

func testApp(t *testing.T) (*App, *stick, string, string) {
	t.Helper()
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	a := New(ctx, Options{DataDir: dir, CacheMax: 1 << 30, MountDir: filepath.Join(dir, "drives")}, slog.New(slog.DiscardHandler))
	t.Cleanup(func() { a.Close(); cancel() })
	st := &stick{volume: "STICK-A"}
	a.identify = st.of
	if err := a.Setup("a long master password"); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(t.TempDir(), "Vault")
	v, err := a.CreateVault(ctx, VaultSpec{Name: "Films", Location: vault.Location{Path: folder},
		Keys: vault.Keys{Password: "vault password", Salt: "vault salt"}})
	if err != nil {
		t.Fatal(err)
	}
	return a, st, v.ID, folder
}

func TestACopyOnAnotherStickIsNotOpened(t *testing.T) {
	a, st, id, _ := testApp(t)
	if _, err := a.Drive(id); err != nil {
		t.Fatalf("first open: %v", err)
	}
	k, _ := a.keyringOrErr()
	if v, _ := findVault(k.Data(), id); v.Folder == nil || v.Folder.Volume != "STICK-A" {
		t.Fatalf("the folder was not remembered: %+v", v.Folder)
	}
	a.closeDrive(id)

	// Another stick with a copy, under the same path.
	st.plug("STICK-B")
	_, err := a.Drive(id)
	if userr.Status(err) != http.StatusConflict {
		t.Fatalf("a copy must not open: %v", err)
	}
	if err := a.UseFolder(id); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Drive(id); err != nil {
		t.Fatalf("after Use this folder: %v", err)
	}
	if v, _ := findVault(k.Data(), id); v.Folder.Volume != "STICK-B" {
		t.Fatalf("the new folder was not remembered: %+v", v.Folder)
	}
}

func TestStickPulledWhileOpen(t *testing.T) {
	a, st, id, folder := testApp(t)
	if _, err := a.Drive(id); err != nil {
		t.Fatal(err)
	}
	// Pulled: the opened vault is closed at once.
	if err := os.Rename(folder, folder+"-away"); err != nil {
		t.Fatal(err)
	}
	a.watchOnce()
	a.mu.Lock()
	_, open := a.open[id]
	a.mu.Unlock()
	if open {
		t.Fatal("the vault must be closed when its folder is gone")
	}
	if _, err := a.Drive(id); userr.Status(err) != http.StatusNotFound {
		t.Fatalf("opening without the folder: %v", err)
	}
	if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("nothing may be made where the folder was")
	}
	// Back, but another folder was put in its place meanwhile on the same
	// path: closed again, with the problem kept.
	os.Rename(folder+"-away", folder)
	if _, err := a.Drive(id); err != nil {
		t.Fatalf("the stick is back: %v", err)
	}
	st.plug("STICK-C")
	a.watchOnce()
	if a.driveProblem(id) == nil {
		t.Fatal("a replaced folder must be reported")
	}
	a.mu.Lock()
	_, open = a.open[id]
	a.mu.Unlock()
	if open {
		t.Fatal("a replaced folder must close the vault")
	}
}

func TestRetryable(t *testing.T) {
	if !retryable(userr.New(http.StatusBadGateway, "x", "")) || !retryable(userr.New(http.StatusInternalServerError, "x", "")) {
		t.Fatal("cloud and drive hiccups are tried again")
	}
	if retryable(userr.New(http.StatusConflict, "x", "")) || retryable(errOtherFolder("/x")) {
		t.Fatal("what the user must resolve is not tried again")
	}
}
