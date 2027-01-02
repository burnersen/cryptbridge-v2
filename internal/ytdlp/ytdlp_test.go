// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ytdlp

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// release is a yt-dlp release on a local server, signed with a test key.
type release struct {
	tag  string
	exe  []byte
	sums []byte // nil: made of exe
	sig  []byte // nil: a valid signature of sums
	// noPage: the page of the newest release is refused (a proxy), only downloads work.
	noPage bool
}

func served(t *testing.T, k testKey, rel *release) *Tool {
	t.Helper()
	tool := New(filepath.Join(t.TempDir(), "yt-dlp"), nil)
	tool.asset = "yt-dlp_test"
	tool.key = func() (pgpKey, error) { return k.key, nil }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sum := sha256.Sum256(rel.exe)
		sums := rel.sums
		if sums == nil {
			sums = []byte(hex.EncodeToString(sum[:]) + "  yt-dlp_test\n")
		}
		sig := rel.sig
		if sig == nil {
			sig = signForTest(t, k, sums, true)
		}
		switch r.URL.Path {
		case "/releases/latest":
			if rel.noPage {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			http.Redirect(w, r, "/releases/tag/"+rel.tag, http.StatusFound)
		case "/releases/latest/download/SHA2-256SUMS":
			http.Redirect(w, r, "/releases/download/"+rel.tag+"/SHA2-256SUMS", http.StatusFound)
		case "/releases/download/" + rel.tag + "/SHA2-256SUMS":
			w.Write(sums)
		case "/releases/download/" + rel.tag + "/SHA2-256SUMS.sig":
			w.Write(sig)
		case "/releases/download/" + rel.tag + "/yt-dlp_test":
			w.Write(rel.exe)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	tool.repo, tool.spare = srv.URL, ""
	return tool
}

// spareOf gives tool the spare copy rel, signed with k.
func spareOf(t *testing.T, tool *Tool, k testKey, rel *release) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sum := sha256.Sum256(rel.exe)
		sums := []byte(hex.EncodeToString(sum[:]) + "  yt-dlp_test\n")
		switch r.URL.Path {
		case "/spare/VERSION":
			io.WriteString(w, rel.tag+"\n")
		case "/spare/SHA2-256SUMS":
			w.Write(sums)
		case "/spare/SHA2-256SUMS.sig":
			w.Write(signForTest(t, k, sums, true))
		case "/spare/yt-dlp_test":
			w.Write(rel.exe)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	tool.spare = srv.URL + "/spare/"
}

// Should yt-dlp's own releases be gone one day, the spare copy steps in: only
// signed by yt-dlp, never instead of a newer one, never while yt-dlp is there.
func TestSpareCopyStepsIn(t *testing.T) {
	k, other := newTestKey(t), newTestKey(t)
	gone := "http://127.0.0.1:1"
	ready := func(tool *Tool) (string, error) {
		tool.checked = time.Time{}
		exe, err := tool.Ready(context.Background(), nil)
		if err != nil {
			return "", err
		}
		return content(t, exe), nil
	}
	tool := served(t, k, &release{tag: "2026.10.26", exe: []byte("original")})
	spareOf(t, tool, k, &release{tag: "2026.11.30", exe: []byte("spare")})
	repo := tool.repo
	if got, err := ready(tool); err != nil || got != "original" {
		t.Fatalf("yt-dlp is there: %q, %v", got, err)
	}
	tool.repo = gone
	if got, err := ready(tool); err != nil || got != "spare" || tool.Info().Version != "2026.11.30" {
		t.Fatalf("yt-dlp is gone, the copy is newer: %q, %v", got, err)
	}
	if left := checkEvery - time.Since(tool.checked); left < 50*time.Minute || left > spareLasts {
		t.Errorf("yt-dlp is asked again in %v", left)
	}
	spareOf(t, tool, k, &release{tag: "2026.10.01", exe: []byte("old")})
	if got, err := ready(tool); err != nil || got != "spare" {
		t.Fatalf("an older copy: %q, %v", got, err)
	}
	tool.repo = repo
	if got, err := ready(tool); err != nil || got != "original" {
		t.Fatalf("yt-dlp is back: %q, %v", got, err)
	}

	fresh := served(t, k, &release{})
	fresh.repo = gone
	spareOf(t, fresh, other, &release{tag: "2026.11.30", exe: []byte("evil")})
	if _, err := ready(fresh); err == nil {
		t.Fatal("a copy signed by another key was installed")
	}
	spareOf(t, fresh, k, &release{tag: "2026.11.30", exe: []byte("spare")})
	if got, err := ready(fresh); err != nil || got != "spare" {
		t.Fatalf("nothing installed: %q, %v", got, err)
	}
}

// The real spare copy, with yt-dlp's own releases out of reach (the workflow
// "Mirror yt-dlp").
func TestLiveSpareCopy(t *testing.T) {
	if os.Getenv("CRYPTCENTRAL_TEST_SPARE") == "" {
		t.Skip("CRYPTCENTRAL_TEST_SPARE is not set")
	}
	tool := New(filepath.Join(t.TempDir(), "yt-dlp"), nil)
	tool.repo = "http://127.0.0.1:1"
	exe, err := tool.Ready(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(exe, "--version").Output()
	if got := strings.TrimSpace(string(out)); err != nil || got == "" || got != tool.Info().Version {
		t.Fatalf("yt-dlp says %q, installed is %q: %v", got, tool.Info().Version, err)
	}
	t.Log("yt-dlp", tool.Info().Version)
}

func content(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestReadyInstallsASignedReleaseAndKeepsTheOld(t *testing.T) {
	k := newTestKey(t)
	rel := &release{tag: "2026.10.26", exe: []byte("first")}
	tool := served(t, k, rel)
	if i := tool.Info(); !i.Available || i.Installed {
		t.Fatalf("info before: %+v", i)
	}
	exe, err := tool.Ready(context.Background(), nil)
	if err != nil || content(t, exe) != "first" {
		t.Fatalf("first: %v", err)
	}
	if i := tool.Info(); !i.Installed || i.Version != "2026.10.26" {
		t.Fatalf("info: %+v", i)
	}
	// A new release within twelve hours is not asked for; after them it replaces the old one.
	rel.tag, rel.exe, rel.noPage = "2026.11.30", []byte("second"), true
	if exe, _ = tool.Ready(context.Background(), nil); content(t, exe) != "first" {
		t.Fatal("asked again too early")
	}
	tool.checked = time.Time{}
	if exe, err = tool.Ready(context.Background(), nil); err != nil || content(t, exe) != "second" || content(t, exe+".old") != "first" {
		t.Fatalf("second: %v", err)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(exe); fi.Mode().Perm()&0o100 == 0 {
			t.Error("not executable")
		}
	}
}

func TestReadyNeverInstallsUncheckedFiles(t *testing.T) {
	k, other := newTestKey(t), newTestKey(t)
	good := "0000000000000000000000000000000000000000000000000000000000000000  yt-dlp_test\n"
	cases := map[string]*release{
		"signed by another key": {tag: "2026.10.26", exe: []byte("x"), sums: []byte(good), sig: signForTest(t, other, []byte(good), true)},
		"file differs":          {tag: "2026.10.26", exe: []byte("x"), sums: []byte(good)},
		"not in the list":       {tag: "2026.10.26", exe: []byte("x"), sums: []byte(strings.Replace(good, "yt-dlp_test", "yt-dlp.exe", 1))},
		"odd tag":               {tag: "latest", exe: []byte("x")},
	}
	for name, rel := range cases {
		tool := served(t, k, rel)
		if _, err := tool.Ready(context.Background(), nil); err == nil {
			t.Errorf("%s: installed", name)
		} else if name == "signed by another key" && !errors.Is(err, ErrSignature) {
			t.Errorf("%s: %v", name, err)
		}
		if left, _ := os.ReadDir(tool.dir); len(left) != 0 {
			t.Errorf("%s: left %v", name, left)
		}
	}
	// With an intact one installed, a bad new release changes nothing and the old one goes on.
	rel := &release{tag: "2026.10.26", exe: []byte("first")}
	tool := served(t, k, rel)
	if _, err := tool.Ready(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	rel.tag, rel.exe, rel.sums = "2026.11.30", []byte("evil"), []byte(good)
	tool.checked = time.Time{}
	exe, err := tool.Ready(context.Background(), nil)
	if err != nil || content(t, exe) != "first" || tool.Info().Version != "2026.10.26" {
		t.Fatalf("after a bad release: %v", err)
	}
	// A changed program file is not run: it is fetched anew.
	rel.tag, rel.exe, rel.sums = "2026.10.26", []byte("first"), nil
	os.WriteFile(exe, []byte("tampered"), 0o700)
	if exe, err = tool.Ready(context.Background(), nil); err != nil || content(t, exe) != "first" {
		t.Fatalf("after tampering: %v", err)
	}
}

func TestAssets(t *testing.T) {
	sums := readTestdata(t, "SHA2-256SUMS")
	for _, p := range [][2]string{{"windows", "amd64"}, {"windows", "arm64"}, {"linux", "amd64"}, {"linux", "arm64"}} {
		if _, err := parseSums(sums, asset(p[0], p[1])); err != nil {
			t.Errorf("%v: %v", p, err)
		}
	}
	if asset("plan9", "amd64") != "" {
		t.Error("plan9")
	}
}

const cookiesTxt = "# Netscape HTTP Cookie File\n" +
	".example.org\tTRUE\t/\tTRUE\t0\tsession\tabc\r\n" +
	"#HttpOnly_www.example.org\tFALSE\t/videos\tFALSE\t4102444800\tid\t7\n" +
	"news.bbc.co.uk\tFALSE\t/\tFALSE\t1\told\tx\n" +
	"not a cookie\n" + "bad domain!\tTRUE\t/\tTRUE\t0\ta\tb\n"

func TestCookies(t *testing.T) {
	sites := ParseCookies(cookiesTxt)
	if len(sites) != 2 || len(sites["example.org"]) != 2 || len(sites["bbc.co.uk"]) != 1 {
		t.Fatalf("sites: %v", sites)
	}
	lines := strings.Join(sites["example.org"], "\n")
	if n, exp := CookieStats(lines); n != 2 || exp != 4102444800 {
		t.Errorf("stats: %d %d", n, exp)
	}
	file := CookieFile(map[string]string{"example.org": lines, "bbc.co.uk": sites["bbc.co.uk"][0]})
	if !strings.HasPrefix(file, "# Netscape HTTP Cookie File\n") || strings.Count(file, "\t") != 18 || CookieFile(nil) != "" {
		t.Errorf("file: %q", file)
	}
	now := time.Unix(1800000000, 0)
	for addr, want := range map[string]string{
		"https://www.example.org/videos/1": "session=abc; id=7",
		"https://example.org/":             "session=abc",
		"http://www.example.org/videos/1":  "id=7", // secure cookies only over https
		"https://news.bbc.co.uk/":          "",     // ended
		"https://badexample.org/":          "",
	} {
		u, _ := url.Parse(addr)
		if got := cookiesFor(file, u, now); got != want {
			t.Errorf("%s: %q", addr, got)
		}
	}
	if !ValidSite("example.org") || ValidSite("../x") || ValidSite("") {
		t.Error("ValidSite")
	}
}

func TestPublicURL(t *testing.T) {
	for _, bad := range []string{"", "ftp://example.org/a", "https://", "https://a b", "https://user:pw@example.org/", "file:///etc/passwd"} {
		if _, err := PublicURL(context.Background(), bad); userr.Status(err) != http.StatusBadRequest {
			t.Errorf("%q: %v", bad, err)
		}
	}
	for _, local := range []string{"http://127.0.0.1:47823/", "http://localhost/", "http://192.168.1.1/x", "http://[::1]/", "http://169.254.169.254/", "http://100.64.0.1/", "http://10.0.0.5/"} {
		if _, err := PublicURL(context.Background(), local); userr.Status(err) != http.StatusForbidden {
			t.Errorf("%q: %v", local, err)
		}
	}
	if _, err := PublicURL(context.Background(), "https://1.1.1.1/film.mp4"); err != nil {
		t.Error(err)
	}
}

func TestDirect(t *testing.T) {
	AllowLocal.Store(true)
	t.Cleanup(func() { AllowLocal.Store(false) })
	film := strings.Repeat("film", 1000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/film.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Write([]byte(film))
		case "/get":
			w.Header().Set("Content-Disposition", `attachment; filename="../My Film.mkv"`)
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write([]byte(film + r.Header.Get("Cookie")))
		case "/moved":
			http.Redirect(w, r, "/film.mp4", http.StatusFound)
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte("<html>"))
		case "/list.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		case "/zip":
			w.Header().Set("Content-Type", "application/zip")
		case "/refused":
			w.WriteHeader(http.StatusForbidden)
		case "/short":
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", "9000")
			w.Write([]byte(film))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	load := func(p, cookies string) (string, error) {
		u, _ := url.Parse(srv.URL + p)
		return Direct(context.Background(), u, cookies, "", t.TempDir(), func(Report) {})
	}
	host := strings.TrimPrefix(srv.URL, "http://")
	host = host[:strings.LastIndex(host, ":")]
	for p, want := range map[string]string{"/film.mp4": "film.mp4", "/moved": "film.mp4", "/get": "My Film.mkv"} {
		file, err := load(p, host+"\tFALSE\t/\tFALSE\t0\tlogin\tyes\n")
		if err != nil || filepath.Base(file) != want {
			t.Fatalf("%s: %q %v", p, file, err)
		}
		if p == "/get" && !strings.HasSuffix(content(t, file), "login=yes") {
			t.Error("the cookies did not go along")
		}
	}
	for _, p := range []string{"/page", "/list.m3u8", "/zip", "/refused"} {
		if file, err := load(p, ""); file != "" || err != nil {
			t.Errorf("%s is for yt-dlp: %q %v", p, file, err)
		}
	}
	if _, err := load("/gone", ""); userr.Status(err) != http.StatusUnprocessableEntity {
		t.Errorf("/gone: %v", err)
	}
	dir := t.TempDir()
	u, _ := url.Parse(srv.URL + "/short")
	if _, err := Direct(context.Background(), u, "", "", dir, func(Report) {}); err == nil {
		t.Error("a download that broke off counted as done")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
	// Without the test switch nothing is loaded from this computer.
	AllowLocal.Store(false)
	if _, err := load("/film.mp4", ""); userr.Status(err) != http.StatusForbidden {
		t.Errorf("local address: %v", err)
	}
}

func TestPortal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake yt-dlp is a shell script")
	}
	fake := func(script string) string {
		exe := filepath.Join(t.TempDir(), "yt-dlp")
		os.WriteFile(exe, []byte("#!/bin/sh\n"+script), 0o700)
		return exe
	}
	var shares []float64
	title := ""
	dir := t.TempDir()
	// Two parts without sizes: each counts half.
	exe := fake(`echo "$@" > args.txt
echo 'CBI [{"format_id": "1"}, {"format_id": "2"}] A film: part [1]'
echo "CBP 50 100 NA"; echo "CBP 100 100 NA"; echo "CBP 10 NA 40"
printf video > dl/Film.mp4; printf x > dl/Film.f1.mp4.part
`)
	page := Page{URL: "https://example.org/watch?v=1", Exe: exe, Cookies: "/c/cookies.txt", FFmpeg: "/ff/ffmpeg", Deno: "/d/deno", Item: 3, Quality: Best}
	file, err := Portal(context.Background(), page, dir, func(r Report) {
		title = r.Title
		if r.Share >= 0 {
			shares = append(shares, r.Share)
		}
	})
	if err != nil || filepath.Base(file) != "Film.mp4" || title != "A film: part [1]" {
		t.Fatalf("%q %q %v", file, title, err)
	}
	args := content(t, filepath.Join(dir, "args.txt"))
	for _, want := range []string{"--ignore-config", "--no-playlist", "--playlist-items 3", "-S res:2160,", "--js-runtimes deno:/d/deno", "--concurrent-fragments 4",
		"--ffmpeg-location /ff", "--cookies /c/cookies.txt", "--abort-on-unavailable-fragments", "-- https://example.org/watch?v=1"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q: %s", want, args)
		}
	}
	if len(shares) != 3 || shares[0] != 0.25 || shares[1] != 0.5 || shares[2] != 0.625 {
		t.Errorf("shares: %v", shares)
	}
	// Without a choice it is the quality that plays everywhere, as before.
	if args := strings.Join(Page{URL: "x"}.loadArgs("dl"), " "); !strings.Contains(args, "-S vcodec:h264,res,acodec:m4a") || strings.Contains(args, "--js-runtimes") || strings.Contains(args, "--cookies") {
		t.Errorf("args: %s", args)
	}
	fail := func(script string) error {
		_, err := Portal(context.Background(), Page{URL: "https://example.org/", Exe: fake(script)}, t.TempDir(), func(Report) {})
		return err
	}
	err = fail(`echo "ERROR: [youtube] abc: Sign in to confirm you're not a bot. Use --cookies" >&2; exit 1`)
	if e, ok := userr.As(err); !ok || e.Msg != "The site takes this internet connection for a robot." {
		t.Errorf("login: %v", err)
	}
	err = fail(`echo "ERROR: [generic] Something odd (caused by X)" >&2; exit 1`)
	if e, ok := userr.As(err); !ok || e.Msg != "yt-dlp could not load this video." || e.Args["said"] != "Something odd" {
		t.Errorf("other: %v %+v", err, e)
	}
	if fail("exit 0") == nil {
		t.Error("no file counted as done")
	}
}

// The sizes a site tells make the bar exact; an estimate never pulls it back.
func TestPortalProgress(t *testing.T) {
	var got []Report
	p := &portalProgress{fn: func(r Report) { got = append(got, r) }}
	io.WriteString(p, `CBI [{"format_id":"v","filesize":900},{"format_id":"a","filesize_approx":100.0}] Film`+"\nCBP 450 900 NA\nCBP 900 900 NA\nCBP 50 100 NA\nCBP 100 100")
	io.WriteString(p, " NA\n")
	want := []float64{-1, 0.45, 0.9, 0.95, 0.99}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i, r := range got {
		if r.Share != want[i] || r.Title != "Film" {
			t.Errorf("%d: %+v, want %v", i, r, want[i])
		}
	}
	got = nil
	io.WriteString(p, "CBI NA NA\nCBP 50 NA 100\nCBP 60 NA 200\nCBP 70 NA NA\n")
	if len(got) != 4 || got[0].Title != "" || got[1].Share != 0.5 || got[2].Share != 0.5 || got[3].Share != -1 {
		t.Errorf("one part, estimates: %+v", got)
	}
}

func TestMeter(t *testing.T) {
	m, at := &meter{}, time.Unix(1000, 0)
	if m.speed(at, 0) != 0 || m.speed(at.Add(500*time.Millisecond), 1000) != 0 {
		t.Error("a speed before the first second")
	}
	for i := range 200 { // 100 bytes every 100 ms, later 300
		n := float64(i) * 100
		if i > 100 {
			n = 10000 + float64(i-100)*300
		}
		at = at.Add(100 * time.Millisecond)
		m.speed(at, n)
	}
	if got := m.speed(at, 10000+99*300); got < 2700 || got > 3300 {
		t.Errorf("speed %v, want about 3000", got)
	}
	if len(m.at) > 30 {
		t.Errorf("%d samples kept", len(m.at))
	}
}

func TestLook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake yt-dlp is a shell script")
	}
	look := func(address string, list bool, answer string) (*Found, string, error) {
		dir := t.TempDir()
		exe := filepath.Join(dir, "yt-dlp")
		os.WriteFile(filepath.Join(dir, "answer"), []byte(answer), 0o600)
		os.WriteFile(exe, []byte("#!/bin/sh\necho \"$@\" > args.txt\n[ -s answer ] || { echo 'ERROR: [x] 1: Video unavailable' >&2; exit 1; }\ncat answer\n"), 0o700)
		f, err := Look(context.Background(), Page{URL: address, Exe: exe}, dir, list)
		return f, content(t, filepath.Join(dir, "args.txt")), err
	}
	f, args, err := look("https://www.youtube.com/watch?v=1&list=2", false, `{"_type":"video","title":"Film","duration":61.5,"height":2160,"filesize":null,"filesize_approx":7,"requested_formats":[{"filesize":900},{"filesize_approx":100.7}]}`)
	if err != nil || f.List || !f.InList || len(f.Videos) != 1 || !reflect.DeepEqual(f.Videos[0], Video{URL: "https://www.youtube.com/watch?v=1&list=2", Title: "Film", Length: 61.5, Size: 1000, Height: 2160}) {
		t.Fatalf("one: %+v %v", f, err)
	}
	if !strings.Contains(args, "--no-playlist") || !strings.Contains(args, "--flat-playlist") {
		t.Errorf("args: %s", args)
	}
	// A list: entries with an address of their own, one without (a page with
	// several videos), one that is gone.
	f, args, err = look("https://example.org/page", true, `{"_type":"playlist","title":"My list","playlist_count":600,"entries":[
		{"_type":"url","url":"https://example.org/a","title":"A","duration":10},
		{"_type":"url","url":"https://example.org/x","title":"[Private video]"}, null,
		{"id":"page-4","url":"https://example.org/files/b.mp4"},
		{"_type":"url","url":"file:///etc/passwd","title":"Local"}]}`)
	if err != nil || !f.List || f.InList || f.Title != "My list" || f.Count != 598 || len(f.Videos) != 3 {
		t.Fatalf("list: %+v %v", f, err)
	}
	want := []Video{{URL: "https://example.org/a", Title: "A", Length: 10}, {URL: "https://example.org/page", Item: 4, Title: "page-4"}, {URL: "https://example.org/page", Item: 5, Title: "Local"}}
	for i, v := range f.Videos {
		if !reflect.DeepEqual(v, want[i]) {
			t.Errorf("entry %d: %+v, want %+v", i, v, want[i])
		}
	}
	if !strings.Contains(args, "--yes-playlist") {
		t.Errorf("args: %s", args)
	}
	// The start page of a channel stands for its videos.
	if _, args, _ = look("https://www.youtube.com/@somebody", false, `{"title":"x"}`); !strings.Contains(args, "/@somebody/videos") {
		t.Errorf("channel: %s", args)
	}
	if _, _, err = look("https://example.org/gone", false, ""); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Errorf("gone: %v", err)
	}
	if _, _, err = look("https://example.org/none", false, `{"_type":"playlist","entries":[]}`); err == nil {
		t.Error("an empty list counted as found")
	}
}

