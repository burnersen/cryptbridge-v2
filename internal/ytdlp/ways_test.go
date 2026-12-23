// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package ytdlp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

func msg(err error) string {
	if e, ok := userr.As(err); ok {
		return e.Msg
	}
	return ""
}

func TestWays(t *testing.T) {
	blocked := explain("ERROR: [generic] Unable to download webpage: HTTP Error 403: Forbidden")
	p := Page{}
	var told []string
	p.Another = func(way string, _ error) { told = append(told, way) }
	step := func(err error, gone bool) string { // the way taken, "" at the end
		t.Helper()
		if left := p.next(err, gone); left != nil {
			return ""
		}
		return told[len(told)-1]
	}
	if step(blocked, false) != wayBrowser || step(blocked, false) != "" {
		t.Error("a refusal is tried once more as a browser, and only once")
	}
	data := explain("ERROR: unable to download video data: HTTP Error 500")
	if step(data, false) != wayOther || step(data, false) != "" {
		t.Error("another quality, once")
	}
	if step(data, true) != wayGaps || step(data, true) != "" {
		t.Error("without the missing parts, once")
	}
	if len(told) != 3 {
		t.Errorf("told of %v", told)
	}
	for _, said := range []string{"ERROR: Unsupported URL: x", "ERROR: [x] This video is DRM protected", "ERROR: [x] Private video. Sign in"} {
		if (&Page{}).next(explain(said), false) == nil {
			t.Errorf("%s: tried once more", said)
		}
	}
	if (&Page{}).next(errors.New("the disk is gone"), false) == nil {
		t.Error("an error that is not yt-dlp's gives another try")
	}
	// A yt-dlp that cannot answer like a browser: what the site said counts.
	p = Page{}
	if err := p.next(blocked, false); err != nil {
		t.Fatal(err)
	}
	if err := p.next(explain("ERROR: Impersonate target \"chrome\" is not available"), false); msg(err) != msg(blocked) {
		t.Errorf("got %v", err)
	}
}

func TestPartsWatch(t *testing.T) {
	retry := func(code, n, try string) string {
		return "[download] Got error: HTTP Error " + code + ": Not Found. Retrying fragment " + n + " (" + try + "/10)..."
	}
	w := partsWatch{}
	if w.line("[hlsnative] Total fragments: 100") || w.line(retry("404", "7", "1")) || w.line(retry("503", "8", "9")) || w.gone {
		t.Error("stopped too early")
	}
	if !w.line(retry("404", "7", "3")) || !w.gone {
		t.Error("a part that is gone is asked for ten times")
	}
	w = partsWatch{skipping: true}
	skip := "[download] Got error: HTTP Error 404: Not Found. Skipping fragment 7 ..."
	w.line("[hlsnative] Total fragments: 100")
	for range 5 {
		if w.line(skip) {
			t.Fatal("five of a hundred are too many")
		}
	}
	w.line("[hlsnative] Total fragments: 10") // the sound
	if w.line(skip) || w.line(skip) || w.all() != 7 {
		t.Errorf("%d missing", w.all())
	}
	if !w.line(skip) || !w.tooMany {
		t.Error("three of ten are fine")
	}
}

// script is a program that is a shell script.
func script(t *testing.T, name, text string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake programs are shell scripts")
	}
	exe := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"+text), 0o700); err != nil {
		t.Fatal(err)
	}
	return exe
}

// A stream with a part that is gone is loaded without it, and says so.
func TestPortalLeavesAMissingPartOut(t *testing.T) {
	dir := t.TempDir()
	exe := script(t, "yt-dlp", `echo run >> runs.txt
echo 'CBL not_live'; echo 'CBI NA Film'; echo '[hlsnative] Total fragments: 50'
case "$*" in
*--skip-unavailable-fragments*)
	[ -f dl/first.part ] && exit 1 # what was there is not used
	echo '[download] Got error: HTTP Error 404: Not Found. Skipping fragment 7 ...'
	echo film > dl/Film.mp4 ;;
*)
	echo x > dl/first.part
	echo '[download] Got error: HTTP Error 404: Not Found. Retrying fragment 7 (3/10)...'
	sleep 20 ;;
esac
`)
	missing, start := 0, time.Now()
	file, err := Portal(context.Background(), Page{URL: "https://example.org/x", Exe: exe}, dir, func(r Report) { missing = r.Missing })
	if err != nil || filepath.Base(file) != "Film.mp4" || missing != 1 {
		t.Fatalf("%q, %d missing, %v", file, missing, err)
	}
	if runs := content(t, filepath.Join(dir, "runs.txt")); runs != "run\nrun\n" || time.Since(start) > 15*time.Second {
		t.Errorf("runs: %q in %s", runs, time.Since(start))
	}
}

