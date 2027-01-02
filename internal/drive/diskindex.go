// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/lib/encoder"

	"github.com/burnersen/CryptCentral/internal/disks"
	"github.com/burnersen/CryptCentral/internal/watchdir"
)

// The index of a whole disk (0.69, the user's wish: to search the whole
// computer as fast as "Everything"): name, size and date of everything on
// it. The one of a vault (index.go) keeps every entry as an object of its
// own; a disk has a million of them, so here every folder is one piece: its
// names in one text, their folded forms in another one, and 24 bytes for the
// rest of each entry. A word is looked for in the whole text of a folder.
//
// How it stays true:
//   - Where the system reports changes (Windows, package watchdir) the folder
//     of each is marked and listed again before the next answer.
//   - Elsewhere a folder says by its own date that something came or went;
//     all are asked before an answer (glance), a moment for a whole disk.
//   - After a start, after too many reports, when somebody asks for it and
//     now and then, every folder is listed again beside everything else and
//     only what differs is taken (pass). One searches in what is known
//     meanwhile. Nobody waiting: it takes its time, and nearly stops while a
//     film plays.
//
// On Windows a disk can be mounted at a folder of another one (C:\Disk3). It
// belongs to that folder (0.70, the user keeps his disks so), each once,
// for they can lead in circles; and since a disk reports only its own
// changes, each is watched by itself (watchMount).
//
// Never in it: what the Guard keeps away, links, folders vaults lie in (only
// unreadable names). Folders left out (Leave) are in it themselves, but not
// what is in them.
const (
	diskIndexMax    = 5000000
	diskSettle      = 400 * time.Millisecond // what an answer waits for the marked folders
	diskGlanceGap   = 2 * time.Second
	diskGlanceCalm  = 3 * time.Second
	diskUnreported  = 10 * time.Minute // how old the last pass may get, for a search
	diskUnplugged   = time.Minute      // ... of a stick on Windows: its folders have no date of their own
	diskReported    = 24 * time.Hour
	diskStaleGap    = time.Minute // between two passes after lost reports
	diskSettleAlone = 5 * time.Minute
	diskSaves       = 30 * time.Minute
	diskMarks       = 20000
	diskIndexFormat = 1
	diskWorkers     = 4
)

// DiskIndexOptions is what an index needs to know from outside.
type DiskIndexOptions struct {
	// Leave are full paths of folders that are not looked into.
	Leave func() []string
	// Never are full paths of folders that are not even counted (disksizes.go).
	Never func() []string
	// Watch: ask the system to report changes. Not for what is unplugged:
	// Windows would say the stick is in use.
	Watch bool
	// Slow: also the disks mounted at a folder that are none of this computer.
	Slow bool
	// Mounted is disks.Mounted, but for tests.
	Mounted func(full string) (disks.Place, bool)
	// Busy reports whether something plays now.
	Busy func() bool
	// Mark tells this disk from another one at the same letter.
	Mark  string
	Store IndexStore
}

// DiskIndexState is what the page shows about an index.
type DiskIndexState struct {
	Files   int       // entries
	Checked time.Time // the end of the last pass; zero: none yet
	Reading bool
	Live    bool // the system reports changes
	LeftOut bool // some folders are left out
}

type item struct {
	what       uint64 // size << 16 | kind << 8 | marks
	modified   int64  // Unix nanoseconds; 0: not known
	name, fold uint32 // where they end in the texts of the folder
}

const (
	itemDir = 1 << iota
	itemHidden
)

func (i item) dir() bool    { return i.what&itemDir != 0 }
func (i item) hidden() bool { return i.what&itemHidden != 0 }
func (i item) size() int64  { return int64(i.what >> 16) }
func (i item) kind() string { return kindNames[i.what>>8&0xff] }

// kindNames are the kinds of KindOf by number.
var kindNames = []string{"file", "video", "audio", "image", "text", "subtitle", "pdf"}