// The qualities of a video: one line per resolution, the size with sound,
// H.264 before a larger file of another codec, nothing that is protected.
func TestQualities(t *testing.T) {
	var all []format
	if err := json.Unmarshal([]byte(`[
		{"vcodec":"none","acodec":"none","width":320,"height":180},
		{"vcodec":"none","acodec":"opus","filesize":900},
		{"vcodec":"none","acodec":"mp4a.40.2","filesize":100},
		{"vcodec":"none","acodec":"mp4a.40.2","filesize":200},
		{"vcodec":"vp9","acodec":"none","width":3840,"height":2160,"tbr":8},
		{"vcodec":"vp9","acodec":"none","width":1920,"height":1080,"filesize":9000},
		{"vcodec":"avc1.640028","acodec":"none","width":1920,"height":1080,"filesize":5000},
		{"vcodec":"avc1.640028","acodec":"none","width":1080,"height":1920,"filesize":6000},
		{"vcodec":"avc1.42001E","acodec":"mp4a.40.2","width":640,"height":360,"filesize_approx":700.5},
		{"height":240,"width":null},
		{"vcodec":"avc1","acodec":"none","width":7680,"height":4320,"filesize":1,"has_drm":true}]`), &all); err != nil {
		t.Fatal(err)
	}
	want := []Quality{{2160, 10200}, {1080, 6200}, {360, 700}, {240, 0}}
	if got := qualities(all, 10); !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	for q, ok := range map[string]bool{"": true, Best: true, Everywhere: true, "1080": true, "0": false, "-1": false, "+72": false, "072": false, "99999": false, "res:1,x": false} {
		if ValidQuality(q) != ok {
			t.Errorf("ValidQuality(%q) is %v", q, !ok)
		}
	}
	if got := strings.Join((Page{Quality: "720"}).args(), " "); !strings.Contains(got, "-S res:720,vcodec:h264,acodec:m4a") {
		t.Errorf("args: %s", got)
	}
}

