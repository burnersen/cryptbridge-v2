// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package thumbs makes the small preview pictures of the rows (0.30) and
// keeps them. A picture of a photo comes from Go's own decoders (JPEG
// turned as the camera says, PNG, GIF, WebP); a film's from FFmpeg (the
// server asks it, package ffmpeg). The cache never holds a picture in the
// clear: every file is sealed with the keyring (AES-GCM under a key of its
// own), and its name is an HMAC of vault, folder and file, so a look at
// the disk tells nothing about the vault. One folder of the cache per
// folder of a vault, so the pictures of one folder can be dropped alone.
package thumbs

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"

	"github.com/burnersen/CryptCentral/internal/atomicfile"
)

// Size is the longest side of a preview picture in pixels: sharp as a
// small picture in a row on a screen with twice the pixels, and big enough
// for the larger look when the pointer rests on it.
const Size = 320

// MaxPixels: a photo with more pixels is not decoded here (it would need
// hundreds of MB); the server asks FFmpeg, if it is there.
const MaxPixels = 50_000_000

// MaxBytes: a picture file larger than this is not read for a preview.
const MaxBytes = 80 << 20

// ErrNoPicture: the file gives no preview picture (not a picture, damaged,
// too big). Kept as such in the cache, so it is not tried again until the
// file changes.
var ErrNoPicture = errors.New("no preview picture")

// Kinds of files by their ending that Go decodes here.
var pictureExt = map[string]bool{".jpg": true, ".jpeg": true, ".jfif": true, ".png": true, ".gif": true, ".webp": true}

// IsPicture reports whether a file of this name is decoded here.
func IsPicture(name string) bool { return pictureExt[lower(filepath.Ext(name))] }

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// FromPicture reads a photo and gives its preview as a JPEG.
func FromPicture(r io.Reader, name string) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxBytes {
		return nil, ErrNoPicture
	}
	ext := lower(filepath.Ext(name))
	var decode func(io.Reader) (image.Image, error)
	var config func(io.Reader) (image.Config, error)
	switch ext {
	case ".jpg", ".jpeg", ".jfif":
		decode, config = jpeg.Decode, jpeg.DecodeConfig
	case ".png":
		decode, config = png.Decode, png.DecodeConfig
	case ".gif":
		decode, config = gif.Decode, gif.DecodeConfig
	case ".webp":
		decode, config = webp.Decode, webp.DecodeConfig
	default:
		return nil, ErrNoPicture
	}
	cfg, err := config(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, ErrNoPicture
	}
	img, err := decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrNoPicture
	}
	small := Scale(img, Size)
	if ext != ".png" && ext != ".gif" && ext != ".webp" {
		small = Orient(small, Orientation(raw))
	}
	return Encode(small)
}

