// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/ytdlp"
)

// videoSite serves a video file of 6 MB, one that is too small, a file
// that is no video, and a page (which is for yt-dlp).
func videoSite(t *testing.T) string {
	t.Helper()
	ytdlp.AllowLocal.Store(true)
	big := strings.Repeat("0123456789abcdef", 6<<16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Film.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", strconv.Itoa(len(big)))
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
	t.Cleanup(func() { srv.Close(); ytdlp.AllowLocal.Store(false) })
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
	if e, _ := j["error"].(map[string]any); j["state"] != "failed" || e == nil || e["msg"] != "The download is so small that it cannot be the video." {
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

// Several videos in one job: a page where the second is chosen, a file, and
// one that is gone. What did not load is listed, the others are there.
func TestFetchSeveral(t *testing.T) {
	p, id := vaultPage(t)
	site := videoSite(t)
	args := filepath.Join(t.TempDir(), "args.txt")
	fakeYtDlp(t, p, `echo "$@" >> "`+args+`"
echo "CBI NA Second film"
echo "CBP 1 2 NA"
head -c 6291456 /dev/zero > "dl/Second film.mp4"
`)
	fakeFFmpeg(t, p, "exit 0\n")
	out := p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "quality": "best", "videos": []map[string]any{
		{"url": site + "/watch", "item": 2, "title": "Second"},
		{"url": site + "/gone", "title": "Lost"},
		{"url": site + "/Film.mp4", "title": "Film.mp4"},
	}})
	j := p.waitJob(out["job"].(string))
	e, _ := j["error"].(map[string]any)
	if j["state"] != "failed" || j["title"] != "Second" || j["count"] != 3.0 || e == nil || e["msg"] != "{failed} of {n} videos did not load." {
		t.Fatalf("job %v", j)
	}
	live := j["live"].(map[string]any)
	failed := live["failed"].([]any)
	if live["n"] != 3.0 || live["of"] != 3.0 || len(failed) != 1 || failed[0].(map[string]any)["title"] != "Lost" || failed[0].(map[string]any)["msg"] != "The site answered with an error ({code})." {
		t.Errorf("live %v", live)
	}
	if got := p.list(id, ""); got != "Film.mp4 Second film.mp4" {
		t.Errorf("vault: %s", got)
	}
	b, _ := os.ReadFile(args)
	if !strings.Contains(string(b), "--playlist-items 2") || !strings.Contains(string(b), "-S res:2160") {
		t.Errorf("yt-dlp got: %s", b)
	}
	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}
	for _, body := range []map[string]any{
		{"vault": id, "path": "", "quality": "huge", "url": site + "/Film.mp4"},
		{"vault": id, "path": "", "videos": []map[string]any{{"url": site + "/Film.mp4"}, {"url": "ftp://example.org/x"}}},
		{"vault": id, "path": "", "videos": make([]map[string]any, ytdlp.ListMax+1)},
	} {
		if code, out := p.post("/api/files/fetch", body); code != http.StatusBadRequest {
			t.Errorf("%d %v", code, out)
		}
	}
}

// The check says whether a video loads, and keeps nothing.
func TestFetchCheck(t *testing.T) {
	p, id := vaultPage(t)
	site := videoSite(t)
	fakeFFmpeg(t, p, "exit 0\n")
	for script, want := range map[string]string{
		"head -c 600000 /dev/zero > dl/A.mp4.part; sleep 30":                     "yes",
		"head -c 6291456 /dev/zero > dl/A.mp4":                                   "yes",
		"head -c 9000 /dev/zero > dl/A.mp4":                                      "no",
		"echo 'ERROR: This video is DRM protected' >&2; exit 1":                  "no",
		"echo 'ERROR: Unable to download webpage: connection reset' >&2; exit 1": "maybe",
	} {
		fakeYtDlp(t, p, script+"\n")
		got := p.mustPost("/api/files/fetch/check", map[string]any{"url": site + "/watch", "quality": "720"})
		if got["state"] != want || want != "yes" && got["msg"] == nil {
			t.Errorf("%s: %v", script, got)
		}
	}
	if got := p.list(id, ""); got != "" {
		t.Errorf("vault: %s", got)
	}
	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}
	if code, _ := p.post("/api/files/fetch/check", map[string]any{"url": site + "/watch", "quality": "x"}); code != http.StatusBadRequest {
		t.Errorf("quality x: %d", code)
	}
}

