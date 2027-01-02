// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/ffmpeg"
)

// TestCutSubtitlesBeside: the page asks before, then the subtitles lie
// beside the cut under the same name, also when that name is taken.
func TestCutSubtitlesBeside(t *testing.T) {
	exe := realFFmpeg(t)
	p, id := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	dir := t.TempDir()
	srt, film := filepath.Join(dir, "s.srt"), filepath.Join(dir, "film.mkv")
	if err := os.WriteFile(srt, []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n\n2\n00:00:05,000 --> 00:00:06,000\nLater\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(exe, "-hide_banner", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25:duration=8", "-i", srt, "-i", srt,
		"-map", "0", "-map", "1", "-map", "2", "-c:v", "libx264", "-g", "25", "-c:s", "srt", "-metadata:s:s:0", "language=ger", "-metadata:s:s:1", "language=eng", film).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	body, err := os.ReadFile(film)
	if err != nil {
		t.Fatal(err)
	}
	// "Film-cut.srt" is there from something else: the pair moves on together.
	for name, text := range map[string]string{"Film.mkv": string(body), "Film-cut.srt": "of something else"} {
		if code, out := p.upload(id, name, text, ""); code != http.StatusOK {
			t.Fatalf("upload: %d %v", code, out)
		}
	}
	ask := map[string]any{"vault": id, "path": "Film.mkv", "format": "mp4", "parts": []map[string]float64{{"start": 0, "end": 7}}}
	look := map[string]any{"look": true}
	for k, v := range ask {
		look[k] = v
	}
	if plan := p.mustPost("/api/files/cut", look); plan["text"] != 2.0 || plan["format"] != "mp4" || plan["lost"] != 0.0 {
		t.Fatalf("plan %v", plan)
	}
	look["format"] = "mkv"
	if plan := p.mustPost("/api/files/cut", look); plan["text"] != 0.0 || plan["format"] != "mkv" {
		t.Fatalf("plan of an MKV %v", plan)
	}
	// Where a part really begins: a key frame every second here. A user who
	// only watches never gets the question (remote.go).
	keys := p.mustPost("/api/files/cut/keys", map[string]any{"vault": id, "path": "Film.mkv", "starts": []float64{2.5, 3, 7.5}})
	if got := fmt.Sprint(keys["keys"]); got != "[map[begin:2 next:3] map[begin:3 next:4] map[begin:7 next:0]]" {
		t.Fatalf("keys %s", got)
	}
	if code, _ := p.post("/api/files/cut/keys", map[string]any{"vault": id, "path": "Film.mkv", "starts": []float64{-1}}); code != http.StatusBadRequest {
		t.Fatalf("a start before the film: %d", code)
	}
	ask["trash"] = true
	out := p.mustPost("/api/files/cut", ask)
	j := p.waitLong(out["job"].(string), time.Minute)
	if live, _ := j["live"].(map[string]any); j["state"] != "done" || live["subs"] != 2.0 || live["mkv"] != false {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, ""); got != "Film-cut (2).eng.srt Film-cut (2).mp4 Film-cut (2).srt Film-cut.srt" {
		t.Fatalf("folder: %s", got)
	}
	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}
}