// Scale fits img into a square of side max (never larger than it was),
// on white, so a picture with transparency looks right as a JPEG.
func Scale(img image.Image, max int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > max || h > max {
		if w >= h {
			w, h = max, h*max/w
		} else {
			w, h = w*max/h, max
		}
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	xdraw.BiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}

// Encode writes the preview as a JPEG.
func Encode(img image.Image) ([]byte, error) {
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// ---------- the cache ----------

// Sealer is the keyring: it seals the files and names them.
type Sealer interface {
	Seal(label string, plain []byte) ([]byte, error)
	Unseal(label string, data []byte) ([]byte, error)
	Mac(label string, parts ...string) string
	OldMac(label string, parts ...string) string // the names of before 1.0.0
}

const label = "thumbs"

// Cache is the folder of the preview pictures.
type Cache struct {
	dir string
	max int64 // bytes; more and the oldest go

	mu     sync.Mutex
	writes int // since the last look at the size
	old    sync.Once
}

// NewCache keeps the pictures in dir, at most max bytes.
func NewCache(dir string, max int64) *Cache { return &Cache{dir: dir, max: max} }

// Key names the picture of one file in one state: changed, it is another.
// Only its size and time count, not its folder and name (0.30.5, the
// user's wish): a file moved or renamed keeps both, so it keeps its
// picture; a file changed gets another time. at is the second of a film
// chosen as its picture (0: the program chose).
type Key struct {
	Vault string
	Size  int64
	Mod   time.Time
	At    float64
}

// layout: the folder of this way of naming. Pictures named the way of
// 0.30.0 to 0.30.4 (by folder and name) are dropped once.
const layout = "2"

func (c *Cache) root() string { return filepath.Join(c.dir, layout) }

// stem names every picture of one file, whatever its moment.
func (c *Cache) stem(mac namer, k Key) string {
	return filepath.Join(c.root(), mac(label, "vault", k.Vault),
		mac(label, "file", strconv.FormatInt(k.Size, 10), strconv.FormatInt(k.Mod.UnixNano(), 10)))
}

func (c *Cache) file(mac namer, k Key) string {
	return c.stem(mac, k) + "-" + mac(label, "at", strconv.FormatFloat(k.At, 'f', 3, 64))
}

// namer is Sealer.Mac, or Sealer.OldMac for what has its old name still.
type namer = func(label string, parts ...string) string

// adopt gives a picture kept by a version before 1.0.0 its name of today:
// when somebody asks for it, because the old name can only be worked out
// from the file it belongs to. What nobody asks for goes with Trim.
func (c *Cache) adopt(s Sealer, k Key) bool {
	old, now := c.file(s.OldMac, k), c.file(s.Mac, k)
	if _, err := os.Stat(old); err != nil {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(now), 0o700); err != nil {
		return false
	}
	if os.Rename(old, now) != nil {
		return false
	}
	_ = os.Remove(filepath.Dir(old)) // ignore: works with the last one only
	return true
}

// dropOld removes the pictures of the earlier way of naming, once.
func (c *Cache) dropOld() {
	c.old.Do(func() {
		list, err := os.ReadDir(c.dir)
		if err != nil {
			return // no cache yet
		}
		for _, e := range list {
			if e.Name() != layout {
				_ = os.RemoveAll(filepath.Join(c.dir, e.Name())) // ignore: what stays is trimmed later
			}
		}
	})
}

// Get gives the kept picture: ok false when there is none yet; a picture
// of zero bytes means the file gives none (ErrNoPicture was kept).
func (c *Cache) Get(s Sealer, k Key) (jpg []byte, ok bool) {
	if jpg, ok = c.Peek(s, k); ok {
		now := time.Now()
		_ = os.Chtimes(c.file(s.Mac, k), now, now) // ignore: only the order of what goes first when the cache is full
	}
	return jpg, ok
}

// Peek is Get for a look that does not count as use: it changes nothing in
// the order of what goes first.
func (c *Cache) Peek(s Sealer, k Key) (jpg []byte, ok bool) {
	raw, err := os.ReadFile(c.file(s.Mac, k))
	if err != nil && c.adopt(s, k) {
		raw, err = os.ReadFile(c.file(s.Mac, k))
	}
	if err != nil {
		return nil, false
	}
	plain, err := s.Unseal(label, raw)
	if err != nil {
		return nil, false // another master password: made again
	}
	if len(plain) == 0 {
		// "No picture" as kept until 0.39: a hiccup of the cloud could end
		// like that too, so the file is looked at once more.
		return nil, false
	}
	if bytes.Equal(plain, noPicture) {
		plain = nil
	}
	return plain, true
}

// Kept tells for many files of one vault which have a picture (At 0), with
// one look at the folder of the cache instead of one per file.
func (c *Cache) Kept(s Sealer, vault string) func(size int64, mod time.Time) bool {
	look := func(mac namer) func(Key) bool {
		names := map[string]bool{}
		if dir, err := os.Open(filepath.Dir(c.file(mac, Key{Vault: vault}))); err == nil { // else nothing is kept yet
			list, _ := dir.Readdirnames(-1) // ignore: what was read until then counts
			_ = dir.Close()                 // read only
			for _, n := range list {
				names[n] = true
			}
		}
		return func(k Key) bool { return len(names) > 0 && names[filepath.Base(c.file(mac, k))] }
	}
	now, old := look(s.Mac), look(s.OldMac)
	return func(size int64, mod time.Time) bool {
		k := Key{Vault: vault, Size: size, Mod: mod}
		return now(k) || old(k)
	}
}

// noPicture stands in the cache for a file that gives no picture.
var noPicture = []byte{0}

// Put keeps a picture (nil: the file gives none).
func (c *Cache) Put(s Sealer, k Key, jpg []byte) error {
	if len(jpg) == 0 {
		jpg = noPicture
	}
	sealed, err := s.Seal(label, jpg)
	if err != nil {
		return err
	}
	c.dropOld()
	p := c.file(s.Mac, k)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := atomicfile.Write(p, sealed, 0o600); err != nil {
		return err
	}
	c.mu.Lock()
	c.writes++
	look := c.writes >= 200
	if look {
		c.writes = 0
	}
	c.mu.Unlock()
	if look {
		c.Trim()
	}
	return nil
}

// Drop forgets the pictures of these files, at every moment.
func (c *Cache) Drop(s Sealer, keys []Key) error {
	var first error
	for _, k := range keys {
		found, err := filepath.Glob(c.stem(s.Mac, k) + "-*")
		if err != nil {
			return err
		}
		old, err := filepath.Glob(c.stem(s.OldMac, k) + "-*")
		if err != nil {
			return err
		}
		found = append(found, old...)
		for _, p := range found {
			if err := os.Remove(p); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

// DropAll forgets every picture.
func (c *Cache) DropAll() error { return os.RemoveAll(c.dir) }

// Used is the size of the cache in bytes.
func (c *Cache) Used() int64 {
	var n int64
	_ = filepath.WalkDir(c.dir, func(_ string, d fs.DirEntry, err error) error { // ignore: a missing folder is an empty cache
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// Trim drops the pictures looked at longest ago until the cache is below
// nine tenths of its size.
func (c *Cache) Trim() {
	type item struct {
		path string
		size int64
		at   time.Time
	}
	var all []item
	var total int64
	_ = filepath.WalkDir(c.dir, func(p string, d fs.DirEntry, err error) error { // ignore: what cannot be read is left
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				all = append(all, item{p, info.Size(), info.ModTime()})
				total += info.Size()
			}
		}
		return nil
	})
	if total <= c.max {
		return
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
	for _, it := range all {
		if total <= c.max*9/10 {
			break
		}
		if os.Remove(it.path) == nil {
			total -= it.size
		}
	}
}

// String is for the log.
func (c *Cache) String() string { return fmt.Sprintf("thumbs cache %s", c.dir) }
