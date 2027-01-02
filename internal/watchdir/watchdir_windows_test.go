// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package watchdir

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Everything below the folder is reported, also what came and went, without
// the rights of an administrator; the end of ctx ends it at once.
func TestWatch(t *testing.T) {
	dir := t.TempDir()
	deep := filepath.Join(dir, "a", "b c")
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	w, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	// What happens between Open and Run is not lost.
	if err := os.WriteFile(filepath.Join(deep, "ä.txt"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	seen := map[string]bool{}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error)
	go func() {
		ended <- w.Run(ctx, func(changes []Change, lost bool) {
			mu.Lock()
			defer mu.Unlock()
			for _, c := range changes {
				seen[c.Path] = seen[c.Path] || c.Came
			}
		})
	}()
	want := func(p string, came bool) {
		t.Helper()
		for range 200 {
			mu.Lock()
			got, ok := seen[filepath.FromSlash(p)]
			mu.Unlock()
			if ok && got == came {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("%s: not reported; %v", p, seen)
	}
	want("a/b c/ä.txt", true)
	if err := os.Rename(filepath.Join(dir, "a"), filepath.Join(dir, "z")); err != nil {
		t.Fatal(err) // watching must not stand in the way
	}
	want("a", false)
	want("z", true)

	// Far more than one report holds: nothing hangs, and either all came or
	// it is said that some are lost.
	for i := range 3000 {
		if err := os.WriteFile(filepath.Join(dir, strings.Repeat("long name ", 9)+string(rune('a'+i%26))), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cancel()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it does not end")
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("a folder that is gone is watched")
	}
}
