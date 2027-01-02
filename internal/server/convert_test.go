// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/ffmpeg"
)

// fakeFFmpeg is a shell script in FFmpeg's place: it writes the MP4 (its
// last argument) or fails like FFmpeg. The real one runs in the mirror
// workflow (internal/ffmpeg, TestLiveRemux).
func fakeFFmpeg(t *testing.T, p *page, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake FFmpeg is a shell script")
	}
	exe := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"+looksOnly+script), 0o700); err != nil {
		t.Fatal(err)
	}
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
}

// looksOnly: FFmpeg is asked first whether the pictures lost their order
// (ffmpeg/order.go); it writes to its standard output then ("-"), and
// says nothing here: the film is sound.
const looksOnly = `for a; do last="$a"; done
[ "$last" = - ] && exit 0
`

const writesMP4 = `for a; do last="$a"; done
echo "out_time_us=1000000"
echo "progress=end"
printf 'an mp4' > "$last"
`

func TestMP4NextToTheOriginal(t *testing.T) {
	p, id := vaultPage(t)
	fakeFFmpeg(t, p, writesMP4)
	for _, f := range []string{"Films/Film.mkv", "Films/Film.mp4", "Films/Other.avi"} {
		if code, out := p.upload(id, f, "film", ""); code != http.StatusOK {
			t.Fatalf("upload %s: %d %v", f, code, out)
		}
	}
	if code, body := p.get("/api/ffmpeg"); code != http.StatusOK || !strings.Contains(string(body), `"installed":true`) {
		t.Fatalf("ffmpeg: %d %s", code, body)
	}
	out := p.mustPost("/api/files/mp4", map[string]any{"vault": id, "path": "Films/Film.mkv"})
	if j := p.waitJob(out["job"].(string)); j["state"] != "done" || j["kind"] != "mp4" || j["title"] != "Film.mkv" {
		t.Fatalf("job %v", j)
	}
	// Film.mp4 is taken: the new one gets a free name, nothing is written over.
	if got := p.list(id, "Films"); got != "Film (2).mp4 Film.mkv Film.mp4 Other.avi" {
		t.Fatalf("folder: %s", got)
	}
	out = p.mustPost("/api/files/mp4", map[string]any{"vault": id, "path": "Films/Other.avi", "trash": true})
	if j := p.waitJob(out["job"].(string)); j["state"] != "done" {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, "Films"); got != "Film (2).mp4 Film.mkv Film.mp4 Other.mp4" {
		t.Fatalf("folder after trash: %s", got)
	}
	// The other way: an MKV beside the MP4, whose name is taken.
	out = p.mustPost("/api/files/mp4", map[string]any{"vault": id, "path": "Films/Other.mp4", "format": "mkv"})
	if j := p.waitJob(out["job"].(string)); j["state"] != "done" || j["kind"] != "mkv" {
		t.Fatalf("job %v", j)
	}
	out = p.mustPost("/api/files/mp4", map[string]any{"vault": id, "path": "Films/Film.mp4", "format": "mkv", "trash": true})
	if j := p.waitJob(out["job"].(string)); j["state"] != "done" {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, "Films"); got != "Film (2).mkv Film (2).mp4 Film.mkv Other.mkv Other.mp4" {
		t.Fatalf("folder after MKV: %s", got)
	}
	if code, _ := p.post("/api/files/mp4", map[string]any{"vault": id, "path": "Films/Other.mp4", "format": "avi"}); code != http.StatusBadRequest {
		t.Errorf("format avi: %d", code)
	}
	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}
}

func TestMP4FailsCleanly(t *testing.T) {
	p, id := vaultPage(t)
	fakeFFmpeg(t, p, `for a; do last="$a"; done
printf 'half' > "$last"
echo "Invalid data found when processing input" >&2
exit 1
`)
	p.upload(id, "Film.mkv", "film", "")
	out := p.mustPost("/api/files/mp4", map[string]any{"vault": id, "path": "Film.mkv", "trash": true})
	j := p.waitJob(out["job"].(string))
	e, _ := j["error"].(map[string]any)
	if j["state"] != "failed" || e == nil || e["msg"] != "FFmpeg could not make an MP4 of this film." {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, ""); got != "Film.mkv" {
		t.Fatalf("vault: %s", got)
	}
	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}
}

func TestMP4RefusesBadPaths(t *testing.T) {
	p, id := vaultPage(t)
	for _, bad := range []string{"", "../x.mkv"} {
		if code, _ := p.post("/api/files/mp4", map[string]any{"vault": id, "path": bad}); code != http.StatusBadRequest {
			t.Errorf("%q: %d", bad, code)
		}
	}
}

func TestCutNextToTheOriginal(t *testing.T) {
	p, id := vaultPage(t)
	fakeFFmpeg(t, p, writesMP4)
	p.upload(id, "Films/Film.mkv", "film", "")
	parts := []map[string]float64{{"start": 1, "end": 5}, {"start": 8, "end": 9}}
	out := p.mustPost("/api/files/cut", map[string]any{"vault": id, "path": "Films/Film.mkv", "parts": parts, "join": true})
	if j := p.waitJob(out["job"].(string)); j["state"] != "done" || j["kind"] != "cut" {
		t.Fatalf("job %v", j)
	}
	out = p.mustPost("/api/files/cut", map[string]any{"vault": id, "path": "Films/Film.mkv", "parts": parts, "format": "mp4", "trash": true})
	if j := p.waitJob(out["job"].(string)); j["state"] != "done" {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, "Films"); got != "Film-cut.mkv Film-cut1.mp4 Film-cut2.mp4" {
		t.Fatalf("folder: %s", got)
	}
	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}
}