type node struct {
	up     *node
	name   string
	names  string // one after the other
	folds  string // the folded ones, each with a line break behind it
	items  []item
	subs   []*node // in the order of the folders in items
	bytes  int64   // what the files in it take, without the folders below
	stamp  int64   // the date of the folder when it was listed
	seq    uint64  // the listing it is from: an older one never takes its place
	hidden bool
	letter bool // a disk mounted here that has a letter of its own, too
	left   bool // not looked into
	read   bool
	gone   bool
}

// DiskIndex is the index of one disk.
type DiskIndex struct {
	d       *Drive
	opt     DiskIndexOptions
	root    string
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	wake    chan struct{}
	hurry   atomic.Bool // somebody waits
	settles sync.Mutex  // one at a time

	mu       sync.RWMutex
	top      *node
	count    int
	seq      uint64
	marked   map[*node]bool // true: with all below it
	stale    bool
	asked    bool      // a pass is wanted
	reading  bool      // a pass runs
	whole    bool      // everything was listed once, in this run or before
	checked  time.Time // the end of the last pass
	began    time.Time // the begin of it
	glanced  time.Time
	settled  time.Time
	saved    time.Time
	changed  bool // since it was saved
	live     bool
	partial  bool
	leftSome bool
	closed   bool
	mounts   map[string]*mount // the disks mounted at folders, by full path

	weights weights // after mu, never before it
}

type mount struct {
	disks.Place
	live   bool // its changes are reported
	asked  time.Time
	cancel context.CancelFunc
}

// NewDiskIndex makes the index of a disk of "This computer" and begins.
func NewDiskIndex(ctx context.Context, d *Drive, opt DiskIndexOptions) *DiskIndex {
	if opt.Leave == nil {
		opt.Leave = func() []string { return nil }
	}
	if opt.Never == nil {
		opt.Never = func() []string { return nil }
	}
	if opt.Busy == nil {
		opt.Busy = func() bool { return false }
	}
	if opt.Mounted == nil {
		opt.Mounted = disks.Mounted
	}
	ctx, cancel := context.WithCancel(ctx)
	ix := &DiskIndex{mounts: map[string]*mount{}, d: d, opt: opt, root: real(d.plain), ctx: ctx, cancel: cancel,
		wake: make(chan struct{}, 1), top: &node{}, marked: map[*node]bool{}, asked: true}
	ix.weights.m = map[string]*weight{}
	ix.wg.Add(1)
	go ix.run()
	return ix
}

// KeepDiskIndex gives the drive of a disk its index; nil ends the one it has.
func (d *Drive) KeepDiskIndex(ix *DiskIndex) {
	if old := d.disk.Swap(ix); old != nil && old != ix {
		old.close()
	}
}

func (ix *DiskIndex) close() {
	ix.cancel()
	ix.mu.Lock()
	ix.closed = true // nothing new begins
	ix.mu.Unlock()
	ix.wg.Wait()
}

// DiskIndex is the index of a disk; nil: none.
func (d *Drive) DiskIndex() *DiskIndex { return d.disk.Load() }

// State says how far the index is.
func (ix *DiskIndex) State() DiskIndexState {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return DiskIndexState{Files: ix.count, Checked: ix.checked, Reading: ix.reading || ix.asked, Live: ix.live, LeftOut: ix.leftSome}
}

// Hurry says that somebody is about to search: what is being read goes on at
// full speed.
func (ix *DiskIndex) Hurry() {
	ix.mu.RLock()
	busy := ix.reading || ix.asked
	ix.mu.RUnlock()
	if busy {
		ix.hurry.Store(true)
	}
	ix.poke()
}

// Check compares the whole disk with the index, now.
func (ix *DiskIndex) Check() {
	ix.mu.Lock()
	ix.asked = true
	ix.mu.Unlock()
	ix.Hurry()
}

func (ix *DiskIndex) poke() {
	select {
	case ix.wake <- struct{}{}:
	default:
	}
}

