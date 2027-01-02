// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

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

	"github.com/burnersen/CryptCentral/internal/recycle"
	"github.com/burnersen/CryptCentral/internal/vault"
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

// What the system hides is shown and changed when one asks for it, and only
// then (0.62).
func TestDiskShowsHiddenFiles(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "share"))
	p, id := vaultPage(t)
	dir := t.TempDir()
	base := onDisk(dir)
	putFile(t, dir, "a.txt", "a")
	putFile(t, dir, ".config/settings.txt", "s")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("attrib", "+h", filepath.Join(dir, ".config")).CombinedOutput(); err != nil {
			t.Fatalf("attrib: %v %s", err, out)
		}
	}
	if got := p.list(testDisk, base); got != "a.txt" {
		t.Fatalf("without asking: %q", got)
	}
	_, body := p.get("/api/list?" + url.Values{"vault": {testDisk}, "path": {base}, "hidden": {"1"}}.Encode())
	if !strings.Contains(string(body), `"name":".config"`) || strings.Count(string(body), `"hidden":true`) != 1 {
		t.Fatalf("asked for: %s", body)
	}
	for want, more := range map[int]url.Values{0: {}, 1: {"hidden": {"1"}}} {
		q := url.Values{"vault": {testDisk}, "path": {base}, "q": {"settings"}, "deep": {"1"}}
		for k, v := range more {
			q[k] = v
		}
		var hits struct{ Hits []struct{ Path string } }
		if _, body := p.get("/api/search?" + q.Encode()); json.Unmarshal(body, &hits) != nil || len(hits.Hits) != want {
			t.Errorf("search %v: %s", more, body)
		}
	}
	p.mustPost("/api/files/rename", map[string]string{"vault": testDisk, "path": base + "/.config/settings.txt", "name": ".s"})
	p.mustPost("/api/files/mkdir", map[string]string{"vault": testDisk, "dir": base, "name": ".new"})
	p.job("/api/files/transfer", map[string]any{"vault": testDisk, "paths": []string{base + "/.config"}, "toVault": id, "toDir": "", "move": false})
	p.job("/api/files/transfer", map[string]any{"vault": testDisk, "paths": []string{base + "/.config"}, "toDir": base + "/.new", "move": true})
	if got := p.list(id, ".config"); got != ".s" {
		t.Fatalf("in the vault: %q", got)
	}
	if !isThere(dir, ".new/.config/.s") || isThere(dir, ".config") {
		t.Fatal("not moved")
	}
}