func TestCutRefuses(t *testing.T) {
	p, id := vaultPage(t)
	fakeFFmpeg(t, p, "exit 1\n")
	p.upload(id, "Film.mkv", "film", "")
	bad := [][]map[string]float64{nil, {{"start": 5, "end": 5.2}}, {{"start": 1, "end": 5}, {"start": 4, "end": 9}}, {{"start": -1, "end": 3}}}
	for _, parts := range bad {
		if code, _ := p.post("/api/files/cut", map[string]any{"vault": id, "path": "Film.mkv", "parts": parts}); code != http.StatusBadRequest {
			t.Errorf("%v: %d", parts, code)
		}
	}
	ok := []map[string]float64{{"start": 0, "end": 5}}
	if code, _ := p.post("/api/files/cut", map[string]any{"vault": id, "path": "Film.mkv", "parts": ok, "format": "avi"}); code != http.StatusBadRequest {
		t.Errorf("format avi: %d", code)
	}
	out := p.mustPost("/api/files/cut", map[string]any{"vault": id, "path": "Film.mkv", "parts": ok, "trash": true})
	j := p.waitJob(out["job"].(string))
	e, _ := j["error"].(map[string]any)
	if j["state"] != "failed" || e == nil || e["msg"] != "FFmpeg could not cut this film." {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, ""); got != "Film.mkv" {
		t.Fatalf("vault: %s", got)
	}
}

// The place of FFmpeg is free as soon as FFmpeg has ended: the next cut
// runs while the one before uploads.
func TestFFmpegFreeWhileSaving(t *testing.T) {
	p, id := vaultPage(t)
	fakeFFmpeg(t, p, writesMP4)
	p.upload(id, "Films/A.mkv", "film", "")
	p.upload(id, "Films/B.mkv", "film", "")
	saving := make(chan struct{}, 2)
	release := make(chan struct{})
	p.srv.beforeSave = func() {
		saving <- struct{}{}
		<-release
	}
	parts := []map[string]float64{{"start": 1, "end": 5}}
	a := p.mustPost("/api/files/cut", map[string]any{"vault": id, "path": "Films/A.mkv", "parts": parts})
	b := p.mustPost("/api/files/mp4", map[string]any{"vault": id, "path": "Films/B.mkv"})
	for i := 0; i < 2; i++ {
		select {
		case <-saving:
		case <-time.After(10 * time.Second):
			close(release)
			t.Fatalf("only %d of 2 jobs got to saving: FFmpeg's place stays taken while a job saves", i)
		}
	}
	close(release)
	for _, out := range []map[string]any{a, b} {
		if j := p.waitJob(out["job"].(string)); j["state"] != "done" {
			t.Fatalf("job %v", j)
		}
	}
}

// The player closes when a cut starts, and the original is often deleted
// right away: it goes only once the cut is saved, and stays if there is none.
func TestDeleteWaitsForTheCut(t *testing.T) {
	p, id := vaultPage(t)
	parts := []map[string]float64{{"start": 1, "end": 5}}
	saving, release := make(chan struct{}, 1), make(chan struct{})
	p.srv.beforeSave = func() {
		saving <- struct{}{}
		<-release
	}
	step := func(job string) string {
		for _, j := range p.srv.jobs.List() {
			if j.ID == job {
				return j.Step
			}
		}
		return ""
	}
	for _, c := range []struct{ ffmpeg, path, left, state string }{
		{writesMP4, "Films", "", "done"}, // the folder around it, too
		{"exit 1\n", "Films/Film.mkv", "Film.mkv", "failed"},
	} {
		fakeFFmpeg(t, p, c.ffmpeg)
		p.upload(id, "Films/Film.mkv", "film", "")
		if c.state == "failed" { // hold FFmpeg back until the deleting waits
			p.srv.convertSlot <- struct{}{}
		}
		cut := p.mustPost("/api/files/cut", map[string]any{"vault": id, "path": "Films/Film.mkv", "parts": parts})["job"].(string)
		if c.state == "done" {
			<-saving
		}
		del := p.mustPost("/api/files/delete", map[string]any{"vault": id, "paths": []string{c.path}})["job"].(string)
		for stop := time.Now().Add(5 * time.Second); step(del) != "source"; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(stop) {
				t.Fatalf("the deleting does not wait: %q", step(del))
			}
		}
		if got := p.list(id, "Films"); got != "Film.mkv" {
			t.Fatalf("while the cut runs: %q", got)
		}
		if c.state == "done" {
			close(release)
		} else {
			<-p.srv.convertSlot
		}
		p.waitJob(cut)
		if j := p.waitJob(del); j["state"] != c.state {
			t.Fatalf("deleting: %v", j)
		}
		if c.left == "" {
			if got := p.list(id, ""); got != "" {
				t.Fatalf("left: %q", got)
			}
		} else if got := p.list(id, "Films"); got != c.left {
			t.Fatalf("left: %q, not %q", got, c.left)
		}
	}
}
