// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

// How the VFS reads a file of a cloud (0.41, the user's PC at home: a film
// jumped slower there than on the server).
//
// rclone's VFS keeps the download of every place alive: after a jump it
// went on loading the place left, up to 128 MB of it, beside the new one.
// Three jumps meant four downloads sharing the line, which a server with a
// fast line hides and a home line does not. And its parallel downloads all
// start at once, so the piece the player waits for got a quarter of the
// line.
//
// The VFS therefore gets the files of a cloud through this layer:
//
//   - It knows where the open files (OpenFile) read now. A download no
//     open file is near any more is stopped (sweep), at once after a jump.
//   - With "Parallel downloads per file" above 1 it does them itself
//     (cloudReader): one connection first, more only while data comes in.
//   - The work in the background (OpenBehind, GiveWay) leaves the line to a
//     player that waits (hold).
//   - The opened decrypter goes on to the next place (spares): opening it
//     anew costs a request of its own for the head of the encrypted file.
//
// rclone takes a stopped download for one that is no longer needed
// (ErrorStreamAbandoned) and starts a new one if somebody still waits.

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/asyncreader"
)

const (
	// segmentSize is what one connection loads at a time; twice as much
	// where that takes less than a second.
	segmentSize = 8 << 20
	// rampStep: one connection more for each so many bytes delivered.
	rampStep = 2 << 20
	// nearBy: a read this close to the one before is no jump.
	nearBy = 32 << 20
	// sweepAfterClose: a player that asks in pieces (Safari, Infuse) opens
	// the file again right away; its download goes on until then. While
	// the file is open elsewhere too, it was most likely a jump.
	sweepAfterClose = 300 * time.Millisecond
	sweepAfterJump  = 30 * time.Millisecond
	// placeKept: a reader that goes back and forth between two places of a
	// file (FFmpeg with picture and sound far apart) keeps both downloads.
	placeKept = 5 * time.Second
	maxPlaces = 4
	// spareKept: decrypters without work are closed after this.
	spareKept = time.Minute
	// stopGrace: a connection may end its current read before it is cut, so
	// its decrypter can go on elsewhere.
	stopGrace = 300 * time.Millisecond
	bufSize   = 256 << 10
	// A read that took waited came from the cloud. The next one follows at
	// once, so the background stays away frontLinger longer; it goes on at
	// crawl bytes a second and connection meanwhile.
	waited      = 20 * time.Millisecond
	frontLinger = 250 * time.Millisecond
	crawl       = 256 << 10
	// oneAhead is what a single connection holds in memory.
	oneAhead = 2 << 20
)

var bufs = sync.Pool{New: func() any { b := make([]byte, bufSize); return &b }}

// ---------- which download is still wanted ----------

// reads knows the downloads of a drive and the places its open files read.
type reads struct {
	streams int   // connections per file at most
	ahead   int64 // how far the VFS reads ahead of a place

	mu    sync.Mutex
	files map[string]*fileReads

	onChange func(paths ...string) // told what the VFS changed; may be nil

	waiting atomic.Int32 // reads of players under way
	last    atomic.Int64 // when one last had to wait for the cloud (UnixNano)
}

type fileReads struct {
	downloads map[download]struct{}
	handles   map[*placed]struct{}
}

// download is one reading of the VFS from the cloud.
type download interface {
	at() int64
	stop()
}

func (r *reads) changed(paths ...string) {
	if r.onChange != nil {
		r.onChange(paths...)
	}
}

func (r *reads) file(p string) *fileReads {
	f, ok := r.files[p]
	if !ok {
		f = &fileReads{downloads: map[download]struct{}{}, handles: map[*placed]struct{}{}}
		r.files[p] = f
	}
	return f
}

func (r *reads) tidy(p string) {
	if f, ok := r.files[p]; ok && len(f.downloads) == 0 && len(f.handles) == 0 {
		delete(r.files, p)
	}
}

func (r *reads) begin(p string, d download) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.file(p).downloads[d] = struct{}{}
}

func (r *reads) end(p string, d download) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if f, ok := r.files[p]; ok {
		delete(f.downloads, d)
		r.tidy(p)
	}
}

