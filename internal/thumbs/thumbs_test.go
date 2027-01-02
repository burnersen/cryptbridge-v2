// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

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

func (s fakeSealer) OldMac(l string, parts ...string) string {
	return s.Mac(l, append([]string{"old"}, parts...)...)
}

// A picture kept by a version before 1.0.0 is found, gets its new name when
// somebody asks for it, and goes when its file is dropped.
func TestPicturesOfBeforeTheRename(t *testing.T) {
	c, s := NewCache(t.TempDir(), 1<<20), fakeSealer{}
	k := Key{Vault: "v", Size: 5, Mod: time.Unix(1700000000, 0)}
	k2 := Key{Vault: "v", Size: 6, Mod: k.Mod, At: 3}
	for _, k := range []Key{k, k2} {
		sealed, _ := s.Seal(label, []byte("JPEG"))
		p := c.file(s.OldMac, k)
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, sealed, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if kept := c.Kept(s, "v"); !kept(k.Size, k.Mod) || kept(k2.Size, k2.Mod) {
		t.Fatal("kept") // k2 has one of another moment only
	}
	if got, ok := c.Get(s, k); !ok || string(got) != "JPEG" {
		t.Fatalf("%q %v", got, ok)
	}
	if _, err := os.Stat(c.file(s.Mac, k)); err != nil {
		t.Fatal("no new name")
	}
	if kept := c.Kept(s, "v"); !kept(k.Size, k.Mod) {
		t.Fatal("not kept any more")
	}
	if err := c.Drop(s, []Key{k2}); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Get(s, k2); ok {
		t.Fatal("dropped, but there")
	}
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
	k := Key{Vault: "v1", Size: 10, Mod: time.Unix(1700000000, 0)}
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
		if strings.Contains(p, "v1") || strings.Contains(p, "1700000000") {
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
	// A film with a chosen moment: Drop forgets every moment of a file.
	film := k
	film.At = 12.5
	c.Put(s, film, []byte("FILM"))
	// The files of a folder alone, then all.
	other := Key{Vault: "v1", Size: 99, Mod: time.Unix(1700000001, 0)}
	c.Put(s, other, []byte("X"))
	c.Drop(s, []Key{k})
	if _, ok := c.Get(s, k); ok {
		t.Fatal("dropped file")
	}
	if _, ok := c.Get(s, film); ok {
		t.Fatal("dropped file, another moment")
	}
	if _, ok := c.Get(s, other); !ok {
		t.Fatal("another file must stay")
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
		c.Put(s, Key{Vault: "v", Size: int64(i + 1)}, big)
	}
	c.Trim()
	if u := c.Used(); u > 10_000 {
		t.Fatalf("used %d", u)
	}
}

// TestPicturesOfEarlierVersionsGo: the pictures named by folder and name
// (0.30.0 to 0.30.4) are removed at the first new picture.
func TestPicturesOfEarlierVersionsGo(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "0123abcd", "4567")
	if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(old, []byte("old"), 0o600)
	c := NewCache(dir, 1<<20)
	if err := c.Put(fakeSealer{}, Key{Vault: "v", Size: 1, Mod: time.Unix(1, 0)}, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(old)); !os.IsNotExist(err) {
		t.Fatalf("old pictures still there: %v", err)
	}
	if _, ok := c.Get(fakeSealer{}, Key{Vault: "v", Size: 1, Mod: time.Unix(1, 0)}); !ok {
		t.Fatal("new picture lost")
	}
}

// "No picture" as kept until 0.39 is looked at once more: a hiccup of the
// cloud could end like that too. Kept now, it counts.
func TestOldNoPictureIsLookedAtAgain(t *testing.T) {
	c, s := NewCache(t.TempDir(), 1<<20), fakeSealer{}
	k := Key{Vault: "v", Size: 7, Mod: time.Unix(1700000000, 0)}
	if err := c.Put(s, k, nil); err != nil {
		t.Fatal(err)
	}
	if jpg, ok := c.Get(s, k); !ok || len(jpg) != 0 {
		t.Fatalf("kept now: %v %v", jpg, ok)
	}
	old, err := s.Seal(label, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.file(s.Mac, k), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Get(s, k); ok {
		t.Fatal("the old kind still counts")
	}
}
