// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/burnersen/cryptbridge-v2/internal/recycle"
	"github.com/burnersen/cryptbridge-v2/internal/vault"
)

// The one disk of these tests is the folder of each test (Options.DiskRoot
// in startIn), never a real one: they delete on it.
const testDisk = "disk-root"

// onDisk is where a folder of t.TempDir lies on that disk.
func onDisk(dir string) string { return filepath.Base(dir) }

func putFile(t *testing.T, dir, name, text string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func isThere(dir, name string) bool {
	_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(name)))
	return err == nil
}

// "This computer" (0.60): every disk is there without adding it, and all
// one does in a file manager works on it.
func TestDisks(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "share"))
	p, id := vaultPage(t)
	dir := t.TempDir()
	base := onDisk(dir)
	putFile(t, dir, "Films/film.mp4", "FILM")
	putFile(t, dir, "Films/two.mp4", "TWO")
	putFile(t, dir, "Films/desktop.ini", "windows")
	putFile(t, dir, "Films/.hidden/secret film.mp4", "x")
	putFile(t, dir, "Old/x.txt", "x")
	if runtime.GOOS == "windows" {
		// A dot hides nothing there, the mark of the file does.
		if out, err := exec.Command("attrib", "+h", filepath.Join(dir, "Films", ".hidden")).CombinedOutput(); err != nil {
			t.Fatalf("attrib: %v %s", err, out)
		}
	}

	if code, body := p.get("/api/disks"); code != http.StatusOK || !strings.Contains(string(body), `"id":"disk-root"`) {
		t.Fatalf("%d %s", code, body)
	}
	if list, err := p.app.Vaults(); err != nil || len(list) != 1 {
		t.Fatalf("a disk among the vaults: %v %v", list, err)
	}

	want := "film.mp4 two.mp4"
	if got := p.list(testDisk, base+"/Films"); got != want {
		t.Fatalf("list: %q", got)
	}
	// Another program changes the folder: it shows when one looks again.
	putFile(t, dir, "Films/zz.txt", "z")
	if got := p.list(testDisk, base+"/Films"); got != want+" zz.txt" {
		t.Fatalf("after a change from outside: %q", got)
	}
	open := p.mustPost("/api/open", map[string]string{"vault": testDisk, "path": base + "/Films/film.mp4"})
	if code, body := p.get(open["url"].(string)); code != http.StatusOK || string(body) != "FILM" {
		t.Fatalf("play: %d %q", code, body)
	}
	var hits struct{ Hits []struct{ Path string } }
	_, body := p.get("/api/search?" + url.Values{"vault": {testDisk}, "path": {base}, "q": {"film.mp4"}, "deep": {"1"}}.Encode())
	if err := json.Unmarshal(body, &hits); err != nil || len(hits.Hits) != 1 || hits.Hits[0].Path != base+"/Films/film.mp4" {
		t.Fatalf("search: %s", body)
	}

	p.mustPost("/api/files/mkdir", map[string]string{"vault": testDisk, "dir": base, "name": "New"})
	p.mustPost("/api/files/rename", map[string]string{"vault": testDisk, "path": base + "/Films/two.mp4", "name": "2.mp4"})
	if code, _ := p.upload(testDisk, base+"/New/c.txt", "C", ""); code != http.StatusOK {
		t.Fatalf("upload: %d", code)
	}
	move := func(from, path, to, toDir string, moving bool) {
		t.Helper()
		p.job("/api/files/transfer", map[string]any{"vault": from, "paths": []string{path}, "toVault": to, "toDir": toDir, "move": moving})
	}
	move(testDisk, base+"/Films/2.mp4", testDisk, base+"/Old", true)
	move(testDisk, base+"/Films/film.mp4", id, "", false)
	move(id, "film.mp4", testDisk, base+"/New", true)
	for name, is := range map[string]bool{"New/c.txt": true, "New/film.mp4": true, "Films/film.mp4": true, "Films/2.mp4": false, "Old/2.mp4": true} {
		if isThere(dir, name) != is {
			t.Errorf("%s: want there %v", name, is)
		}
	}
	info := p.mustPost("/api/files/info", map[string]any{"vault": testDisk, "paths": []string{base + "/New"}})
	if raw, _ := json.Marshal(info); !strings.Contains(string(raw), `"files":2`) {
		t.Fatalf("info: %s", raw)
	}
	p.job("/api/files/delete", map[string]any{"vault": testDisk, "paths": []string{base + "/Old"}, "forGood": !recycle.Has(dir)})
	if isThere(dir, "Old") {
		t.Fatal("not deleted")
	}

	// A folder does not go into itself, also not through its entry in the list.
	fid := p.mustPost("/api/folders/add", map[string]string{"path": filepath.Join(dir, "New")})["vault"].(map[string]any)["id"].(string)
	j := p.waitJob(p.mustPost("/api/files/transfer", map[string]any{"vault": testDisk, "paths": []string{base + "/New"}, "toVault": fid, "toDir": "", "move": true})["job"].(string))
	if j["state"] == "done" || !isThere(dir, "New/c.txt") {
		t.Fatalf("into itself: %v", j)
	}

	for _, bad := range []string{"disk-", "disk-1", "disk-c", "disk-/etc"} {
		if code, _ := p.get("/api/list?vault=" + url.QueryEscape(bad) + "&path="); code == http.StatusOK {
			t.Errorf("%q was opened", bad)
		}
	}
}