// sweep stops the downloads of the file p that no open file is near to.
func (r *reads) sweep(p string) {
	r.mu.Lock()
	var gone []download
	if f, ok := r.files[p]; ok {
		var places []int64
		for h := range f.handles {
			places = h.wanted(places)
		}
	next:
		for d := range f.downloads {
			at := d.at()
			for _, w := range places {
				if at >= w-nearBy && at <= w+r.ahead+2*nearBy {
					continue next
				}
			}
			gone = append(gone, d)
		}
	}
	r.mu.Unlock()
	for _, d := range gone {
		d.stop()
	}
}

// behind says whether a download of the file p at the place at is only for
// work in the background.
func (r *reads) behind(p string, at int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	f, ok := r.files[p]
	if !ok {
		return false
	}
	found := false
	for h := range f.handles {
		for _, w := range h.wanted(nil) {
			if at < w-nearBy || at > w+r.ahead+2*nearBy {
				continue
			}
			if !h.behind {
				return false
			}
			found = true
		}
	}
	return found
}

// front says whether a player waits for the cloud now.
func (r *reads) front() bool {
	return r.waiting.Load() > 0 || time.Since(time.Unix(0, r.last.Load())) < frontLinger
}

// hold keeps the background from its next n bytes while a player waits (a
// cut took a click on the bar three quarters of a home line, 0.49.1), but
// no longer than they take at crawl: a cloud ends a connection that stands
// still, and a film on a slow line may wait all the time.
func (r *reads) hold(ctx context.Context, n int) {
	for until := time.Now().Add(time.Duration(n) * time.Second / crawl); r.front() && time.Now().Before(until); {
		select {
		case <-time.After(10 * time.Millisecond):
		case <-ctx.Done():
			return
		}
	}
}

// placed is an open file that says where it reads.
type placed struct {
	File
	r      *reads
	p      string
	behind bool // read by work in the background

	mu     sync.Mutex
	off    int64 // the place of Read
	places []place
}

type place struct {
	at   int64
	used time.Time
}

func (r *reads) follow(p string, f File, behind bool) File {
	h := &placed{File: f, r: r, p: p, behind: behind}
	r.mu.Lock()
	r.file(p).handles[h] = struct{}{}
	r.mu.Unlock()
	return h
}

// wanted adds the places the file reads: the last one always (a player
// with a full buffer waits long), the ones before for a moment.
func (h *placed) wanted(to []int64) []int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, w := range h.places {
		if i == len(h.places)-1 || time.Since(w.used) < placeKept {
			to = append(to, w.at)
		}
	}
	return to
}

// reading notes a read at off, before it asks the VFS for the data.
func (h *placed) reading(off int64) {
	now := time.Now()
	h.mu.Lock()
	for i := len(h.places) - 1; i >= 0; i-- {
		if w := h.places[i]; off >= w.at-nearBy && off <= w.at+nearBy {
			h.places = append(append(h.places[:i], h.places[i+1:]...), place{off, now})
			h.mu.Unlock()
			return
		}
	}
	if len(h.places) == maxPlaces {
		h.places = append(h.places[:0], h.places[1:]...)
	}
	h.places = append(h.places, place{off, now})
	h.mu.Unlock()
	h.r.sweep(h.p) // a jump, or a file just opened
}

// asks notes a read of a player until done is called.
func (h *placed) asks() (done func()) {
	if h.behind {
		return func() {}
	}
	began := time.Now()
	h.r.waiting.Add(1)
	return func() {
		if now := time.Now(); now.Sub(began) > waited {
			h.r.last.Store(now.UnixNano())
		}
		h.r.waiting.Add(-1)
	}
}

func (h *placed) Read(b []byte) (int, error) {
	defer h.asks()()
	h.mu.Lock()
	off := h.off
	h.mu.Unlock()
	h.reading(off)
	n, err := h.File.Read(b)
	h.mu.Lock()
	h.off += int64(n)
	h.mu.Unlock()
	return n, err
}

func (h *placed) ReadAt(b []byte, off int64) (int, error) {
	defer h.asks()()
	h.reading(off)
	return h.File.ReadAt(b, off)
}

func (h *placed) Seek(off int64, whence int) (int64, error) {
	n, err := h.File.Seek(off, whence)
	if err == nil {
		h.mu.Lock()
		h.off = n
		h.mu.Unlock()
	}
	return n, err
}

