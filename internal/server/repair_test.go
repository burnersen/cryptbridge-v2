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
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/ffmpeg"
)

// An account that only watches cannot check or repair, an administrator
// can; without FFmpeg the page is told so, and nonsense is refused.
func TestRepairWhoAndWhat(t *testing.T) {
	p, id := vaultPage(t)
	p.upload(id, "Films/Film.mkv", "film", "")
	anna, err := p.app.AddAccount("Anna", "four short easy words", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.app.Tick(anna.ID, id, "Films", true); err != nil {
		t.Fatal(err)
	}
	if _, err := p.app.AddAccount("Admin", "the admin password", true); err != nil {
		t.Fatal(err)
	}
	p.srv.ffmpeg = ffmpeg.Fixed(filepath.Join(t.TempDir(), "ffmpeg")) // no ffprobe
	user, admin := newDevice(t, p, RemoteOptions{}), newDevice(t, p, RemoteOptions{})
	user.post("/api/account/signin", map[string]string{"name": "Anna", "password": "four short easy words"})
	admin.post("/api/account/signin", map[string]string{"name": "Admin", "password": "the admin password"})
	asks := map[string]map[string]any{
		"/api/repair/look":  {"vault": id, "path": "Films/Film.mkv"},
		"/api/repair/start": {"vault": id, "files": []map[string]any{{"path": "Films/Film.mkv", "faults": []string{"order"}}}},
	}
	for route, body := range asks {
		if code, _ := user.post(route, body); code != http.StatusForbidden {
			t.Errorf("%s as a user: %d", route, code)
		}
		if code, out := p.post(route, body); code != http.StatusConflict {
			t.Errorf("%s as the owner without FFmpeg: %d %v", route, code, out)
		}
		if code, out := admin.post(route, body); code != http.StatusConflict {
			t.Errorf("%s as an administrator without FFmpeg: %d %s", route, code, out)
		}
	}
	for _, bad := range []any{"", "../x.mkv", 7} {
		if code, _ := p.post("/api/repair/look", map[string]any{"vault": id, "path": bad}); code != http.StatusBadRequest {
			t.Errorf("look %v: %d", bad, code)
		}
	}
	for name, files := range map[string]any{
		"none":      []map[string]any{},
		"outside":   []map[string]any{{"path": "../x.mkv", "faults": []string{"order"}}},
		"no faults": []map[string]any{{"path": "Films/Film.mkv", "faults": []string{}}},
	} {
		if code, _ := p.post("/api/repair/start", map[string]any{"vault": id, "files": files}); code != http.StatusBadRequest {
			t.Errorf("start %s: %d", name, code)
		}
	}
}

// faultyFilms makes films with a fault each, and a sound one.
func faultyFilms(t *testing.T, exe string) map[string]string {
	t.Helper()
	dir := t.TempDir()
	do := func(name string, args ...string) {
		t.Helper()
		if out, err := exec.Command(exe, append(append([]string{"-v", "error", "-y"}, args...), filepath.Join(dir, name))...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", name, err, out)
		}
	}
	source := func(rate string) []string {
		return []string{"-f", "lavfi", "-i", "testsrc2=s=320x180:r=" + rate, "-f", "lavfi", "-i", "sine", "-t", "60"}
	}
	x264 := []string{"-c:v", "libx264", "-preset", "veryfast", "-bf", "3", "-pix_fmt", "yuv420p", "-c:a", "aac", "-movflags", "+faststart"}
	do("good.mp4", append(source("25"), x264...)...)
	good := filepath.Join(dir, "good.mp4")
	do("order.mp4", "-i", good, "-c", "copy", "-movflags", "+faststart", "-bsf:v", "setts=pts=DTS")
	do("index.mp4", "-i", good, "-c", "copy") // the size of good.mp4, only its index is at the end
	do("speed.mp4", "-i", good, "-c", "copy", "-movflags", "+faststart", "-bsf:v", "setts=pts=PTS*25/30:dts=DTS*25/30")
	do("doubled.mp4", append(append(source("24"), "-vf", "fps=30"), x264...)...)
	films := map[string]string{"broken.mp4": strings.Repeat("no film ", 5000)}
	for _, n := range []string{"good.mp4", "order.mp4", "index.mp4", "speed.mp4", "doubled.mp4"} {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		films[n] = string(b)
	}
	return films
}

// faults looks at a video and gives its faults, "!" behind one that is sure,
// and what else was said.
func (p *page) faults(id, path string) string {
	p.t.Helper()
	out := p.mustPost("/api/repair/look", map[string]any{"vault": id, "path": path})
	var got []string
	for _, x := range out["findings"].([]any) {
		f := x.(map[string]any)
		s := fmt.Sprint(f["fault"])
		if f["sure"] == true {
			s += "!"
		}
		got = append(got, s)
	}
	for _, k := range []string{"unreadable", "unknown", "beside"} {
		if out[k] == true {
			got = append(got, k)
		}
	}
	return strings.Join(got, " ")
}

// repair starts the repair body and gives what became of the videos, once
// its jobs ended in state.
func (p *page) repair(body map[string]any, state string) (done []map[string]any) {
	p.t.Helper()
	for _, job := range p.mustPost("/api/repair/start", body)["jobs"].([]any) {
		j := p.waitLong(job.(string), 3*time.Minute)
		if j["state"] != state {
			p.t.Fatalf("job %v", j)
		}
		for _, o := range j["live"].(map[string]any)["done"].([]any) {
			done = append(done, o.(map[string]any))
		}
	}
	return done
}

func ticked(path string, faults ...string) map[string]any {
	return map[string]any{"path": path, "faults": faults}
}

// The whole way with the real FFmpeg: look at films and repair the ticked
// ones, with and without their originals going.
func TestRepairWithRealFFmpeg(t *testing.T) {
	exe := realFFmpeg(t)
	p, id := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	for name, body := range faultyFilms(t, exe) {
		if code, out := p.upload(id, "Films/"+name, body, ""); code != http.StatusOK {
			t.Fatalf("upload: %d %v", code, out)
		}
	}
	p.upload(id, "Films/old.vob", "no film", "")
	look := func(name string) string { t.Helper(); return p.faults(id, "Films/"+name) }
	for name, want := range map[string]string{
		"good.mp4": "", "index.mp4": "index!", "order.mp4": "order!", "speed.mp4": "speed!", "doubled.mp4": "doubled!", "broken.mp4": "unreadable", "old.vob": "unknown",
	} {
		if got := look(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	began := time.Now()
	if look("speed.mp4") != "speed!" || time.Since(began) > 200*time.Millisecond {
		t.Errorf("the second look read the film again: %v", time.Since(began))
	}

	// Beside the original, which stays; a film that is sound by now is left
	// alone, whatever the page says.
	p.mustPost("/api/position", map[string]any{"vault": id, "path": "Films/speed.mp4", "position": 20, "duration": 50})
	done := p.repair(map[string]any{"vault": id, "files": []any{ticked("Films/order.mp4", "order"), ticked("Films/good.mp4", "speed")}, "word": "repariert"}, "done")
	if len(done) != 2 || done[0]["result"] != "Films/order (repariert).mp4" || done[1]["result"] != nil || done[1]["error"] != nil {
		t.Fatalf("done: %v", done)
	}
	if got := p.list(id, "Films"); got != "broken.mp4 doubled.mp4 good.mp4 index.mp4 old.vob order (repariert).mp4 order.mp4 speed.mp4" {
		t.Fatalf("folder: %s", got)
	}
	if got := look("order (repariert).mp4"); got != "" {
		t.Errorf("the repaired one: %q", got)
	}
	if got := look("order.mp4"); got != "order! beside" {
		t.Errorf("its original: %q", got)
	}

	// In the place of the original: its name and its position.
	done = p.repair(map[string]any{"vault": id, "files": []any{ticked("Films/speed.mp4", "speed")}, "delete": true}, "done")
	if len(done) != 1 || done[0]["result"] != "Films/speed.mp4" || done[0]["deleted"] != true {
		t.Fatalf("done: %v", done)
	}
	if got := look("speed.mp4"); got != "" {
		t.Errorf("in its place: %q", got)
	}
	if out := p.mustPost("/api/open", map[string]string{"vault": id, "path": "Films/speed.mp4"}); out["position"] != 20.0 {
		t.Errorf("the position did not follow: %v", out["position"])
	}

	// The same with a film whose copy has the size and the date of its
	// original: what was seen of the original does not stand for the copy.
	done = p.repair(map[string]any{"vault": id, "files": []any{ticked("Films/index.mp4", "index")}, "delete": true}, "done")
	if got := look("index.mp4"); got != "" || done[0]["result"] != "Films/index.mp4" {
		t.Errorf("index: %q, %v", got, done)
	}

	// Broken: said, and the original stays.
	done = p.repair(map[string]any{"vault": id, "files": []any{ticked("Films/broken.mp4", "order")}, "delete": true}, "failed")
	if len(done) != 1 || done[0]["result"] != nil || done[0]["error"] != "look" || done[0]["deleted"] == true {
		t.Fatalf("broken: %v", done)
	}

	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}
}

// Doubled pictures go by converting, although the film is small and short on
// bit rate and would stay otherwise. A film without them is not converted.
func TestRepairDoubledPictures(t *testing.T) {
	exe := realFFmpeg(t)
	p, id := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	p.mustPost("/api/shrink/settings", map[string]any{"settings": map[string]any{"presetHevc": "ultrafast", "encoder": "cpu"}})
	films := faultyFilms(t, exe)
	p.upload(id, "doubled.mp4", films["doubled.mp4"], "")
	p.upload(id, "good.mp4", films["good.mp4"], "")
	done := p.repair(map[string]any{"vault": id, "files": []any{ticked("doubled.mp4", "doubled")}, "delete": true}, "done")
	if len(done) != 1 || done[0]["converted"] != true || done[0]["deleted"] != true || fmt.Sprint(done[0]["faults"]) != "[doubled]" {
		t.Fatalf("doubled: %v", done)
	}
	if got := p.faults(id, done[0]["result"].(string)); got != "" {
		t.Errorf("converted: %q", got)
	}
	done = p.repair(map[string]any{"vault": id, "files": []any{ticked("good.mp4", "doubled")}, "delete": true}, "failed")
	if len(done) != 1 || done[0]["converted"] == true || done[0]["error"] != "doubled" {
		t.Fatalf("good: %v", done)
	}
}

// A repair that is stopped leaves the original, and nothing of a copy.
func TestRepairStop(t *testing.T) {
	exe := realFFmpeg(t)
	p, id := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	p.upload(id, "order.mp4", faultyFilms(t, exe)["order.mp4"], "")
	p.srv.convertSlot <- struct{}{} // another job of FFmpeg runs
	out := p.mustPost("/api/repair/start", map[string]any{"vault": id, "files": []any{map[string]any{"path": "order.mp4", "faults": []string{"order"}}}, "delete": true})
	p.mustPost("/api/jobs/cancel", map[string]any{"id": out["job"]})
	if j := p.waitLong(out["job"].(string), 20*time.Second); j["state"] != "cancelled" {
		t.Fatalf("job %v", j)
	}
	<-p.srv.convertSlot
	if got := p.list(id, ""); got != "order.mp4" {
		t.Fatalf("folder: %s", got)
	}
}
