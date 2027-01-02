// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// The sizes of the folders of a disk (0.72, the user's wish: the column was
// empty under "This computer"). They come out of the index: every folder
// knows what its own files take, so a sum over all below it is a moment even
// for a whole disk, and it is as true as the index.
//
// What the index leaves out (Windows, installed programs, the folders of
// vaults) is not in it, but it takes room all the same: such a folder is
// counted through beside everything else when somebody looks at it, one at a
// time, and kept for an hour. Never counted: links, what the Guard keeps
// away, network drives, a disk met a second time.
const (
	weightLife = time.Hour
	weightWant = 30 * time.Second // nobody asked for longer: not counted any more
)

type weights struct {
	sync.Mutex
	m       map[string]*weight // by full path
	running bool
}

// weight is a folder outside of the index.
type weight struct {
	Count
	at    time.Time // when it was counted; zero: not yet
	asked time.Time
	none  bool // it has no size to show
}

// DiskSizes gives the sizes of folders of a disk, as far as they are known;
// more: ask again in a moment.
func (d *Drive) DiskSizes(ctx context.Context, paths []string) (sizes map[string]Count, more bool) {
	sizes = map[string]Count{}
	ix := d.DiskIndex()
	if ix == nil {
		return sizes, false
	}
	more = ix.refresh(ctx, true)
	ix.mu.RLock()
	ix.weights.Lock()
	for _, p := range paths {
		clean, err := Clean(p)
		if err != nil {
			continue
		}
		var c Count
		known, later := ix.weigh(clean, &c)
		if known {
			sizes[p] = c
		}
		more = more || later
	}
	ix.weights.Unlock()
	ix.mu.RUnlock()
	ix.countLeft()
	return sizes, more
}

// weigh adds up the folder p. later: not all of it is known yet. ix.mu and
// ix.weights are held.
func (ix *DiskIndex) weigh(p string, c *Count) (known, later bool) {
	n, exact := ix.at(p)
	if n.left || (!exact && n.within()) {
		w := ix.outside(fullPath(ix.root, p))
		*c = w.Count
		return !w.at.IsZero() && !w.none, w.at.IsZero()
	}
	if !exact || !n.read {
		return false, !ix.whole
	}
	known = true
	var add func(n *node)
	add = func(n *node) {
		switch {
		case n.left:
			w := ix.outside(ix.full(n))
			if w.at.IsZero() {
				known, later = false, true
			}
			c.Files += w.Files
			c.Folders += w.Folders
			c.Bytes += w.Bytes
		case !n.read && !ix.whole:
			known, later = false, true
		case !n.read && ix.partial:
			known = false
		default: // one we may not read counts as nothing, as everywhere
			c.Files += len(n.items) - len(n.subs)
			c.Folders += len(n.subs)
			c.Bytes += n.bytes
			for _, s := range n.subs {
				add(s)
			}
		}
	}
	add(n)
	return known, later
}

// within reports whether n lies in a folder that is left out.
func (n *node) within() bool {
	for ; n != nil; n = n.up {
		if n.left {
			return true
		}
	}
	return false
}

// outside is what is known of a folder the index leaves out.
func (ix *DiskIndex) outside(full string) weight {
	w := ix.weights.m[full]
	if w == nil {
		w = &weight{}
		ix.weights.m[full] = w
	}
	w.asked = time.Now()
	return *w
}

// countLeft counts what outside was asked for, unless that runs already.
func (ix *DiskIndex) countLeft() {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.weights.Lock()
	defer ix.weights.Unlock()
	if ix.weights.running || ix.closed || ix.weights.next() == "" {
		return
	}
	ix.weights.running = true
	ix.wg.Add(1)
	go func() {
		defer ix.wg.Done()
		for {
			ix.weights.Lock()
			full := ix.weights.next()
			if full == "" || ix.ctx.Err() != nil {
				ix.weights.running = false
				ix.weights.Unlock()
				return
			}
			w := ix.weights.m[full]
			ix.weights.Unlock()
			c, ok := ix.countOutside(full)
			ix.weights.Lock()
			if ix.ctx.Err() == nil {
				w.Count, w.none, w.at = c, !ok, time.Now()
			}
			ix.weights.Unlock()
		}
	}()
}

// next is the folder to count: one never counted before one that is old.
func (l *weights) next() string {
	old := ""
	for full, w := range l.m {
		switch {
		case time.Since(w.asked) > weightWant:
		case w.at.IsZero():
			return full
		case time.Since(w.at) > weightLife:
			old = full
		}
	}
	return old
}

// forget: something in or around the folder full was changed by the program.
func (l *weights) forget(full string) {
	l.Lock()
	defer l.Unlock()
	for k := range l.m {
		if inside(k, full) || inside(full, k) {
			delete(l.m, k)
		}
	}
}

// countOutside goes through the folder full. false: it has no size to show.
func (ix *DiskIndex) countOutside(full string) (c Count, ok bool) {
	g := ix.d.guard.places()
	away := append(append(append([]string{}, g.system...), g.mounts...), ix.opt.Never()...)
	never := func(p string) bool {
		for _, a := range away {
			if inside(p, a) {
				return true
			}
		}
		return false
	}
	st, err := os.Lstat(full)
	if err != nil || never(full) {
		return c, false
	}
	if elsewhere(st.Mode()) {
		return c, false // a link, or a disk that is counted at another place
	}
	for up := full; len(up) > len(ix.root); up = filepath.Dir(up) {
		if p, is := ix.opt.Mounted(up); is && p.Slow && !ix.opt.Slow {
			return c, false
		}
	}
	worked := time.Duration(0)
	for dirs := []string{full}; len(dirs) > 0; {
		if ix.ctx.Err() != nil {
			return c, false
		}
		dir, began := dirs[len(dirs)-1], time.Now()
		dirs = dirs[:len(dirs)-1]
		entries, err := os.ReadDir(dir)
		if err != nil && dir == full {
			return c, false
		}
		for _, e := range entries {
			switch {
			case isLink(filepath.Join(dir, e.Name()), e.Type()): // or a disk mounted here
			case e.IsDir():
				if p := filepath.Join(dir, e.Name()); !never(p) {
					c.Folders++
					dirs = append(dirs, p)
				}
			case e.Type().IsRegular(), elsewhere(e.Type()):
				if info, err := e.Info(); err == nil {
					c.Files++
					c.Bytes += max(info.Size(), 0)
				}
			}
		}
		if worked += time.Since(began); worked > 10*time.Millisecond {
			if ix.opt.Busy() {
				ix.rest(10 * worked)
			}
			worked = 0
		}
	}
	return c, true
}
