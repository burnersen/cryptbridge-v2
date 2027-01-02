// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"
)

// Clean names from the list to the job: a folder with everything inside, a
// video named after what is in it (an MP4 with H.265 that was called
// .av1.mkv), a taken name that is never written over, a .ts that needs
// FFmpeg (not installed here: it keeps what its name says).
func TestCleanNames(t *testing.T) {
	p, id := vaultPage(t)
	film, err := os.ReadFile("../probe/testdata/hevc-ac3.mp4") // H.265, 64x48, in MP4
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"New Folder/video.h265.mp4.av1.mkv": string(film),
		"New Folder/Note (1).TXT":           "n",
		"New Folder/Taken.txt":              "t",
		"New Folder/taken - .txt":           "u",
		"New Folder/film.ts":                "not really a film",
		"New Folder/.hidden":                "h",
		"Other/stay.txt":                    "s",
	} {
		if code, out := p.upload(id, name, body, ""); code != http.StatusOK {
			t.Fatalf("upload %s: %d %v", name, code, out)
		}
	}

	// The list: the folder and all inside, hidden files left out.
	code, body := p.post("/api/files/names/list", map[string]any{"vault": id, "paths": []string{"New Folder"}, "deep": true})
	var list struct {
		Entries []cleanEntry
	}
	if code != http.StatusOK {
		t.Fatalf("list: %d %v", code, body)
	}
	raw, _ := json.Marshal(body) // ignore: a map of the test's own decoding
	if err := json.Unmarshal(raw, &list); err != nil || len(list.Entries) != 6 || list.Entries[0].Path != "New Folder" || !list.Entries[0].Dir {
		t.Fatalf("list: %s %v", raw, err)
	}
	for _, e := range list.Entries {
		if e.Name == ".hidden" || e.Video != (e.Name == "video.h265.mp4.av1.mkv" || e.Name == "film.ts") {
			t.Errorf("entry: %+v", e)
		}
	}

	// The names.
	code, body = p.post("/api/files/names/look", map[string]any{"vault": id, "entries": list.Entries})
	if code != http.StatusOK {
		t.Fatalf("look: %d %v", code, body)
	}
	raw, _ = json.Marshal(body["names"]) // ignore: as above
	var names map[string]cleanName
	if err := json.Unmarshal(raw, &names); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]cleanName{
		"New Folder":                        {Name: "New.Folder"},
		"New Folder/video.h265.mp4.av1.mkv": {Name: "video.48p.h265.mp4", Look: "read"},
		"New Folder/Note (1).TXT":           {Name: "Note.1.txt"},
		"New Folder/Taken.txt":              {Name: "Taken.txt"},
		"New Folder/taken - .txt":           {Name: "taken.txt", Taken: true},
		"New Folder/film.ts":                {Name: "film.ts", Look: "ffmpeg"},
	} {
		if names[p] != want {
			t.Errorf("%s: %+v, want %+v", p, names[p], want)
		}
	}

	// Renaming: the folder and the files in one job; the taken name stays.
	var renames []map[string]string
	for p, n := range names {
		if n.Name != "" {
			renames = append(renames, map[string]string{"path": p, "name": n.Name})
		}
	}
	j := p.waitJob(p.mustPost("/api/files/names/apply", map[string]any{"vault": id, "renames": renames})["job"].(string))
	if j["state"] != "failed" || j["error"].(map[string]any)["msg"] != "One entry kept its name." {
		t.Fatalf("job: %v", j)
	}
	if got := p.list(id, ""); got != "New.Folder Other" {
		t.Errorf("top: %s", got)
	}
	if got := sortedNames(p, id, "New.Folder"); got != ".hidden,Note.1.txt,Taken.txt,film.ts,taken - .txt,video.48p.h265.mp4" {
		t.Errorf("folder: %s", got)
	}
	if got := p.list(id, "Other"); got != "stay.txt" {
		t.Errorf("other: %s", got)
	}
}

