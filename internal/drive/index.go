// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/gob"
	"errors"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/walk"
)

// The index of the search (0.54, the user's wish: as fast as "Everything"):
// name, size and date of everything in the vault, in memory, and sealed on
// the disk for the next start. A search only looks in here.
//
// How it stays true:
//   - A change through the program or the drive letter marks its folder
//     (mark); marked folders are listed again before the next answer.
//   - A report of the cloud does not say where (notify.go): the whole vault
//     is read again beside the next search, in one listing where the cloud
//     can. The answer comes at once from what is known and says "updating";
//     the page asks again.
//   - Without reports the same happens when the last read is some time ago.
//
// Nothing is read before somebody searches.
const (
	indexMax      = 1000000 // entries; more are left out, and said
	indexMarks    = 100     // marked folders; more: the whole vault is read
	indexFirst    = 1500 * time.Millisecond
	indexSettle   = 3 * time.Second // what an answer waits for marked folders
	indexReported = 12 * time.Hour  // how old it may get: the cloud reports changes
	indexSilent   = 10 * time.Minute
	indexHere     = 15 * time.Second // a folder of this computer is read quickly
	indexSaves    = 10 * time.Minute
	indexFormat   = 2 // 2: dates to the nanosecond (0.63), so a hit is told apart as its row is
)

// indexGap is the least time between two reads of the whole vault.
var indexGap = 30 * time.Second

// indexed is one entry; fold is its name as the search compares it.
type indexed struct {
	name, fold string
	dir        bool
	size       int64
	modified   int64 // Unix nanoseconds; 0: not known
}

func (x indexed) entry(dir string) Entry {
	e := Entry{Name: x.name, Path: path.Join(dir, x.name), Dir: x.dir, Size: x.size, Kind: "folder"}
	if x.modified != 0 {
		e.Modified = time.Unix(0, x.modified)
	}
	if !x.dir {
		e.Kind = KindOf(x.name)
	}
	return e
}

func toIndexed(name string, dir bool, size int64, modified time.Time) indexed {
	x := indexed{name: name, fold: fold(name), dir: dir}
	if !dir {
		x.size = size
	}
	if y := modified.Year(); y > 1678 && y < 2262 { // what nanoseconds can say
		x.modified = modified.UnixNano()
	}
	return x
}

// IndexStore keeps the index over a restart; what it gets is not sealed yet.
type IndexStore struct {
	Load func() ([]byte, error)
	Save func([]byte) error
}

type index struct {
	d      *Drive
	ctx    context.Context
	cancel context.CancelFunc
	store  IndexStore
	loaded sync.Once
	relist sync.Mutex // one at a time

	mu      sync.RWMutex
	dirs    map[string][]indexed // what is in each folder; an empty one has none
	count   int
	at      time.Time // the last whole read; zero: never, dirs is not whole
	saved   time.Time
	marked  map[string]bool // folders to list again
	stale   bool            // something changed somewhere
	during  map[string]bool // marked while a read was running
	reading chan struct{}   // closed at its end; nil: none
	partial bool            // more than indexMax
	err     error           // of the last read
}

func newIndex(ctx context.Context, d *Drive) *index {
	ctx, cancel := context.WithCancel(ctx)
	return &index{d: d, ctx: ctx, cancel: cancel, dirs: map[string][]indexed{}, marked: map[string]bool{}}
}

// KeepIndex hands the drive the place its index is kept in.
func (d *Drive) KeepIndex(s IndexStore) { d.index.store = s }

