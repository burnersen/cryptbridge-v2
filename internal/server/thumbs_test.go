// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/rclone/rclone/fs"
)

// TestPreviewPictures: a photo gets a small sealed picture, a text file
// none, and both kinds of clearing empty the store.
func TestPreviewPictures(t *testing.T) {
	p, id := vaultPage(t)
	img := image.NewRGBA(image.Rect(0, 0, 900, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 900; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if code, out := p.upload(id, "Photos/beach.png", buf.String(), ""); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, out)
	}
	if code, out := p.upload(id, "Photos/notes.txt", "just text", ""); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, out)
	}
	thumb := func(path string) (int, []byte) {
		return p.get("/api/thumb?vault=" + id + "&path=" + url.QueryEscape(path))
	}
	for round := 0; round < 2; round++ { // the second answer comes from the store
		code, body := thumb("Photos/beach.png")
		if code != http.StatusOK {
			t.Fatalf("round %d: %d %s", round, code, body)
		}
		pic, err := jpeg.Decode(bytes.NewReader(body))
		if err != nil {
			t.Fatalf("round %d: not a JPEG: %v", round, err)
		}
		if b := pic.Bounds(); b.Dx() > 320 || b.Dy() > 320 || b.Dx() < 100 {
			t.Fatalf("round %d: size %v", round, b)
		}
	}
	// Renamed and moved, a file keeps its picture (0.30.5: named by size
	// and time, not by folder and name).
	kept := func() int {
		n := 0
		filepath.Walk(filepath.Join(p.dir, "thumbs"), func(_ string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				n++
			}
			return nil
		})
		return n
	}
	before := kept()
	if before == 0 {
		t.Fatal("no picture kept before the rename")
	}
	p.mustPost("/api/files/rename", map[string]string{"vault": id, "path": "Photos/beach.png", "name": "shore.png"})
	if code, _ := thumb("Photos/shore.png"); code != http.StatusOK || kept() != before {
		t.Fatalf("renamed: %d, %d pictures kept, want %d", code, kept(), before)
	}
	if code, _ := thumb("Photos/notes.txt"); code != http.StatusNoContent {
		t.Fatalf("text file: %d, want 204", code)
	}
	if code, _ := thumb("Photos/missing.png"); code == http.StatusOK {
		t.Fatal("a missing file got a picture")
	}

	used := func() float64 {
		code, body := p.get("/api/thumbs")
		var out struct{ Used float64 }
		if code != http.StatusOK || json.Unmarshal(body, &out) != nil {
			t.Fatalf("used: %d %s", code, body)
		}
		return out.Used
	}
	if used() == 0 {
		t.Fatal("nothing kept")
	}
	// Nothing of the picture lies in the clear: no JPEG start anywhere.
	filepath.Walk(p.dir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			if b, _ := os.ReadFile(path); bytes.Contains(b, []byte{0xff, 0xd8, 0xff}) {
				t.Errorf("%s holds a JPEG in the clear", path)
			}
		}
		return nil
	})

	p.mustPost("/api/thumbs/clear", map[string]string{"vault": id, "path": "Photos"})
	if u := used(); u != 0 {
		t.Fatalf("after clearing the folder: %v bytes", u)
	}
	thumb("Photos/shore.png")
	p.mustPost("/api/thumbs/clear", map[string]string{"vault": "", "path": ""})
	if u := used(); u != 0 {
		t.Fatalf("after clearing all: %v bytes", u)
	}
}

// A photo the cloud does not give right now is no photo without a picture
// (0.40): the page is told to ask again, nothing is kept, and the next
// question gets the picture. Before, the row stayed without one until the
// page was loaded anew. Only the folder of the photo goes away: when the
// folder of the vault goes, the watcher (internal/app/watch.go) closes the
// vault within a second, which is another answer (404).
func TestPictureIsAskedAgainAfterAHiccup(t *testing.T) {
	p, id := vaultPage(t)
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 400, 300))); err != nil {
		t.Fatal(err)
	}
	p.mustPost("/api/files/mkdir", map[string]string{"vault": id, "dir": "", "name": "P"})
	if code, out := p.upload(id, "P/a.png", buf.String(), ""); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, out)
	}
	if got := p.list(id, "P"); got != "a.png" {
		t.Fatal(got)
	}
	d, err := p.srv.app.Drive(id)
	if err != nil {
		t.Fatal(err)
	}
	dirs, err := d.Fs().Features().UnWrap().List(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	photos := ""
	for _, e := range dirs {
		if _, ok := e.(fs.Directory); ok {
			photos = filepath.Join(d.Fs().Features().UnWrap().Root(), e.Remote())
		}
	}
	if photos == "" {
		t.Fatal("the folder of the photo is not there")
	}
	away := photos + ".away"
	if err := os.Rename(photos, away); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if code, body := p.get("/api/thumb?vault=" + id + "&path=P/a.png"); code != http.StatusServiceUnavailable {
			t.Fatalf("cloud away: %d %s, want 503", code, body)
		}
	}
	if err := os.Rename(away, photos); err != nil {
		t.Fatal(err)
	}
	if code, body := p.get("/api/thumb?vault=" + id + "&path=P/a.png"); code != http.StatusOK || len(body) == 0 {
		t.Fatalf("cloud back: %d", code)
	}
}