func (h *placed) Close() error {
	err := h.File.Close()
	wait := sweepAfterClose
	h.r.mu.Lock()
	if f, ok := h.r.files[h.p]; ok {
		delete(f.handles, h)
		if len(f.handles) > 0 {
			wait = sweepAfterJump
		}
		h.r.tidy(h.p)
	}
	h.r.mu.Unlock()
	time.AfterFunc(wait, func() { h.r.sweep(h.p) })
	return err
}

// ---------- the cloud as the VFS sees it ----------

// cloud is the vault as its VFS sees it: as it is, but its files are read
// through this layer.
type cloud struct {
	fs.Fs
	r *reads
}

func (c cloud) wrap(entries fs.DirEntries) fs.DirEntries {
	for i, e := range entries {
		if o, ok := e.(fs.Object); ok {
			entries[i] = c.object(o)
		}
	}
	return entries
}

func (c cloud) object(o fs.Object) fs.Object {
	if o == nil {
		return nil
	}
	if _, ok := o.(*cloudObject); ok {
		return o
	}
	return &cloudObject{Object: o, r: c.r}
}

func (c cloud) List(ctx context.Context, dir string) (fs.DirEntries, error) {
	entries, err := c.Fs.List(ctx, dir)
	return c.wrap(entries), err
}

func (c cloud) NewObject(ctx context.Context, remote string) (fs.Object, error) {
	o, err := c.Fs.NewObject(ctx, remote)
	if err != nil {
		return nil, err
	}
	return c.object(o), nil
}

func (c cloud) Put(ctx context.Context, in io.Reader, src fs.ObjectInfo, options ...fs.OpenOption) (fs.Object, error) {
	o, err := c.Fs.Put(ctx, in, src, options...)
	if err != nil {
		return o, err
	}
	c.r.changed(src.Remote())
	return c.object(o), nil
}

// Mkdir and Rmdir, as Remove of a file: the index of the search hears of
// what is changed on the drive letter (index.go).
func (c cloud) Mkdir(ctx context.Context, dir string) error {
	defer c.r.changed(dir)
	return c.Fs.Mkdir(ctx, dir)
}

func (c cloud) Rmdir(ctx context.Context, dir string) error {
	defer c.r.changed(dir)
	return c.Fs.Rmdir(ctx, dir)
}

// Features gives the cloud's features; those that take or give a file
// unpack and pack it (the crypt backend moves only files of its own kind).
func (c cloud) Features() *fs.Features {
	ft := *c.Fs.Features()
	if do := ft.ListP; do != nil {
		ft.ListP = func(ctx context.Context, dir string, callback fs.ListRCallback) error {
			return do(ctx, dir, func(entries fs.DirEntries) error { return callback(c.wrap(entries)) })
		}
	}
	one := func(do func(context.Context, fs.Object, string) (fs.Object, error)) func(context.Context, fs.Object, string) (fs.Object, error) {
		if do == nil {
			return nil
		}
		return func(ctx context.Context, src fs.Object, remote string) (fs.Object, error) {
			from := src.Remote()
			o, err := do(ctx, plainObject(src), remote)
			if err != nil {
				return o, err
			}
			c.r.changed(from, remote)
			return c.object(o), nil
		}
	}
	ft.Move, ft.Copy = one(ft.Move), one(ft.Copy)
	if do := ft.DirMove; do != nil {
		ft.DirMove = func(ctx context.Context, src fs.Fs, from, to string) error {
			defer c.r.changed(from, to)
			return do(ctx, src, from, to)
		}
	}
	return &ft
}

// plainObject is the file as the cloud gave it.
func plainObject(o fs.Object) fs.Object {
	if c, ok := o.(*cloudObject); ok {
		return c.Object
	}
	return o
}

// cloudObject is a file of the cloud; the VFS opens it through this layer.
type cloudObject struct {
	fs.Object
	r *reads

	mu     sync.Mutex
	spares []io.ReadCloser // decrypters without work; each can go on at another place
	coming int             // decrypters of stopped downloads about to come back
	more   chan struct{}   // closed when one came back
	tidy   *time.Timer
}

// UnWrap is the file as the cloud gave it (fs.ObjectUnWrapper).
func (o *cloudObject) UnWrap() fs.Object { return o.Object }