func (ix *DiskIndex) run() {
	defer ix.wg.Done()
	var w *watchdir.Watcher
	if ix.opt.Watch {
		var err error
		if w, err = watchdir.Open(ix.root); err != nil && !errors.Is(err, watchdir.ErrNone) {
			rfs.Logf(nil, "the changes of %s are not reported: %v", ix.root, err)
		}
	}
	// Before anything is read: a change in between is reported.
	if w != nil && ix.ctx.Err() == nil {
		ix.live = true
		ix.wg.Add(1)
		go func() {
			defer ix.wg.Done()
			err := w.Run(ix.ctx, ix.report)
			ix.mu.Lock()
			ix.live, ix.stale = false, true
			ix.mu.Unlock()
			if ix.ctx.Err() == nil {
				rfs.Logf(nil, "the changes of %s are no longer reported: %v", ix.root, err)
			}
		}()
	}
	ix.load()
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		ix.mu.RLock()
		age := time.Since(ix.checked)
		pass := ix.asked || (ix.stale && age > diskStaleGap) || (ix.live && age > diskReported)
		alone := len(ix.marked) > 0 && time.Since(ix.settled) > diskSettleAlone
		save := ix.changed && ix.whole && time.Since(ix.saved) > diskSaves
		ix.mu.RUnlock()
		if pass {
			ix.pass()
			continue
		}
		if alone {
			ix.settle()
		}
		if save {
			ix.save()
		}
		select {
		case <-ix.ctx.Done():
			return
		case <-ix.wake:
		case <-tick.C:
		}
	}
}

// ---------- reading the disk ----------

// places are the folders something is special about, by the folder they lie
// in: away (not even shown) or left (not looked into).
type diskPlaces map[string]map[string]bool // folder -> name -> left

func samePath(p string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}

func (ix *DiskIndex) places() diskPlaces {
	g, out := ix.d.guard.places(), diskPlaces{}
	add := func(list []string, left bool) {
		for _, p := range list {
			dir := samePath(filepath.Dir(p))
			if out[dir] == nil {
				out[dir] = map[string]bool{}
			}
			if name := samePath(filepath.Base(p)); left || !out[dir][name] {
				out[dir][name] = left
			}
		}
	}
	add(g.keep, true)
	add(g.system, true)
	add(ix.opt.Leave(), true)
	add(g.mounts, false)
	add(g.closed, false)
	return out
}

// listing is a folder as it is on the disk now.
type listing struct {
	node
	dirs []string // the names of the folders in it
	left map[string]bool
	hide map[string]bool
}

// look lists the folder at full.
func (ix *DiskIndex) look(full string, places diskPlaces) (*listing, error) {
	l := &listing{left: map[string]bool{}, hide: map[string]bool{}}
	// The date first: what comes while it is listed makes it look old later.
	if st, err := os.Lstat(full); err == nil {
		l.stamp = nanos(st.ModTime())
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		return nil, err
	}
	special := places[samePath(full)]
	top := full == ix.root || ix.mountAt(full) != nil
	var names, folds strings.Builder
	l.items = make([]item, 0, len(entries))
	for _, e := range entries {
		name, mode := e.Name(), e.Type()
		left, known := special[samePath(name)]
		if (known && !left) || (top && systemFolder(name)) {
			continue
		}
		mounted := false
		if elsewhere(mode) {
			var reached bool
			if mounted, reached = ix.mounted(filepath.Join(full, name)); mounted {
				left = left || !reached
			} else if isLink(filepath.Join(full, name), mode) {
				continue
			}
			// Kept by a cloud's program for later: a file as any other.
		} else if !e.IsDir() && !mode.IsRegular() {
			continue
		}
		std := encoder.OS.ToStandardName(name)
		var it item
		if left { // it may hang, as a network drive that is gone
			it.what = itemDir
		} else {
			info, err := e.Info()
			if err != nil {
				continue // gone meanwhile
			}
			it.modified = nanos(info.ModTime())
			if e.IsDir() || mounted {
				it.what = itemDir
			} else {
				it.what = uint64(min(max(info.Size(), 0), 1<<48-1))<<16 | uint64(kindNumber(std))<<8
			}
		}
		if markedHidden(e) || clutter(std) {
			it.what |= itemHidden
		}
		if it.dir() {
			l.dirs = append(l.dirs, std)
			l.left[std] = left
			l.hide[std] = it.hidden()
		}
		names.WriteString(std)
		folds.WriteString(fold(std))
		folds.WriteByte('\n')
		if folds.Len() > math.MaxUint32/2 {
			break // never: a folder with names of 2 GB
		}
		it.name, it.fold = uint32(names.Len()), uint32(folds.Len()-1)
		l.items = append(l.items, it)
	}
	l.names, l.folds = strings.Clone(names.String()), strings.Clone(folds.String())
	return l, nil
}

