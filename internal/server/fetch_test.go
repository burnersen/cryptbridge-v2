// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/burnersen/cryptbridge-v2/internal/ytdlp"
)

// videoSite serves a video file of 6 MB, one that is too small, a file
// that is no video, and a page (which is for yt-dlp).
func videoSite(t *testing.T) string {
	t.Helper()
	ytdlp.AllowLocal = true
	big := strings.Repeat("0123456789abcdef", 6<<16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Film.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Write([]byte(big))
		case "/small.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Write([]byte("tiny"))
		case "/watch":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<html>" + r.Header.Get("Cookie")))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() { srv.Close(); ytdlp.AllowLocal = false })
	return srv.URL
}

func fakeYtDlp(t *testing.T, p *page, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake yt-dlp is a shell script")
	}
	exe := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	p.srv.ytdlp = ytdlp.Fixed(exe)
}

func TestFetchAVideoFile(t *testing.T) {
	p, id := vaultPage(t)
	site := videoSite(t)
	p.mustPost("/api/files/mkdir", map[string]any{"vault": id, "dir": "", "name": "Loaded"})
	out := p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "Loaded", "url": site + "/Film.mp4"})
	if j := p.waitJob(out["job"].(string)); j["state"] != "done" || j["kind"] != "fetch" || j["title"] != "127.0.0.1" {
		t.Fatalf("job %v", j)
	}
	out = p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "Loaded", "url": site + "/Film.mp4", "name": "My evening"})
	if j := p.waitJob(out["job"].(string)); j["state"] != "done" {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, "Loaded"); got != "Film.mp4 My evening.mp4" {
		t.Fatalf("folder: %s", got)
	}
	// Too small: it did not work, and nothing stays.
	out = p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/small.mp4"})
	j := p.waitJob(out["job"].(string))
	if e, _ := j["error"].(map[string]any); j["state"] != "failed" || e == nil || e["msg"] != "The download is smaller than 5 MB, so it did not work." {
		t.Fatalf("job %v", j)
	}
	out = p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/gone"})
	if j := p.waitJob(out["job"].(string)); j["state"] != "failed" {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, ""); got != "Loaded" {
		t.Fatalf("vault: %s", got)
	}
	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}
}

func TestFetchRefuses(t *testing.T) {
	p, id := vaultPage(t)
	for _, c := range []struct {
		body map[string]any
		code int
	}{
		{map[string]any{"vault": id, "path": "", "url": "http://127.0.0.1:1/x.mp4"}, http.StatusForbidden},
		{map[string]any{"vault": id, "path": "", "url": "http://192.168.0.1/x.mp4"}, http.StatusForbidden},
		{map[string]any{"vault": id, "path": "", "url": "file:///etc/passwd"}, http.StatusBadRequest},
		{map[string]any{"vault": id, "path": "", "url": ""}, http.StatusBadRequest},
		{map[string]any{"vault": id, "path": "../x", "url": "https://1.1.1.1/x.mp4"}, http.StatusBadRequest},
		{map[string]any{"vault": id, "path": "", "url": "https://1.1.1.1/x.mp4", "name": "a/b"}, http.StatusBadRequest},
		{map[string]any{"vault": id, "path": "No such folder", "url": "https://1.1.1.1/x.mp4"}, http.StatusNotFound},
	} {
		if code, out := p.post("/api/files/fetch", c.body); code != c.code {
			t.Errorf("%v: %d %v", c.body, code, out)
		}
	}
}

func TestFetchAPortalWithLogins(t *testing.T) {
	p, id := vaultPage(t)
	site := videoSite(t)
	// The fake yt-dlp writes a video of 6 MB and keeps what it was given.
	seen := filepath.Join(t.TempDir(), "seen.txt")
	fakeYtDlp(t, p, `echo "$@" > "`+seen+`"
for a; do case "$prev" in --cookies) cat "$a" >> "`+seen+`";; esac; prev="$a"; done
echo "CBP 1 2 NA"
head -c 6291456 /dev/zero > "dl/A portal video.mp4"
`)
	fakeFFmpeg(t, p, "exit 0\n")
	if code, out := p.post("/api/logins", map[string]any{"text": "nothing here"}); code != http.StatusUnprocessableEntity {
		t.Fatalf("no cookies: %d %v", code, out)
	}
	out := p.mustPost("/api/logins", map[string]any{"text": "# Netscape HTTP Cookie File\n.example.org\tTRUE\t/\tTRUE\t0\tsession\tsecret-value\n"})
	if sites := out["sites"].([]any); len(sites) != 1 || sites[0] != "example.org" {
		t.Fatalf("saved: %v", out)
	}
	code, body := p.get("/api/logins")
	if code != http.StatusOK || !strings.Contains(string(body), `"site":"example.org","cookies":1`) || strings.Contains(string(body), "secret-value") {
		t.Fatalf("logins: %d %s", code, body)
	}
	out = p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/watch"})
	if j := p.waitJob(out["job"].(string)); j["state"] != "done" {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, ""); got != "A portal video.mp4" {
		t.Fatalf("vault: %s", got)
	}
	b, _ := os.ReadFile(seen)
	if !strings.Contains(string(b), "-- "+site+"/watch") || !strings.Contains(string(b), "session\tsecret-value") {
		t.Errorf("yt-dlp got: %s", b)
	}
	// The cookie file went with the job.
	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}
	p.mustPost("/api/logins/delete", map[string]any{"site": "example.org"})
	if code, _ := p.post("/api/logins/delete", map[string]any{"site": "example.org"}); code != http.StatusNotFound {
		t.Errorf("delete twice: %d", code)
	}
	// yt-dlp fails: its reason in a sentence, nothing left.
	fakeYtDlp(t, p, `echo "ERROR: [x] 1: This video is DRM protected" >&2; printf half > dl/half.mp4.part; exit 1`)
	out = p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/watch"})
	j := p.waitJob(out["job"].(string))
	if e, _ := j["error"].(map[string]any); j["state"] != "failed" || e == nil || e["msg"] != "The video is protected against copying (DRM)." {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, ""); got != "A portal video.mp4" {
		t.Fatalf("vault: %s", got)
	}
}
