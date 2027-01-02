// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/drive"
)

func (p *page) search(id, query string) (names string, updating bool) {
	p.t.Helper()
	code, body := p.get("/api/search?vault=" + id + "&path=&deep=1&q=" + url.QueryEscape(query))
	var res struct {
		Hits     []struct{ Path string }
		Updating bool
	}
	if code != http.StatusOK || json.Unmarshal(body, &res) != nil || res.Hits == nil {
		p.t.Fatalf("search %q: %d %s", query, code, body)
	}
	var out []string
	for _, e := range res.Hits {
		out = append(out, e.Path)
	}
	return strings.Join(out, " "), res.Updating
}

func (p *page) settled(id, query string) string {
	p.t.Helper()
	for range 100 {
		if names, updating := p.search(id, query); !updating {
			return names
		}
		time.Sleep(50 * time.Millisecond)
	}
	p.t.Fatal("the index never gets ready")
	return ""
}

// The search follows what is changed on the page, and its index lies on the
// disk without a readable name.
func TestSearchIndex(t *testing.T) {
	p, id := vaultPage(t)
	p.upload(id, "Series/Secret.S01E01.mkv", "x", "")
	p.upload(id, "Films/Holiday.mp4", "yy", "")
	if got := p.settled(id, "type:video"); got != "Films/Holiday.mp4 Series/Secret.S01E01.mkv" {
		t.Fatalf("videos: %s", got)
	}
	p.mustPost("/api/files/rename", map[string]string{"vault": id, "path": "Films/Holiday.mp4", "name": "Sea.mp4"})
	if got := p.settled(id, "sea|secret"); got != "Films/Sea.mp4 Series/Secret.S01E01.mkv" {
		t.Errorf("after renaming: %s", got)
	}
	if got := p.settled(id, "folder:series"); got != "Series/Secret.S01E01.mkv" {
		t.Errorf("in a folder: %s", got)
	}
	var file string
	for range 100 {
		found, _ := filepath.Glob(filepath.Join(p.dir, "index", "*.bin"))
		if len(found) == 1 {
			file = found[0]
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	data, err := os.ReadFile(file)
	if err != nil || bytes.Contains(data, []byte("Secret")) || bytes.Contains(data, []byte{0x1f, 0x8b, 8}) {
		t.Errorf("the index on the disk: %v, %d bytes", err, len(data))
	}
	p.mustPost("/api/vaults/remove", map[string]string{"id": id})
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the index stays after the vault was removed: %v", err)
	}
}

func TestSavedSearches(t *testing.T) {
	p, _ := vaultPage(t)
	if _, body := p.get("/api/searches"); !strings.Contains(string(body), `"searches":[]`) {
		t.Fatalf("at first: %s", body)
	}
	mine := []map[string]string{{"name": "New films", "q": "type:video date:week"}}
	p.mustPost("/api/searches", map[string]any{"searches": mine})
	if got := p.srv.loadPrefs().Searches[ownerLook]; len(got) != 1 || got[0].Query != "type:video date:week" {
		t.Errorf("kept: %+v", got)
	}
	for _, bad := range []map[string]string{{"name": "", "q": "x"}, {"name": "x", "q": " "}, {"name": strings.Repeat("x", 41), "q": "x"}} {
		if code, _ := p.post("/api/searches", map[string]any{"searches": []any{bad}}); code != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, code)
		}
	}
	p.mustPost("/api/searches", map[string]any{"searches": []any{}})
	if got := p.srv.loadPrefs().Searches; len(got) != 0 {
		t.Errorf("removed: %+v", got)
	}
}

// Thousands of hits (0.58): the first answer is short, the page then asks for
// all, packed, and may hand all of them to one action.
func TestSearchAllHits(t *testing.T) {
	p, _ := vaultPage(t)
	dir := t.TempDir()
	const count = 5200
	name := func(i int) string { return fmt.Sprintf("%s %05d.mp4", strings.Repeat("long name ", 20), i) }
	for i := range count {
		if err := os.WriteFile(filepath.Join(dir, name(i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	added := p.mustPost("/api/folders/add", map[string]string{"name": "Many", "path": dir})
	id := added["vault"].(map[string]any)["id"].(string)
	if first := strings.Count(p.settled(id, "type:video"), ".mp4"); first != drive.SearchFirstHits {
		t.Fatalf("the first answer: %d", first)
	}
	req, err := http.NewRequest(http.MethodGet, p.base+"/api/search?all=1&deep=1&path=&q=type:video&vault="+id, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := p.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() // read only
	if resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("not packed: %d %v", resp.StatusCode, resp.Header)
	}
	z, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Hits      []struct{ Path string }
		Found     int
		Truncated bool
	}
	if err := json.NewDecoder(z).Decode(&res); err != nil || len(res.Hits) != count || res.Found != count || res.Truncated {
		t.Fatalf("all: %d of %d, %v", len(res.Hits), res.Found, err)
	}
	paths := make([]string, count) // more than a megabyte of names
	for i, h := range res.Hits {
		paths[i] = h.Path
	}
	list := p.mustPost("/api/files/names/list", map[string]any{"vault": id, "paths": paths})
	if got := len(list["entries"].([]any)); got != cleanListMax || list["truncated"] != true {
		t.Errorf("handed over: %d, %v", got, list["truncated"])
	}
}