// The files of the program are not there, a vault on the disk is not
// broken, and neither goes along with the folder around it.
func TestDisksAreGuarded(t *testing.T) {
	outer := t.TempDir()
	data := filepath.Join(outer, "data")
	p := startIn(t, data, nil)
	p.enter()
	p.mustPost("/api/setup", map[string]string{"password": master})
	dir := t.TempDir()
	around, base := onDisk(outer), onDisk(dir)
	p.mustPost("/api/vaults/create", map[string]any{"name": "W", "location": vault.Location{Path: filepath.Join(dir, "place", "Vault")}, "crypt": vault.DefaultCrypt(),
		"keys": vault.Keys{Password: "vault password", Salt: "vault salt"}, "profile": "films"})
	putFile(t, dir, "free/a.txt", "a")
	putFile(t, dir, "place/b.txt", "b")

	if got := p.list(testDisk, around); got != "" {
		t.Fatalf("the folder of the program shows: %q", got)
	}
	for _, name := range []string{"/data", "/data/cache"} {
		if code, body := p.get("/api/list?" + url.Values{"vault": {testDisk}, "path": {around + name}}.Encode()); code == http.StatusOK {
			t.Errorf("%s: %s", name, body)
		}
	}
	if code, _ := p.post("/api/open", map[string]string{"vault": testDisk, "path": around + "/data/keyring.json"}); code == http.StatusOK {
		t.Error("the keyring was opened")
	}
	refused := func(what, route string, body map[string]any) {
		t.Helper()
		body["vault"] = testDisk
		code, out := p.post(route, body)
		if job, ok := out["job"].(string); ok {
			if j := p.waitJob(job); j["state"] != "done" {
				return
			}
		} else if code != http.StatusOK {
			return
		}
		t.Errorf("%s was done", what)
	}
	for what, path := range map[string]string{"the program": around + "/data", "around the program": around, "the vault": base + "/place/Vault", "around the vault": base + "/place", "the top": ""} {
		refused("move "+what, "/api/files/transfer", map[string]any{"paths": []string{path}, "toDir": base + "/free", "move": true})
		refused("rename "+what, "/api/files/rename", map[string]any{"path": path, "name": "other"})
		refused("delete "+what, "/api/files/delete", map[string]any{"paths": []string{path}, "forGood": true})
	}
	refused("a folder in the vault", "/api/files/mkdir", map[string]any{"dir": base + "/place/Vault", "name": "x"})
	refused("a file into the vault", "/api/files/transfer", map[string]any{"paths": []string{base + "/free/a.txt"}, "toDir": base + "/place/Vault"})
	refused("a file to the program", "/api/files/transfer", map[string]any{"paths": []string{base + "/free/a.txt"}, "toDir": around + "/data"})
	if runtime.GOOS != "windows" {
		refused("a hidden file", "/api/files/mkdir", map[string]any{"dir": base + "/free", "name": ".profile"})
	}
	// Beside them everything goes on.
	p.job("/api/files/transfer", map[string]any{"vault": testDisk, "paths": []string{base + "/place/b.txt"}, "toDir": base + "/free", "move": true})
	if !isThere(dir, "free/b.txt") || !isThere(data, "keyring.json") || !isThere(dir, "place/Vault") {
		t.Fatal("not as it should be")
	}
}

