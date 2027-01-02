// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rclone/rclone/fs"

	"github.com/burnersen/CryptCentral/internal/tuning"
)

// A folder moves in one step through the program's own layers. Since
// 0.29.13 it went file by file: the layer hid the kind of the vault.
func TestFolderMovesInOneStep(t *testing.T) {
	d := testDrive(t, map[string][]byte{"A/a.txt": []byte("a"), "A/sub/b.txt": []byte("b")})
	for name, f := range map[string]fs.Fs{
		"vault": d.Fs(),
		"cloud": cloud{Fs: d.Fs(), r: &reads{files: map[string]*fileReads{}}},
	} {
		to := "B " + name
		if err := f.Features().DirMove(t.Context(), f, "A", to); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := f.Features().DirMove(t.Context(), f, to, "A"); err != nil {
			t.Fatalf("%s back: %v", name, err)
		}
	}
	if _, err := d.Rename(t.Context(), "A", "C"); err != nil {
		t.Fatal(err)
	}
	if got, err := d.List("C/sub"); err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
}

// DropTrashes never touches an ordinary folder: .Trash-1000 in it is the
// trash of the computer.
func TestDropTrashesLeavesAFolderAlone(t *testing.T) {
	dir := t.TempDir()
	kept := []string{".trash/a.txt", ".Trash-1000/files/b.txt", ".Trash/c.txt"}
	for _, name := range kept {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := LocalFolder(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Open(t.Context(), f, tuning.Of(tuning.Films, nil).VFS(false, false, 1<<30))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	if gone, err := d.DropTrashes(t.Context()); err != nil || len(gone) > 0 {
		t.Fatalf("removed %v %v", gone, err)
	}
	for _, name := range kept {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Error(err)
		}
	}
	// A folder that happens to be called .trash is an ordinary one.
	if list, err := d.List(""); err != nil || len(list) != 1 || list[0].Name != ".trash" {
		t.Fatalf("%v %v", list, err)
	}
}
