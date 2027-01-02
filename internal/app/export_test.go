// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"

	_ "github.com/rclone/rclone/backend/alias"

	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/userr"
	"github.com/burnersen/CryptCentral/internal/vault"
)

func freshApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	a := New(ctx, Options{DataDir: dir, CacheMax: 1 << 30, MountDir: filepath.Join(dir, "drives")}, slog.New(slog.DiscardHandler))
	t.Cleanup(func() { a.Close(); cancel() })
	if err := a.Setup("another long master password"); err != nil {
		t.Fatal(err)
	}
	return a
}

// Vaults go from one program into another with their cloud connection,
// its own name and the own tuning, and only with the password of the file.
func TestExportAndImportVaults(t *testing.T) {
	ctx := context.Background()
	a, _, localID, _ := testApp(t)
	cloud := t.TempDir()
	if _, err := a.ImportRclone(ctx, "[nas]\ntype = alias\nremote = "+cloud+"\n", false); err != nil {
		t.Fatal(err)
	}
	if err := a.SetRemoteLabel("nas", "The NAS"); err != nil {
		t.Fatal(err)
	}
	remote, err := a.CreateVault(ctx, VaultSpec{Name: "Photos", Location: vault.Location{Remote: "nas", Path: "Photos"},
		Keys: vault.Keys{Password: "photo password", Salt: "photo salt"}})
	if err != nil {
		t.Fatal(err)
	}
	k, _ := a.keyringOrErr()
	k.Update(func(d *keyring.Data) error {
		for i := range d.Vaults {
			d.Vaults[i].Mount, d.Vaults[i].AutoConnect = "Z:", true
		}
		return nil
	})

	if _, err := a.ExportVaults([]string{localID, remote.ID}, "wrong", "file password", "test"); userr.Status(err) != http.StatusUnauthorized {
		t.Fatalf("a wrong master password: %v", err)
	}
	if _, err := a.ExportVaults([]string{localID}, "a long master password", "short", "test"); userr.Status(err) != http.StatusBadRequest {
		t.Fatalf("a short file password: %v", err)
	}
	file, err := a.ExportVaults([]string{localID, remote.ID}, "a long master password", "file password", "test")
	if err != nil {
		t.Fatal(err)
	}

	b := freshApp(t)
	if _, err := b.PeekExport(file, "not the password"); userr.Status(err) != http.StatusForbidden {
		t.Fatalf("a wrong file password: %v", err)
	}
	if _, err := b.PeekExport([]byte(`{"format":"something"}`), "file password"); userr.Status(err) != http.StatusBadRequest {
		t.Fatalf("another file: %v", err)
	}
	p, err := b.PeekExport(file, "file password")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Vaults) != 2 || p.Vaults[1].Cloud != "The NAS" || p.Vaults[0].Known || !p.Vaults[0].Local {
		t.Fatalf("preview: %+v", p)
	}
	res, err := b.ImportExport(ctx, file, "file password", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Vaults) != 2 || len(res.Skipped) != 0 || len(res.Clouds) != 1 {
		t.Fatalf("import: %+v", res)
	}
	kb, _ := b.keyringOrErr()
	d := kb.Data()
	if d.Labels["nas"] != "The NAS" || d.Remotes["nas"]["remote"] != cloud {
		t.Fatalf("connection: %v %v", d.Labels, d.Remotes)
	}
	for _, v := range d.Vaults {
		if v.Mount != "" || v.AutoConnect {
			t.Fatalf("drive settings travelled: %+v", v)
		}
	}
	if _, err := b.Drive(d.Vaults[1].ID); err != nil {
		t.Fatalf("the imported vault does not open: %v", err)
	}

	// Again: nothing twice.
	p, _ = b.PeekExport(file, "file password")
	if !p.Vaults[0].Known || !p.Vaults[1].Known {
		t.Fatalf("known: %+v", p)
	}
	res, _ = b.ImportExport(ctx, file, "file password", nil)
	if len(res.Vaults) != 0 || len(res.Clouds) != 0 {
		t.Fatalf("twice: %+v", res)
	}

	// A connection of the same name signed in otherwise here: used when
	// the vault opens through it, else the file's comes under a new name.
	c := freshApp(t)
	c.ImportRclone(ctx, "[nas]\ntype = alias\nremote = "+cloud+"/\n", false)
	res, err = c.ImportExport(ctx, file, "file password", []string{remote.ID})
	if err != nil || len(res.Vaults) != 1 || len(res.Clouds) != 0 || res.Vaults[0].Location.Remote != "nas" {
		t.Fatalf("same account: %+v %v", res, err)
	}
	e := freshApp(t)
	e.ImportRclone(ctx, "[nas]\ntype = alias\nremote = "+t.TempDir()+"\n", false)
	res, err = e.ImportExport(ctx, file, "file password", []string{remote.ID})
	if err != nil || len(res.Vaults) != 1 || len(res.Clouds) != 1 || res.Vaults[0].Location.Remote != "nas-2" {
		t.Fatalf("another account: %+v %v", res, err)
	}
}
