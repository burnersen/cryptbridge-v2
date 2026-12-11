// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package thumbs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeSealer seals by flipping bytes: enough to see that nothing is
// written in the clear.
type fakeSealer struct{}

func (fakeSealer) Seal(_ string, p []byte) ([]byte, error) {
	out := make([]byte, len(p))
	for i, b := range p {
		out[i] = ^b
	}
	return append([]byte("S"), out...), nil
}
func (fakeSealer) Unseal(_ string, d []byte) ([]byte, error) {
	if len(d) == 0 || d[0] != 'S' {
		return nil, errors.New("not sealed")
	}
	out := make([]byte, len(d)-1)
	for i, b := range d[1:] {
		out[i] = ^b
	}
	return out, nil
}
func (fakeSealer) Mac(_ string, parts ...string) string {
	s := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(s[:8])
}

func picture(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 80, 255})
		}
	}
	// A red mark top left, to see where it went.
	for x := 0; x < w/4; x++ {
		for y := 0; y < h/4; y++ {
			img.Set(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	return img
}

func TestPreviewOfAPicture(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, picture(1200, 600))
	jpg, err := FromPicture(&buf, "Holiday.PNG")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(jpg))
	if err != nil || cfg.Width != Size || cfg.Height != Size/2 {
		t.Fatalf("preview %v: %+v", err, cfg)
	}
	if _, err := FromPicture(strings.NewReader("no picture"), "x.jpg"); !errors.Is(err, ErrNoPicture) {
		t.Fatalf("not a picture: %v", err)
	}
	if IsPicture("film.mkv") || !IsPicture("a.JPEG") {
		t.Fatal("IsPicture")
	}
}

// A photo of a phone held upright is stored on its side with orientation
// 6; the preview stands upright.
func TestOrientationOfAPhoto(t *testing.T) {
	var buf bytes.Buffer
	jpeg.Encode(&buf, picture(400, 200), nil)
	raw := withOrientation(buf.Bytes(), 6)
	if o := Orientation(raw); o != 6 {
		t.Fatalf("orientation %d", o)
	}
	jpg, err := FromPicture(bytes.NewReader(raw), "phone.jpg")
	if err != nil {
		t.Fatal(err)
	}
	img, _ := jpeg.Decode(bytes.NewReader(jpg))
	if b := img.Bounds(); b.Dx() >= b.Dy() {
		t.Fatalf("not upright: %v", b)
	}
	// Turned clockwise: the red top left corner is now top right.
	r, g, _, _ := img.At(img.Bounds().Dx()-5, 5).RGBA()
	if r < 0xc000 || g > 0x4000 {
		t.Fatalf("the corner did not turn along: %x %x", r, g)
	}
	if Orientation([]byte("nothing")) != 1 {
		t.Fatal("no JPEG")
	}
}

// withOrientation puts an APP1 EXIF segment with one field after the SOI.
func withOrientation(jpg []byte, o byte) []byte {
	tiff := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, o, 0, 0, 0, 0, 0, 0, 0, 0}
	seg := append([]byte("Exif\x00\x00"), tiff...)
	n := len(seg) + 2
	app1 := append([]byte{0xFF, 0xE1, byte(n >> 8), byte(n)}, seg...)
	out := append([]byte{}, jpg[:2]...)
	out = append(out, app1...)
	return append(out, jpg[2:]...)
}

func TestTheCacheKeepsNothingInTheClear(t *testing.T) {
	dir := t.TempDir()
	c := NewCache(dir, 1<<20)
	s := fakeSealer{}
	k := Key{Vault: "v1", Dir: "Films/Secret", Name: "Holiday.jpg", Size: 10, Mod: time.Unix(1700000000, 0)}
	if _, ok := c.Get(s, k); ok {
		t.Fatal("empty cache")
	}
	if err := c.Put(s, k, []byte("JPEGDATA")); err != nil {
		t.Fatal(err)
	}
	got, ok := c.Get(s, k)
	if !ok || string(got) != "JPEGDATA" {
		t.Fatalf("got %q %v", got, ok)
	}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if strings.Contains(p, "Secret") || strings.Contains(p, "Holiday") {
			t.Errorf("a name in the clear: %s", p)
		}
		if !d.IsDir() {
			raw, _ := os.ReadFile(p)
			if bytes.Contains(raw, []byte("JPEGDATA")) {
				t.Errorf("a picture in the clear: %s", p)
			}
		}
		return nil
	})
	// Changed file: another picture.
	k2 := k
	k2.Size = 11
	if _, ok := c.Get(s, k2); ok {
		t.Fatal("a changed file must not get the old picture")
	}
	// A folder alone, then all.
	other := Key{Vault: "v1", Dir: "Other", Name: "a.jpg"}
	c.Put(s, other, []byte("X"))
	c.DropFolder(s, "v1", "Films/Secret")
	if _, ok := c.Get(s, k); ok {
		t.Fatal("dropped folder")
	}
	if _, ok := c.Get(s, other); !ok {
		t.Fatal("another folder must stay")
	}
	if c.Used() == 0 {
		t.Fatal("used")
	}
	c.DropAll()
	if _, ok := c.Get(s, other); ok || c.Used() != 0 {
		t.Fatal("all dropped")
	}
}

func TestTheCacheStaysSmall(t *testing.T) {
	dir := t.TempDir()
	c := NewCache(dir, 10_000)
	s := fakeSealer{}
	big := bytes.Repeat([]byte("x"), 1000)
	for i := 0; i < 30; i++ {
		c.Put(s, Key{Vault: "v", Name: strings.Repeat("a", i+1)}, big)
	}
	c.Trim()
	if u := c.Used(); u > 10_000 {
		t.Fatalf("used %d", u)
	}
}
