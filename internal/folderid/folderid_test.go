// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package folderid

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMissingFolder(t *testing.T) {
	_, err := Of(filepath.Join(t.TempDir(), "gone"))
	if !errors.Is(err, ErrMissing) {
		t.Fatalf("a missing folder: %v", err)
	}
}

func TestAFileIsNoFolder(t *testing.T) {
	f := filepath.Join(t.TempDir(), "f")
	os.WriteFile(f, nil, 0o600)
	if _, err := Of(f); err == nil || errors.Is(err, ErrMissing) {
		t.Fatalf("a file: %v", err)
	}
}

// On Windows the folder that replaces another of the same path has
// another ID; on Linux the ID is the file system's, the same for both.
func TestReplacedFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Vault")
	os.Mkdir(dir, 0o700)
	a, err := Of(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Of(dir)
	if !a.Same(b) {
		t.Fatal("the same folder twice must have the same ID")
	}
	os.Rename(dir, dir+"-old")
	os.Mkdir(dir, 0o700)
	c, err := Of(dir)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && a.Same(c) {
		t.Fatal("a replaced folder must have another ID on Windows")
	}
}
