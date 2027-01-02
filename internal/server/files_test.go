// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/vault"
)

// vaultPage is a server with a master password and one empty vault.
func vaultPage(t *testing.T) (*page, string) {
	t.Helper()
	p := start(t)
	p.enter()
	p.mustPost("/api/setup", map[string]string{"password": master})
	out := p.mustPost("/api/vaults/create", map[string]any{
		"name": "Films", "location": vault.Location{Path: filepath.Join(t.TempDir(), "V")}, "crypt": vault.DefaultCrypt(),
		"keys": vault.Keys{Password: "vault password", Salt: "vault salt"}, "profile": "films",
	})
	return p, out["vault"].(map[string]any)["id"].(string)
}

func (p *page) upload(id, path, body, mode string) (int, map[string]any) {
	p.t.Helper()
	q := url.Values{"vault": {id}, "path": {path}, "mode": {mode}, "modified": {"1700000000000"}}
	req, _ := http.NewRequest(http.MethodPut, p.base+"/api/upload?"+q.Encode(), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := p.client.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (p *page) list(id, dir string) string {
	p.t.Helper()
	code, body := p.get("/api/list?vault=" + id + "&path=" + url.QueryEscape(dir))
	var res struct{ Entries []struct{ Name string } }
	if code != http.StatusOK || json.Unmarshal(body, &res) != nil {
		p.t.Fatalf("list %q: %d %s", dir, code, body)
	}
	var names []string
	for _, e := range res.Entries {
		names = append(names, e.Name)
	}
	return strings.Join(names, " ")
}

// waitJob waits for a job and returns it.
func (p *page) waitJob(id string) map[string]any {
	p.t.Helper()
	for i := 0; i < 1500; i++ {
		code, body := p.get("/api/jobs")
		var res struct{ Jobs []map[string]any }
		if code != http.StatusOK || json.Unmarshal(body, &res) != nil {
			p.t.Fatalf("jobs: %d %s", code, body)
		}
		for _, j := range res.Jobs {
			if j["id"] == id && j["state"] != "running" {
				return j
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	p.t.Fatalf("job %s did not end", id)
	return nil
}

func (p *page) job(path string, v any) map[string]any {
	p.t.Helper()
	j := p.waitJob(p.mustPost(path, v)["job"].(string))
	if j["state"] != "done" {
		p.t.Fatalf("%s: %v", path, j)
	}
	return j
}

func TestFileManager(t *testing.T) {
	p, id := vaultPage(t)

	// Upload: folders are made, a taken name is refused or kept twice.
	if code, out := p.upload(id, "Films/a.mp4", "AAAA", ""); code != http.StatusOK || out["path"] != "Films/a.mp4" {
		t.Fatalf("upload: %d %v", code, out)
	}
	if code, _ := p.upload(id, "Films/a.mp4", "BB", ""); code != http.StatusConflict {
		t.Fatalf("taken name: %d", code)
	}
	if _, out := p.upload(id, "Films/a.mp4", "BB", "keep"); out["path"] != "Films/a (2).mp4" {
		t.Fatalf("keep both: %v", out)
	}
	if code, _ := p.upload(id, "../x", "x", ""); code != http.StatusBadRequest {
		t.Fatalf("bad path: %d", code)
	}
	if code, _ := p.upload(id, ".cryptbridge-vault", "x", "replace"); code != http.StatusForbidden {
		t.Fatalf("check file: %d", code)
	}
	// Uploads need the right type: a form from another page can not send one.
	req, _ := http.NewRequest(http.MethodPut, p.base+"/api/upload?vault="+id+"&path=f.txt", strings.NewReader("x"))
	req.Header.Set("Content-Type", "text/plain")
	if resp, err := p.client.Do(req); err != nil || resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain upload: %v %v", resp, err)
	}

	// New folder, rename (the position follows), move, copy.
	p.mustPost("/api/files/mkdir", map[string]string{"vault": id, "dir": "", "name": "Old"})
	if code, out := p.post("/api/files/mkdir", map[string]string{"vault": id, "dir": "", "name": "a:b"}); code != http.StatusBadRequest || out["error"] == nil {
		t.Fatalf("bad name: %d %v", code, out)
	}
	p.mustPost("/api/position", map[string]any{"vault": id, "path": "Films/a.mp4", "position": 100, "duration": 1000})
	if out := p.mustPost("/api/files/rename", map[string]string{"vault": id, "path": "Films/a.mp4", "name": "Holiday.mp4"}); out["path"] != "Films/Holiday.mp4" {
		t.Fatalf("rename: %v", out)
	}
	p.job("/api/files/transfer", map[string]any{"vault": id, "paths": []string{"Films"}, "toDir": "Old", "move": true})
	if got := p.list(id, ""); got != "Old" {
		t.Fatalf("after move: %s", got)
	}
	if out := p.mustPost("/api/open", map[string]string{"vault": id, "path": "Old/Films/Holiday.mp4"}); out["position"] != 100.0 {
		t.Fatalf("the position did not follow: %v", out)
	}
	j := p.job("/api/files/transfer", map[string]any{"vault": id, "paths": []string{"Old/Films/Holiday.mp4"}, "toDir": "", "move": false})
	if j["files"] != 1.0 || j["done"] != 1.0 || j["bytes"] != 4.0 {
		t.Fatalf("progress: %v", j)
	}
	if got := p.list(id, ""); got != "Old Holiday.mp4" {
		t.Fatalf("after copy: %s", got)
	}
	code, out := p.post("/api/files/transfer", map[string]any{"vault": id, "paths": []string{"Old"}, "toDir": "Old/Films", "move": true})
	if code != http.StatusOK {
		t.Fatalf("start: %d %v", code, out)
	}
	if j := p.waitJob(out["job"].(string)); j["state"] != "failed" || j["error"].(map[string]any)["msg"] != "A folder can not go into itself." {
		t.Fatalf("into itself: %v", j)
	}

	// Moving where the name is taken: it stays, and the job says so.
	p.mustPost("/api/files/mkdir", map[string]string{"vault": id, "dir": "", "name": "Taken"})
	p.job("/api/files/transfer", map[string]any{"vault": id, "paths": []string{"Holiday.mp4"}, "toDir": "Taken", "move": false})
	j = p.job("/api/files/transfer", map[string]any{"vault": id, "paths": []string{"Holiday.mp4"}, "toDir": "Taken", "move": true})
	if live, _ := j["live"].(map[string]any); live["count"] != 1.0 || live["left"].([]any)[0] != "Holiday.mp4" || j["count"] != 1.0 {
		t.Fatalf("what stayed: %v", j)
	}
	if got := p.list(id, "") + "/" + p.list(id, "Taken"); got != "Old Taken Holiday.mp4/Holiday.mp4" {
		t.Fatalf("after a move onto a taken name: %s", got)
	}
	p.job("/api/files/delete", map[string]any{"vault": id, "paths": []string{"Taken"}, "forGood": true})

	// Deleting is for good, also through the address pages of earlier
	// versions call (/api/files/trash): nothing goes into the trash.
	p.job("/api/files/trash", map[string]any{"vault": id, "paths": []string{"Holiday.mp4"}})
	if got := p.list(id, ""); got != "Old" {
		t.Fatalf("after delete: %s", got)
	}
	// The page has no trash any more: nothing went there, its addresses are gone.
	d, err := p.app.Drive(id)
	if err != nil {
		t.Fatal(err)
	}
	if list, err := d.TrashList(context.Background()); err != nil || len(list) != 0 {
		t.Fatalf("trash after delete: %v %v", list, err)
	}
	if code, _ := p.get("/api/trash?vault=" + id); code != http.StatusNotFound {
		t.Fatalf("the trash address: %d", code)
	}
	if code, _ := p.post("/api/files/trash", map[string]any{"vault": id, "paths": []string{}}); code != http.StatusBadRequest {
		t.Fatalf("no paths: %d", code)
	}

	// Download a folder as ZIP.
	zipURL := p.mustPost("/api/files/zip", map[string]any{"vault": id, "paths": []string{"Old"}})["url"].(string)
	if !strings.HasSuffix(zipURL, "/Old.zip") {
		t.Fatalf("zip address: %s", zipURL)
	}
	code, raw := p.get(zipURL)
	if code != http.StatusOK {
		t.Fatalf("zip: %d", code)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
		if f.Name == "Old/Films/a (2).mp4" {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			if string(b) != "BB" {
				t.Fatalf("zip content %q", b)
			}
		}
	}
	if got := strings.Join(names, " "); !strings.Contains(got, "Old/Films/Holiday.mp4") || !strings.Contains(got, "Old/Films/a (2).mp4") {
		t.Fatalf("zip has %s", got)
	}
	// The same as a link that leaves the page: 30 minutes only.
	linkURL := p.mustPost("/api/files/zip", map[string]any{"vault": id, "paths": []string{"Old"}, "link": true})["url"].(string)
	if linkURL == zipURL || !strings.HasSuffix(linkURL, "/Old.zip") {
		t.Fatalf("zip link: %s", linkURL)
	}
	if code, raw := p.get(linkURL); code != http.StatusOK || len(raw) == 0 {
		t.Fatalf("zip link: %d", code)
	}
	p.srv.streams.mu.Lock()
	p.srv.streams.now = func() time.Time { return time.Now().Add(31 * time.Minute) }
	p.srv.streams.mu.Unlock()
	if code, _ := p.get(linkURL); code != http.StatusNotFound {
		t.Fatalf("zip link after 31 minutes: %d", code)
	}
	if code, _ := p.get(zipURL); code != http.StatusOK {
		t.Fatalf("zip after 31 minutes: %d", code)
	}
	p.srv.streams.mu.Lock()
	p.srv.streams.now = time.Now
	p.srv.streams.mu.Unlock()

	// Delete for good.
	p.job("/api/files/delete", map[string]any{"vault": id, "paths": []string{"Old"}})
	if got := p.list(id, ""); got != "" {
		t.Fatalf("after delete: %s", got)
	}
	p.mustPost("/api/jobs/clear", map[string]any{})
	if _, body := p.get("/api/jobs"); !strings.Contains(string(body), `"jobs":[]`) {
		t.Fatalf("cleared: %s", body)
	}

	// Locked: nothing changes.
	p.mustPost("/api/lock", map[string]any{})
	if code, _ := p.post("/api/files/mkdir", map[string]string{"vault": id, "dir": "", "name": "X"}); code != http.StatusUnauthorized {
		t.Fatalf("locked mkdir: %d", code)
	}
	if code, _ := p.upload(id, "x.txt", "x", ""); code != http.StatusUnauthorized {
		t.Fatalf("locked upload: %d", code)
	}
}

func TestProbeTellsWhatIsInAFilm(t *testing.T) {
	p, id := vaultPage(t)
	raw, err := os.ReadFile(filepath.Join("..", "probe", "testdata", "h264-ac3.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := p.upload(id, "Kino.mkv", string(raw), ""); code != http.StatusOK {
		t.Fatalf("upload: %d", code)
	}
	code, out := p.post("/api/probe", map[string]string{"vault": id, "path": "Kino.mkv"})
	if code != http.StatusOK || out["known"] != true || out["container"] != "matroska" {
		t.Fatalf("probe: %d %v", code, out)
	}
	streams := out["streams"].([]any)
	if len(streams) != 2 || streams[1].(map[string]any)["codec"] != "ac3" {
		t.Fatalf("streams: %v", streams)
	}
	if code, _ := p.post("/api/probe", map[string]string{"vault": id, "path": "missing.mkv"}); code != http.StatusNotFound {
		t.Fatalf("a missing film: %d", code)
	}
}

// The window "Info" counts a folder through all its subfolders.
func TestInfoCountsAFolder(t *testing.T) {
	p, id := vaultPage(t)
	for _, f := range []string{"A/one.txt", "A/B/two.txt", "A/B/C/three.txt"} {
		if code, out := p.upload(id, f, "12345", ""); code != http.StatusOK {
			t.Fatalf("upload %s: %d %v", f, code, out)
		}
	}
	out := p.mustPost("/api/files/info", map[string]any{"vault": id, "paths": []string{"A"}})
	if out["files"] != 3.0 || out["folders"] != 2.0 || out["bytes"] != 15.0 || out["partial"] != false {
		t.Fatalf("info: %v", out)
	}
	if code, _ := p.post("/api/files/info", map[string]any{"vault": id, "paths": []string{"A", "A/B"}}); code != http.StatusBadRequest {
		t.Fatalf("two folders: %d", code)
	}
}

// The sizes of the folders of a list come in one answer; a change through
// the program drops the kept size of the folders it touches.
func TestFolderSizesFollowChanges(t *testing.T) {
	p, id := vaultPage(t)
	p.upload(id, "A/x.txt", "12345", "")
	p.upload(id, "B/y.txt", "123", "")
	sizes := func() map[string]any {
		return p.mustPost("/api/files/sizes", map[string]any{"vault": id, "paths": []string{"A", "B"}})["sizes"].(map[string]any)
	}
	bytes := func(m map[string]any, k string) any { return m[k].(map[string]any)["bytes"] }
	if m := sizes(); bytes(m, "A") != 5.0 || bytes(m, "B") != 3.0 {
		t.Fatalf("sizes: %v", m)
	}
	p.upload(id, "A/C/z.txt", "1234567", "")
	if m := sizes(); bytes(m, "A") != 12.0 {
		t.Fatalf("after an upload: %v", m)
	}
	p.job("/api/files/delete", map[string]any{"vault": id, "paths": []string{"A/x.txt"}})
	if m := sizes(); bytes(m, "A") != 7.0 || bytes(m, "B") != 3.0 {
		t.Fatalf("after a delete: %v", m)
	}
}
