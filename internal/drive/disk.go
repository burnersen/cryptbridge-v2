// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package drive

// "This computer" (0.60, the user's wish: to look into every drive as in
// the file manager, without adding a folder first). A whole disk is opened
// like an ordinary folder (plain.go) and differs in this:
//
//   - The Guard: the folder of the program and the places its vaults are
//     connected at are never shown nor read. The folders vaults lie in are
//     shown, but neither they nor what they lie in is changed: one deleted
//     file with an unreadable name is a lost film.
//   - What the file manager of the system hides is not shown, and on Linux
//     (names with a dot) not changed either: these are settings of programs
//     and keys, and an administrator far away needs none of them.
//   - No index of the search and no sizes of folders by themselves: a disk
//     has a million files. A search looks through the folders it is asked
//     for, now, and passes by what it may not read.

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/lib/encoder"

	"github.com/burnersen/cryptbridge-v2/internal/disks"
	"github.com/burnersen/cryptbridge-v2/internal/recycle"
)

// ErrDiskProtected: a place of a disk the page does not change.
var ErrDiskProtected = errors.New("protected place of the disk")

// Guard knows the places of a disk that are not the user's to change.
type Guard struct {
	// Hide gives the full paths that are never shown nor touched, Mounts
	// those of drives of this program (hidden too, and never looked into:
	// they are served by this very program), Keep those shown but left as
	// they are.
	Hide, Mounts, Keep func() []string

	mu         sync.Mutex
	at         time.Time
	hide, keep []string
}

// guardLife is how long the places are kept: a walk asks for every folder.
const guardLife = 2 * time.Second

func (g *Guard) places() (hide, keep []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.hide != nil && time.Since(g.at) < guardLife {
		return g.hide, g.keep
	}
	hide = []string{}
	for _, p := range g.Mounts() {
		hide = append(hide, filepath.Join(real(filepath.Dir(p)), filepath.Base(p)))
	}
	for _, p := range g.Hide() {
		hide = append(hide, real(p))
	}
	keep = []string{}
	for _, p := range g.Keep() {
		keep = append(keep, real(p))
	}
	g.at, g.hide, g.keep = time.Now(), hide, keep
	return hide, keep
}

// real is the path p without links and short names; what does not exist
// (yet) counts below the folder that does.
func real(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	up := filepath.Dir(p)
	if up == p {
		return p
	}
	return filepath.Join(real(up), filepath.Base(p))
}

// inside reports whether the full path p is base or lies in it.
func inside(p, base string) bool {
	if runtime.GOOS == "windows" {
		p, base = strings.ToLower(p), strings.ToLower(base)
	}
	sep := string(filepath.Separator)
	return p == base || strings.HasPrefix(p, strings.TrimSuffix(base, sep)+sep)
}

func insideAny(p string, bases []string) bool {
	for _, b := range bases {
		if inside(p, b) {
			return true
		}
	}
	return false
}

// Disk opens the disk at root (C:\, or / on Linux) for "This computer".
func Disk(ctx context.Context, root string, g *Guard) (rfs.Fs, error) {
	f, err := LocalFolder(ctx, root)
	if err != nil {
		return nil, err
	}
	l := f.(localFolder)
	l.guard = g
	return l, nil
}

// listDisk is List of a disk: without the hidden places.
func (l localFolder) listDisk(ctx context.Context, dir string) (rfs.DirEntries, error) {
	at := real(fullPath(l.dir, dir))
	hide, _ := l.guard.places()
	if insideAny(at, hide) {
		return nil, rfs.ErrorDirNotFound
	}
	// rclone shows a folder this user may not open as an empty one, and
	// would copy it as one.
	open, err := os.Open(at)
	if errors.Is(err, os.ErrPermission) {
		return nil, err
	} else if err == nil {
		_ = open.Close() // ignore: only looked whether it opens
	}
	entries, err := l.Fs.List(ctx, dir)
	kept := entries[:0]
	for _, e := range entries {
		full := filepath.Join(at, encoder.OS.FromStandardName(path.Base(e.Remote())))
		if !insideAny(full, hide) {
			kept = append(kept, e)
		}
	}
	return kept, err
}

// NewObject finds one file, on a disk not in the hidden places.
func (l localFolder) NewObject(ctx context.Context, p string) (rfs.Object, error) {
	if l.guard != nil {
		if hide, _ := l.guard.places(); insideAny(real(fullPath(l.dir, p)), hide) {
			return nil, rfs.ErrorObjectNotFound
		}
	}
	return l.Fs.NewObject(ctx, p)
}

func fullPath(root, p string) string {
	return filepath.Join(root, filepath.FromSlash(encoder.OS.FromStandardPath(p)))
}

// dotted reports whether p is, or lies in, something Linux hides.
func dotted(p string) bool {
	return runtime.GOOS != "windows" && strings.Contains("/"+p, "/.")
}