// mark notes that p changed: it came, went or has another content.
func (ix *index) mark(paths ...string) {
	if of := ix.d.disk.Load(); of != nil {
		of.touch(paths)
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if len(ix.dirs) == 0 && ix.reading == nil {
		return // nothing known yet
	}
	for _, p := range paths {
		add := func(dir string) {
			for dir != "" && ix.dirs[dir] == nil { // not known: the folder it is in
				dir = parentOf(dir)
			}
			ix.marked[dir] = true
			if ix.during != nil {
				ix.during[dir] = true
			}
		}
		add(parentOf(p))
		if ix.dirs[p] != nil {
			add(p)
		}
	}
	if len(ix.marked) > indexMarks {
		ix.stale = true
	}
}

// changed notes that something changed, nobody knows where.
func (ix *index) changed() {
	ix.mu.Lock()
	ix.stale = true
	ix.mu.Unlock()
}

// left reports whether the entry p is not in the index: what is no file of
// the user.
func (ix *index) left(p string) bool {
	top, _, _ := strings.Cut(p, "/")
	return ix.d.hidden("", top) || ix.d.hidden(parentOf(p), path.Base(p))
}

// tree lists everything below dir and hands it to add in pieces.
func (ix *index) tree(ctx context.Context, dir string, add func(dir string, x indexed) bool) error {
	f := ix.d.Fs()
	slow := f.Features().SlowModTime // a date would cost a request for each file
	enough := errors.New("enough")
	var one sync.Mutex
	err := walk.ListR(ctx, f, dir, true, -1, walk.ListAll, func(entries fs.DirEntries) error {
		if n, ok := f.(noTrash); ok {
			entries = n.half.visible(entries)
		}
		one.Lock()
		defer one.Unlock()
		for _, e := range entries {
			p := e.Remote()
			if p == dir || ix.left(p) {
				continue
			}
			_, folder := e.(fs.Directory)
			var modified time.Time
			if !slow || folder {
				modified = e.ModTime(ctx)
			}
			if !add(parentOf(p), toIndexed(path.Base(p), folder, e.Size(), modified)) {
				return enough
			}
		}
		return nil
	})
	if errors.Is(err, enough) {
		return nil
	}
	return err
}

// put adds x to dirs.
func put(dirs map[string][]indexed, dir string, x indexed) {
	dirs[dir] = append(dirs[dir], x)
	if p := path.Join(dir, x.name); x.dir && dirs[p] == nil {
		dirs[p] = []indexed{}
	}
}

// read begins to read the whole vault, unless that is running already, and
// gives the channel that is closed at its end.
func (ix *index) read() <-chan struct{} {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if ix.reading != nil {
		return ix.reading
	}
	done := make(chan struct{})
	ix.reading, ix.during, ix.stale = done, map[string]bool{}, false
	first := ix.at.IsZero()
	if first {
		ix.dirs, ix.count = map[string][]indexed{"": {}}, 0
	}
	go func() {
		defer close(done)
		dirs, count, partial := map[string][]indexed{"": {}}, 0, false
		err := ix.tree(ix.ctx, "", func(dir string, x indexed) bool {
			if first { // the search finds in it from the first moment on
				ix.mu.Lock()
				put(ix.dirs, dir, x)
				ix.count++
				ix.mu.Unlock()
			} else {
				put(dirs, dir, x)
			}
			count++
			partial = count >= indexMax
			return !partial
		})
		waiting := ix.d.waitingDirs() // what the cloud does not have yet
		ix.mu.Lock()
		defer ix.mu.Unlock()
		during := ix.during
		ix.reading, ix.during, ix.err = nil, nil, err
		if err != nil {
			ix.stale = true
			return
		}
		if !first {
			ix.dirs, ix.count = dirs, count
		}
		ix.at, ix.partial, ix.marked = time.Now(), partial, during
		for _, dir := range waiting {
			if ix.dirs[dir] != nil {
				ix.marked[dir] = true
			}
		}
		if time.Since(ix.saved) > indexSaves {
			ix.saved = time.Now()
			go ix.save()
		}
	}()
	return done
}

// settle lists the marked folders again.
func (ix *index) settle(ctx context.Context) {
	ix.relist.Lock()
	defer ix.relist.Unlock()
	for ctx.Err() == nil {
		ix.mu.Lock()
		dir, found := "", false
		for dir = range ix.marked {
			found = true
			break
		}
		delete(ix.marked, dir)
		ix.mu.Unlock()
		if !found {
			return
		}
		if !ix.again(ctx, dir) {
			ix.mark(path.Join(dir, "?")) // next time
			return
		}
	}
}

// again lists dir again; false: it could not be read now.
func (ix *index) again(ctx context.Context, dir string) bool {
	entries, err := ix.d.List(dir) // with what waits for its upload
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) || dir == "" {
			return false
		}
		ix.mu.Lock()
		ix.drop(dir)
		ix.mu.Unlock()
		return true // the folder above is marked too
	}
	now, fresh := make([]indexed, 0, len(entries)), []string{}
	folders := map[string]bool{}
	ix.mu.Lock()
	for _, e := range entries {
		now = append(now, toIndexed(e.Name, e.Dir, e.Size, e.Modified))
		if e.Dir {
			folders[e.Path] = true
			if ix.dirs[e.Path] == nil {
				fresh = append(fresh, e.Path)
			}
		}
	}
	for _, x := range ix.dirs[dir] {
		if p := path.Join(dir, x.name); x.dir && !folders[p] {
			ix.drop(p)
		}
	}
	ix.count += len(now) - len(ix.dirs[dir])
	ix.dirs[dir] = now
	for _, p := range fresh {
		ix.dirs[p] = []indexed{}
	}
	ix.mu.Unlock()
	for _, p := range fresh { // a folder that is new, with all in it
		part, n := map[string][]indexed{p: {}}, 0
		if err := ix.tree(ctx, p, func(dir string, x indexed) bool { put(part, dir, x); n++; return n < indexMax }); err != nil {
			ix.changed()
			continue
		}
		ix.mu.Lock()
		for dir, list := range part {
			ix.count += len(list) - len(ix.dirs[dir])
			ix.dirs[dir] = list
		}
		ix.mu.Unlock()
	}
	return true
}