// mounted says whether a disk is mounted at the folder full, and whether to
// look into it: each disk once, and only those of this computer.
func (ix *DiskIndex) mounted(full string) (is, reached bool) {
	p, is := ix.opt.Mounted(full)
	if !is {
		return false, false
	}
	if p.Slow && !ix.opt.Slow {
		return true, false
	}
	if own, ok := ix.opt.Mounted(ix.root); ok && own.Root == p.Root {
		return true, false
	}
	ix.mu.Lock()
	var other string
	for at, m := range ix.mounts {
		if m.Root == p.Root && at != full {
			other = at
		}
	}
	ix.mu.Unlock()
	if other != "" {
		if o, ok := ix.opt.Mounted(other); ok && o.Root == p.Root {
			return true, false
		}
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if other != "" {
		ix.unmount(other)
	}
	if m := ix.mounts[full]; m != nil && m.Root != p.Root { // another disk in its place
		ix.unmount(full)
	}
	if m := ix.mounts[full]; m != nil {
		m.Place = p
		return true, true
	}
	for _, m := range ix.mounts { // another worker was faster
		if m.Root == p.Root {
			return true, false
		}
	}
	ix.mounts[full] = &mount{Place: p}
	return true, true
}

// unmount forgets the disk mounted at full; ix.mu is held.
func (ix *DiskIndex) unmount(full string) {
	if m := ix.mounts[full]; m != nil && m.cancel != nil {
		m.cancel()
	}
	delete(ix.mounts, full)
}

func (ix *DiskIndex) mountAt(full string) *mount {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return ix.mounts[full]
}

// watchMount asks for the changes of the disk mounted at full, before it is
// read.
func (ix *DiskIndex) watchMount(n *node, full string) {
	m := ix.mountAt(full)
	if m == nil {
		return
	}
	ix.mu.Lock()
	n.letter = m.Name != ""
	m.asked = time.Now()
	wanted := ix.opt.Watch && !m.Unplugs && !m.Slow && m.cancel == nil && !ix.closed
	if !wanted {
		ix.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(ix.ctx)
	m.cancel = cancel
	ix.wg.Add(1)
	ix.mu.Unlock()
	w, err := watchdir.Open(full)
	if err != nil {
		cancel()
		ix.wg.Done()
		if !errors.Is(err, watchdir.ErrNone) {
			rfs.Logf(nil, "the changes of %s are not reported: %v", full, err)
		}
		return // looked through anew now and then, as a stick
	}
	ix.mu.Lock()
	m.live = true
	ix.mu.Unlock()
	rel, _ := filepath.Rel(ix.root, full) // ignore: it lies below it
	go func() {
		defer ix.wg.Done()
		defer cancel()
		_ = w.Run(ctx, func(changes []watchdir.Change, lost bool) { // ignore: what follows is the same for each end
			for i := range changes {
				changes[i].Path = filepath.Join(rel, changes[i].Path)
			}
			ix.report(changes, false)
			if lost {
				ix.again(full)
			}
		})
		ix.mu.Lock()
		if m.live, m.cancel = false, nil; ix.mounts[full] == m {
			m.asked = time.Time{}
		}
		ix.mu.Unlock()
	}()
}

// again marks everything on the disk mounted at full.
func (ix *DiskIndex) again(full string) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.markMount(full)
}

func (ix *DiskIndex) markMount(full string) {
	rel, _ := filepath.Rel(ix.root, full) // ignore: it lies below it
	if n, ok := ix.at(encoder.OS.ToStandardPath(filepath.ToSlash(rel))); ok && !n.left {
		ix.marked[n] = true
	}
}

func nanos(t time.Time) int64 {
	if y := t.Year(); y > 1678 && y < 2262 {
		return t.UnixNano()
	}
	return 0
}

func kindNumber(name string) int { return max(0, slices.Index(kindNames, KindOf(name))) }

// take puts the listing into the folder n and returns the folders in it that
// are new; ix.mu is held.
func (ix *DiskIndex) take(n *node, l *listing, seq uint64) (fresh []*node) {
	if n.gone || n.seq > seq {
		return nil
	}
	n.seq = seq
	if n.stamp != l.stamp {
		n.stamp, ix.changed = l.stamp, true
	}
	if n.read && n.names == l.names && slices.Equal(n.items, l.items) {
		return nil // the usual case: nothing of the new one is kept
	}
	ix.changed = true
	old := make(map[string]*node, len(n.subs))
	for _, s := range n.subs {
		old[s.name] = s
	}
	subs := make([]*node, 0, len(l.dirs))
	for _, name := range l.dirs {
		s := old[name]
		if s != nil && s.left != l.left[name] {
			s = nil // an other kind of folder now
		}
		if s == nil {
			s = &node{up: n, name: name, left: l.left[name]}
			fresh = append(fresh, s)
		} else {
			delete(old, name)
		}
		s.hidden = l.hide[name]
		subs = append(subs, s)
	}
	for _, s := range old {
		ix.drop(s)
	}
	ix.count += len(l.items) - len(n.items)
	n.names, n.folds, n.items, n.read = l.names, l.folds, l.items, true
	n.bytes = bytesOf(l.items)
	n.subs = slices.Clip(subs)
	return fresh
}

func bytesOf(items []item) (n int64) {
	for _, it := range items {
		if !it.dir() {
			n += it.size()
		}
	}
	return n
}

// drop forgets the folder n with all in it; ix.mu is held.
func (ix *DiskIndex) drop(n *node) {
	ix.count -= len(n.items)
	n.gone = true
	delete(ix.marked, n)
	for _, s := range n.subs {
		ix.drop(s)
	}
	n.subs, n.items, n.names, n.folds = nil, nil, "", ""
}

// place is where n is: its path as the page names it.
func (n *node) place() string {
	if n.up == nil {
		return ""
	}
	if up := n.up.place(); up != "" {
		return up + "/" + n.name
	}
	return n.name
}

func (ix *DiskIndex) full(n *node) string {
	return fullPath(ix.root, n.place())
}

// task is a folder to list: deep with every folder below it, else only with
// those that are new.
type task struct {
	n    *node
	full string
	deep bool
}

// work lists the folders of tasks, several at once. quiet: not faster than
// it may be beside everything else, unless somebody waits.
func (ix *DiskIndex) work(tasks []task, quiet bool) {
	places := ix.places()
	var mu sync.Mutex
	more := sync.NewCond(&mu)
	busy := 0
	stop := context.AfterFunc(ix.ctx, more.Broadcast)
	defer stop()
	next := func() (task, bool) {
		mu.Lock()
		defer mu.Unlock()
		for len(tasks) == 0 && busy > 0 && ix.ctx.Err() == nil {
			more.Wait()
		}
		if len(tasks) == 0 || ix.ctx.Err() != nil {
			return task{}, false
		}
		t := tasks[len(tasks)-1]
		tasks = tasks[:len(tasks)-1]
		busy++
		return t, true
	}
	done := func(found []task) {
		mu.Lock()
		tasks = append(tasks, found...)
		busy--
		mu.Unlock()
		more.Broadcast()
	}
	var wg sync.WaitGroup
	for worker := range diskWorkers {
		wg.Go(func() {
			worked := time.Duration(0)
			for {
				for worker > 0 && quiet && (!ix.hurry.Load() || ix.opt.Busy()) {
					mu.Lock()
					over := len(tasks) == 0 && busy == 0
					mu.Unlock()
					if over || !ix.rest(100*time.Millisecond) {
						break
					}
				}
				t, ok := next()
				if !ok {
					return
				}
				began := time.Now()
				done(ix.list(t, places))
				if !quiet {
					continue
				}
				switch worked += time.Since(began); {
				case worked < 10*time.Millisecond: // no clock is exact enough for less
				case ix.opt.Busy():
					ix.rest(10 * worked)
					worked = 0
				case !ix.hurry.Load():
					ix.rest(worked)
					worked = 0
				default:
					worked = 0
				}
			}
		})
	}
	wg.Wait()
}

func (ix *DiskIndex) rest(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ix.ctx.Done():
		return false
	}
}