// diskProtected are the paths of a disk that are not changed: the places of
// the Guard, what lies in them and what they lie in.
func (d *Drive) diskProtected(p string) bool {
	if d.diskClosed(p) {
		return true
	}
	at := real(d.diskPath(p))
	hide, keep := d.guard.places()
	for _, list := range [][]string{hide, keep} {
		for _, b := range list {
			if inside(b, at) {
				return true
			}
		}
	}
	return false
}

// diskClosed reports whether nothing may be put into the folder p of a disk.
func (d *Drive) diskClosed(p string) bool {
	if p != "" && (systemFolder(path.Clean(p)) || dotted(p)) {
		return true
	}
	at := real(d.diskPath(p))
	hide, keep := d.guard.places()
	return insideAny(at, hide) || insideAny(at, keep)
}

// diskInternal: never shown nor read.
func (d *Drive) diskInternal(p string) bool {
	if p == "" {
		return false
	}
	hide, _ := d.guard.places()
	return systemFolder(path.Clean(p)) || dotted(p) || insideAny(real(d.diskPath(p)), hide)
}

// hiddenOn are the names in dir the file manager of the system hides.
func (d *Drive) hiddenOn(dir string) func(name string) bool {
	if d.guard == nil {
		return func(string) bool { return false }
	}
	marked := markedHidden(d.diskPath(dir))
	return func(name string) bool { return dotted(name) || marked[encoder.OS.FromStandardName(name)] }
}

var errStop = errors.New("enough")

// walkDisk hands the entries of dir and of every folder below it to fn,
// folder by folder; what the system hides only with all. A folder that may
// not be read is passed by, only dir itself has to be readable. errStop of
// fn ends it.
func (d *Drive) walkDisk(ctx context.Context, dir string, all bool, fn func(rfs.DirEntries) error) error {
	queue := []string{dir}
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		at := queue[0]
		queue = queue[1:]
		entries, err := d.f.List(ctx, at)
		if err != nil {
			if at == dir {
				return err
			}
			continue
		}
		if !all {
			hidden := d.hiddenOn(at)
			kept := entries[:0]
			for _, e := range entries {
				if name := path.Base(e.Remote()); !hidden(name) && !d.hidden(at, name) {
					kept = append(kept, e)
				}
			}
			entries = kept
		}
		if err := fn(entries); errors.Is(err, errStop) {
			return nil
		} else if err != nil {
			return err
		}
		for _, e := range entries {
			if _, ok := e.(rfs.Directory); ok {
				queue = append(queue, e.Remote())
			}
		}
	}
	return nil
}

// searchDisk looks through the folders of a disk as they are now.
func (d *Drive) searchDisk(ctx context.Context, dir string, q *Query, how SearchHow) (SearchResult, error) {
	var res SearchResult
	seen := 0
	err := d.walkDisk(ctx, dir, false, func(entries rfs.DirEntries) error {
		for _, x := range entries {
			seen++
			_, isDir := x.(rfs.Directory)
			name := path.Base(x.Remote())
			e := Entry{Name: name, Path: x.Remote(), Dir: isDir, Modified: x.ModTime(ctx)}
			if !isDir {
				e.Size, e.Kind = x.Size(), KindOf(name)
			}
			if q.Match(e) && (how.May == nil || how.May(e.Path)) {
				res.Hits = append(res.Hits, e)
			}
		}
		res.Truncated = len(res.Hits) >= SearchMaxHits || seen >= diskMaxEntries
		if res.Truncated {
			return errStop
		}
		return nil
	})
	if ctx.Err() != nil {
		res.Truncated, err = true, nil
	}
	how.cut(&res)
	return res, err
}

// diskMaxEntries is where a search of a disk ends.
const diskMaxEntries = 1000000

// TrashFor reports whether all of paths can go into the trash of the
// computer: below / every disk mounted has its own, or none.
func (d *Drive) TrashFor(paths []string) bool {
	if !d.Plain() {
		return false
	}
	asked := map[string]bool{}
	for _, raw := range paths {
		p, err := Clean(raw)
		if err != nil {
			continue // Delete says it
		}
		dir := filepath.Dir(d.diskPath(p))
		if !asked[dir] && !recycle.Has(dir) {
			return false
		}
		asked[dir] = true
	}
	return true
}

// FreeIn is the room of the disk the folder dir lies on (a disk of "This
// computer"); false: not known here.
func (d *Drive) FreeIn(dir string) (int64, bool) {
	if d.guard == nil {
		return -1, false
	}
	at := d.diskPath(dir)
	_, free, err := disks.Space(at)
	for err != nil && len(at) > len(d.plain) { // a folder that is made with the file
		at = filepath.Dir(at)
		_, free, err = disks.Space(at)
	}
	return free, err == nil
}

// intoItself reports whether moving or copying p of d into dir of target
// would put a folder into itself, seen through two entries of the list.
func (d *Drive) intoItself(p string, target *Drive, dir string) bool {
	return d.Plain() && target.Plain() && inside(real(target.diskPath(dir)), real(d.diskPath(p)))
}
