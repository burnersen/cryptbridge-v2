// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/burnersen/cryptbridge-v2/internal/update"
)

// fakeReleases serves one release the way GitHub does and points the
// update at it.
func fakeReleases(t *testing.T, tag string, files map[string]string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/download/"+tag+"/"+path.Base(r.URL.Path), http.StatusFound)
	})
	mux.HandleFunc("/download/"+tag+"/", func(w http.ResponseWriter, r *http.Request) {
		// As GitHub: on to where the file is kept, an address without the tag.
		http.Redirect(w, r, "/kept/"+path.Base(r.URL.Path), http.StatusFound)
	})
	mux.HandleFunc("/kept/", func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[path.Base(r.URL.Path)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body)) // ignore: a test server
	})
	srv := httptest.NewServer(mux)
	old := updateReleases
	updateReleases = srv.URL
	t.Cleanup(func() { updateReleases = old; srv.Close() })
}

func sumOf(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// updatePage is a page whose program is the file exe of the version 1.0.0.
func updatePage(t *testing.T, service bool) (p *page, exe string, restarts *int) {
	t.Helper()
	p, _ = vaultPage(t)
	exe = filepath.Join(t.TempDir(), "cryptbridge-v2")
	if err := os.WriteFile(exe, []byte(oldProgram), 0o755); err != nil {
		t.Fatal(err)
	}
	restarts = new(int)
	p.srv.opt.Version, p.srv.opt.Exe, p.srv.opt.Service = "1.0.0", exe, service
	p.srv.opt.Restart = func() error { *restarts++; return nil }
	p.srv.opt.Quit = func() {}
	return p, exe, restarts
}

const (
	oldProgram = "#!/bin/sh\necho CryptBridge-v2 1.0.0\n"
	newProgram = "#!/bin/sh\necho CryptBridge-v2 1.4.0\n"
)

func TestUpdateOnlyOnAClick(t *testing.T) {
	asset := update.AssetName(runtime.GOOS, runtime.GOARCH)
	if runtime.GOOS == "windows" || asset == "" {
		t.Skip("the stand-in program is a shell script")
	}
	p, exe, restarts := updatePage(t, false)
	state := func() map[string]any {
		t.Helper()
		code, body := p.get("/api/update")
		var st map[string]any
		if err := json.Unmarshal(body, &st); code != http.StatusOK || err != nil {
			t.Fatalf("state: %d %v", code, err)
		}
		return st
	}
	if st := state(); st["version"] != "1.0.0" || st["way"] != "self" || st["backup"] != false {
		t.Fatalf("%v", st)
	}

	// The same version: nothing to do, and installing is refused.
	fakeReleases(t, "v1.0.0", map[string]string{update.SumsName: sumOf(oldProgram) + "  " + asset + "\n", asset: oldProgram})
	if out := p.mustPost("/api/update/check", map[string]any{}); out["state"] != update.IsNewest || out["latest"] != "1.0.0" {
		t.Fatalf("%v", out)
	}
	if code, _ := p.post("/api/update/install", map[string]any{}); code != http.StatusConflict {
		t.Fatalf("install of the same version: %d", code)
	}

	// A changed file is refused and the program stays.
	fakeReleases(t, "v1.4.0", map[string]string{update.SumsName: sumOf(newProgram) + "  " + asset + "\n", asset: newProgram + "# changed\n"})
	if code, _ := p.post("/api/update/install", map[string]any{}); code != http.StatusBadGateway {
		t.Fatalf("changed file: %d", code)
	}
	if got, _ := os.ReadFile(exe); string(got) != oldProgram || *restarts != 0 {
		t.Fatal("a refused update touched the program")
	}

	// The real one: in place, the old one kept, started anew.
	fakeReleases(t, "v1.4.0", map[string]string{update.SumsName: sumOf(newProgram) + "  " + asset + "\n", asset: newProgram})
	if out := p.mustPost("/api/update/check", map[string]any{}); out["state"] != update.Available || out["latest"] != "1.4.0" {
		t.Fatalf("%v", out)
	}
	p.mustPost("/api/update/install", map[string]any{})
	if got, _ := os.ReadFile(exe); string(got) != newProgram || *restarts != 1 {
		t.Fatalf("not installed (restarts %d)", *restarts)
	}
	if st := state(); st["backup"] != true {
		t.Fatal("no backup offered")
	}

	// And back.
	p.mustPost("/api/update/back", map[string]any{})
	if got, _ := os.ReadFile(exe); string(got) != oldProgram || *restarts != 2 {
		t.Fatal("the version before is not back")
	}
}

// A server's program belongs to root: the page says what is new and
// changes nothing.
func TestUpdateOfAServiceIsLeftToTheSetup(t *testing.T) {
	p, exe, restarts := updatePage(t, true)
	if code, body := p.get("/api/update"); code != http.StatusOK || !strings.Contains(string(body), `"way":"setup"`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := p.post("/api/update/install", map[string]any{}); code != http.StatusConflict {
		t.Fatalf("install on a server: %d", code)
	}
	if got, _ := os.ReadFile(exe); string(got) != oldProgram || *restarts != 0 {
		t.Fatal("the program of a server was touched")
	}
}