// list lists one folder and returns what there is to list in it.
func (ix *DiskIndex) list(t task, places diskPlaces) []task {
	ix.mu.Lock()
	ix.seq++
	seq := ix.seq
	ix.mu.Unlock()
	ix.watchMount(t.n, t.full)
	l, err := ix.look(t.full, places)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && t.n.up != nil {
			ix.mu.Lock()
			if !t.n.gone { // the folder above says it, soon
				ix.marked[t.n.up] = ix.marked[t.n.up]
			}
			ix.mu.Unlock()
		}
		return nil // not ours to read: as in a walk, passed by
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	fresh := ix.take(t.n, l, seq)
	if t.deep {
		fresh = t.n.subs
	}
	if ix.count >= diskIndexMax {
		ix.partial = true
		return nil
	}
	out := make([]task, 0, len(fresh))
	for _, s := range fresh {
		if !s.left {
			out = append(out, task{s, fullPath(t.full, s.name), true})
		} else {
			ix.leftSome = true
		}
	}
	return out
}

// pass lists the whole disk and takes what differs.
func (ix *DiskIndex) pass() {
	began := time.Now()
	ix.mu.Lock()
	ix.reading, ix.asked, ix.stale, ix.began = true, false, false, began
	ix.partial, ix.leftSome = false, false
	clear(ix.marked) // all of them are listed
	first := !ix.whole
	ix.mu.Unlock()
	gone := []string{}
	ix.mu.RLock()
	for at := range ix.mounts {
		gone = append(gone, at)
	}
	ix.mu.RUnlock()
	gone = slices.DeleteFunc(gone, func(at string) bool { _, ok := ix.opt.Mounted(at); return ok })
	ix.mu.Lock()
	for _, at := range gone {
		ix.unmount(at)
	}
	ix.mu.Unlock()
	ix.work([]task{{ix.top, ix.root, true}}, true)
	ix.hurry.Store(false)
	ix.mu.Lock()
	ix.reading = false
	if ix.ctx.Err() == nil {
		ix.whole, ix.checked, ix.glanced = true, time.Now(), began
	}
	save := ix.changed && ix.whole && ix.ctx.Err() == nil && (first || time.Since(ix.saved) > diskSaves)
	n := ix.count
	ix.mu.Unlock()
	if first && ix.ctx.Err() == nil {
		rfs.Infof(nil, "index of %s: %d entries in %v", ix.root, n, time.Since(began).Round(time.Millisecond))
	}
	if save {
		ix.save()
	}
}

