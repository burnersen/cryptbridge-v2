// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"context"
	"sort"
	"testing"
)

// A file manager cannot make its trash folder at the top of a vault, so it
// deletes for good; folders of other names, also deeper down, are made.
func TestNoDesktopTrashInAVault(t *testing.T) {
	d := testDrive(t, map[string][]byte{"A/a.txt": []byte("x")})
	for _, p := range []string{".Trash-1000", ".Trash", ".Trash-0"} {
		if err := d.VFS().Mkdir(p, 0o755); err == nil {
			t.Fatalf("%s was made", p)
		}
	}
	for _, p := range []string{"A/.Trash-1000", ".Trashy", ".Trash-x", "Trash-1000"} {
		if err := d.VFS().Mkdir(p, 0o755); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
}

// Trash folders made before (by a file manager, by the first CryptBridge)
// go when the vault opens; everything else stays.
func TestDropTrashes(t *testing.T) {
	d := testDrive(t, map[string][]byte{
		".Trash-1000/files/test.mp4":          []byte("x"),
		".Trash-1000/info/test.mp4.trashinfo": []byte("y"),
		".trash/20261201-ab/old.mp4":          []byte("z"),
		"Films/a.mp4":                         []byte("a"),
		"Films/.Trash-1000/b.mp4":             []byte("b"),
	})
	ctx := context.Background()
	listNames(t, d, "") // the listing is kept: it must be read afresh after
	gone, err := d.DropTrashes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(gone)
	if join(gone) != ".Trash-1000 .trash" {
		t.Fatalf("removed %v", gone)
	}
	if names := listNames(t, d, ""); names != "Films" {
		t.Fatalf("top holds %q", names)
	}
	if names := listNames(t, d, "Films"); names != ".Trash-1000 a.mp4" {
		t.Fatalf("Films holds %q", names)
	}
	if gone, err := d.DropTrashes(ctx); err != nil || len(gone) != 0 {
		t.Fatalf("again: %v %v", gone, err)
	}
}
