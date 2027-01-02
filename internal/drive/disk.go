// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

// "This computer" (0.60, the user's wish: to look into every drive as in
// the file manager, without adding a folder first). A whole disk is opened
// like an ordinary folder (plain.go) and differs in this:
//
//   - The Guard: the places the program's vaults are connected at are never
//     shown nor read, and its own folder is shown but stays closed. The
//     folders vaults lie in are shown, but neither they nor what they lie in
//     is changed: one deleted file with an unreadable name is a lost film.
//   - What the file manager of the system hides is marked (Entry.Hidden) and
//     shown when the page asks for it (0.62, the user's wish: an ordinary
//     file manager; for administrators too).
//   - Links are shown and lead where they lead (0.62). Only the view follows
//     them (diskView): copying, counting and searching a folder never does,
//     because a link may lead anywhere, also in circles.
//   - A disk has a million files: its index and the sizes of its folders are
//     made apart (diskindex.go, disksizes.go). Without the index a search
//     looks through the folders it is asked for, now, and passes by what it
//     may not read, and no folder is counted by itself.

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

	"github.com/burnersen/CryptCentral/internal/disks"
	"github.com/burnersen/CryptCentral/internal/recycle"
)

// ErrDiskProtected: a place of a disk the page does not change.
var ErrDiskProtected = errors.New("protected place of the disk")

// ErrDiskClosed: the folder of the program itself, which is not opened.
var ErrDiskClosed = errors.New("folder of the program")

// ErrLinkStays: a link that can only be copied, not moved, to there.
var ErrLinkStays = errors.New("link can not be moved there")

// ErrSomeStay: a folder was moved, but not the links in it.
var ErrSomeStay = errors.New("links stay in the folder")

// Guard knows the places of a disk that are not the user's to change. All
// are full paths.
type Guard struct {
	// Mounts are the drives of this program: never shown and never looked
	// into, they are served by this very program.
	Mounts func() []string
	// Closed are shown, but not opened: the program's own files.
	Closed func() []string
	// Keep are shown and opened, but left as they are.
	Keep func() []string
	// System are as Keep, and nothing walks through them: what the kernel
	// shows as files.
	System []string

	mu   sync.Mutex
	at   time.Time
	last *places
}

type places struct{ mounts, closed, keep, system []string }

// guardLife is how long the places are kept: a walk asks for every folder.
const guardLife = 2 * time.Second

func (g *Guard) places() *places {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.last != nil && time.Since(g.at) < guardLife {
		return g.last
	}
	p := &places{system: g.System}
	for _, m := range g.Mounts() {
		p.mounts = append(p.mounts, itself(m))
	}
	for _, c := range g.Closed() {
		p.closed = append(p.closed, real(c))
	}
	for _, k := range g.Keep() {
		p.keep = append(p.keep, real(k))
	}
	g.at, g.last = time.Now(), p
	return p
}

// itself is the full path of the entry p: a link in the folders before it is
// followed, p itself is not.
func itself(p string) string { return filepath.Join(real(filepath.Dir(p)), filepath.Base(p)) }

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
	l.follow, err = rfs.NewFs(ctx, ":local,copy_links=true:"+root)
	return l, err
}

// diskView is a disk as the page shows it: with links and the folder of the
// program. Changes go through the localFolder in it.
type diskView struct{ localFolder }

func (v diskView) List(ctx context.Context, dir string) (rfs.DirEntries, error) {
	entries, err := v.listDisk(ctx, dir, true)
	return v.withoutSystem(dir, entries), err
}

func (v diskView) NewObject(ctx context.Context, p string) (rfs.Object, error) {
	if v.outOfReach(p) {
		return nil, rfs.ErrorObjectNotFound
	}
	return v.follow.NewObject(ctx, p)
}

// outOfReach reports whether p is never read: see Guard.
func (l localFolder) outOfReach(p string) bool {
	g, at := l.guard.places(), real(fullPath(l.dir, p))
	return insideAny(at, g.mounts) || insideAny(at, g.closed)
}