// ---------- changes ----------

// at is the folder p (as the page names it) of the index, or the nearest one
// above it that is there; ix.mu is held.
func (ix *DiskIndex) at(p string) (n *node, exact bool) {
	n = ix.top
	for part := range strings.SplitSeq(p, "/") {
		if part == "" {
			continue
		}
		s := n.sub(part)
		if s == nil {
			return n, false
		}
		n = s
	}
	return n, true
}

func (n *node) sub(name string) *node {
	// In the order of the file system's own names, which is nearly always
	// the one of the names here.
	if i, ok := slices.BinarySearchFunc(n.subs, name, func(s *node, name string) int { return strings.Compare(s.name, name) }); ok {
		return n.subs[i]
	}
	for _, s := range n.subs {
		if s.name == name || (runtime.GOOS == "windows" && strings.EqualFold(s.name, name)) {
			return s
		}
	}
	return nil
}

// mark notes that the entry p changed; ix.mu is held.
func (ix *DiskIndex) mark(p string, came bool) {
	n, _ := ix.at(parentOf(p))
	if n.left {
		return
	}
	ix.marked[n] = ix.marked[n]
	if came && n.read {
		// A folder put in the place of another one with its name.
		if s, ok := ix.at(p); ok && s.read {
			ix.marked[s] = true
		}
	}
	if len(ix.marked) > diskMarks {
		ix.stale = true
		clear(ix.marked)
	}
}

