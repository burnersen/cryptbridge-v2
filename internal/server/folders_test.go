// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/recycle"
	"github.com/burnersen/CryptCentral/internal/vault"
)

// An ordinary folder beside a vault (0.42): the page does the same with
// it, copying into the vault encrypts, deleting goes into the trash of the
// computer, and nothing that lies in it is touched by itself.
func TestFolderWithoutEncryption(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "share"))
	p, id := vaultPage(t)
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return full
	}
	there := func(name string) bool {
		t.Helper()
		_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		return err == nil
	}
	write("film.mp4", "FILM")
	write("Trip/day 1/a.jpg", "A")
	write("Trip/b.jpg", "B")
	write("desktop.ini", "windows")
	inTrash := write(".Trash-1000/files/old.txt", "the user deleted this in the file manager")
	write("$RECYCLE.BIN/x/old.txt", "and this on Windows")

	added := p.mustPost("/api/folders/add", map[string]string{"name": "", "path": dir})["vault"].(map[string]any)
	fid := added["id"].(string)
	if added["plain"] != true || added["name"] != filepath.Base(dir) {
		t.Fatalf("%v", added)
	}
	if code, _ := p.post("/api/folders/add", map[string]string{"path": dir}); code != http.StatusConflict {
		t.Fatalf("the same folder twice: %d", code)
	}
	if got := p.list(fid, ""); got != "Trip film.mp4" {
		t.Fatalf("list: %q", got)
	}
	open := p.mustPost("/api/open", map[string]string{"vault": fid, "path": "film.mp4"})
	if code, body := p.get(open["url"].(string)); code != http.StatusOK || string(body) != "FILM" {
		t.Fatalf("play: %d %q", code, body)
	}

	// Change: new folder, rename (also only the case, also a folder), upload.
	p.mustPost("/api/files/mkdir", map[string]string{"vault": fid, "dir": "", "name": "New"})
	p.mustPost("/api/files/rename", map[string]string{"vault": fid, "path": "film.mp4", "name": "Film.mp4"})
	p.mustPost("/api/files/rename", map[string]string{"vault": fid, "path": "Trip", "name": "Trips"})
	if code, _ := p.upload(fid, "New/c.txt", "C", ""); code != http.StatusOK {
		t.Fatalf("upload: %d", code)
	}
	if got := p.list(fid, ""); got != "New Trips Film.mp4" {
		t.Fatalf("after the changes: %q", got)
	}
	if !there("Trips/day 1/a.jpg") || there("Trip/b.jpg") || !there("New/c.txt") {
		t.Fatal("the changes are not on the disk")
	}

	// Into the vault: encrypted, there and back whole.
	p.job("/api/files/transfer", map[string]any{"vault": fid, "paths": []string{"Trips", "Film.mp4"}, "toVault": id, "toDir": "", "move": false})
	if got := p.list(id, ""); got != "Trips Film.mp4" {
		t.Fatalf("in the vault: %q", got)
	}
	v, err := p.app.Vaults()
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range v {
		if x.ID != id {
			continue
		}
		if err := filepath.WalkDir(x.Where, func(path string, _ fs.DirEntry, err error) error {
			if strings.Contains(path, "Film") {
				t.Errorf("a name in the clear in the vault: %s", path)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	p.job("/api/files/transfer", map[string]any{"vault": id, "paths": []string{"Film.mp4"}, "toVault": fid, "toDir": "New", "move": true})
	if raw, err := os.ReadFile(filepath.Join(dir, "New", "Film.mp4")); err != nil || string(raw) != "FILM" {
		t.Fatalf("back out of the vault: %q %v", raw, err)
	}

	// Delete: into the trash where there is one.
	p.job("/api/files/delete", map[string]any{"vault": fid, "paths": []string{"Trips", "New/c.txt"}, "forGood": !recycle.Has(dir)})
	if there("Trips") || there("New/c.txt") {
		t.Fatal("deleted files are still there")
	}
	if got := p.list(fid, "New"); got != "Film.mp4" {
		t.Fatalf("after deleting: %q", got)
	}
	if share := os.Getenv("XDG_DATA_HOME"); recycle.Has(dir) && filepath.Separator == '/' {
		if _, err := os.Stat(filepath.Join(share, "Trash", "files", "Trips", "day 1", "a.jpg")); err != nil {
			t.Fatalf("not in the trash: %v", err)
		}
	}
	for _, path := range []string{"", ".Trash-1000", ".Trash-1000/files/old.txt", "$RECYCLE.BIN"} {
		if j := p.waitJob(p.mustPost("/api/files/delete", map[string]any{"vault": fid, "paths": []string{path}, "forGood": true})["job"].(string)); j["state"] == "done" {
			t.Fatalf("deleted %q", path)
		}
	}

	// What only a vault has.
	if code, _ := p.post("/api/vaults/sheet", map[string]string{"id": fid, "password": master}); code != http.StatusBadRequest {
		t.Fatalf("emergency sheet: %d", code)
	}
	if code, _ := p.post("/api/drives/connect", map[string]string{"id": fid}); code != http.StatusBadRequest {
		t.Fatalf("drive: %d", code)
	}
	if code, _ := p.post("/api/vaults/export", map[string]any{"ids": []string{fid}, "master": master, "password": "file password 1"}); code != http.StatusBadRequest {
		t.Fatalf("export: %d", code)
	}

	// Opened anew and taken out of the list: everything stays.
	p.mustPost("/api/vaults/update", map[string]string{"id": fid, "name": "Mine", "profile": "films"})
	p.list(fid, "")
	time.Sleep(300 * time.Millisecond) // a removal of trash folders would run beside the opening
	p.mustPost("/api/vaults/remove", map[string]string{"id": fid})
	if _, err := os.Stat(inTrash); err != nil {
		t.Fatalf("the trash of the user was touched: %v", err)
	}
	if !there("Film.mp4") || !there("desktop.ini") || !there("$RECYCLE.BIN/x/old.txt") {
		t.Fatal("removing the entry changed the folder")
	}
}

// What is no ordinary folder is not added as one.
func TestAddFolderRefuses(t *testing.T) {
	p, _ := vaultPage(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	place := filepath.Join(t.TempDir(), "W")
	id := p.mustPost("/api/vaults/create", map[string]any{"name": "W", "location": vault.Location{Path: place}, "crypt": vault.DefaultCrypt(),
		"keys": vault.Keys{Password: "vault password", Salt: "vault salt"}, "profile": "films"})["vault"].(map[string]any)["id"].(string)
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if code, _ := p.upload(id, name, "x", ""); code != http.StatusOK {
			t.Fatal(code)
		}
	}
	p.mustPost("/api/vaults/remove", map[string]string{"id": id})
	for path, want := range map[string]int{
		"":                         http.StatusBadRequest,
		"Films":                    http.StatusBadRequest,
		filepath.Join(dir, "none"): http.StatusNotFound,
		file:                       http.StatusBadRequest,
		place:                      http.StatusConflict,
	} {
		if code, out := p.post("/api/folders/add", map[string]string{"path": path}); code != want {
			t.Errorf("%q: %d %v, want %d", path, code, out, want)
		}
	}
}