// A file whose connection breaks off goes on at its place; when the file on
// the server is another one by then, nothing is put together.
func TestDirectGoesOn(t *testing.T) {
	AllowLocal.Store(true)
	pauses := goOnAfter
	goOnAfter = []time.Duration{time.Millisecond, time.Millisecond}
	defer func() { goOnAfter = pauses; AllowLocal.Store(false) }()
	film := strings.Repeat("0123456789", 40000)
	for _, c := range []struct {
		name    string
		ranges  bool
		changes bool
		whole   bool
	}{{"goes on", true, false, true}, {"the server cannot", false, false, false}, {"another file", true, true, false}} {
		var asked []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			from, tag := 0, `"a"`
			asked = append(asked, r.Header.Get("Range"))
			if c.changes && len(asked) > 1 {
				tag = `"b"`
			}
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("ETag", tag)
			if c.ranges {
				w.Header().Set("Accept-Ranges", "bytes")
			}
			if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &from); err == nil && c.ranges && r.Header.Get("If-Range") == tag {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(film)-1, len(film)))
				w.Header().Set("Content-Length", fmt.Sprint(len(film)-from))
				w.WriteHeader(http.StatusPartialContent)
			} else {
				from = 0
				w.Header().Set("Content-Length", fmt.Sprint(len(film)))
			}
			end := min(from+150000, len(film)) // every answer breaks off after so much
			io.WriteString(w, film[from:end])
			if end < len(film) {
				w.(http.Flusher).Flush()
				panic(http.ErrAbortHandler)
			}
		}))
		u, _ := url.Parse(srv.URL + "/Film.mp4")
		dir := t.TempDir()
		file, err := Direct(context.Background(), u, "", "", dir, func(Report) {})
		if c.whole && (err != nil || content(t, file) != film || len(asked) < 3) {
			t.Errorf("%s: %v, asked %q", c.name, err, asked)
		}
		if left, _ := os.ReadDir(dir); !c.whole && (err == nil || !OnTheWay(err) || len(left) != 0) {
			t.Errorf("%s: %v, asked %q, left %v", c.name, err, asked, left)
		}
		srv.Close()
	}
}

