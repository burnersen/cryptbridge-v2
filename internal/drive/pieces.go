// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

// Pieces read a few places of a file (0.40, the user's server: preview
// pictures and clean names took long): the header of a film, its index,
// one picture in it. The VFS is made for playing: at every place it asks
// for the rest of the file and reads up to 128 MB ahead, which took 13 to
// 60 MB for one small picture. Pieces ask the cloud for exactly the piece
// that is needed, over a connection that stays open for the next one, and
// keep the pieces in memory, so the program's reader and FFmpeg share them.
// Nothing goes into the VFS cache on the disk.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"sync"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/vfs/vfscommon"
)

const (
	pieceSize  = 1 << 20 // one request to the cloud reads at least this
	pieceGrow  = 4       // read on in a row, a request grows up to so many pieces
	piecesKept = 24      // pieces in memory; the one fetched longest ago goes
	pieceTries = 3       // a broken connection is opened again so often
)

// Pieces is one file opened to read some places of it. Safe for several
// readers at once. Close it when every reader is done.
type Pieces struct {
	ctx  context.Context
	size int64
	obj  fs.Object // the file in the cloud; nil: read through file
	file File      // the file through the VFS (a folder of this computer, a waiting upload)

	reads *reads // set: every request leaves the line to a player that waits (Behind)

	shared bool // file belongs to another Pieces (Another), which closes it

	mu     sync.Mutex
	rc     io.ReadCloser    // the open reading of obj
	held   map[int64][]byte // pieces that never go (Hold)
	kept   map[int64][]byte
	order  []int64 // the pieces in kept, the oldest first
	next   int64   // the piece after the last one fetched
	run    int64   // how many pieces the last request read
	failed error   // the first error of the cloud
}

// OpenPieces opens the file p. Reading ends with ctx.
func (d *Drive) OpenPieces(ctx context.Context, p string) (*Pieces, os.FileInfo, error) {
	p, err := Clean(p)
	if err != nil || p == "" {
		return nil, nil, ErrBadPath
	}
	node, err := d.vfs.Stat(p)
	if err != nil {
		return nil, nil, err
	}
	if node.IsDir() {
		return nil, nil, fmt.Errorf("%s is a folder", p)
	}
	out := &Pieces{ctx: ctx, size: node.Size(), kept: map[int64][]byte{}}
	if d.vfs.Opt.CacheMode == vfscommon.CacheModeFull {
		// The object the VFS knows: asking the cloud for it anew would
		// list the whole folder on pCloud.
		if obj, ok := node.DirEntry().(fs.Object); ok && sameFile(obj, node) {
			out.obj = obj
			return out, node, nil
		}
	}
	f, fi, err := d.OpenFile(p)
	if err != nil {
		return nil, nil, err
	}
	out.file, out.size = f, fi.Size()
	return out, fi, nil
}

// Behind says that the file is read for work in the background, before
// anything is read: a player that waits for the cloud goes first.
func (d *Drive) Behind(p *Pieces) { p.reads = d.reads }

// Failed is the first error of the cloud while reading (nil: everything
// asked for was read). A caller that got nothing out of the file learns
// from it whether the file or the cloud was the reason.
func (p *Pieces) Failed() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.failed
}

// Hold keeps the pieces that are in memory now until the end: the header
// and the index of a film, which every FFmpeg run reads anew. Without it
// they go when a few more places were read, and come from the cloud again
// for every picture (an overview has dozens).
func (p *Pieces) Hold() {
	p.mu.Lock()
	defer p.mu.Unlock()
	held := make(map[int64][]byte, len(p.held)+len(p.kept))
	maps.Copy(held, p.held)
	maps.Copy(held, p.kept)
	p.held, p.kept, p.order = held, map[int64][]byte{}, nil
}

// Another opens the same file once more, with a connection of its own, so
// two places are read at the same time. It knows the pieces held (Hold).
// Close it before p.
func (p *Pieces) Another() *Pieces {
	p.mu.Lock()
	defer p.mu.Unlock()
	return &Pieces{ctx: p.ctx, size: p.size, obj: p.obj, file: p.file, shared: true, reads: p.reads, held: p.held, kept: map[int64][]byte{}}
}

