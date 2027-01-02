// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type placesAnswer struct{ Favorites, Recent []placeView }

func places1(t *testing.T, p *page, body map[string]any) placesAnswer {
	t.Helper()
	var code int
	var m map[string]any
	if body == nil {
		var raw []byte
		code, raw = p.get("/api/places")
		_ = json.Unmarshal(raw, &m) // ignore: the check below sees it
	} else {
		code, m = p.post("/api/places", body)
	}
	if code != http.StatusOK {
		t.Fatalf("%v: %d %v", body, code, m)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var out placesAnswer
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func namesOf(l []placeView) string {
	out := []string{}
	for _, p := range l {
		out = append(out, p.Name)
	}
	return strings.Join(out, ",")
}

func TestFavorites(t *testing.T) {
	p, id := vaultPage(t)
	dir := t.TempDir()
	base := onDisk(dir)
	putFile(t, dir, "Films/one.mp4", "x")
	for _, d := range []string{"Series", "Secret"} {
		if code, b := p.post("/api/files/mkdir", map[string]any{"vault": id, "dir": "", "name": d}); code != http.StatusOK {
			t.Fatalf("%d %v", code, b)
		}
	}
	places1(t, p, map[string]any{"do": "add", "vault": id, "path": "Series"})
	places1(t, p, map[string]any{"do": "add", "vault": testDisk, "path": base + "/Films"})
	got := places1(t, p, map[string]any{"do": "add", "vault": id, "path": ""})
	if namesOf(got.Favorites) != "Series,Films,Films" || got.Favorites[0].Where != "Films › Series" ||
		got.Favorites[1].Where != filepath.Join(dir, "Films") || !got.Favorites[1].Plain || got.Favorites[0].Plain {
		t.Fatalf("%+v", got.Favorites)
	}
	// Twice is once; a name of one's own; another order.
	places1(t, p, map[string]any{"do": "add", "vault": id, "path": "Series"})
	places1(t, p, map[string]any{"do": "rename", "vault": id, "path": "Series", "name": "To watch"})
	got = places1(t, p, map[string]any{"do": "order", "list": []map[string]any{{"vault": testDisk, "path": base + "/Films"}, {"vault": id, "path": "Series"}}})
	if namesOf(got.Favorites) != "Films,To watch,Films" {
		t.Fatalf("order: %s", namesOf(got.Favorites))
	}
	if code, _ := p.post("/api/places", map[string]any{"do": "rename", "vault": id, "path": "Series", "name": strings.Repeat("x", 61)}); code != http.StatusBadRequest {
		t.Fatalf("long name: %d", code)
	}

	// The newest folder first, once each; gone ones go.
	for _, d := range []string{"Series", "Secret", "Series"} {
		places1(t, p, map[string]any{"do": "visit", "vault": id, "path": d})
	}
	if got = places1(t, p, nil); namesOf(got.Recent) != "Series,Secret" {
		t.Fatalf("recent: %s", namesOf(got.Recent))
	}
	if got = places1(t, p, map[string]any{"do": "leave", "vault": id, "path": "Series"}); namesOf(got.Recent) != "Secret" {
		t.Fatalf("left: %s", namesOf(got.Recent))
	}

	// They follow a renamed folder, with what is in it.
	places1(t, p, map[string]any{"do": "add", "vault": id, "path": "Secret/Deep"})
	if code, b := p.post("/api/files/rename", map[string]any{"vault": id, "path": "Secret", "name": "Open"}); code != http.StatusOK {
		t.Fatalf("%d %v", code, b)
	}
	got = places1(t, p, nil)
	if namesOf(got.Recent) != "Open" || got.Favorites[3].Path != "Open/Deep" {
		t.Fatalf("after the rename: %+v", got)
	}

	// No name of a vault lies in the clear, and a restart finds them again.
	raw, err := os.ReadFile(filepath.Join(p.dir, "places"))
	if err != nil || bytes.Contains(raw, []byte("Series")) || bytes.Contains(raw, []byte("watch")) {
		t.Fatalf("the file: %v %q", err, raw)
	}
	p.srv.places.of, p.srv.places.all = nil, nil
	if again := places1(t, p, nil); namesOf(again.Favorites) != namesOf(got.Favorites) || namesOf(again.Recent) != "Open" {
		t.Fatalf("read again: %+v", again)
	}
	if got = places1(t, p, map[string]any{"do": "clear"}); len(got.Recent) != 0 || len(got.Favorites) != 4 {
		t.Fatalf("cleared: %+v", got)
	}
	if got = places1(t, p, map[string]any{"do": "remove", "vault": id, "path": "Series"}); namesOf(got.Favorites) != "Films,Films,Deep" {
		t.Fatalf("removed: %s", namesOf(got.Favorites))
	}
}

// Other programs are only for the page of the computer itself, and get the
// path the file has there.
func TestLocalPrograms(t *testing.T) {
	p, id := vaultPage(t)
	dir := t.TempDir()
	putFile(t, dir, "Films/one, two.mkv", "x")
	var shown []string
	p.srv.reveal = revealer{show: func(f string) error { shown = append(shown, "show "+f); return nil }, open: func(f string) error { shown = append(shown, "open "+f); return nil }}
	at := map[string]any{"vault": testDisk, "path": onDisk(dir) + "/Films/one, two.mkv"}
	for _, do := range []string{"show", "open"} {
		if code, b := p.post("/api/local/"+do, at); code != http.StatusOK {
			t.Fatalf("%s: %d %v", do, code, b)
		}
	}
	full := filepath.Join(dir, "Films", "one, two.mkv")
	if strings.Join(shown, "|") != "show "+full+"|open "+full {
		t.Fatalf("%q", shown)
	}
	for _, c := range []struct {
		vault, path string
		code        int
	}{{testDisk, onDisk(dir) + "/none.mkv", http.StatusNotFound}, {testDisk, "../etc", http.StatusBadRequest}, {id, "", http.StatusConflict},
		{testDisk, onDisk(p.dir) + "/keyring.json", http.StatusForbidden}} {
		if code, b := p.post("/api/local/open", map[string]any{"vault": c.vault, "path": c.path}); code != c.code {
			t.Errorf("%s %q: %d %v, want %d", c.vault, c.path, code, b, c.code)
		}
	}
	if len(shown) != 2 {
		t.Fatalf("%q", shown)
	}
	// The way back (0.70): what the Explorer opened, as the page names it.
	for path, want := range map[string]map[string]any{
		full:                        {"vault": testDisk, "path": onDisk(dir) + "/Films/one, two.mkv", "dir": false},
		filepath.Join(dir, "Films"): {"vault": testDisk, "path": onDisk(dir) + "/Films", "dir": true},
	} {
		if code, b := p.post("/api/local/find", map[string]any{"path": path}); code != http.StatusOK || !reflect.DeepEqual(b, want) {
			t.Errorf("find %s: %d %v", path, code, b)
		}
	}
	for _, path := range []string{"", "one.mkv", filepath.Join(dir, "none.mkv")} {
		if code, b := p.post("/api/local/find", map[string]any{"path": path}); code != http.StatusNotFound {
			t.Errorf("find %q: %d %v", path, code, b)
		}
	}
	// Other devices get the page of the owner without these routes.
	for _, path := range []string{"/api/local", "/api/local/open", "/api/local/find", "/api/openwith"} {
		if code := status(p.srv.ownerMux(), path); code != http.StatusNotFound {
			t.Errorf("%s from another device: %d", path, code)
		}
	}
}

func status(h http.Handler, path string) int {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}")))
	return w.Code
}
