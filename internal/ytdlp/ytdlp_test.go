// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package ytdlp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/userr"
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
	tool.repo = srv.URL
	return tool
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
	AllowLocal = true
	t.Cleanup(func() { AllowLocal = false })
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
		return Direct(context.Background(), u, cookies, t.TempDir(), func(float64) {})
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
	if _, err := Direct(context.Background(), u, "", dir, func(float64) {}); err == nil {
		t.Error("a download that broke off counted as done")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
	// Without the test switch nothing is loaded from this computer.
	AllowLocal = false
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
	dir := t.TempDir()
	exe := fake(`echo "$@" > args.txt
echo "CBP 50 100 NA"; echo "CBP 100 100 NA"; echo "CBP 10 NA 40"
printf video > dl/Film.mp4; printf x > dl/Film.f1.mp4.part
`)
	file, err := Portal(context.Background(), exe, "https://example.org/watch?v=1", "/c/cookies.txt", "/ff/ffmpeg", dir, func(f float64) { shares = append(shares, f) })
	if err != nil || filepath.Base(file) != "Film.mp4" {
		t.Fatalf("%q %v", file, err)
	}
	args := content(t, filepath.Join(dir, "args.txt"))
	for _, want := range []string{"--ignore-config", "--no-playlist", "--ffmpeg-location /ff", "--cookies /c/cookies.txt", "--abort-on-unavailable-fragments", "-- https://example.org/watch?v=1"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q: %s", want, args)
		}
	}
	if len(shares) != 3 || shares[0] != 0.5 || shares[1] != 0.99 || shares[2] != 0.625 {
		t.Errorf("shares: %v", shares)
	}
	_, err = Portal(context.Background(), fake(`echo "ERROR: [youtube] abc: Sign in to confirm you're not a bot. Use --cookies" >&2; exit 1`), "https://example.org/", "", "", t.TempDir(), func(float64) {})
	if e, ok := userr.As(err); !ok || e.Msg != "The site only shows this video to logged-in users." {
		t.Errorf("login: %v", err)
	}
	_, err = Portal(context.Background(), fake(`echo "ERROR: [generic] Something odd (caused by X)" >&2; exit 1`), "https://example.org/", "", "", t.TempDir(), func(float64) {})
	if e, ok := userr.As(err); !ok || e.Msg != "yt-dlp could not load this video." || e.Args["said"] != "Something odd" {
		t.Errorf("other: %v %+v", err, e)
	}
	if _, err = Portal(context.Background(), fake("exit 0"), "https://example.org/", "", "", t.TempDir(), func(float64) {}); err == nil {
		t.Error("no file counted as done")
	}
}