// drop forgets the folder dir with all in it; ix.mu is held.
func (ix *index) drop(dir string) {
	for _, x := range ix.dirs[dir] {
		if x.dir {
			ix.drop(path.Join(dir, x.name))
		}
	}
	ix.count -= len(ix.dirs[dir])
	delete(ix.dirs, dir)
	delete(ix.marked, dir)
}

// ready makes the index as good as it gets in a moment and reports whether
// it is still being updated. An error: nothing could be read.
func (ix *index) ready(ctx context.Context) (updating bool, err error) {
	ix.loaded.Do(ix.load)
	ix.mu.RLock()
	never, age, stale := ix.at.IsZero(), time.Since(ix.at), ix.stale
	ix.mu.RUnlock()
	old := indexSilent
	switch {
	case ix.d.reads == nil:
		old = indexHere
	case ix.d.Reports():
		old = indexReported
	}
	if never || age > old || (stale && age >= indexGap) {
		done := ix.read()
		if never {
			select {
			case <-done:
			case <-time.After(indexFirst):
			case <-ctx.Done():
			}
		}
	}
	settle, cancel := context.WithTimeout(ctx, indexSettle)
	defer cancel()
	settled := make(chan struct{})
	go func() {
		defer close(settled)
		ix.settle(ix.ctx)
	}()
	select {
	case <-settled:
	case <-settle.Done(): // it goes on, the page asks again
		updating = true
	}
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	if ix.at.IsZero() && ix.reading == nil && ix.err != nil {
		return false, ix.err
	}
	return updating || ix.reading != nil, nil
}

// knows reports whether dir is a folder in the index.
func (ix *index) knows(dir string) bool {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return ix.dirs[dir] != nil
}

// each hands over every folder from dir on down (only dir itself without
// deep) with what is in it. empty says of an entry whether it is an empty
// folder.
func (ix *index) each(dir string, deep bool, fn func(dir string, list []indexed, empty func(x indexed) bool)) {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	queue := []string{dir}
	for len(queue) > 0 {
		dir := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		fn(dir, ix.dirs[dir], func(x indexed) bool {
			if !x.dir {
				return false
			}
			p := path.Join(dir, x.name)
			return len(ix.dirs[p]) == 0 && ix.dirs[p] != nil && !ix.marked[p] && !ix.at.IsZero()
		})
		for _, x := range ix.dirs[dir] {
			if x.dir && deep {
				queue = append(queue, path.Join(dir, x.name))
			}
		}
	}
}

// ---------- on the disk ----------

type savedIndex struct {
	Format int
	At     time.Time
	Dirs   map[string][]savedEntry
}

type savedEntry struct {
	N string
	D bool
	S int64
	M int64
}

func (ix *index) save() {
	if ix.store.Save == nil {
		return
	}
	ix.mu.RLock()
	out := savedIndex{Format: indexFormat, At: ix.at, Dirs: make(map[string][]savedEntry, len(ix.dirs))}
	for dir, list := range ix.dirs {
		s := make([]savedEntry, len(list))
		for i, x := range list {
			s[i] = savedEntry{x.name, x.dir, x.size, x.modified}
		}
		out.Dirs[dir] = s
	}
	ix.mu.RUnlock()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if gob.NewEncoder(z).Encode(out) != nil || z.Close() != nil || ix.ctx.Err() != nil {
		return
	}
	if err := ix.store.Save(b.Bytes()); err != nil {
		fs.Logf(nil, "the index of the search could not be kept: %v", err)
	}
}

// load takes the index of the last run. Something may have changed since, so
// the vault is read again beside the first search.
func (ix *index) load() {
	if ix.store.Load == nil {
		return
	}
	data, err := ix.store.Load()
	if err != nil {
		return // none yet
	}
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return
	}
	var in savedIndex
	if gob.NewDecoder(z).Decode(&in) != nil || in.Format != indexFormat || in.Dirs == nil || in.At.IsZero() {
		return
	}
	dirs, count := make(map[string][]indexed, len(in.Dirs)), 0
	for dir, list := range in.Dirs {
		s := make([]indexed, len(list))
		for i, x := range list {
			s[i] = indexed{name: x.N, fold: fold(x.N), dir: x.D, size: x.S, modified: x.M}
		}
		dirs[dir] = s
		count += len(s)
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if ix.at.IsZero() && ix.reading == nil {
		ix.dirs, ix.count, ix.stale = dirs, count, true
		ix.at = time.Now().Add(-indexGap - time.Second) // stale, and not too young to be read again
	}
}