// A check stops as soon as the first part is there, tries the same ways as
// a download, and says what a download would say.
func TestCheck(t *testing.T) {
	try := func(text string) (string, error, time.Duration) {
		dir, begun := t.TempDir(), time.Now()
		file, err := Check(context.Background(), Page{URL: "https://example.org/v", Exe: script(t, "yt-dlp", text)}, dir)
		return file, err, time.Since(begun)
	}
	if file, err, took := try("head -c 600000 /dev/zero > dl/Film.mp4.part\nsleep 30\n"); file != "" || err != nil || took > 10*time.Second {
		t.Errorf("loads: %q %v after %v", file, err, took)
	}
	if file, err, _ := try("case \"$*\" in *impersonate*) head -c 600000 /dev/zero > dl/Film.mp4.part; sleep 30;; esac\necho 'ERROR: HTTP Error 403: Forbidden' >&2; exit 1\n"); file != "" || err != nil {
		t.Errorf("as a browser: %q %v", file, err)
	}
	if file, err, _ := try("printf short > dl/Clip.mp4\n"); filepath.Base(file) != "Clip.mp4" || err != nil {
		t.Errorf("short: %q %v", file, err)
	}
	if _, err, _ := try("echo 'ERROR: This video is DRM protected' >&2; exit 1\n"); err == nil || OnTheWay(err) {
		t.Errorf("protected: %v", err)
	}
	if _, err, _ := try("echo 'ERROR: Unable to download webpage: timed out' >&2; exit 1\n"); err == nil || !OnTheWay(err) {
		t.Errorf("no connection: %v", err)
	}
}

