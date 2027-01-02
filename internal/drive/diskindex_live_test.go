// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/tuning"
)

// How long a real disk takes, to be measured by hand; it only reads:
// CRYPTCENTRAL_TEST_DISK=/ (or C:\) go test ./internal/drive -run TestLiveDiskIndex -v
func TestLiveDiskIndex(t *testing.T) {
	root := os.Getenv("CRYPTCENTRAL_TEST_DISK")
	if root == "" {
		t.Skip("CRYPTCENTRAL_TEST_DISK is not set")
	}
	ctx := t.Context()
	none := func() []string { return nil }
	f, err := Disk(ctx, root, &Guard{Mounts: none, Closed: none, Keep: none, System: []string{"/proc", "/sys", "/dev"}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := Open(ctx, f, tuning.Of(tuning.Films, nil).VFS(false, false, 1<<30))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	took := func(what string, do func()) {
		began := time.Now()
		do()
		t.Logf("%-28s %8.3f s", what, time.Since(began).Seconds())
	}
	var ix *DiskIndex
	wait := func() {
		for ix.State().Reading {
			ix.Hurry()
			time.Sleep(5 * time.Millisecond)
		}
	}
	took("read the first time", func() {
		ix = NewDiskIndex(ctx, d, DiskIndexOptions{Watch: true})
		d.KeepDiskIndex(ix)
		wait()
	})
	var m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m)
	t.Logf("%d entries, reported: %v, %d MB in use", ix.State().Files, ix.State().Live, m.HeapAlloc>>20)
	took("compared again", func() { ix.Check(); wait() })
	var tops []string
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		tops = append(tops, e.Name())
	}
	took("sizes of all at the top", func() {
		sizes, more := d.DiskSizes(ctx, tops)
		t.Log(len(sizes), "sizes, more:", more)
	})
	for _, query := range []string{"readme.md", "a", "type:video", "nothing is called so"} {
		took("search: "+query, func() {
			res, err := d.Search(ctx, "", query, SearchHow{Deep: true})
			if err != nil {
				t.Error(err)
			}
			t.Log("found", res.Found)
		})
	}
}
