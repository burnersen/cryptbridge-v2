// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/object"
	"github.com/rclone/rclone/vfs/vfscommon"
)

func randomBytes(n int, seed byte) []byte {
	b := make([]byte, n)
	_, _ = rand.NewChaCha8([32]byte{seed}).Read(b) // never fails
	return b
}

func streamsOf(n int) func(*vfscommon.Options) {
	return func(o *vfscommon.Options) { o.CacheMode, o.ChunkStreams = vfscommon.CacheModeFull, n }
}

// Whatever a player does, the bytes are those of the file: with one and
// with several connections, over the borders of the segments, with jumps
// that stop downloads, with several requests at once.
func TestReadingGivesTheRightBytes(t *testing.T) {
	data := randomBytes(26<<20+12345, 1)
	for _, streams := range []int{1, 4} {
		t.Run(fmt.Sprint(streams), func(t *testing.T) {
			d := testDriveWith(t, map[string][]byte{"film.mkv": data}, streamsOf(streams))
			t.Parallel() // from here: rclone does not open two vaults at once without a race
			var wg sync.WaitGroup
			for g := range 3 {
				wg.Go(func() {
					rnd := rand.New(rand.NewPCG(uint64(g), 7))
					for range 4 {
						f, _, err := d.OpenFile("film.mkv")
						if err != nil {
							t.Error(err)
							return
						}
						for range 2 {
							at := rnd.Int64N(int64(len(data)))
							n := min(int64(1+rnd.IntN(6<<20)), int64(len(data))-at)
							if _, err := f.Seek(at, io.SeekStart); err != nil {
								t.Error(err)
							}
							got := make([]byte, n)
							if _, err := io.ReadFull(f, got); err != nil {
								t.Errorf("at %d: %v", at, err)
							} else if !bytes.Equal(got, data[at:at+n]) {
								t.Errorf("wrong bytes at %d", at)
							}
						}
						_ = f.Close() // ignore: read only
					}
				})
			}
			wg.Wait()
			f, _, err := d.OpenFile("film.mkv")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if got, err := io.ReadAll(f); err != nil || !bytes.Equal(got, data) {
				t.Fatalf("the whole file: %d bytes, %v", len(got), err)
			}
		})
	}
}

// slowCloud delivers slowly and counts what it is asked for.
type slowCloud struct {
	fs.Fs
	mu    sync.Mutex
	opens []int64
}

type slowObject struct {
	fs.Object
	c *slowCloud
}

type slowReader struct{ io.ReadCloser }

func (c *slowCloud) List(ctx context.Context, dir string) (fs.DirEntries, error) {
	entries, err := c.Fs.List(ctx, dir)
	for i, e := range entries {
		if o, ok := e.(fs.Object); ok {
			entries[i] = &slowObject{o, c}
		}
	}
	return entries, err
}

func (c *slowCloud) Features() *fs.Features {
	ft := *c.Fs.Features()
	ft.ListP = nil
	return &ft
}

func (o *slowObject) Open(ctx context.Context, options ...fs.OpenOption) (io.ReadCloser, error) {
	for _, opt := range options {
		if x, ok := opt.(*fs.RangeOption); ok {
			o.c.mu.Lock()
			o.c.opens = append(o.c.opens, x.Start)
			o.c.mu.Unlock()
		}
	}
	rc, err := o.Object.Open(ctx, options...)
	if err != nil {
		return nil, err
	}
	return slowReader{rc}, nil
}

// Read: about 12 MB a second.
func (r slowReader) Read(b []byte) (int, error) {
	time.Sleep(5 * time.Millisecond)
	return r.ReadCloser.Read(b[:min(len(b), 64<<10)])
}

