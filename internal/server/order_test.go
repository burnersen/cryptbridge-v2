// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/ffmpeg"
)

// Films whose pictures lost their order (ffmpeg/order.go), with the real
// FFmpeg: the page is told, "MP4", the downloader and converting put them
// right, and a sound film stays as it is, byte for byte.
func TestOrderWithRealFFmpeg(t *testing.T) {
	exe := realFFmpeg(t)
	p, id := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	good, bad := orderFilms(t, exe, "testsrc2=size=640x360:rate=25:duration=12", "4M", "-vf", "noise=alls=20:allf=t")
	read := func(f string) string {
		t.Helper()
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	whole := read(good)
	lost := func(path string) bool { t.Helper(); return p.orderLost(id, path) }
	for name, body := range map[string]string{"Good.mp4": whole, "Bad.mp4": read(bad)} {
		if code, out := p.upload(id, name, body, ""); code != http.StatusOK {
			t.Fatalf("upload: %d %v", code, out)
		}
	}
	for name, want := range map[string]bool{"Good.mp4": false, "Bad.mp4": true} {
		if out := p.mustPost("/api/probe", map[string]any{"vault": id, "path": name, "order": true}); out["lost"] != want {
			t.Errorf("%s: %v", name, out)
		}
	}

	// MP4 of an MP4, the original deleted: the new one has its name.
	out := p.mustPost("/api/files/mp4", map[string]any{"vault": id, "path": "Bad.mp4", "trash": true})
	if j := p.waitLong(out["job"].(string), time.Minute); j["state"] != "done" {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, ""); got != "Bad.mp4 Good.mp4" || lost("Bad.mp4") {
		t.Fatalf("after MP4: %s, lost %v", got, lost("Bad.mp4"))
	}

	// The downloader: the one is repaired, the other arrives as it is.
	site := videoSite(t)
	for name, file := range map[string]string{"Loaded bad.mp4": bad, "Loaded good.mp4": good} {
		fakeYtDlp(t, p, `echo "CBP 1 2 NA"; cp "`+file+`" "dl/`+name+`"`)
		out = p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/watch"})
		if j := p.waitLong(out["job"].(string), time.Minute); j["state"] != "done" {
			t.Fatalf("job %v", j)
		}
		if lost(name) {
			t.Errorf("%s: in the wrong order", name)
		}
	}
	d, err := p.srv.app.Drive(id)
	if err != nil {
		t.Fatal(err)
	}
	f, _, err := d.OpenFile("Loaded good.mp4")
	if err != nil {
		t.Fatal(err)
	}
	same, err := io.ReadAll(f)
	_ = f.Close() // ignore: read only
	if err != nil || string(same) != whole {
		t.Errorf("a sound film was changed: %d bytes of %d, %v", len(same), len(whole), err)
	}
}

// The same on the way to H.265.
func TestShrinkPutsPicturesInOrder(t *testing.T) {
	exe := realFFmpeg(t)
	p, id := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	p.mustPost("/api/shrink/settings", map[string]any{"settings": map[string]any{"presetHevc": "ultrafast", "encoder": "cpu"}})
	_, bad := orderFilms(t, exe, "testsrc2=size=1280x720:rate=25:duration=31", "8M")
	b, err := os.ReadFile(bad)
	if err != nil {
		t.Fatal(err)
	}
	if code, out := p.upload(id, "Film.mp4", string(b), ""); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, out)
	}
	out := p.mustPost("/api/shrink/start", map[string]any{"vault": id, "paths": []string{"Film.mp4"}})
	j := p.waitLong(out["job"].(string), 5*time.Minute)
	first := j["live"].(map[string]any)["done"].([]any)[0].(map[string]any)
	if first["converted"] != true {
		t.Fatalf("not converted: %v", first)
	}
	if p.orderLost(id, first["result"].(string)) {
		t.Error("still in the wrong order")
	}
}

// orderFilms makes a film and the same without the times of its pictures.
func orderFilms(t *testing.T, exe, source, rate string, more ...string) (good, bad string) {
	t.Helper()
	dir := t.TempDir()
	good, bad = filepath.Join(dir, "good.mp4"), filepath.Join(dir, "bad.mp4")
	make := append([]string{"-f", "lavfi", "-i", source, "-f", "lavfi", "-i", "sine", "-shortest", "-c:v", "libx264", "-preset", "veryfast",
		"-b:v", rate, "-bf", "3", "-c:a", "aac", "-ac", "2"}, more...)
	for _, args := range [][]string{append(make, good), {"-i", good, "-c", "copy", "-bsf:v", "setts=pts=DTS", bad}} {
		if out, err := exec.Command(exe, append([]string{"-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	return good, bad
}

func (p *page) orderLost(id, path string) bool {
	p.t.Helper()
	return p.mustPost("/api/probe", map[string]any{"vault": id, "path": path, "order": true})["lost"].(bool)
}
