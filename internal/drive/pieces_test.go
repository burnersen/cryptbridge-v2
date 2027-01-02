// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"bytes"
	"context"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/rclone/rclone/vfs/vfscommon"
)

// Pieces give the bytes of the file wherever one reads, straight from the
// cloud and through the VFS (a folder of this computer).
func TestPieces(t *testing.T) {
	content := make([]byte, 9*pieceSize+12345)
	for i := range content {
		content[i] = byte(rand.Uint32())
	}
	for _, mode := range []vfscommon.CacheMode{vfscommon.CacheModeFull, vfscommon.CacheModeWrites} {
		d := testDriveWith(t, map[string][]byte{"F/film.mkv": content}, func(o *vfscommon.Options) { o.CacheMode = mode })
		p, fi, err := d.OpenPieces(context.Background(), "F/film.mkv")
		if err != nil || fi.Size() != int64(len(content)) {
			t.Fatal(err)
		}
		if (p.obj != nil) != (mode == vfscommon.CacheModeFull) {
			t.Fatalf("mode %v: straight from the cloud: %v", mode, p.obj != nil)
		}
		for range 60 {
			off := rand.IntN(len(content))
			b := make([]byte, rand.IntN(3*pieceSize))
			n, err := p.ReadAt(b, int64(off))
			want := content[off:min(off+len(b), len(content))]
			if err != nil && err != io.EOF || (err == io.EOF) != (off+len(b) > len(content)) || !bytes.Equal(b[:n], want) {
				t.Fatalf("mode %v: %d bytes at %d: %d, %v", mode, len(b), off, n, err)
			}
		}
		r := p.Reader()
		whole, err := io.ReadAll(r)
		if err != nil || !bytes.Equal(whole, content) || r.Close() != nil {
			t.Fatalf("mode %v: whole: %d bytes, %v", mode, len(whole), err)
		}
		if len(p.kept) > piecesKept || p.Failed() != nil {
			t.Fatalf("mode %v: %d pieces kept, %v", mode, len(p.kept), p.Failed())
		}
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// Several readings of one film at once: each gives the right bytes, and
// what is held (header and index) is not fetched again by any of them.
func TestPiecesAtOnce(t *testing.T) {
	content := make([]byte, 12*pieceSize+777)
	for i := range content {
		content[i] = byte(rand.Uint32())
	}
	for _, mode := range []vfscommon.CacheMode{vfscommon.CacheModeFull, vfscommon.CacheModeWrites} {
		d := testDriveWith(t, map[string][]byte{"film.mkv": content}, func(o *vfscommon.Options) { o.CacheMode = mode })
		p, _, err := d.OpenPieces(context.Background(), "film.mkv")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.ReadAt(make([]byte, 100), 0); err != nil {
			t.Fatal(err)
		}
		p.Hold()
		all := []*Pieces{p, p.Another(), p.Another()}
		var wg sync.WaitGroup
		for _, one := range all {
			wg.Go(func() {
				for range 40 {
					off := rand.IntN(len(content))
					b := make([]byte, 1+rand.IntN(2*pieceSize))
					n, err := one.ReadAt(b, int64(off))
					if err != nil && err != io.EOF || !bytes.Equal(b[:n], content[off:min(off+len(b), len(content))]) {
						t.Errorf("mode %v: %d bytes at %d: %d, %v", mode, len(b), off, n, err)
					}
				}
			})
		}
		wg.Wait()
		for i := len(all) - 1; i >= 0; i-- {
			if _, ok := all[i].known(0); !ok && p.obj != nil {
				t.Errorf("mode %v: the header went", mode)
			}
			if err := all[i].Close(); err != nil {
				t.Error(err)
			}
		}
	}
}

// An error of the cloud is told apart from a file that holds nothing.
func TestPiecesTellAFailure(t *testing.T) {
	d := testDriveWith(t, map[string][]byte{"film.mkv": []byte("some film")}, func(o *vfscommon.Options) { o.CacheMode = vfscommon.CacheModeFull })
	if got := names(t, d, ""); got != "film.mkv" {
		t.Fatal(got) // listed, so the VFS knows it
	}
	p, _, err := d.OpenPieces(context.Background(), "film.mkv")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	// The encrypted file goes away behind the back of the program.
	root := d.Fs().Features().UnWrap().Root()
	list, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		if e.Name() != checkFile {
			if err := os.Remove(filepath.Join(root, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := p.ReadAt(make([]byte, 4), 0); err == nil || p.Failed() == nil {
		t.Fatalf("read: %v, failed: %v", err, p.Failed())
	}
}