// listDisk is List of a disk. view: also the links and the folder of the
// program.
func (l localFolder) listDisk(ctx context.Context, dir string, view bool) (rfs.DirEntries, error) {
	full := fullPath(l.dir, dir)
	at, g := real(full), l.guard.places()
	if insideAny(at, g.mounts) {
		return nil, rfs.ErrorDirNotFound
	}
	if insideAny(at, g.closed) {
		return nil, ErrDiskClosed
	}
	// rclone shows a folder this user may not open as an empty one, and
	// would copy it as one.
	there, err := os.ReadDir(full)
	if errors.Is(err, os.ErrPermission) {
		return nil, err
	}
	special, links := map[string]bool{}, []string{}
	for _, e := range there {
		switch {
		case elsewhere(e.Type()):
			links = append(links, e.Name())
		case !e.IsDir() && !e.Type().IsRegular():
			special[e.Name()] = true // a socket, a pipe: reading one waits for ever
		}
	}
	entries, err := l.Fs.List(ctx, dir)
	kept := entries[:0]
	for _, e := range entries {
		name := encoder.OS.FromStandardName(path.Base(e.Remote()))
		p := filepath.Join(at, name)
		if !special[name] && !insideAny(p, g.mounts) && (view || !insideAny(p, g.closed)) {
			kept = append(kept, e)
		}
	}
	if !view || err != nil {
		return kept, err
	}
	for _, name := range links {
		p := filepath.Join(full, name)
		st, err := os.Stat(p)
		if err != nil || insideAny(real(p), g.mounts) {
			continue // leads nowhere
		}
		remote := path.Join(dir, encoder.OS.ToStandardName(name))
		if st.IsDir() {
			kept = append(kept, rfs.NewDir(remote, st.ModTime()))
		} else if st.Mode()&os.ModeType&^os.ModeIrregular == 0 {
			if o, err := l.follow.NewObject(ctx, remote); err == nil {
				kept = append(kept, o)
			}
		}
	}
	return kept, nil
}

// elsewhere reports whether rclone may leave out an entry although it can be
// opened: a link, and on Windows a junction or what a cloud's program keeps
// for later.
func elsewhere(m os.FileMode) bool {
	return m&os.ModeSymlink != 0 || (runtime.GOOS == "windows" && m&os.ModeIrregular != 0)
}

// isLink reports whether the entry at full is a link (or a junction).
func isLink(full string, m os.FileMode) bool {
	if !elsewhere(m) {
		return false
	}
	_, err := os.Readlink(full)
	return err == nil
}

// NewObject finds one file, on a disk not in the places out of reach.
func (l localFolder) NewObject(ctx context.Context, p string) (rfs.Object, error) {
	if l.guard != nil && l.outOfReach(p) {
		return nil, rfs.ErrorObjectNotFound
	}
	return l.Fs.NewObject(ctx, p)
}

func fullPath(root, p string) string {
	return filepath.Join(root, filepath.FromSlash(encoder.OS.FromStandardPath(p)))
}

// diskProtected are the paths of a disk that are not changed: the places of
// the Guard, what lies in them and what they lie in. A link is one entry,
// wherever it leads.
func (d *Drive) diskProtected(p string) bool {
	if p != "" && systemFolder(path.Clean(p)) {
		return true
	}
	at, g := itself(d.diskPath(p)), d.guard.places()
	for _, list := range [][]string{g.mounts, g.closed, g.keep, g.system} {
		for _, b := range list {
			if inside(at, b) || inside(b, at) {
				return true
			}
		}
	}
	return false
}

// diskClosed reports whether nothing may be put into the folder p of a disk.
func (d *Drive) diskClosed(p string) bool {
	at, g := real(d.diskPath(p)), d.guard.places()
	return (p != "" && systemFolder(path.Clean(p))) ||
		insideAny(at, g.mounts) || insideAny(at, g.closed) || insideAny(at, g.keep) || insideAny(at, g.system)
}

// diskInternal: never read.
func (d *Drive) diskInternal(p string) bool {
	return p != "" && (systemFolder(path.Clean(p)) || d.f.(localFolder).outOfReach(p))
}

// ofSystem reports whether p is something the kernel shows as a file.
func (d *Drive) ofSystem(p string) bool {
	return d.guard != nil && insideAny(real(d.diskPath(p)), d.guard.places().system)
}

// mark is what the file system says about an entry beside rclone.
type mark struct{ hidden, link bool }

// marks are those of the entries in the folder dir of a disk; hidden is what
// the file manager of the system would not show.
func (d *Drive) marks(dir string) func(name string) mark {
	if d.guard == nil {
		return func(string) mark { return mark{} }
	}
	full := d.diskPath(dir)
	entries, _ := os.ReadDir(full) // ignore: the listing itself says it
	of := make(map[string]mark, len(entries))
	for _, e := range entries {
		if m := (mark{hidden: markedHidden(e), link: isLink(filepath.Join(full, e.Name()), e.Type())}); m.hidden || m.link {
			of[e.Name()] = m
		}
	}
	return func(name string) mark {
		m := of[encoder.OS.FromStandardName(name)]
		m.hidden = m.hidden || clutter(name)
		return m
	}
}

