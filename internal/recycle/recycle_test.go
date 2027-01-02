// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package recycle

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// What goes into the trash is gone from its place, a file as well as a
// folder with files; on Windows this uses the real recycle bin.
func TestMove(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "share"))
	if !Has(dir) {
		t.Skip("no trash for the temporary folder here")
	}
	file := filepath.Join(dir, "Ä film & more.txt")
	folder := filepath.Join(dir, "folder")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(folder, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "sub", "b.txt"), []byte("y"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{file, folder} {
		if err := Move(p); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s is still there: %v", p, err)
		}
	}
	if err := Move(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a missing file: %v", err)
	}
}