// A site that lets only browsers in.
func TestPortalAnswersLikeABrowser(t *testing.T) {
	dir := t.TempDir()
	exe := script(t, "yt-dlp", `case "$*" in
*"--impersonate chrome"*dump-single-json*) echo '{"title":"Film"}' ;;
*"--impersonate chrome"*) [ -f dl/junk ] && exit 1; echo film > dl/Film.mp4 ;;
*) mkdir -p dl; echo x > dl/junk; echo 'ERROR: [generic] Got HTTP Error 403 caused by Cloudflare anti-bot challenge; try again with --extractor-args "generic:impersonate"' >&2; exit 1 ;;
esac
`)
	p := Page{URL: "https://example.org/x", Exe: exe, Plugins: "/plugins"}
	if file, err := Portal(context.Background(), p, dir, func(Report) {}); err != nil || filepath.Base(file) != "Film.mp4" {
		t.Errorf("load: %q %v", file, err)
	}
	if f, err := Look(context.Background(), p, t.TempDir(), false); err != nil || f.Videos[0].Title != "Film" {
		t.Errorf("look: %+v %v", f, err)
	}
	if args := strings.Join(p.args("a"), " "); !strings.Contains(args, "--plugin-dirs /plugins") || !strings.Contains(args, "--encoding utf-8") {
		t.Errorf("args: %s", args)
	}
}

// fakeFFmpeg writes its last argument.
const fakeFFmpeg = `echo "$@" > ../ffmpeg.txt
for f; do :; done
head -c 50000 /dev/zero > "$f"
`

// A live stream goes on until the user ends it; what is there is kept.
func TestLiveStreamIsKept(t *testing.T) {
	dir := t.TempDir()
	exe := script(t, "yt-dlp", `echo 'CBL is_live'; echo 'CBI [{"filesize":null},{"filesize":null}] News'
head -c 90000 /dev/zero > dl/News.f1.mp4.part; head -c 40000 /dev/zero > dl/News.f2.m4a.part; head -c 40000 /dev/zero > dl/Other.mp4.part
sleep 30
`)
	finish := make(chan struct{}, 1)
	finish <- struct{}{} // an old one: it must not end this recording
	var last Report
	p := Page{URL: "https://example.org/x", Exe: exe, FFmpeg: script(t, "ffmpeg", fakeFFmpeg), Finish: finish}
	start := time.Now()
	file, err := Portal(context.Background(), p, dir, func(r Report) {
		if r.Live > 0 && last.Live == 0 {
			finish <- struct{}{}
		}
		last = r
	})
	if err != nil || filepath.Base(file) != "News.mp4" || last.Title != "News" || last.Bytes < 170000 || time.Since(start) > 20*time.Second {
		t.Fatalf("%q %+v %v after %s", file, last, err, time.Since(start))
	}
	if args := content(t, filepath.Join(dir, "ffmpeg.txt")); !strings.Contains(args, "News.f1.mp4.part") || !strings.Contains(args, "News.f2.m4a.part") || strings.Contains(args, "Other") {
		t.Errorf("joined: %s", args)
	}
	if _, err := os.Stat(filepath.Join(dir, "dl", "News.f1.mp4.part")); err == nil {
		t.Error("the parts stay beside the finished file")
	}

	// One that breaks off is kept as well, one that never began is an error.
	p.Exe = script(t, "yt-dlp", `echo 'CBL is_live'; echo 'CBI NA News'; head -c 90000 /dev/zero > dl/News.mp4.part; echo 'ERROR: broken' >&2; exit 1`)
	if file, err := Portal(context.Background(), p, t.TempDir(), func(Report) {}); err != nil || filepath.Base(file) != "News.mp4" {
		t.Errorf("broken off: %q %v", file, err)
	}
	p.Exe = script(t, "yt-dlp", `echo 'CBL is_live'; echo 'CBI NA News'; echo 'ERROR: [x] 1: This live event will begin in 2 hours.' >&2; exit 1`)
	if _, err := Portal(context.Background(), p, t.TempDir(), func(Report) {}); msg(err) != "The live stream has not started yet." {
		t.Errorf("not begun: %v", err)
	}
	// Too little room to begin with is said, not recorded for a second.
	was := free
	free = func(string) int64 { return liveRoom / 2 }
	p.Exe = exe
	_, err = Portal(context.Background(), p, t.TempDir(), func(Report) {})
	free = was
	if msg(err) != "The disk of this computer is full." {
		t.Errorf("no room: %v", err)
	}
	// Stopped by the user is not ended: nothing is made.
	ctx, cancel := context.WithCancel(context.Background())
	if file, err := Portal(ctx, p, t.TempDir(), func(r Report) {
		if r.Live > 0 {
			cancel()
		}
	}); !errors.Is(err, context.Canceled) || file != "" {
		t.Errorf("stopped: %q %v", file, err)
	}
	cancel()
}

func TestPlugin(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	got, err := NewPlugin(dir).Ready()
	if err != nil || got != dir {
		t.Fatal(got, err)
	}
	if text := content(t, filepath.Join(dir, "videocatcher", "yt_dlp_plugins", "extractor", "videocatcher.py")); !strings.Contains(text, "def leads_inside(") {
		t.Error("the plugin that is written does not keep out of the own network")
	}
}