// sortedNames gives the names in a folder, sorted and joined by commas
// (p.list joins by spaces, which names here hold).
func sortedNames(p *page, id, dir string) string {
	p.t.Helper()
	code, body := p.get("/api/list?vault=" + id + "&path=" + url.QueryEscape(dir))
	var res struct{ Entries []struct{ Name string } }
	if code != http.StatusOK || json.Unmarshal(body, &res) != nil {
		p.t.Fatalf("list %q: %d %s", dir, code, body)
	}
	var out []string
	for _, e := range res.Entries {
		out = append(out, e.Name)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// An account that only watches cannot clean names, an administrator can,
// also where the owner never ticked anything for it.
func TestCleanNamesOnlyForAdministrators(t *testing.T) {
	p, id := vaultPage(t)
	if code, out := p.upload(id, "Films/My Film (2).txt", "f", ""); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, out)
	}
	anna, err := p.app.AddAccount("Anna", "four short easy words", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.app.Tick(anna.ID, id, "Films", true); err != nil {
		t.Fatal(err)
	}
	if _, err := p.app.AddAccount("Admin", "the admin password", true); err != nil {
		t.Fatal(err)
	}
	user := newDevice(t, p, RemoteOptions{})
	if code, _ := user.post("/api/account/signin", map[string]string{"name": "Anna", "password": "four short easy words"}); code != http.StatusOK {
		t.Fatal("user sign in")
	}
	list := map[string]any{"vault": id, "paths": []string{"Films"}, "deep": true}
	look := map[string]any{"vault": id, "entries": []map[string]any{{"path": "Films/My Film (2).txt", "name": "My Film (2).txt"}}}
	apply := map[string]any{"vault": id, "renames": []map[string]string{{"path": "Films/My Film (2).txt", "name": "My.Film.2.txt"}}}
	for route, body := range map[string]any{"list": list, "look": look, "apply": apply} {
		if code, _ := user.post("/api/files/names/"+route, body); code != http.StatusForbidden {
			t.Errorf("%s as user: %d", route, code)
		}
	}

	admin := newDevice(t, p, RemoteOptions{})
	if code, _ := admin.post("/api/account/signin", map[string]string{"name": "Admin", "password": "the admin password"}); code != http.StatusOK {
		t.Fatal("admin sign in")
	}
	if code, body := admin.post("/api/files/names/list", list); code != http.StatusOK || !strings.Contains(string(body), `"path":"Films/My Film (2).txt"`) {
		t.Fatalf("list as admin: %d %s", code, body)
	}
	if code, body := admin.post("/api/files/names/look", look); code != http.StatusOK || !strings.Contains(string(body), `"name":"My.Film.2.txt"`) {
		t.Fatalf("look as admin: %d %s", code, body)
	}
	code, body := admin.post("/api/files/names/apply", apply)
	if code != http.StatusOK {
		t.Fatalf("apply as admin: %d %s", code, body)
	}
	var started struct{ Job string }
	if err := json.Unmarshal(body, &started); err != nil || started.Job == "" {
		t.Fatalf("apply as admin: %s %v", body, err)
	}
	if j := p.waitJob(started.Job); j["state"] != "done" {
		t.Fatalf("job: %v", j)
	}
	if got := p.list(id, "Films"); got != "My.Film.2.txt" {
		t.Errorf("after the admin: %s", got)
	}
}

// Since 0.50 administrators also add the cookies of portals and change the
// words clean names leave out; an account that only watches does neither,
// and what else the owner decides stays closed to both.
func TestLoginsAndWordsForAdministrators(t *testing.T) {
	p, id := vaultPage(t)
	for name, admin := range map[string]bool{"Anna": false, "Admin": true} {
		if _, err := p.app.AddAccount(name, "four short easy words", admin); err != nil {
			t.Fatal(err)
		}
	}
	signedIn := func(name string) *device {
		d := newDevice(t, p, RemoteOptions{})
		if code, _ := d.post("/api/account/signin", map[string]string{"name": name, "password": "four short easy words"}); code != http.StatusOK {
			t.Fatal("sign in " + name)
		}
		return d
	}
	user, admin := signedIn("Anna"), signedIn("Admin")
	cookies := func(value string) map[string]string {
		return map[string]string{"text": "# Netscape HTTP Cookie File\n.example.org\tTRUE\t/\tTRUE\t0\tsession\t" + value + "\n"}
	}

	for route, body := range map[string]map[string]string{"/api/logins": cookies("x"), "/api/logins/delete": {"site": "example.org"}, "/api/files/names/words": {"text": "german"}} {
		if code, _ := user.post(route, body); code != http.StatusForbidden {
			t.Errorf("%s as user: %d", route, code)
		}
	}
	for _, route := range []string{"/api/logins", "/api/files/names/words"} {
		if code, _ := user.get(route); code != http.StatusForbidden {
			t.Errorf("reading %s as user: %d", route, code)
		}
	}

	// Cookies: in the one keyring, so the owner sees them and a download
	// gets them; what is in them never goes back to a page.
	p.mustPost("/api/logins", cookies("of-the-owner"))
	if code, body := admin.post("/api/logins", cookies("of-the-admin")); code != http.StatusOK || !strings.Contains(string(body), "example.org") {
		t.Fatalf("cookies as admin: %d %s", code, body)
	}
	if file := p.app.CookieFile(); !strings.Contains(file, "of-the-admin") || strings.Contains(file, "of-the-owner") {
		t.Fatalf("kept: %s", file)
	}
	if code, body := admin.get("/api/logins"); code != http.StatusOK || !strings.Contains(string(body), `"site":"example.org","cookies":1`) || strings.Contains(string(body), "of-the") {
		t.Fatalf("list as admin: %d %s", code, body)
	}
	if code, body := admin.post("/api/logins/delete", map[string]string{"site": "example.org"}); code != http.StatusOK || p.app.CookieFile() != "" {
		t.Fatalf("delete as admin: %d %s", code, body)
	}

	// The words: saved for everyone, the other settings stay.
	p.mustPost("/api/settings", map[string]any{"lockMinutes": 42})
	if code, body := admin.post("/api/files/names/words", map[string]string{"text": "German,  BluRay\nGERMAN"}); code != http.StatusOK || !strings.Contains(string(body), `"text":"german, bluray"`) {
		t.Fatalf("words as admin: %d %s", code, body)
	}
	if kept := p.srv.loadPrefs(); kept.NameFilter == nil || *kept.NameFilter != "german, bluray" || kept.LockMinutes != 42 {
		t.Fatalf("settings after the admin: %+v", kept)
	}
	look := map[string]any{"vault": id, "entries": []map[string]any{{"path": "Film 2019 German 1080p WEB-DL", "dir": true}}}
	if _, body := admin.post("/api/files/names/look", look); !strings.Contains(string(body), `"name":"Film.2019.WEB.DL.1080p"`) {
		t.Fatalf("clean name with the new words: %s", body)
	}
	if code, _ := admin.post("/api/files/names/words", map[string]string{}); code != http.StatusBadRequest {
		t.Fatalf("no words at all: %d", code)
	}
	code, body := admin.get("/api/files/names/words")
	var words struct{ Text, Default string }
	if code != http.StatusOK || json.Unmarshal(body, &words) != nil || words.Text != "german, bluray" || !strings.Contains(words.Default, "bluray") {
		t.Fatalf("words: %d %s", code, body)
	}
	if code, _ := admin.post("/api/files/names/words", map[string]string{"text": words.Default}); code != http.StatusOK || p.srv.loadPrefs().NameFilter != nil {
		t.Fatalf("back to the standard: %d %v", code, p.srv.loadPrefs().NameFilter)
	}

	// Still the owner's alone.
	for _, route := range []string{"/api/settings", "/api/accounts", "/api/remotes", "/api/status", "/api/update"} {
		if code, _ := admin.get(route); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
			t.Errorf("%s as admin: %d", route, code)
		}
	}
}