// When the connection fails a video is tried again after a pause; anything
// else is not. What did not load can be sent once more as it stands.
func TestFetchTriesAgain(t *testing.T) {
	p, id := vaultPage(t)
	site := videoSite(t)
	p.srv.fetchWaits = []time.Duration{time.Millisecond, time.Millisecond}
	fakeFFmpeg(t, p, "exit 0\n")
	runs := filepath.Join(t.TempDir(), "runs")
	count := func() int { b, _ := os.ReadFile(runs); os.Remove(runs); return len(b) }
	fakeYtDlp(t, p, `printf x >> "`+runs+`"; [ $(wc -c < "`+runs+`") -lt 3 ] && { echo "ERROR: Unable to download webpage: timed out" >&2; exit 1; }
head -c 6291456 /dev/zero > dl/Late.mp4
`)
	out := p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/watch"})
	if j := p.waitJob(out["job"].(string)); j["state"] != "done" || count() != 3 {
		t.Fatalf("job %v", j)
	}
	fakeYtDlp(t, p, `printf x >> "`+runs+`"; echo "ERROR: Unable to download webpage: timed out" >&2; exit 1`)
	out = p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/watch"})
	if j := p.waitJob(out["job"].(string)); j["state"] != "failed" || count() != 3 {
		t.Fatalf("job %v", j)
	}
	fakeYtDlp(t, p, `printf x >> "`+runs+`"; echo "CBI NA Real title"; echo "ERROR: This video is DRM protected" >&2; exit 1`)
	out = p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "quality": "720", "videos": []any{
		map[string]any{"url": site + "/Film.mp4"}, map[string]any{"url": site + "/watch", "item": 2, "title": "Second"}}})
	j := p.waitJob(out["job"].(string))
	live := j["live"].(map[string]any)
	again, _ := live["again"].([]any)
	if j["state"] != "failed" || count() != 1 || len(again) != 1 || live["quality"] != "720" {
		t.Fatalf("job %v", j)
	}
	if v := again[0].(map[string]any); v["url"] != site+"/watch" || v["item"] != 2.0 || v["title"] != "Real title" {
		t.Errorf("again: %v", v)
	}
	fakeYtDlp(t, p, "head -c 6291456 /dev/zero > dl/Second.mp4\n")
	out = p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": j["dir"], "quality": live["quality"], "videos": again})
	if j := p.waitJob(out["job"].(string)); j["state"] != "done" {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, ""); got != "Film.mp4 Late.mp4 Second.mp4" {
		t.Errorf("vault: %s", got)
	}
}

func TestFetchLook(t *testing.T) {
	p, _ := vaultPage(t)
	site := videoSite(t)
	fakeYtDlp(t, p, `echo '{"_type":"playlist","title":"Evening","entries":[{"_type":"url","url":"https://example.org/a","title":"A","duration":90},{"title":"B"}]}'`)
	one := p.mustPost("/api/files/fetch/look", map[string]any{"url": site + "/Film.mp4"})
	v := one["videos"].([]any)[0].(map[string]any)
	if one["list"] != false || v["title"] != "Film.mp4" || v["size"] != float64(6<<20) {
		t.Errorf("file: %v", one)
	}
	list := p.mustPost("/api/files/fetch/look", map[string]any{"url": site + "/watch", "quality": "best"})
	videos := list["videos"].([]any)
	if list["list"] != true || list["title"] != "Evening" || len(videos) != 2 || videos[0].(map[string]any)["length"] != 90.0 || videos[1].(map[string]any)["item"] != 2.0 {
		t.Errorf("list: %v", list)
	}
	fakeYtDlp(t, p, `echo "ERROR: Unsupported URL: x" >&2; exit 1`)
	if code, out := p.post("/api/files/fetch/look", map[string]any{"url": site + "/watch"}); code != http.StatusUnprocessableEntity {
		t.Errorf("no video: %d %v", code, out)
	}
	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}
	ytdlp.AllowLocal.Store(false)
	if code, _ := p.post("/api/files/fetch/look", map[string]any{"url": "http://192.168.0.1/"}); code != http.StatusForbidden {
		t.Errorf("own network: %d", code)
	}
}

