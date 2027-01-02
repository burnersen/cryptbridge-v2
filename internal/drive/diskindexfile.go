// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"time"

	rfs "github.com/rclone/rclone/fs"
)

// The index of a disk as it is kept over a restart: folder after folder, the
// ones in it right behind it. The folded names are made anew.

// save keeps the index as it is now.
func (ix *DiskIndex) save() {
	if ix.opt.Store.Save == nil {
		return
	}
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed) // ignore: the level is a right one
	w := bufio.NewWriterSize(z, 64<<10)
	var tmp []byte
	num := func(n uint64) { tmp = binary.AppendUvarint(tmp, n) }
	text := func(s string) { num(uint64(len(s))); tmp = append(tmp, s...) }
	flush := func() { _, _ = w.Write(tmp); tmp = tmp[:0] } // ignore: a buffer in memory

	ix.mu.RLock()
	num(diskIndexFormat)
	text(ix.opt.Mark)
	num(uint64(ix.checked.Unix()))
	var put func(n *node)
	put = func(n *node) {
		num(uint64(bit(n.read) | bit(n.left)<<1 | bit(n.hidden)<<2 | bit(n.letter)<<3))
		num(uint64(n.stamp))
		num(uint64(len(n.items)))
		at := uint32(0)
		for _, it := range n.items {
			text(n.names[at:it.name])
			at = it.name
			num(it.what)
			num(uint64(it.modified))
		}
		flush()
		for _, s := range n.subs {
			put(s)
		}
	}
	put(ix.top)
	ix.mu.RUnlock()

	err := errors.Join(w.Flush(), z.Close())
	if err == nil && ix.ctx.Err() == nil {
		err = ix.opt.Store.Save(b.Bytes())
	}
	if err != nil {
		rfs.Logf(nil, "the index of %s could not be kept: %v", ix.root, err)
	}
	ix.mu.Lock()
	ix.saved, ix.changed = time.Now(), err != nil
	ix.mu.Unlock()
}

func bit(b bool) int {
	if b {
		return 1
	}
	return 0
}

var errIndexFile = errors.New("not an index of this disk")

// load takes the index of the last run; a pass compares it with the disk.
func (ix *DiskIndex) load() {
	if ix.opt.Store.Load == nil {
		return
	}
	data, err := ix.opt.Store.Load()
	if err != nil {
		return // none yet
	}
	top, count, left, at, err := readDiskIndex(data, ix.opt.Mark)
	if err != nil {
		return // another stick, another version: read anew
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if len(ix.marked) > 0 { // they name folders of the empty one
		clear(ix.marked)
		ix.stale = true
	}
	ix.top, ix.count, ix.leftSome, ix.checked, ix.saved, ix.whole = top, count, left, at, time.Now(), true
}

func readDiskIndex(data []byte, mark string) (top *node, count int, left bool, at time.Time, err error) {
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, 0, false, at, err
	}
	r := bufio.NewReaderSize(z, 64<<10)
	num := func() uint64 {
		n, e := binary.ReadUvarint(r)
		if e != nil && err == nil {
			err = e
		}
		return n
	}
	var buf []byte
	text := func() []byte {
		n := num()
		if err != nil || n > 1<<16 {
			err = errors.Join(err, errIndexFile)
			return nil
		}
		buf = append(buf[:0], make([]byte, n)...)
		if _, e := io.ReadFull(r, buf); e != nil {
			err = e
		}
		return buf
	}
	if num() != diskIndexFormat || string(text()) != mark {
		return nil, 0, false, at, errors.Join(err, errIndexFile)
	}
	at = time.Unix(int64(num()), 0)
	var get func(up *node, name string, depth int) *node
	get = func(up *node, name string, depth int) *node {
		n := &node{up: up, name: name}
		marks := num()
		n.read, n.left, n.hidden, n.letter = marks&1 != 0, marks&2 != 0, marks&4 != 0, marks&8 != 0
		left = left || n.left
		n.stamp = int64(num())
		items := num()
		if items > diskIndexMax*2 || depth > 5000 {
			err = errors.Join(err, errIndexFile)
		}
		if err != nil {
			return n
		}
		n.items = make([]item, items)
		dirs := 0
		var names, folds strings.Builder
		for i := range n.items {
			name := text()
			names.Write(name)
			folds.WriteString(fold(string(name)))
			folds.WriteByte('\n')
			it := item{what: num(), modified: int64(num()), name: uint32(names.Len()), fold: uint32(folds.Len() - 1)}
			if int(it.what>>8&0xff) >= len(kindNames) {
				err = errors.Join(err, errIndexFile)
			}
			if err != nil {
				return n
			}
			if it.dir() {
				dirs++
			}
			n.items[i] = it
		}
		n.names, n.folds = strings.Clone(names.String()), strings.Clone(folds.String())
		n.bytes = bytesOf(n.items)
		count += len(n.items)
		n.subs = make([]*node, 0, dirs)
		from := uint32(0)
		for _, it := range n.items {
			if it.dir() && err == nil {
				n.subs = append(n.subs, get(n, n.names[from:it.name], depth+1))
			}
			from = it.name
		}
		return n
	}
	top = get(nil, "", 0)
	return top, count, left, at, err
}
