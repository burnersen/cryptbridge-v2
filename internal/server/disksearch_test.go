// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/app"
)

// The search over the whole computer (0.69): every disk is found in by
// itself, other programs' files show up, switched off nothing of it is left,
// and only the owner switches it.
func TestDiskSearch(t *testing.T) {
	indexDisks = true // as the program does, on the disk of this test only
	p, _ := vaultPage(t)
	indexDisks = false
	dir := t.TempDir()
	base := onDisk(dir)
	putFile(t, dir, "Films/Needle film.mp4", "FILM")

	state := func() (st app.DiskSearchState) {
		t.Helper()
		code, body := p.get("/api/disks/search")
		if code != http.StatusOK || json.Unmarshal(body, &st) != nil {
			t.Fatalf("%d %s", code, body)
		}
		return st
	}
	find := func(want int) map[string]any {
		t.Helper()
		var out map[string]any
		for range 300 {
			_, body := p.get("/api/search?deep=1&vault=" + testDisk + "&q=" + url.QueryEscape("needle"))
			out = nil
			if err := json.Unmarshal(body, &out); err != nil {
				t.Fatalf("%s", body)
			}
			if out["found"] == float64(want) && out["updating"] != true {
				return out
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("wanted %d: %v", want, out)
		return nil
	}
	p.mustPost("/api/disks/check", map[string]any{}) // nobody waits for the start
	for i := 0; !state().Ready; i++ {
		if i > 300 {
			t.Fatal("no index")
		}
		time.Sleep(20 * time.Millisecond)
	}
	out := find(1)
	hit := out["hits"].([]any)[0].(map[string]any)
	if hit["path"] != base+"/Films/Needle film.mp4" || out["files"].(float64) < 3 {
		t.Fatalf("%v", out)
	}
	putFile(t, dir, "Films/Another needle.txt", "x")
	find(2)
	p.mustPost("/api/files/rename", map[string]any{"vault": testDisk, "path": base + "/Films/Another needle.txt", "name": "Gone.txt"})
	find(1)

	// The sizes of its folders, in the row and in the window "Info" (0.72).
	sizes := func() map[string]any {
		t.Helper()
		var out map[string]any
		for range 300 {
			out = p.mustPost("/api/files/sizes", map[string]any{"vault": testDisk, "paths": []string{base + "/Films"}})
			if out["more"] != true {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		return out
	}
	if c, _ := sizes()["sizes"].(map[string]any)[base+"/Films"].(map[string]any); c["bytes"] != float64(5) || c["files"] != float64(2) {
		t.Fatalf("sizes: %v", c)
	}
	if c := p.mustPost("/api/files/info", map[string]any{"vault": testDisk, "paths": []string{base + "/Films"}}); c["bytes"] != float64(5) {
		t.Fatalf("info: %v", c)
	}

	// Names of the disk are kept, but not for everybody to read.
	kept := filepath.Join(p.dir, "index", testDisk+".bin")
	for i := 0; ; i++ {
		raw, err := os.ReadFile(kept)
		if err == nil {
			if bytes.Contains(raw, []byte("Needle")) || bytes.HasPrefix(raw, []byte{0x1f, 0x8b}) {
				t.Fatal("the names lie in the clear")
			}
			break
		}
		if i > 300 {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	p.mustPost("/api/disks/search", map[string]any{"on": false})
	for i := 0; state().Ready; i++ {
		if i > 300 {
			t.Fatal("still there")
		}
		time.Sleep(20 * time.Millisecond)
	}
	for i := 0; isThere(p.dir, "index/"+testDisk+".bin"); i++ {
		if i > 300 {
			t.Fatal("the index is still on the disk")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if out := sizes(); len(out["sizes"].(map[string]any)) != 0 || out["more"] == true {
		t.Fatalf("no index, no sizes: %v", out)
	}
	if out := find(1); out["files"] != float64(0) {
		t.Fatalf("without an index a walk finds it: %v", out)
	}
	if p.srv.loadPrefs().DiskSearch == nil {
		t.Error("the choice is not kept")
	}
}

// On a server it waits to be switched on, and who only watches gets nothing.
func TestDiskSearchOfAServer(t *testing.T) {
	p := start(t)
	if !p.srv.diskSearch().On {
		t.Error("off on a computer")
	}
	p.srv.opt.Service = true
	if p.srv.diskSearch().On {
		t.Error("on without being asked, on a server")
	}
}