// Close ends the reading.
func (p *Pieces) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.drop()
	p.kept, p.order, p.held = map[int64][]byte{}, nil, nil
	if p.file != nil && !p.shared {
		return p.file.Close()
	}
	return nil
}

func (p *Pieces) drop() {
	if p.rc != nil {
		_ = p.rc.Close() // ignore: read only, nothing to lose
		p.rc = nil
	}
}

// ReadAt reads at a place of the file (io.ReaderAt).
func (p *Pieces) ReadAt(b []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("negative offset")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for n < len(b) {
		if off >= p.size {
			return n, io.EOF
		}
		if err := p.ctx.Err(); err != nil {
			return n, err
		}
		if p.file != nil {
			m, err := p.file.ReadAt(b[n:], off)
			if err != nil && !errors.Is(err, io.EOF) {
				p.fail(err)
			}
			return n + m, err
		}
		i := off / pieceSize
		piece, err := p.piece(i)
		if err != nil {
			p.fail(err)
			return n, err
		}
		m := copy(b[n:], piece[off-i*pieceSize:])
		n += m
		off += int64(m)
	}
	return n, nil
}

func (p *Pieces) fail(err error) {
	if p.failed == nil {
		p.failed = err
	}
}

// known gives piece i when it is in memory; with p.mu held.
func (p *Pieces) known(i int64) ([]byte, bool) {
	if b, ok := p.held[i]; ok {
		return b, true
	}
	b, ok := p.kept[i]
	return b, ok
}

// piece gives piece i, from memory or from the cloud; with p.mu held.
func (p *Pieces) piece(i int64) ([]byte, error) {
	if b, ok := p.known(i); ok {
		return b, nil
	}
	run := int64(1)
	if i == p.next && p.run > 0 {
		run = min(p.run*2, pieceGrow)
	}
	from := i * pieceSize
	to := min(from+run*pieceSize, p.size)
	for k := i + 1; k*pieceSize < to; k++ {
		if _, ok := p.known(k); ok {
			to = k * pieceSize
			break
		}
	}
	buf := make([]byte, to-from)
	var err error
	if p.reads != nil {
		p.reads.hold(p.ctx, pieceSize/2) // two seconds at most
	}
	for range pieceTries {
		if err = p.fetch(buf, from); err == nil || p.ctx.Err() != nil {
			break
		}
		p.drop()
	}
	if err != nil {
		p.drop()
		return nil, err
	}
	for at := int64(0); at < int64(len(buf)); at += pieceSize {
		k := i + at/pieceSize
		p.kept[k] = buf[at:min(at+pieceSize, int64(len(buf)))]
		p.order = append(p.order, k)
		p.next = k + 1
	}
	p.run = run
	for len(p.order) > piecesKept {
		delete(p.kept, p.order[0])
		p.order = p.order[1:]
	}
	return p.kept[i], nil
}

// fetch fills buf from place from of the file in the cloud.
func (p *Pieces) fetch(buf []byte, from int64) error {
	seeker, ok := p.rc.(fs.RangeSeeker)
	if ok {
		// The decrypter of a vault goes to another place by itself; it
		// knows the header of the encrypted file already.
		if _, err := seeker.RangeSeek(p.ctx, from, io.SeekStart, int64(len(buf))); err != nil {
			return err
		}
	} else {
		p.drop()
		rc, err := p.obj.Open(p.ctx, &fs.RangeOption{Start: from, End: from + int64(len(buf)) - 1})
		if err != nil {
			return err
		}
		p.rc = rc
	}
	_, err := io.ReadFull(p.rc, buf)
	return err
}

// Reader reads the file from its start, with seeking; each reader has a
// place of its own. Closing it does not close the Pieces.
func (p *Pieces) Reader() io.ReadSeekCloser {
	return struct {
		*io.SectionReader
		io.Closer
	}{io.NewSectionReader(p, 0, p.size), io.NopCloser(nil)}
}