// report takes what the system says.
func (ix *DiskIndex) report(changes []watchdir.Change, lost bool) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.stale = ix.stale || lost
	for _, c := range changes {
		parts := strings.Split(filepath.ToSlash(c.Path), "/")
		for i := range parts {
			parts[i] = encoder.OS.ToStandardName(parts[i])
		}
		ix.mark(strings.Join(parts, "/"), c.Came)
	}
}

// touch notes what the program itself changed.
func (ix *DiskIndex) touch(paths []string) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	for _, p := range paths {
		ix.mark(p, true)
		ix.weights.forget(fullPath(ix.root, p))
	}
}

// settle lists the marked folders again.
func (ix *DiskIndex) settle() {
	ix.settles.Lock()
	defer ix.settles.Unlock()
	ix.mu.Lock()
	tasks := make([]task, 0, len(ix.marked))
	for n, deep := range ix.marked {
		tasks = append(tasks, task{n, ix.full(n), deep})
	}
	clear(ix.marked)
	ix.settled = time.Now()
	ix.mu.Unlock()
	if len(tasks) > 0 {
		ix.work(tasks, false)
	}
}

// glance asks every folder for its date and lists those that changed.
func (ix *DiskIndex) glance(gap time.Duration) {
	type known struct {
		task
		stamp int64
	}
	var all []known
	ix.mu.Lock()
	if time.Since(ix.glanced) < gap {
		ix.mu.Unlock()
		return
	}
	ix.glanced = time.Now()
	var walk func(n *node, full string)
	walk = func(n *node, full string) {
		if n.read {
			all = append(all, known{task{n, full, false}, n.stamp})
		}
		for _, s := range n.subs {
			walk(s, fullPath(full, s.name))
		}
	}
	walk(ix.top, ix.root)
	ix.mu.Unlock()
	var mu sync.Mutex
	var tasks []task
	var next atomic.Int64
	var wg sync.WaitGroup
	for range diskWorkers {
		wg.Go(func() {
			for ix.ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(all) {
					return
				}
				k := all[i]
				if st, err := os.Lstat(k.full); err == nil && nanos(st.ModTime()) != k.stamp {
					mu.Lock()
					tasks = append(tasks, k.task)
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
	if len(tasks) > 0 {
		ix.work(tasks, false)
	}
}

// refresh makes the index as good as it gets in a moment; true: there is
// more to come. calm: somebody only looks at a list, so nothing is read again
// as soon, nor as fast, as for a search.
func (ix *DiskIndex) refresh(ctx context.Context, calm bool) bool {
	unplugged, gap := diskUnplugged, diskGlanceGap
	if calm {
		unplugged, gap = diskUnreported, diskGlanceCalm
	}
	ix.mu.Lock()
	age := time.Since(ix.checked)
	dates := runtime.GOOS != "windows"
	if !ix.live && !ix.reading && ix.whole && ((dates && age > diskUnreported) || (!dates && age > unplugged)) {
		ix.asked = true
	}
	if ix.whole && !ix.reading && !dates {
		for at, m := range ix.mounts {
			if !m.live && time.Since(m.asked) > unplugged {
				m.asked = time.Now()
				ix.markMount(at)
			}
		}
	}
	live, settle := ix.live, ix.whole && !ix.closed
	// The dates were looked at, but not just now: once more in a moment.
	soon := calm && dates && !live && settle && time.Since(ix.glanced) < gap
	if settle {
		ix.wg.Add(1)
	}
	ix.mu.Unlock()
	if calm && settle {
		ix.poke()
	} else {
		ix.Hurry()
	}
	late := false
	if settle {
		done := make(chan struct{})
		go func() {
			defer ix.wg.Done()
			defer close(done)
			if !live && dates {
				ix.glance(gap)
			}
			ix.settle()
		}()
		wait := time.NewTimer(diskSettle)
		defer wait.Stop()
		select {
		case <-done:
		case <-wait.C: // it goes on, the page asks again
			late = true
		case <-ctx.Done():
		}
	}
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return late || soon || ix.reading || ix.asked || ix.stale
}

// ---------- searching ----------

// search looks into the index; false: it does not know the folder dir.
func (ix *DiskIndex) search(ctx context.Context, dir string, q *Query, how SearchHow) (res SearchResult, ok bool) {
	updating := ix.refresh(ctx, false)
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	from, exact := ix.at(dir)
	if !exact || (from != ix.top && (!from.read || !ix.whole)) {
		return res, false
	}
	nodes := make([]*node, 0, 1024)
	var walk func(n *node)
	walk = func(n *node) {
		nodes = append(nodes, n)
		for _, s := range n.subs {
			if s.read && (how.Hidden || !s.hidden) && !(how.Once && s.letter) {
				walk(s)
			}
		}
	}
	walk(from)

	const part = 256
	needle := q.needle()
	var next atomic.Int64
	workers := make([]*best, min(runtime.GOMAXPROCS(0), 8, len(nodes)/part+1))
	var wg sync.WaitGroup
	for w := range workers {
		b := newBest(how)
		workers[w] = b
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(part)) - part
				if i >= len(nodes) {
					return
				}
				for _, n := range nodes[i:min(i+part, len(nodes))] {
					n.find(q, how, needle, b)
				}
			}
		})
	}
	wg.Wait()
	for _, b := range workers[1:] {
		workers[0].join(b)
	}
	workers[0].into(&res)
	res.Updating, res.Files, res.LeftOut = updating, ix.count, ix.leftSome && from == ix.top
	res.Truncated = res.Truncated || ix.partial || ctx.Err() != nil
	if !ix.checked.IsZero() {
		res.Checked = ix.checked.Unix()
	}
	return res, true
}