func TestDenoJSON(t *testing.T) {
	p := denoPinned()
	for _, key := range []string{"windows-amd64", "windows-arm64", "linux-amd64", "linux-arm64"} {
		b, ok := p.Builds[key]
		if !ok || b.Version != p.Version || b.Size < 30<<20 || !sha256Hex.MatchString(b.SHA256) || len(b.URLs) != 2 ||
			!strings.HasPrefix(b.URLs[0], "https://github.com/burnersen/CryptCentral/releases/download/deno-"+p.Version+"/") ||
			!strings.HasPrefix(b.URLs[1], "https://github.com/denoland/deno/releases/download/v"+p.Version+"/") {
			t.Errorf("%s: %+v", key, b)
		}
	}
}

// With CRYPTCENTRAL_TEST_DENO=original the real Deno for this computer is
// downloaded from its own release page and runs a line of JavaScript
// (.github/workflows/mirror-deno.yml).
func TestLiveDeno(t *testing.T) {
	if os.Getenv("CRYPTCENTRAL_TEST_DENO") != "original" {
		t.Skip("only when asked")
	}
	d := NewDeno(filepath.Join(t.TempDir(), "deno"))
	d.build.URLs = d.build.URLs[1:]
	exe, err := d.install(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := ffmpeg.RunTool(context.Background(), &out, &out, time.Minute, nil, t.TempDir(), nil, exe, "eval", "console.log(6 * 7)"); err != nil || strings.TrimSpace(out.String()) != "42" {
		t.Fatalf("%q %v", out.String(), err)
	}
}

func TestDenoInstall(t *testing.T) {
	d := NewDeno(filepath.Join(t.TempDir(), "deno"))
	if !d.ok {
		t.Skip("no Deno for this computer")
	}
	var pack bytes.Buffer
	z := zip.NewWriter(&pack)
	w, _ := z.Create(filepath.Base(d.exe()))
	w.Write([]byte("the program"))
	z.Close()
	loads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		loads++
		if r.URL.Path == "/bad" {
			w.Write(bytes.Repeat([]byte("x"), pack.Len()))
			return
		}
		w.Write(pack.Bytes())
	}))
	defer srv.Close()
	sum := sha256.Sum256(pack.Bytes())
	d.build = ffmpeg.Build{File: "deno.zip", Version: "2.0.0", Size: int64(pack.Len()), SHA256: hex.EncodeToString(sum[:]), URLs: []string{srv.URL + "/bad"}}
	at := func(s string) *url.URL { u, _ := url.Parse(s); return u }
	ctx := context.Background()
	// Only YouTube needs it; a file that is not the pinned one never stays.
	if exe, err := d.For(ctx, at("https://example.org/film"), nil); exe != "" || err != nil || loads != 0 {
		t.Errorf("other site: %q %v, %d loads", exe, err, loads)
	}
	if exe, err := d.For(ctx, at("https://youtu.be/x"), nil); exe != "" || err == nil {
		t.Errorf("a wrong file: %q %v", exe, err)
	}
	old := filepath.Join(d.dir, "1.0.0")
	os.MkdirAll(old, 0o700)
	d.build.URLs = append(d.build.URLs, srv.URL+"/good")
	exe, err := d.For(ctx, at("https://www.youtube.com/watch?v=1"), nil)
	if err != nil || content(t, exe) != "the program" {
		t.Fatalf("install: %q %v", exe, err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the old version stayed")
	}
	before := loads
	if again, err := d.For(ctx, at("https://example.org/film"), nil); again != exe || err != nil || loads != before {
		t.Errorf("again: %q %v", again, err)
	}
	os.WriteFile(exe, []byte("cut off"), 0o700)
	if _, ok := d.Path(); ok {
		t.Error("a damaged program counted as installed")
	}
	if exe, err := NoDeno().For(ctx, at("https://youtu.be/x"), nil); exe != "" || err != nil {
		t.Errorf("no build: %q %v", exe, err)
	}
}
