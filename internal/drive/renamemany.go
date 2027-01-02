// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

// Many renames at once, for clean names (0.34): a folder and what is in it
// can be renamed in one go. The deepest go first, so every path still
// names its entry when its turn comes; a name that is taken is never
// written over, that entry just keeps its name.
//
// 0.40 (the user's server, pCloud): Rename asks the cloud for the whole
// folder twice before every single rename. Here every folder is read once,
// its files are then renamed a few at a time from that list, and the list
// is kept up to date with every rename.

import (
	"context"
	"errors"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/operations"
)

const (
	renamesAtOnce = 4               // requests to the cloud at the same time
	renameShow    = 3 * time.Second // the VFS (the page, the drive) learns the new names this often meanwhile
)

// Renaming is one rename: the entry at Path gets the name Name.
type Renaming struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// RenameOutcome is what became of one rename.
type RenameOutcome struct {
	Path  string // the entry as it was asked for
	To    string // its new path; "" when it kept its name
	Taken bool   // the name was taken already
	Err   error  // another reason it kept its name
}

// RenameMany renames the entries, the deepest first, and reports each.
// done is called after every rename that worked (positions follow it), one
// at a time.
func (d *Drive) RenameMany(ctx context.Context, list []Renaming, prog *Progress, done func(from, to string)) []RenameOutcome {
	order := append([]Renaming(nil), list...)
	sort.SliceStable(order, func(i, j int) bool {
		return strings.Count(order[i].Path, "/") > strings.Count(order[j].Path, "/")
	})
	prog.add(int64(len(order)), 0)
	out := make([]RenameOutcome, len(order))
	slot := make(chan struct{}, renamesAtOnce)
	var told sync.Mutex
	tell := func(from, to string) {
		if done != nil {
			told.Lock()
			defer told.Unlock()
			done(from, to)
		}
	}
	for from := 0; from < len(order); {
		// One depth after the other; its folders side by side.
		to := from
		depth := strings.Count(order[from].Path, "/")
		folders := map[string]*renameFolder{}
		var wg sync.WaitGroup
		for ; to < len(order) && strings.Count(order[to].Path, "/") == depth; to++ {
			dir := parentOf(order[to].Path)
			if folders[dir] == nil {
				folders[dir] = &renameFolder{d: d, dir: dir, slot: slot, prog: prog, tell: tell}
			}
			out[to].Path = order[to].Path
			folders[dir].items = append(folders[dir].items, renameItem{Renaming: order[to], out: &out[to]})
		}
		for _, f := range folders {
			wg.Add(1)
			go func() {
				defer wg.Done()
				f.run(ctx)
			}()
		}
		wg.Wait()
		from = to
	}
	return out
}

type renameItem struct {
	Renaming
	out *RenameOutcome
}

// renameFolder renames entries of one folder.
type renameFolder struct {
	d     *Drive
	dir   string
	items []renameItem
	slot  chan struct{}
	prog  *Progress
	tell  func(from, to string)

	mu      sync.Mutex
	there   map[string]fs.DirEntry // what the folder holds, by name
	taken   map[string]int         // the same by lower case, with the names promised to a rename on its way
	changed []string               // renamed since the VFS was told
	shown   time.Time
}

func (f *renameFolder) run(ctx context.Context) {
	defer f.show(true)
	if err := f.read(ctx); err != nil {
		for _, it := range f.items {
			it.out.Err = err
			f.prog.step()
		}
		return
	}
	// A name that another entry of this list still has waits until that
	// one is renamed; the rest goes side by side.
	leaving := map[string]bool{}
	for _, it := range f.items {
		if !strings.EqualFold(path.Base(it.Path), it.Name) {
			leaving[strings.ToLower(path.Base(it.Path))] = true
		}
	}
	var wait []renameItem
	var wg sync.WaitGroup
	for _, it := range f.items {
		if low := strings.ToLower(it.Name); leaving[low] && low != strings.ToLower(path.Base(it.Path)) {
			wait = append(wait, it)
			continue
		}
		f.slot <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-f.slot }()
			f.one(ctx, it)
			f.prog.step()
		}()
	}
	wg.Wait()
	for len(wait) > 0 {
		var still []renameItem
		for _, it := range wait {
			f.slot <- struct{}{}
			f.one(ctx, it)
			<-f.slot
			if it.out.Taken {
				still = append(still, it)
			} else {
				f.prog.step()
			}
		}
		if len(still) == len(wait) { // each waits for another: they stay
			for range still {
				f.prog.step()
			}
			return
		}
		wait = still
	}
}

