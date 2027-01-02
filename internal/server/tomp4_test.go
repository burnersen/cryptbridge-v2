// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/ffmpeg"
)

func TestMP4Target(t *testing.T) {
	for _, c := range [][3]string{
		{"Film.mkv", ffmpeg.MP4Repack, "Film.mp4"}, {"Film.2020.avi", ffmpeg.MP4Encode, "Film.2020.mp4"}, {"Film.m4v", ffmpeg.MP4Sound, "Film.mp4"},
		{"Film.mp4", ffmpeg.MP4Sound, "Film (AAC).mp4"}, {"Film.MP4", ffmpeg.MP4Encode, "Film (H.264).mp4"}, {"Film.mp4", ffmpeg.MP4Repack, "Film (new).mp4"},
	} {
		if got := mp4Target(c[0], c[1]); got != c[2] {
			t.Errorf("%s, %s: %s", c[0], c[1], got)
		}
	}
}

func TestToMP4RefusesAndSaysWhatFailed(t *testing.T) {
	p, id := vaultPage(t)
	fakeFFmpeg(t, p, "exit 1\n")
	for _, paths := range [][]string{{}, {"../x.mkv"}, {"1", "2", "3", "4", "5", "6", "7", "8", "9"}} {
		if code, _ := p.post("/api/mp4/look", map[string]any{"vault": id, "paths": paths}); code != http.StatusBadRequest {
			t.Errorf("look %v: %d", paths, code)
		}
	}
	for _, body := range []map[string]any{{"paths": []string{}}, {"paths": []string{""}}, {"paths": []string{"a.mkv"}, "sound": "loud"}} {
		body["vault"] = id
		if code, _ := p.post("/api/mp4/start", body); code == http.StatusOK {
			t.Errorf("start %v: %d", body, code)
		}
	}
	p.upload(id, "a.mkv", "no film", "")
	p.upload(id, "b.avi", "no film", "")
	looked := p.mustPost("/api/mp4/look", map[string]any{"vault": id, "paths": []string{"a.mkv"}})["looked"].(map[string]any)["a.mkv"].(map[string]any)
	if looked["what"] != ffmpeg.MP4Unread || looked["target"] != "a.mp4" {
		t.Fatalf("looked %v", looked)
	}
	j := p.waitJob(p.mustPost("/api/mp4/start", map[string]any{"vault": id, "paths": []string{"a.mkv", "b.avi", "gone.mkv"}, "delete": true})["job"].(string))
	done := j["live"].(map[string]any)["done"].([]any)
	if j["state"] != "failed" || len(done) != 3 {
		t.Fatalf("job %v", j)
	}
	for _, o := range done {
		if o.(map[string]any)["error"] != "look" {
			t.Errorf("%v", o)
		}
	}
	if got := p.list(id, ""); got != "a.mkv b.avi" {
		t.Fatalf("vault: %s", got)
	}
}

// The whole way with the real FFmpeg, in one job: packed anew, only the
// sound, left alone, encoded, and one that is broken in the middle of them.
func TestToMP4WithRealFFmpeg(t *testing.T) {
	exe := realFFmpeg(t)
	p, id := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	put := func(name string, args ...string) {
		t.Helper()
		file := filepath.Join(t.TempDir(), filepath.Base(name))
		if out, err := exec.Command(exe, append(append([]string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25:duration=3",
			"-f", "lavfi", "-i", "sine=duration=3", "-pix_fmt", "yuv420p"}, args...), file)...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if code, out := p.upload(id, name, string(b), ""); code != http.StatusOK {
			t.Fatalf("%s: %d %v", name, code, out)
		}
	}
	put("F/Dts.mkv", "-c:v", "libx264", "-c:a", "ac3")
	put("F/Sub/Sound.mp4", "-c:v", "libx264", "-c:a", "ac3")
	put("F/Good.mp4", "-c:v", "libx264", "-c:a", "aac")
	put("F/There.mkv", "-c:v", "libx264", "-c:a", "aac")
	put("F/There.mp4", "-c:v", "libx264", "-c:a", "aac")
	put("F/Old.avi", "-c:v", "mpeg4", "-vtag", "XVID", "-c:a", "mp3")
	put("F/Older.avi", "-c:v", "mpeg4", "-vtag", "XVID", "-c:a", "mp3")
	p.upload(id, "F/Broken.mkv", "no film", "")

	all := []string{"F/Dts.mkv", "F/Broken.mkv", "F/Sub/Sound.mp4", "F/There.mkv", "F/Old.avi", "F/Older.avi"}
	looked := p.mustPost("/api/mp4/look", map[string]any{"vault": id, "paths": append([]string{"F/Good.mp4"}, all...)})["looked"].(map[string]any)
	for path, want := range map[string]string{"F/Good.mp4": "fits", "F/Dts.mkv": "repack", "F/Sub/Sound.mp4": "sound", "F/There.mkv": "repack", "F/Old.avi": "encode", "F/Broken.mkv": "unread"} {
		l := looked[path].(map[string]any)
		if l["what"] != want || (l["taken"] == true) != (path == "F/There.mkv") {
			t.Errorf("%s: %v", path, l)
		}
	}
	j := p.waitLong(p.mustPost("/api/mp4/start", map[string]any{"vault": id, "paths": all, "encode": []string{"F/Old.avi"}, "delete": true})["job"].(string), time.Minute)
	e, _ := j["error"].(map[string]any)
	if j["state"] != "failed" || e["msg"] != "One video could not be converted." {
		t.Fatalf("job %v", j)
	}
	done := j["live"].(map[string]any)["done"].([]any)
	var said []string
	for _, o := range done {
		o := o.(map[string]any)
		s := o["name"].(string)
		for _, k := range []string{"error", "skipped", "result"} {
			if v, _ := o[k].(string); v != "" {
				s += " " + k + "=" + v
			}
		}
		said = append(said, s)
	}
	if got, want := strings.Join(said, "|"), "Dts.mkv result=F/Dts.mp4|Broken.mkv error=look|Sound.mp4 result=F/Sub/Sound.mp4|There.mkv skipped=taken|Old.avi result=F/Old.mp4|Older.avi skipped=encode"; got != want {
		t.Fatalf("done:\n%s\nwant\n%s", got, want)
	}
	if got := p.list(id, "F"); got != "Sub Broken.mkv Dts.mp4 Good.mp4 Old.mp4 Older.avi There.mkv There.mp4" {
		t.Fatalf("folder: %s", got)
	}
	looked = p.mustPost("/api/mp4/look", map[string]any{"vault": id, "paths": []string{"F/Dts.mp4", "F/Sub/Sound.mp4", "F/Old.mp4"}})["looked"].(map[string]any)
	for path, l := range looked {
		if l.(map[string]any)["what"] != "fits" {
			t.Errorf("%s afterwards: %v", path, l)
		}
	}
	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}
}