// linkAt says whether p is a link, and what it leads to: a file (obj) or a
// folder.
func (d *Drive) linkAt(ctx context.Context, p string) (is bool, obj rfs.Object, err error) {
	if d.guard == nil {
		return false, nil, nil
	}
	full := d.diskPath(p)
	st, err := os.Lstat(full)
	if err != nil || !isLink(full, st.Mode()) {
		return false, nil, nil // whoever asks finds the file itself, or not
	}
	if st, err = os.Stat(full); err != nil || st.IsDir() {
		return true, nil, err
	}
	obj, err = d.f.(localFolder).follow.NewObject(ctx, p)
	return true, obj, err
}

// placeLink copies or moves the link from as what it is, a link.
func placeLink(from, to string, moving bool) error {
	if moving {
		if err := os.Rename(from, to); err == nil {
			return nil // on the same disk
		}
	}
	at, err := os.Readlink(from)
	if err != nil {
		return err
	}
	if err := os.Symlink(at, to); err != nil {
		return err
	}
	if moving {
		return os.Remove(from)
	}
	return nil
}

// placeLinks does the same with the links in the folder dir of src, which is
// copied or moved to the folder to of dst. What can not be made there stays.
func placeLinks(src rfs.Fs, dir string, dst rfs.Fs, to string, moving bool) {
	a, ok := src.(localFolder)
	b, same := dst.(localFolder)
	if !ok || !same {
		return
	}
	full := fullPath(a.dir, dir)
	entries, _ := os.ReadDir(full) // ignore: it was listed before
	for _, e := range entries {
		if isLink(filepath.Join(full, e.Name()), e.Type()) {
			_ = placeLink(filepath.Join(full, e.Name()), filepath.Join(fullPath(b.dir, to), e.Name()), moving) // ignore: Move says that something stayed
		}
	}
}

var errStop = errors.New("enough")

// mountsIn are the disks mounted at folders of dir (Windows), which rclone
// takes for links. seen are the disks looked through already: they can lead
// in circles.
func (d *Drive) mountsIn(dir string, seen map[string]bool) (out rfs.DirEntries) {
	if runtime.GOOS != "windows" {
		return nil
	}
	full := d.diskPath(dir)
	if len(seen) == 0 {
		own, _ := disks.Mounted(d.plain) // ignore: then it has no name
		seen[own.Root] = true
	}
	there, _ := os.ReadDir(full) // ignore: the listing itself says it
	for _, e := range there {
		at := filepath.Join(full, e.Name())
		if !elsewhere(e.Type()) || insideAny(at, d.guard.places().mounts) {
			continue
		}
		if p, ok := disks.Mounted(at); ok && !p.Slow && !seen[p.Root] {
			seen[p.Root] = true
			var when time.Time
			if info, err := e.Info(); err == nil {
				when = info.ModTime()
			}
			out = append(out, rfs.NewDir(path.Join(dir, encoder.OS.ToStandardName(e.Name())), when))
		}
	}
	return out
}

// walkDisk hands the entries of dir and of every folder below it to fn,
// folder by folder; what the system hides only with all. No link is
// followed; the disks mounted at folders only with mounts. A folder that may not be read is passed by, only dir itself has
// to be readable. errStop of fn ends it.
func (d *Drive) walkDisk(ctx context.Context, dir string, all, mounts bool, fn func(rfs.DirEntries) error) error {
	seen := map[string]bool{}
	queue := []string{dir}
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		at := queue[0]
		queue = queue[1:]
		if at != dir && d.ofSystem(at) {
			continue
		}
		entries, err := d.f.List(ctx, at)
		if err != nil {
			if at == dir {
				return err
			}
			continue
		}
		if mounts {
			entries = append(entries, d.mountsIn(at, seen)...)
		}
		if !all {
			marks := d.marks(at)
			kept := entries[:0]
			for _, e := range entries {
				if !marks(path.Base(e.Remote())).hidden {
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
	err := d.walkDisk(ctx, dir, how.Hidden, true, func(entries rfs.DirEntries) error {
		for _, x := range entries {
			seen++
			_, isDir := x.(rfs.Directory)
			name := path.Base(x.Remote())
			e := Entry{Name: name, Path: x.Remote(), Dir: isDir, Modified: x.ModTime(ctx)}
			if !isDir {
				e.Size, e.Kind = x.Size(), KindOf(name)
			}
			if q.Match(e) && how.takes(q, e) {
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
	return d.Plain() && target.Plain() && inside(real(target.diskPath(dir)), itself(d.diskPath(p)))
}