// Administrators get to the disks, accounts that only watch never, whatever
// their ticks say (the user's choice).
// A folder one may not open says so: rclone alone shows it as empty.
func TestDiskFolderNotAllowed(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a user who may not open everything")
	}
	p := startIn(t, t.TempDir(), nil)
	p.enter()
	p.mustPost("/api/setup", map[string]string{"password": master})
	dir := t.TempDir()
	putFile(t, dir, "closed/a.txt", "a")
	putFile(t, dir, "open/b.txt", "b")
	closed := filepath.Join(dir, "closed")
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(closed, 0o700); err != nil {
			t.Error(err)
		}
	})
	if code, body := p.get("/api/list?" + url.Values{"vault": {testDisk}, "path": {onDisk(dir) + "/closed"}}.Encode()); code != http.StatusForbidden || !strings.Contains(string(body), "does not let you") {
		t.Fatalf("%d %s", code, body)
	}
	if got := p.list(testDisk, onDisk(dir)+"/open"); got != "b.txt" {
		t.Fatalf("beside it: %q", got)
	}
}

func TestDisksForAdministratorsOnly(t *testing.T) {
	p, id := vaultPage(t)
	dir := t.TempDir()
	base := onDisk(dir)
	putFile(t, dir, "a.txt", "A")
	if code, _ := p.upload(id, "ticked.txt", "T", ""); code != http.StatusOK {
		t.Fatal(code)
	}
	ids := map[string]string{}
	for name, admin := range map[string]bool{"Anna": false, "Admin": true} {
		acc, err := p.app.AddAccount(name, "four short easy words", admin)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = acc.ID
	}
	if err := p.app.Tick(ids["Anna"], testDisk, "", true); err == nil {
		t.Fatal("a disk was ticked")
	}
	if err := p.app.Tick(ids["Anna"], id, "ticked.txt", true); err != nil {
		t.Fatal(err)
	}
	// The tick does not follow the file out of the vault.
	p.job("/api/files/transfer", map[string]any{"vault": id, "paths": []string{"ticked.txt"}, "toVault": testDisk, "toDir": base, "move": true})

	for name, ok := range map[string]bool{"Anna": false, "Admin": true} {
		d := newDevice(t, p, RemoteOptions{})
		if code, _ := d.post("/api/account/signin", map[string]string{"name": name, "password": "four short easy words"}); code != http.StatusOK {
			t.Fatal("sign in " + name)
		}
		look := func(what string, code int) {
			t.Helper()
			if (code == http.StatusOK) != ok {
				t.Errorf("%s: %s %d", name, what, code)
			}
		}
		code, _ := d.get("/api/disks")
		look("disks", code)
		code, _ = d.get("/api/list?" + url.Values{"vault": {testDisk}, "path": {base}}.Encode())
		look("list", code)
		for _, file := range []string{"/a.txt", "/ticked.txt"} {
			code, _ = d.post("/api/open", map[string]string{"vault": testDisk, "path": base + file})
			look("open "+file, code)
			code, _ = d.get("/api/text?" + url.Values{"vault": {testDisk}, "path": {base + file}}.Encode())
			look("text "+file, code)
		}
		code, _ = d.post("/api/files/mkdir", map[string]string{"vault": testDisk, "dir": base, "name": "by " + name})
		look("mkdir", code)
		if code, body := d.get("/api/vaults"); code != http.StatusOK || strings.Contains(string(body), "disk-") {
			t.Errorf("%s: vaults %d %s", name, code, body)
		}
	}
}
