// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/disks"
)

// sizesAre asks until the sizes are what they should be; -1: no size.
func sizesAre(t *testing.T, d *Drive, want map[string]int64) {
	t.Helper()
	var paths []string
	for p := range want {
		paths = append(paths, p)
	}
	var got map[string]Count
	var more bool
	for range 300 {
		got, more = d.DiskSizes(t.Context(), paths)
		right := !more
		for p, bytes := range want {
			c, ok := got[p]
			right = right && ok == (bytes >= 0) && (!ok || c.Bytes == bytes)
		}
		if right {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%v, more: %v, wanted %v", got, more, want)
}

func bytesIn(t *testing.T, dir, name string, n int) {
	t.Helper()
	write(t, dir, name)
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), make([]byte, n), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The sizes of folders come out of the index, with what the index leaves out
// but takes room, and without what the Guard keeps away.
func TestDiskSizes(t *testing.T) {
	dir := real(t.TempDir())
	bytesIn(t, dir, "A/one", 100)
	bytesIn(t, dir, "A/In/Deep/two", 20)
	bytesIn(t, dir, "A/Vault/three", 3)
	bytesIn(t, dir, "Programs/Tool/four", 4000)
	bytesIn(t, dir, "System/five", 50000)
	bytesIn(t, dir, "A/Drive/six", 600000)
	if err := os.MkdirAll(filepath.Join(dir, "Empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	in := func(name string) func() []string {
		return func() []string { return []string{filepath.Join(dir, name)} }
	}
	d := diskOf(t, dir, &Guard{Keep: in("A/Vault"), Mounts: in("A/Drive"), System: in("System")()})
	if sizes, more := d.DiskSizes(t.Context(), []string{"A"}); len(sizes) > 0 || more {
		t.Fatal("without an index nothing is counted")
	}
	store := IndexStore{}
	var kept []byte
	store.Save = func(b []byte) error { kept = append([]byte{}, b...); return nil }
	store.Load = func() ([]byte, error) {
		if kept == nil {
			return nil, os.ErrNotExist
		}
		return kept, nil
	}
	make := func() {
		d.KeepDiskIndex(NewDiskIndex(t.Context(), d, DiskIndexOptions{Leave: in("Programs"), Watch: true, Store: store}))
		indexReady(t, d)
	}
	make()
	want := map[string]int64{"A": 123, "A/In": 20, "A/Vault": 3, "Empty": 0, "Programs": 4000, "Programs/Tool": 4000, "System": -1, "A/Drive": -1, "Gone": -1}
	sizesAre(t, d, want)
	if got, _ := d.DiskSizes(t.Context(), []string{"A"}); got["A"] != (Count{Files: 3, Folders: 3, Bytes: 123}) {
		t.Errorf("%+v", got["A"])
	}

	// Out of what was kept, after a restart.
	make()
	sizesAre(t, d, want)

	// Changed by the program: at once, in what is left out, too.
	if err := d.Delete(t.Context(), []string{"A/In"}, nil); err != nil {
		t.Fatal(err)
	}
	sizesAre(t, d, map[string]int64{"A": 103, "A/In": -1})
	if _, err := d.Rename(t.Context(), "Programs/Tool/four", "five"); err != nil {
		t.Fatal(err)
	}
	sizesAre(t, d, map[string]int64{"Programs": 4000})

	// Changed by another one. Where nothing is reported, the dates of the
	// folders are looked at now and then only.
	bytesIn(t, dir, "A/New/seven", 7)
	if runtime.GOOS != "windows" {
		d.DiskIndex().mu.Lock()
		d.DiskIndex().glanced = time.Time{}
		d.DiskIndex().mu.Unlock()
	}
	sizesAre(t, d, map[string]int64{"A": 110, "A/New": 7})
	d.KeepDiskIndex(nil)
}

// A disk mounted at a folder counts there; not in circles, and a network
// drive that is left out has no size. Links stand in for mounted disks.
func TestDiskSizesMounts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a right there")
	}
	dir, other, cloud := t.TempDir(), t.TempDir(), t.TempDir()
	bytesIn(t, other, "Deep/film", 500)
	bytesIn(t, cloud, "film", 7)
	bytesIn(t, dir, "All/own", 1)
	places := map[string]disks.Place{dir: {Root: "own"}}
	for at, p := range map[string]struct {
		to string
		disks.Place
	}{"All/Disk": {other, disks.Place{Root: "third"}}, "All/Cloud": {cloud, disks.Place{Root: "cloud", Slow: true}}, "All/circle": {dir, disks.Place{Root: "own"}}} {
		full := filepath.Join(dir, at)
		if err := os.Symlink(p.to, full); err != nil {
			t.Fatal(err)
		}
		places[full] = p.Place
	}
	d := diskOf(t, dir, &Guard{})
	d.KeepDiskIndex(NewDiskIndex(t.Context(), d, DiskIndexOptions{Mounted: func(full string) (disks.Place, bool) { p, ok := places[full]; return p, ok }}))
	indexReady(t, d)
	sizesAre(t, d, map[string]int64{"All": 501, "All/Disk": 500, "All/Disk/Deep": 500, "All/Cloud": -1, "All/Cloud/film": -1, "All/circle": -1})
}