// After a jump nothing goes on loading the place left, also when the new
// request comes while the old one is still open (that is what a browser
// does).
func TestJumpStopsTheOldDownload(t *testing.T) {
	base := testDrive(t, map[string][]byte{"film.mkv": make([]byte, 64<<20)})
	for _, streams := range []int{0, 4} {
		t.Run(fmt.Sprint(streams), func(t *testing.T) {
			slow := &slowCloud{Fs: base.Fs()}
			opt := base.vfs.Opt
			opt.ChunkStreams, opt.ChunkSize = streams, 64<<20
			opt.CacheMode = vfscommon.CacheModeFull
			d, err := Open(t.Context(), slow, opt)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(d.Close)
			buf := make([]byte, 64<<10)
			first, _, err := d.OpenFile("film.mkv")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadFull(first, buf); err != nil {
				t.Fatal(err)
			}
			second, _, err := d.OpenFile("film.mkv")
			if err != nil {
				t.Fatal(err)
			}
			defer second.Close()
			const to = 56 << 20
			if _, err := second.ReadAt(buf, to); err != nil {
				t.Fatal(err)
			}
			if err := first.Close(); err != nil {
				t.Fatal(err)
			}
			for stop := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
				old := 0
				d.reads.mu.Lock()
				for dl := range d.reads.files["film.mkv"].downloads {
					if dl.at() < to-nearBy {
						old++
					}
				}
				d.reads.mu.Unlock()
				if old == 0 {
					break
				}
				if time.Now().After(stop) {
					t.Fatalf("%d downloads of the old place still run", old)
				}
			}
			// What the player wants is still loaded.
			if _, err := second.ReadAt(buf, to+4<<20); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// One connection opens the film; more come only once data arrives.
func TestOneConnectionFirst(t *testing.T) {
	base := testDrive(t, map[string][]byte{"film.mkv": make([]byte, 40<<20)})
	slow := &slowCloud{Fs: base.Fs()}
	list, err := slow.List(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	r := &reads{streams: 4, files: map[string]*fileReads{}}
	var o fs.Object
	for _, e := range list {
		if x, ok := e.(fs.Object); ok && x.Remote() == "film.mkv" {
			o = cloud{Fs: slow, r: r}.object(x)
		}
	}
	rc, err := o.Open(t.Context(), &fs.HashesOption{}, &fs.RangeOption{Start: 0, End: -1})
	if err != nil {
		t.Fatal(err)
	}
	opens := func() int { slow.mu.Lock(); defer slow.mu.Unlock(); return len(slow.opens) }
	if _, err := io.ReadFull(rc, make([]byte, rampStep/2)); err != nil {
		t.Fatal(err)
	}
	if n := opens(); n != 1 {
		t.Fatalf("%d connections at the beginning", n)
	}
	if _, err := io.ReadFull(rc, make([]byte, 3*rampStep)); err != nil {
		t.Fatal(err)
	}
	for stop := time.Now().Add(3 * time.Second); opens() != 4; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(stop) {
			t.Fatalf("%d connections later, want 4", opens())
		}
	}
	if err := rc.Close(); err != nil {
		t.Fatal(err)
	}
	if len(r.files) != 0 {
		t.Fatalf("a closed download is still known: %v", r.files)
	}
}

// A file written anew is read anew, not through what was opened before.
func TestReadingAfterUpdate(t *testing.T) {
	old, fresh := randomBytes(3<<20, 2), randomBytes(3<<20, 3)
	d := testDriveWith(t, map[string][]byte{"a.bin": old}, streamsOf(4))
	o, err := cloud{Fs: d.Fs(), r: d.reads}.NewObject(t.Context(), "a.bin")
	if err != nil {
		t.Fatal(err)
	}
	read := func() []byte {
		rc, err := o.Open(t.Context(), &fs.HashesOption{}, &fs.RangeOption{Start: 0, End: -1})
		if err != nil {
			t.Fatal(err)
		}
		defer rc.Close()
		b, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if !bytes.Equal(read(), old) {
		t.Fatal("wrong bytes before")
	}
	if len(o.(*cloudObject).spares) == 0 {
		t.Fatal("no decrypter kept")
	}
	src := object.NewStaticObjectInfo("a.bin", time.Now(), int64(len(fresh)), true, nil, nil)
	if err := o.Update(t.Context(), bytes.NewReader(fresh), src); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(), fresh) {
		t.Fatal("the old content after an update")
	}
}

// The drive renames and writes files through the VFS, so through the layer.
func TestWritingThroughTheLayer(t *testing.T) {
	d := testDrive(t, map[string][]byte{"a.txt": []byte("one")})
	if err := d.vfs.Rename("a.txt", "b.txt"); err != nil {
		t.Fatal(err)
	}
	if err := d.vfs.WriteFile("c.txt", []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.vfs.WaitForWriters(20 * time.Second)
	for name, want := range map[string]string{"b.txt": "one", "c.txt": "two"} {
		f, _, err := d.OpenFile(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(f)
		_ = f.Close() // ignore: read only
		if err != nil || string(got) != want {
			t.Fatalf("%s: %q %v", name, got, err)
		}
	}
	if _, _, err := d.OpenFile("a.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the old name: %v", err)
	}
}

// oneLine is a cloud at the end of a home line: 8 MB a second for all
// connections together.
type oneLine struct {
	*slowCloud
	mu   sync.Mutex
	free time.Time
}

type lineObject struct {
	fs.Object
	l *oneLine
}

type lineReader struct {
	io.ReadCloser
	l *oneLine
}

func (l *oneLine) List(ctx context.Context, dir string) (fs.DirEntries, error) {
	entries, err := l.Fs.List(ctx, dir)
	for i, e := range entries {
		if o, ok := e.(fs.Object); ok {
			entries[i] = &lineObject{o, l}
		}
	}
	return entries, err
}

func (o *lineObject) Open(ctx context.Context, options ...fs.OpenOption) (io.ReadCloser, error) {
	rc, err := o.Object.Open(ctx, options...)
	if err != nil { // the download was ended meanwhile: no reader around nothing
		return nil, err
	}
	return lineReader{rc, o.l}, nil
}

func (r lineReader) Read(b []byte) (int, error) {
	n, err := r.ReadCloser.Read(b[:min(len(b), 64<<10)])
	r.l.mu.Lock()
	r.l.free = maxTime(r.l.free, time.Now()).Add(time.Duration(n) * time.Second / (8 << 20))
	until := r.l.free
	r.l.mu.Unlock()
	time.Sleep(time.Until(until))
	return n, err
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// Where the user goes in a film comes first (0.49.1): a cut that reads the
// same film leaves the line to the player, and goes on afterwards.
func TestPlayerGoesFirst(t *testing.T) {
	base := testDrive(t, map[string][]byte{"film.mkv": make([]byte, 400<<20)})
	line := &oneLine{slowCloud: &slowCloud{Fs: base.Fs()}}
	opt := base.vfs.Opt
	opt.ChunkStreams, opt.ChunkSize, opt.ReadAhead = 4, 64<<20, 16<<20
	opt.CacheMode = vfscommon.CacheModeFull
	d, err := Open(t.Context(), line, opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	jump := func(to int64) time.Duration {
		began := time.Now()
		f, _, err := d.OpenFile("film.mkv")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.ReadAt(make([]byte, 8<<20), to); err != nil {
			t.Fatal(err)
		}
		return time.Since(began)
	}
	alone := jump(350 << 20)
	job, _, err := d.OpenBehind("film.mkv")
	if err != nil {
		t.Fatal(err)
	}
	var got atomic.Int64
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		buf := make([]byte, 256<<10)
		for {
			n, err := job.Read(buf)
			got.Add(int64(n))
			if err != nil {
				return
			}
		}
	}()
	for got.Load() < 6<<20 { // four connections by now
		time.Sleep(5 * time.Millisecond)
	}
	if beside := jump(250 << 20); beside > alone*3/2+300*time.Millisecond {
		t.Errorf("8 MB took %v beside a cut, %v alone", beside, alone)
	}
	was := got.Load()
	for stop := time.Now().Add(20 * time.Second); got.Load() < was+8<<20; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(stop) {
			t.Fatal("the cut does not go on")
		}
	}
	_ = job.Close() // ignore: read only
	<-ended
}