// A live stream: the page ends it and it lands in the folder, however short
// it is; and a video without a part that is gone is there with a note.
func TestFetchLiveAndGaps(t *testing.T) {
	p, id := vaultPage(t)
	site := videoSite(t)
	fakeYtDlp(t, p, `case "$*" in
*--skip-unavailable-fragments*)
	echo '[hlsnative] Total fragments: 50'; echo '[download] Skipping fragment 7 ...'; echo 'CBP 1 2 NA'
	head -c 6000000 /dev/zero > dl/Gap.mp4 ;;
*playlist-items\ 1:10*)
	echo 'CBL is_live'; echo 'CBI NA News'; head -c 90000 /dev/zero > dl/News.mp4.part; sleep 30 ;;
*)
	echo 'CBL not_live'; echo 'CBI NA Gap'; echo '[download] Got error: HTTP Error 404: Not Found. Retrying fragment 7 (3/10)...'; sleep 30 ;;
esac
`)
	ff := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(ff, []byte("#!/bin/sh\n"+looksOnly+"for f; do :; done\nhead -c 50000 /dev/zero > \"$f\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	p.srv.ffmpeg = ffmpeg.Fixed(ff)
	out := p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "videos": []any{
		map[string]any{"url": site + "/watch"}, map[string]any{"url": site + "/watch", "item": 2}}})
	job := out["job"].(string)
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		j, _ := p.srv.jobs.Get(job)
		if l, ok := j.Live.(fetchLive); ok && l.Live > 0 {
			if len(p.srv.fetchSlot) != 0 {
				t.Error("a live stream keeps the other videos waiting")
			}
			break
		}
		if time.Now().After(end) {
			t.Fatalf("no recording: %+v", j)
		}
	}
	if got := p.mustPost("/api/jobs/finish", map[string]any{"id": job}); got["finishing"] != true {
		t.Errorf("finish: %v", got)
	}
	j := p.waitJob(job)
	live, _ := j["live"].(map[string]any)
	gaps, _ := live["gaps"].([]any)
	if j["state"] != "done" || len(gaps) != 1 || gaps[0].(map[string]any)["title"] != "Gap" || gaps[0].(map[string]any)["parts"] != 1.0 {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, ""); got != "Gap.mp4 News.mp4" {
		t.Errorf("vault: %s", got)
	}
}

// With a real yt-dlp (CRYPTCENTRAL_TEST_YTDLP) and the FFmpeg of this
// computer: a film in parts (HLS), its quality, title and progress, and a
// page with two films of which the second is chosen.
func TestFetchWithRealYtDlp(t *testing.T) {
	exe := os.Getenv("CRYPTCENTRAL_TEST_YTDLP")
	ff, err := exec.LookPath("ffmpeg")
	if exe == "" || err != nil {
		t.Skip("no real yt-dlp and FFmpeg")
	}
	p, id := vaultPage(t)
	ytdlp.AllowLocal.Store(true)
	t.Cleanup(func() { ytdlp.AllowLocal.Store(false) })
	p.srv.ytdlp, p.srv.ffmpeg = ytdlp.Fixed(exe), ffmpeg.Fixed(ff)
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command(ff, append([]string{"-v", "error"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	one, two := filepath.Join(dir, "one.mp4"), filepath.Join(dir, "two.mp4")
	run("-f", "lavfi", "-i", "testsrc2=s=1280x720:r=25", "-f", "lavfi", "-i", "sine", "-t", "20", "-c:v", "libx264", "-preset", "ultrafast", "-g", "50", "-b:v", "4M", "-minrate", "4M", "-maxrate", "4M", "-bufsize", "4M", "-c:a", "aac", one)
	run("-i", one, "-map", "0", "-c", "copy", "-metadata", "title=two", two)
	run("-i", one, "-c", "copy", "-hls_time", "2", "-hls_list_size", "0", filepath.Join(dir, "Stream.m3u8"))
	os.WriteFile(filepath.Join(dir, "page.html"), []byte(`<html><title>Two films</title><video src="/one.mp4"></video><video src="/two.mp4"></video>`), 0o600)
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	found := p.mustPost("/api/files/fetch/look", map[string]any{"url": srv.URL + "/page.html"})
	videos := found["videos"].([]any)
	if found["list"] != true || len(videos) != 2 || videos[1].(map[string]any)["item"] != 2.0 {
		t.Fatalf("look: %v", found)
	}
	out := p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "quality": "best", "videos": []any{
		map[string]any{"url": srv.URL + "/Stream.m3u8"}, videos[1]}})
	j := p.waitJob(out["job"].(string))
	if j["state"] != "done" {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, ""); got != "Stream.mp4 Two films (2).mp4" {
		t.Errorf("vault: %s", got)
	}

	// Pages yt-dlp alone does not know what to do with (its plugin does): a
	// list a script hands to the player, and one with a part that is gone.
	list, err := os.ReadFile(filepath.Join(dir, "Stream.m3u8"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "Holes.m3u8"), []byte(strings.Replace(string(list), "Stream3.ts", "gone.ts", 1)), 0o600)
	os.WriteFile(filepath.Join(dir, "script.html"), []byte(`<html><title>In a script</title><script>player.load("/Stream.m3u8?play=1")</script>`), 0o600)
	os.WriteFile(filepath.Join(dir, "holes.html"), []byte(`<html><title>With a hole</title><script>window.setup = {"file": "\/Holes.m3u8"}</script>`), 0o600)
	out = p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "videos": []any{
		map[string]any{"url": srv.URL + "/script.html"}, map[string]any{"url": srv.URL + "/holes.html"}}})
	j = p.waitJob(out["job"].(string))
	live, _ := j["live"].(map[string]any)
	if gaps, _ := live["gaps"].([]any); j["state"] != "done" || len(gaps) != 1 {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, ""); got != "In a script.mp4 Stream.mp4 Two films (2).mp4 With a hole.mp4" {
		t.Errorf("vault: %s", got)
	}

	// The same film once more, into another folder: yt-dlp says how long it
	// is, so the version that is there is found.
	p.mustPost("/api/files/mkdir", map[string]string{"vault": id, "dir": "", "name": "Else"})
	out = p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "Else", "videos": []any{map[string]any{"url": srv.URL + "/Stream.m3u8"}}})
	j = p.waitJob(out["job"].(string))
	live, _ = j["live"].(map[string]any)
	if again, _ := live["again"].([]any); j["state"] != "failed" || len(again) != 1 || again[0].(map[string]any)["there"] != "Stream.mp4" || again[0].(map[string]any)["other"] != true {
		t.Fatalf("another version: %v", j)
	}
}

