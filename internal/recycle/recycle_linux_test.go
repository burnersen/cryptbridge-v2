// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package recycle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The desktop finds the file and where it was; a second file of the same
// name does not replace the first.
func TestTrashOfTheDesktop(t *testing.T) {
	share, dir := filepath.Join(t.TempDir(), "share"), t.TempDir()
	t.Setenv("XDG_DATA_HOME", share)
	p := filepath.Join(dir, "a b.txt")
	for _, text := range []string{"one", "two"} {
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Move(p); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{"a b.txt": "one", "a b.2.txt": "two"} {
		got, err := os.ReadFile(filepath.Join(share, "Trash", "files", name))
		if err != nil || string(got) != want {
			t.Fatalf("%s: %q %v", name, got, err)
		}
		note, err := os.ReadFile(filepath.Join(share, "Trash", "info", name+".trashinfo"))
		if err != nil || !strings.HasPrefix(string(note), "[Trash Info]\nPath="+strings.ReplaceAll(p, " ", "%20")+"\nDeletionDate=20") {
			t.Fatalf("note: %q %v", note, err)
		}
	}
}

// Another disk than the home folder gets a trash of its own at its top.
func TestTrashOfAnotherDisk(t *testing.T) {
	const other = "/dev/shm"
	here, err := device(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	there, err := device(other)
	if err != nil || here == there {
		t.Skip("no second file system here")
	}
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "share"))
	dir, err := os.MkdirTemp(other, "recycle-test-")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) }) // a temporary folder
	p := filepath.Join(dir, "recycle-test.txt")
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := canFor(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.top != other || filepath.Dir(c.dir) != other {
		t.Fatalf("%+v", c)
	}
	if err := Move(p); err != nil {
		t.Fatal(err)
	}
	found := filepath.Join(c.dir, "files", "recycle-test.txt")
	if _, err := os.Stat(found); err != nil {
		t.Fatal(err)
	}
	info := filepath.Join(c.dir, "info", "recycle-test.txt.trashinfo")
	note, err := os.ReadFile(info)
	if err != nil || !strings.Contains(string(note), "Path="+filepath.Base(dir)+"/recycle-test.txt") {
		t.Fatalf("%q %v", note, err)
	}
	_ = os.Remove(found) // tidy up in the shared folder
	_ = os.Remove(info)
}