// read lists the folder in the cloud, once.
func (f *renameFolder) read(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := Clean(f.dir)
	if err != nil {
		return err
	}
	f.dir = dir
	f.slot <- struct{}{}
	defer func() { <-f.slot }()
	entries, err := f.d.Fs().List(ctx, dir)
	if errors.Is(err, fs.ErrorDirNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	f.there, f.taken = make(map[string]fs.DirEntry, len(entries)), make(map[string]int, len(entries))
	for _, e := range entries {
		name := path.Base(e.Remote())
		f.there[name] = e
		f.taken[strings.ToLower(name)]++
	}
	return nil
}

// one renames one entry and notes what became of it.
func (f *renameFolder) one(ctx context.Context, it renameItem) {
	o := it.out
	o.Taken, o.Err = false, nil
	from, err := Clean(it.Path)
	to := path.Join(f.dir, it.Name)
	switch {
	case ctx.Err() != nil:
		err = ctx.Err()
	case err != nil:
	case !ValidName(it.Name):
		err = ErrBadName
	case f.d.protected(from) || f.d.protected(to):
		err = f.d.refused()
	}
	if err != nil {
		o.Err = err
		return
	}
	if to == from {
		o.To = to
		return
	}
	old := path.Base(from)
	low, lowOld := strings.ToLower(it.Name), strings.ToLower(old)
	f.mu.Lock()
	e, ok := f.there[old]
	busy := f.taken[low] > 0 && low != lowOld
	if low == lowOld {
		busy = f.taken[low] > 1 // "a" and "A" both there
	}
	if ok && !busy {
		f.taken[low]++
	}
	f.mu.Unlock()
	if !ok {
		// A link is not in the list.
		if o.To, err = f.d.Rename(ctx, from, it.Name); err == nil {
			f.tell(it.Path, o.To)
		} else if errors.Is(err, ErrExists) {
			o.Taken = true
		} else {
			o.Err = err
		}
		return
	}
	if busy {
		o.Taken = true
		return
	}
	err = f.move(ctx, e, from, to, low == lowOld)
	f.mu.Lock()
	if err == nil {
		delete(f.there, old)
		f.taken[lowOld]--
	} else {
		f.taken[low]--
	}
	f.changed = append(f.changed, from)
	f.mu.Unlock()
	if _, isDir := e.(fs.Directory); isDir {
		f.d.forget(from, true)
	}
	f.show(false)
	if err != nil {
		o.Err = err
		return
	}
	o.To = to
	f.tell(it.Path, to)
}

// move gives the entry its new path. Where only the case changes, it goes
// by a free name: a system that does not tell "a" from "A" would see the
// target as already there.
func (f *renameFolder) move(ctx context.Context, e fs.DirEntry, from, to string, sameName bool) error {
	cloud := f.d.Fs()
	obj, _ := e.(fs.Object) // nil: a folder
	if sameName {
		f.mu.Lock()
		held := make(map[string]nameKind, len(f.taken))
		for n, count := range f.taken {
			if count > 0 {
				held[n] = nameKind{}
			}
		}
		tmp := path.Join(f.dir, freeName(path.Base(to)+".renaming", held, obj == nil))
		f.mu.Unlock()
		if obj == nil {
			if err := move(ctx, cloud, from, nil, true, cloud, tmp, nil); err != nil {
				return err
			}
		} else {
			moved, err := operations.Move(ctx, cloud, nil, tmp, obj)
			if err != nil {
				return err
			}
			obj = moved
		}
		from = tmp
	}
	return move(ctx, cloud, from, obj, obj == nil, cloud, to, nil)
}

// show tells the VFS and the waiting pages of the new names, now and then
// while the work goes on, and at its end (last).
func (f *renameFolder) show(last bool) {
	f.mu.Lock()
	if len(f.changed) == 0 || !last && time.Since(f.shown) < renameShow {
		f.mu.Unlock()
		return
	}
	changed := f.changed
	f.changed, f.shown = nil, time.Now()
	f.mu.Unlock()
	f.d.forget(f.dir, true)
	f.d.forgetSizes(changed...)
}