// Update writes the file anew: its decrypters belong to the old content.
func (o *cloudObject) Update(ctx context.Context, in io.Reader, src fs.ObjectInfo, options ...fs.OpenOption) error {
	o.drop()
	err := o.Object.Update(ctx, in, src, options...)
	o.drop()
	o.r.changed(o.Remote())
	return err
}

// Remove deletes the file.
func (o *cloudObject) Remove(ctx context.Context) error {
	defer o.r.changed(o.Remote())
	return o.Object.Remove(ctx)
}

// Open is the VFS's way to the data. Its downloads ask with a HashesOption;
// everything else (Pieces) reads as it always did.
func (o *cloudObject) Open(ctx context.Context, options ...fs.OpenOption) (io.ReadCloser, error) {
	from, limit, vfsDownload := int64(0), int64(-1), false
	for _, opt := range options {
		switch x := opt.(type) {
		case *fs.HashesOption:
			vfsDownload = true
		case *fs.RangeOption:
			from, limit = x.Decode(o.Size())
		}
	}
	size := o.Size()
	if !vfsDownload || size <= 0 || from >= size {
		return o.Object.Open(ctx, options...)
	}
	end := size
	if limit >= 0 {
		end = min(end, from+limit)
	}
	ctx, cancel := context.WithCancel(ctx)
	c := &cloudReader{ctx: ctx, cancel: cancel, o: o, pos: from, end: end, next: from, segment: segmentSize}
	c.changed = sync.NewCond(&c.mu)
	o.r.begin(o.Remote(), c)
	if o.r.streams <= 1 {
		c.segment = end - from // one connection for all of it
	}
	return c, nil
}