// A video whose name the folder has already is not loaded a second time, and
// never saved as "Name (2)" without being asked for (the user's wish).
func TestFetchLeavesWhatIsThere(t *testing.T) {
	p, id := vaultPage(t)
	site := videoSite(t)
	args := filepath.Join(t.TempDir(), "args.txt")
	fakeYtDlp(t, p, `echo "$@" >> "`+args+`"
echo "CBI NA A film: part 1"
echo "CBP 1 2 NA"
sleep 1
head -c 6291456 /dev/zero > "dl/A film part 1.mp4"
`)
	fakeFFmpeg(t, p, "exit 0\n")
	load := func(v map[string]any) map[string]any {
		out := p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "videos": []map[string]any{v}})
		return p.waitJob(out["job"].(string))
	}
	msg := func(j map[string]any) any { e, _ := j["error"].(map[string]any); return e["msg"] }
	const there = "The folder already has a video of this name."

	file := map[string]any{"url": site + "/Film.mp4", "title": "Film.mp4"}
	if j := load(file); j["state"] != "done" {
		t.Fatalf("first: %v", j)
	}
	j := load(file)
	if j["state"] != "failed" || msg(j) != there {
		t.Fatalf("second: %v", j)
	}
	// The title is known only once the download begins.
	watch := map[string]any{"url": site + "/watch"}
	if j := load(watch); j["state"] != "done" {
		t.Fatalf("page: %v", j)
	}
	if j := load(watch); j["state"] != "failed" || msg(j) != there {
		t.Fatalf("page, second: %v", j)
	}
	if got := p.list(id, ""); got != "A film part 1.mp4 Film.mp4" {
		t.Errorf("vault: %s", got)
	}
	// Keep both: the page sends back what the job says, with its answer.
	again := j["live"].(map[string]any)["again"].([]any)[0].(map[string]any)
	if again["there"] != "Film.mp4" || again["size"] != float64(6<<20) {
		t.Errorf("the page shows %v", again)
	}
	again["mode"] = "keep"
	if j := load(again); j["state"] != "done" {
		t.Fatalf("anyway: %v", j)
	}
	if got := p.list(id, ""); got != "A film part 1.mp4 Film (2).mp4 Film.mp4" {
		t.Errorf("vault: %s", got)
	}

	// Replace: the same name, and one with another ending.
	again["mode"] = "replace"
	if j := load(again); j["state"] != "done" {
		t.Fatalf("replace: %v", j)
	}
	d, err := p.srv.app.Drive(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Upload(t.Context(), "Second.mkv", strings.NewReader("old"), 3, time.Now(), drive.UploadRefuse); err != nil {
		t.Fatal(err)
	}
	named := map[string]any{"url": site + "/Film.mp4", "name": "Second"}
	if j := load(named); j["state"] != "failed" || msg(j) != there {
		t.Fatalf("another ending: %v", j)
	}
	named["mode"], named["there"] = "replace", "Second.mkv"
	if j := load(named); j["state"] != "done" {
		t.Fatalf("replace another ending: %v", j)
	}
	if got := p.list(id, ""); got != "A film part 1.mp4 Film (2).mp4 Film.mp4 Second.mp4" {
		t.Errorf("vault: %s", got)
	}
	// A replacement that does not load leaves the old one.
	if j := load(map[string]any{"url": site + "/gone", "name": "Second", "mode": "replace", "there": "Second.mp4"}); j["state"] != "failed" {
		t.Fatalf("gone: %v", j)
	}
	if got := p.list(id, ""); !strings.Contains(got, "Second.mp4") {
		t.Errorf("vault: %s", got)
	}
}