// Links lead where they lead, and a change is one of the link, never of what
// it leads to (0.62).
func TestDiskLinks(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "share"))
	p, id := vaultPage(t)
	dir := t.TempDir()
	base := onDisk(dir)
	putFile(t, dir, "real/film.mp4", "FILM")
	putFile(t, dir, "work/own.txt", "own")
	putFile(t, dir, "other/file", "another file")
	windows := runtime.GOOS == "windows"
	link := func(to, name string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(name))
		if st, err := os.Stat(filepath.Join(dir, to)); windows && err == nil && st.IsDir() {
			if out, err := exec.Command("cmd", "/c", "mklink", "/J", full, filepath.Join(dir, to)).CombinedOutput(); err != nil {
				t.Fatalf("mklink: %v %s", err, out)
			}
			return
		}
		if err := os.Symlink(filepath.Join(dir, filepath.FromSlash(to)), full); err != nil {
			t.Fatal(err)
		}
	}
	link("real", "work/folder")
	link("real/film.mp4", "work/file")
	link("nowhere", "work/broken")
	link("work", "work/round") // in circles
	post := func(route string, body map[string]any) (int, map[string]any) {
		t.Helper()
		body["vault"] = testDisk
		code, out := p.post(route, body)
		if job, ok := out["job"].(string); ok {
			if j := p.waitJob(job); j["state"] != "done" {
				return http.StatusConflict, j
			}
		}
		return code, out
	}
	safe := func(after string) {
		t.Helper()
		if text, err := os.ReadFile(filepath.Join(dir, "real", "film.mp4")); err != nil || string(text) != "FILM" {
			t.Fatalf("after %s: %q %v", after, text, err)
		}
	}

	if got := p.list(testDisk, base+"/work"); got != "folder round file own.txt" {
		t.Fatalf("list: %q", got)
	}
	if got := p.list(testDisk, base+"/work/folder"); got != "film.mp4" {
		t.Fatalf("through the link: %q", got)
	}
	for _, path := range []string{"/work/file", "/work/folder/film.mp4"} {
		open := p.mustPost("/api/open", map[string]string{"vault": testDisk, "path": base + path})
		if code, body := p.get(open["url"].(string)); code != http.StatusOK || string(body) != "FILM" {
			t.Fatalf("%s: %d %q", path, code, body)
		}
	}
	// The search and the count do not go through links: this one ends.
	info := p.mustPost("/api/files/info", map[string]any{"vault": testDisk, "paths": []string{base + "/work"}})
	if raw, _ := json.Marshal(info); !strings.Contains(string(raw), `"files":1`) {
		t.Errorf("info: %s", raw)
	}

	// A file named as a link gets another name, or it would take its place.
	// The same for a link that leads nowhere.
	post("/api/files/transfer", map[string]any{"paths": []string{base + "/other/file"}, "toDir": base + "/work"})
	safe("copying onto the link")
	if !isThere(dir, "work/file (2)") {
		t.Error("no copy with another name")
	}
	if code, _ := p.upload(testDisk, base+"/work/file", "NEW", "replace"); code == http.StatusOK {
		t.Error("the link was replaced")
	}
	safe("replacing the link")
	if code, _ := post("/api/files/mkdir", map[string]any{"dir": base + "/work", "name": "broken"}); code == http.StatusOK {
		t.Error("a folder in the place of a link")
	}

	// Into a vault goes what it leads to, and only as a copy.
	if code, _ := post("/api/files/transfer", map[string]any{"paths": []string{base + "/work/file"}, "toVault": id, "toDir": "", "move": true}); code == http.StatusOK || !isThere(dir, "work/file") {
		t.Error("a link was moved into a vault")
	}
	for _, name := range []string{"/work/file", "/work/folder"} {
		if code, out := post("/api/files/transfer", map[string]any{"paths": []string{base + name}, "toVault": id, "toDir": ""}); code != http.StatusOK {
			t.Errorf("copy %s: %v", name, out)
		}
	}
	if got := p.list(id, "") + " " + p.list(id, "folder"); got != "folder file film.mp4" {
		t.Errorf("in the vault: %q", got)
	}

	// Renamed, moved, deleted: the link alone.
	if code, out := post("/api/files/rename", map[string]any{"path": base + "/work/folder", "name": "renamed"}); code != http.StatusOK || !isThere(dir, "work/renamed") {
		t.Errorf("rename: %v", out)
	}
	if code, out := post("/api/files/transfer", map[string]any{"paths": []string{base + "/work/renamed", base + "/work/file"}, "toDir": base + "/other", "move": true}); code != http.StatusOK || isThere(dir, "work/renamed") {
		t.Errorf("move: %v", out)
	}
	if to, err := os.Readlink(filepath.Join(dir, "other", "renamed")); err != nil || filepath.Base(to) != "real" {
		t.Errorf("the moved link: %q %v", to, err)
	}
	// A folder goes with the links in it, and does not go into itself.
	if code, _ := post("/api/files/transfer", map[string]any{"paths": []string{base + "/work"}, "toDir": base + "/work/round", "move": true}); code == http.StatusOK {
		t.Error("into itself through a link")
	}
	if code, out := post("/api/files/transfer", map[string]any{"paths": []string{base + "/work"}, "toDir": base + "/other"}); code != http.StatusOK || !isThere(dir, "other/work/own.txt") {
		t.Errorf("copy a folder with links: %v", out)
	}
	if _, err := os.Readlink(filepath.Join(dir, "other", "work", "broken")); err != nil && !windows {
		t.Errorf("a link was not copied: %v", err)
	}
	forGood := !recycle.Has(dir)
	if code, out := post("/api/files/delete", map[string]any{"paths": []string{base + "/other/renamed", base + "/work/round"}, "forGood": forGood}); code != http.StatusOK || isThere(dir, "other/renamed") || !isThere(dir, "work/own.txt") {
		t.Errorf("delete: %v", out)
	}
	safe("deleting the link")
	// A folder with a link in it, moved into a vault: the files go, the link
	// stays and one is told.
	link("real", "work/again")
	if code, out := post("/api/files/transfer", map[string]any{"paths": []string{base + "/work"}, "toVault": id, "toDir": "", "move": true}); code == http.StatusOK || isThere(dir, "work/own.txt") || !isThere(dir, "work/again") {
		t.Errorf("move a folder with a link into a vault: %v", out)
	}
	safe("everything")
}

// The files of the program stay closed, a vault on the disk is not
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

	if got := p.list(testDisk, around); got != "data" {
		t.Fatalf("around the program: %q", got)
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
	refused("a copy of the program's files", "/api/files/transfer", map[string]any{"paths": []string{around + "/data"}, "toDir": base + "/free"})
	if runtime.GOOS != "windows" {
		// Nor by a link to them.
		if err := os.Symlink(data, filepath.Join(dir, "free", "way")); err != nil {
			t.Fatal(err)
		}
		if code, body := p.get("/api/list?" + url.Values{"vault": {testDisk}, "path": {base + "/free/way"}}.Encode()); code != http.StatusForbidden {
			t.Errorf("through a link: %d %s", code, body)
		}
		if code, _ := p.post("/api/open", map[string]string{"vault": testDisk, "path": base + "/free/way/keyring.json"}); code == http.StatusOK {
			t.Error("the keyring was opened through a link")
		}
		refused("a file to the program through a link", "/api/files/transfer", map[string]any{"paths": []string{base + "/free/a.txt"}, "toDir": base + "/free/way"})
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
		code, _ = d.get("/api/disks/search")
		look("search over the computer", code)
		code, _ = d.post("/api/disks/check", map[string]any{})
		look("check", code)
		if code, _ = d.post("/api/disks/search", map[string]any{"on": true}); code == http.StatusOK {
			t.Errorf("%s switches the search over the computer", name)
		}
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