// take gives a reader of the file from..from+n: a decrypter without work
// goes there (one request), else the file is opened (two).
func (o *cloudObject) take(ctx context.Context, from, n int64) (io.ReadCloser, error) {
	o.mu.Lock()
	if len(o.spares) == 0 && o.coming > 0 {
		// After a jump the decrypters come back within milliseconds; opening
		// anew costs a whole request more.
		if o.more == nil {
			o.more = make(chan struct{})
		}
		more := o.more
		o.mu.Unlock()
		select {
		case <-more:
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		o.mu.Lock()
	}
	var rc io.ReadCloser
	if k := len(o.spares); k > 0 {
		rc = o.spares[k-1]
		o.spares = o.spares[:k-1]
	}
	o.mu.Unlock()
	if rc != nil {
		if at, err := rc.(fs.RangeSeeker).RangeSeek(ctx, from, io.SeekStart, n); err == nil && at == from {
			return rc, nil
		}
		_ = rc.Close() // ignore: read only
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return o.Object.Open(ctx, &fs.RangeOption{Start: from, End: from + n - 1})
}

// give takes back a reader that did its work or was stopped between two
// reads.
func (o *cloudObject) give(rc io.ReadCloser) {
	if _, ok := rc.(fs.RangeSeeker); !ok {
		_ = rc.Close() // ignore: read only
		return
	}
	o.mu.Lock()
	if len(o.spares) >= max(1, o.r.streams) {
		o.mu.Unlock()
		_ = rc.Close() // ignore: read only
		return
	}
	o.spares = append(o.spares, rc)
	if o.more != nil {
		close(o.more)
		o.more = nil
	}
	if o.tidy != nil {
		o.tidy.Stop()
	}
	o.tidy = time.AfterFunc(spareKept, o.drop)
	o.mu.Unlock()
}

func (o *cloudObject) expect(n int) {
	o.mu.Lock()
	o.coming += n
	o.mu.Unlock()
}

func (o *cloudObject) drop() {
	o.mu.Lock()
	old := o.spares
	o.spares = nil
	o.mu.Unlock()
	for _, rc := range old {
		_ = rc.Close() // ignore: read only
	}
}

// ---------- one download ----------

// segment is a part of the file one connection loads.
type segment struct {
	size   int64
	loaded int64
	read   int64
	bufs   []*[]byte // the loaded data not read yet; every buffer but the last is full
	err    error
}

// cloudReader reads a file from a place on, for the VFS. It begins with one
// connection; while data comes in, up to reads.streams load the segments
// after it side by side.
type cloudReader struct {
	ctx    context.Context
	cancel context.CancelFunc
	o      *cloudObject

	mu       sync.Mutex
	changed  *sync.Cond
	pos, end int64
	next     int64 // where the next segment begins
	segment  int64
	got      int64
	segs     []*segment // the first one is read now
	working  int
	stopped  bool
}

func (c *cloudReader) at() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pos
}

// Read gives the data in order.
func (c *cloudReader) Read(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for {
		if c.stopped {
			return 0, asyncreader.ErrorStreamAbandoned
		}
		if c.pos >= c.end {
			return 0, io.EOF
		}
		c.more()
		s := c.segs[0]
		if s.read < s.loaded {
			n := 0
			for n < len(b) && s.read < s.loaded {
				buf := *s.bufs[0]
				at := s.read % bufSize
				have := min(bufSize-at, s.loaded-s.read)
				m := copy(b[n:], buf[at:at+have])
				n += m
				s.read += int64(m)
				if s.read%bufSize == 0 || s.read == s.size {
					bufs.Put(s.bufs[0])
					s.bufs = s.bufs[1:]
				}
			}
			c.pos += int64(n)
			c.got += int64(n)
			if s.read == s.size {
				c.segs = c.segs[1:]
			}
			c.changed.Broadcast() // a single connection may wait for room
			return n, nil
		}
		if s.err != nil {
			if c.ctx.Err() != nil {
				return 0, asyncreader.ErrorStreamAbandoned // the VFS closes the file
			}
			return 0, s.err
		}
		c.changed.Wait()
	}
}

// more starts the connections there should be now; with c.mu held.
func (c *cloudReader) more() {
	want := int64(1)
	if c.o.r.streams > 1 {
		want = min(1+c.got/rampStep, int64(c.o.r.streams))
	}
	for int64(len(c.segs)) < want && c.next < c.end {
		s := &segment{size: min(c.segment, c.end-c.next)}
		from := c.next
		c.next += s.size
		c.segs = append(c.segs, s)
		c.working++
		go c.load(s, from)
	}
}

// load fills one segment.
func (c *cloudReader) load(s *segment, from int64) {
	began := time.Now()
	c.giveWay(from)
	rc, err := c.o.take(c.ctx, from, s.size)
	for err == nil {
		c.giveWay(from + s.loaded) // only this goroutine writes loaded
		c.mu.Lock()
		// One connection for all: the VFS keeps what it wants to have ahead.
		for !c.stopped && s.size > 2*segmentSize && s.loaded-s.read >= oneAhead {
			c.changed.Wait()
		}
		stopped := c.stopped
		at := s.loaded
		if !stopped && at%bufSize == 0 {
			s.bufs = append(s.bufs, bufs.Get().(*[]byte))
		}
		var buf []byte
		if !stopped {
			buf = (*s.bufs[len(s.bufs)-1])[at%bufSize:]
		}
		c.mu.Unlock()
		if stopped {
			break
		}
		if left := s.size - at; int64(len(buf)) > left {
			buf = buf[:left]
		}
		var n int
		n, err = rc.Read(buf)
		c.mu.Lock()
		s.loaded += int64(n)
		full := s.loaded == s.size
		c.changed.Broadcast()
		c.mu.Unlock()
		if full {
			err = nil
			break
		}
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF // shorter than the cloud said
		}
	}
	if rc != nil {
		if err == nil {
			c.o.give(rc)
		} else {
			_ = rc.Close() // ignore: read only
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s.err = err
	if err == nil && !c.stopped && s.size == c.segment && c.segment == segmentSize && time.Since(began) < time.Second {
		c.segment = 2 * segmentSize // a fast line: fewer requests
	}
	c.working--
	if c.stopped {
		c.o.expect(-1)
		if c.working == 0 {
			c.cancel()
		}
	}
	c.changed.Broadcast()
}

// giveWay lets a player that waits go first, if this download is only for
// the background.
func (c *cloudReader) giveWay(at int64) {
	if r := c.o.r; r.front() && r.behind(c.o.Remote(), at) {
		r.hold(c.ctx, bufSize)
	}
}

// stop ends the download: nobody waits for it any more.
func (c *cloudReader) stop() {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	c.stopped = true
	c.o.expect(c.working)
	if c.working == 0 {
		c.cancel()
	} else {
		time.AfterFunc(stopGrace, c.cancel)
	}
	c.changed.Broadcast()
	c.mu.Unlock()
	c.o.r.end(c.o.Remote(), c)
}

// Close ends the download.
func (c *cloudReader) Close() error {
	c.stop()
	return nil
}