// A film that is in the vault in another version is asked about, wherever
// it lies, but not a film of another length that only shares the name.
func TestFetchFindsAnotherVersion(t *testing.T) {
	p, id := vaultPage(t)
	site := videoSite(t)
	film, err := os.ReadFile("../probe/testdata/hevc-ac3.mp4")
	if err != nil {
		t.Fatal(err)
	}
	p.mustPost("/api/files/mkdir", map[string]string{"vault": id, "dir": "", "name": "Old"})
	if code, out := p.upload(id, "Old/A.film.cf.480p.h265.mp4", string(film), ""); code != http.StatusOK {
		t.Fatalf("%d %v", code, out)
	}
	waitFor(t, func() bool { // it is on its way to the vault for a moment
		return p.mustPost("/api/doubles", map[string]any{"vault": id, "path": ""})["files"] == float64(1)
	})
	seconds := p.mustPost("/api/doubles/look", map[string]any{"vault": id, "path": "Old/A.film.cf.480p.h265.mp4"})["seconds"].(float64)
	fakeFFmpeg(t, p, "exit 0\n")
	site2 := func(long string) {
		fakeYtDlp(t, p, "echo 'CBF "+long+" 1080'\necho 'CBI NA A film'\necho 'CBP 1 2 NA'\nsleep 2\nhead -c 6291456 /dev/zero > 'dl/A film.mp4'\n")
	}
	load := func(v map[string]any) map[string]any {
		return p.waitJob(p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "videos": []map[string]any{v}})["job"].(string))
	}
	watch := map[string]any{"url": site + "/watch"}

	site2(strconv.FormatFloat(seconds, 'f', 1, 64))
	j := load(watch)
	if e, _ := j["error"].(map[string]any); j["state"] != "failed" || e["msg"] != "You have this film already, in another version." {
		t.Fatalf("not asked: %v", j)
	}
	again := j["live"].(map[string]any)["again"].([]any)[0].(map[string]any)
	if again["there"] != "A.film.cf.480p.h265.mp4" || again["in"] != "Old" || again["other"] != true || again["marks"] != "48p h265" || again["lines"] != float64(1080) || again["size"] != float64(len(film)) {
		t.Errorf("the page shows %v", again)
	}
	if got := p.list(id, ""); got != "Old/" && got != "Old" {
		t.Errorf("vault: %s", got)
	}
	again["mode"] = "keep"
	if j := load(again); j["state"] != "done" {
		t.Fatalf("keep: %v", j)
	}
	if got := p.list(id, "Old"); got != "A.film.cf.480p.h265.mp4" {
		t.Errorf("Old: %s", got)
	}
	p.job("/api/files/delete", map[string]any{"vault": id, "paths": []string{"A film.mp4"}})

	again["mode"] = "replace"
	if j := load(again); j["state"] != "done" {
		t.Fatalf("replace: %v", j)
	}
	if top, old := p.list(id, ""), p.list(id, "Old"); !strings.Contains(top, "A film.mp4") || old != "" {
		t.Errorf("vault: %s, Old: %s", top, old)
	}
	p.job("/api/files/delete", map[string]any{"vault": id, "paths": []string{"A film.mp4"}})

	// Another film of that name; and one whose length nobody says.
	if code, out := p.upload(id, "Old/A.film.cf.480p.h265.mp4", string(film), ""); code != http.StatusOK {
		t.Fatalf("%d %v", code, out)
	}
	for _, long := range []string{"5400", "NA"} {
		site2(long)
		if j := load(watch); j["state"] != "done" {
			t.Fatalf("length %s: %v", long, j)
		}
		p.job("/api/files/delete", map[string]any{"vault": id, "paths": []string{"A film.mp4"}})
	}
}