// find hands what fits in the folder n to b.
func (n *node) find(q *Query, how SearchHow, needle string, b *best) {
	if needle != "" && !strings.Contains(n.folds, needle) {
		return
	}
	dir, asked := "", false
	place := func() string {
		if !asked {
			dir, asked = n.place(), true
		}
		return dir
	}
	if len(q.folders) > 0 && !q.inFolder(place()) {
		return
	}
	var empty map[int]bool // the empty folders
	if q.empty {
		empty = map[int]bool{}
		sub := 0
		for i, it := range n.items {
			if it.dir() {
				if s := n.subs[sub]; s.read && len(s.items) == 0 {
					empty[i] = true
				}
				sub++
			}
		}
	}
	test := func(i int) {
		it := n.items[i]
		if it.hidden() && !how.Hidden {
			return
		}
		name, folded := uint32(0), uint32(0)
		if i > 0 {
			name, folded = n.items[i-1].name, n.items[i-1].fold+1
		}
		x := facts{name: n.names[name:it.name], folded: n.folds[folded:it.fold], dir: it.dir(), empty: empty[i], size: it.size(), modified: it.modified, kind: it.kind()}
		if !q.fits(x) {
			return
		}
		e := Entry{Name: x.name, Path: path.Join(place(), x.name), Dir: x.dir, Size: x.size, Kind: x.kind, Hidden: it.hidden()}
		if x.dir {
			e.Kind = "folder"
		}
		if x.modified != 0 {
			e.Modified = time.Unix(0, x.modified)
		}
		if how.takes(q, e) {
			b.add(e)
		}
	}
	if needle == "" {
		for i := range n.items {
			test(i)
		}
		return
	}
	for at := 0; ; {
		found := strings.Index(n.folds[at:], needle)
		if found < 0 {
			return
		}
		i := sort.Search(len(n.items), func(i int) bool { return int(n.items[i].fold) > at+found })
		test(i)
		at = int(n.items[i].fold) + 1
	}
}
