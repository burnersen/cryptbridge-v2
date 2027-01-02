// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package drive is an opened vault: rclone's virtual file system (VFS) on
// top of the decrypted vault. The VFS reads in growing chunks, reads ahead
// and, for vaults in a remote, caches on disk; it gives every file as a
// handle that can seek, which is what a video player needs to jump.
package drive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/filter"
	"github.com/rclone/rclone/fs/rc"
	"github.com/rclone/rclone/fs/walk"
	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscache/writeback"
	"github.com/rclone/rclone/vfs/vfscommon"

	"github.com/burnersen/CryptCentral/internal/oldname"
)

// ErrBadPath: a path from the page that leaves the vault or is malformed.
var ErrBadPath = errors.New("invalid path")

// Drive is one opened vault.
type Drive struct {
	vfs    *vfs.VFS
	f      fs.Fs  // the vault as the page changes it
	guard  *Guard // of a whole disk (disk.go); nil: a vault or a folder
	plain  string // the folder on the disk, for one without encryption (plain.go); "": a vault
	reads  *reads // the downloads of the VFS and who waits for them (reading.go); nil: a folder of this computer
	opened time.Time
	// sending counts the uploads of the page (Upload) on their way into
	// the vault now. They do not go through the VFS, so its cache does
	// not count them; the status adds them (the tray, the end, the update).
	sending atomic.Int32
	sizes   sizes // counted folder sizes (sizes.go)
	// follower listens to the cloud's reports of changes (notify.go).
	follower *follower
	news     news                      // the changes counted for waiting pages (notify.go)
	index    *index                    // of the search (index.go)
	disk     atomic.Pointer[DiskIndex] // the one of a disk (diskindex.go); nil: none
}

// Sending is the number of uploads of the page on their way into the vault.
func (d *Drive) Sending() int { return int(d.sending.Load()) }

// Open puts a VFS on the vault f. ctx must live as long as the drive.
func Open(ctx context.Context, f fs.Fs, opt vfscommon.Options) (*Drive, error) {
	// The check file stays in the vault but is not shown: people took it
	// for clutter in the old CryptBridge's drives. The filter is the VFS's
	// own (vfs.New copies it from ctx), so page and drive both skip it.
	fi, err := filter.NewFilter(nil)
	if err == nil {
		if _, plain := f.(localFolder); !plain {
			err = errors.Join(fi.AddRule("- /"+checkFile), fi.AddRule("- /"+oldname.CheckFile))
		}
	}
	if err != nil {
		return nil, err
	}
	o := opt
	d := &Drive{f: noTrash{f, newPartials()}, opened: time.Now()} // no desktop trash inside (notrash.go)
	if l, ok := f.(localFolder); ok {
		d.f, d.plain, d.guard = f, l.dir, l.guard
	}
	d.index = newIndex(ctx, d)
	seen := d.f
	if d.guard != nil {
		seen = diskView{f.(localFolder)}
	}
	if o.CacheMode == vfscommon.CacheModeFull { // a cloud
		d.reads = &reads{streams: o.ChunkStreams, ahead: int64(o.ReadAhead), files: map[string]*fileReads{}, onChange: d.index.mark}
		seen = cloud{Fs: d.f, r: d.reads}
		if o.ChunkStreams > 1 {
			// reading.go asks for the parts of a file itself.
			o.ChunkStreams, o.ChunkSize = 0, -1
		}
	}
	d.vfs = vfs.New(filter.ReplaceConfig(ctx, fi), seen, &o)
	d.follow(ctx, f, time.Duration(o.PollInterval))
	return d, nil
}

// VFS is the file system of the drive, which a mounted drive letter or
// folder shares with the page.
func (d *Drive) VFS() *vfs.VFS { return d.vfs }

// Close stops the VFS: waits briefly for writes, then ends its work.
//
// The cache holds what was read and written, decrypted. It is removed,
// unless files in it still wait for their upload: those stay and go into
// the vault when it is opened next (rclone queues them again then).
func (d *Drive) Close() {
	d.follower.stop()
	d.index.cancel()
	d.KeepDiskIndex(nil)
	d.vfs.WaitForWriters(10 * time.Second)
	waiting := d.Waiting()
	d.vfs.Shutdown()
	if waiting > 0 {
		return
	}
	// With a time limit: a file a film still reads can keep the clean-up
	// waiting, and the program must end.
	done := make(chan struct{})
	go func() {
		_ = d.vfs.CleanUp() // ignore: cache files that remain are removed on the next start
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

// Abandon closes the vault at once, without waiting for writes or uploads,
// because its folder is gone (a stick was pulled): an upload now would
// make the folder anew where it was. What waits stays in the cache.
func (d *Drive) Abandon() {
	d.follower.stop()
	d.index.cancel()
	d.KeepDiskIndex(nil)
	d.vfs.Shutdown()
}

// waitingFiles returns the path of every file that waits for its upload
// or is on its way: the cloud does not list these yet.
func (d *Drive) waitingFiles() []string {
	call := rc.Calls.Get("vfs/queue")
	if call == nil {
		return nil
	}
	out, err := call.Fn(context.Background(), rc.Params{"fs": fs.ConfigString(d.vfs.Fs())})
	if err != nil {
		return nil
	}
	queue, ok := out["queue"].([]writeback.QueueInfo)
	if !ok {
		return nil
	}
	files := make([]string, 0, len(queue))
	for _, q := range queue {
		files = append(files, q.Name)
	}
	return files
}

// waitingDirs returns every folder that holds, at any depth, a file
// waiting for its upload, the top ("") included when there is one.
func (d *Drive) waitingDirs() []string {
	files := d.waitingFiles()
	if len(files) == 0 {
		return nil
	}
	seen := map[string]bool{"": true}
	for _, name := range files {
		for dir := parentOf(name); dir != "" && !seen[dir]; dir = parentOf(dir) {
			seen[dir] = true
		}
	}
	dirs := make([]string, 0, len(seen))
	for dir := range seen {
		dirs = append(dirs, dir)
	}
	return dirs
}

// Waiting counts the files that are not in the vault yet: being uploaded,
// waiting for it, or failed and tried again.
func (d *Drive) Waiting() int {
	cache, ok := d.vfs.Stats()["diskCache"].(rc.Params)
	if !ok {
		return 0
	}
	n := 0
	for _, key := range []string{"uploadsInProgress", "uploadsQueued", "erroredFiles"} {
		if v, ok := cache[key].(int); ok {
			n += v
		}
	}
	return n
}

// Clean checks a path from the page: slash separated, relative to the top
// of the vault, no "..", no empty parts. "" is the top.
func Clean(p string) (string, error) {
	p = strings.Trim(p, "/")
	if p == "" {
		return "", nil
	}
	if strings.ContainsAny(p, "\\\x00") {
		return "", ErrBadPath
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." {
			return "", ErrBadPath
		}
	}
	return p, nil
}

// MustClean is Clean for a path checked before: a bad one becomes "".
func MustClean(p string) string {
	c, err := Clean(p)
	if err != nil {
		return ""
	}
	return c
}

// Entry is a file or folder of a vault, as the page sees it.
type Entry struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	Dir      bool      `json:"dir"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	Kind     string    `json:"kind"`
	Hidden   bool      `json:"hidden,omitempty"` // of a disk: the system would not show it
	Link     bool      `json:"link,omitempty"`   // of a disk: it lies elsewhere
}

func entryOf(dir string, fi os.FileInfo) Entry {
	e := Entry{Name: fi.Name(), Path: path.Join(dir, fi.Name()), Dir: fi.IsDir(), Modified: fi.ModTime()}
	if e.Dir {
		e.Kind = "folder"
	} else {
		e.Size = fi.Size()
		e.Kind = KindOf(e.Name)
	}
	return e
}

// List returns the entries of a folder, folders first, then by name. The
// check file and the trash of the vault are left out: they are no files
// of the user (the trash has its own list).
func (d *Drive) List(dir string) ([]Entry, error) {
	all, err := d.ListAll(dir)
	return slices.DeleteFunc(all, func(e Entry) bool { return e.Hidden }), err
}

// ListAll is List with what the system hides, marked as Hidden (a disk).
func (d *Drive) ListAll(dir string) ([]Entry, error) {
	dir, err := Clean(dir)
	if err != nil {
		return nil, err
	}
	if d.guard != nil {
		// A disk is as it is now, whatever other programs did to it: it is
		// read in a moment, so nothing kept is shown.
		if root, err := d.vfs.Root(); err == nil {
			stale(root, dir)
		}
	}
	infos, err := d.vfs.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(infos))
	marks := d.marks(dir)
	for _, fi := range infos {
		if d.hidden(dir, fi.Name()) {
			continue
		}
		e, m := entryOf(dir, fi), marks(fi.Name())
		e.Hidden, e.Link = m.hidden, m.link
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// Stat returns one entry.
func (d *Drive) Stat(p string) (Entry, error) {
	p, err := Clean(p)
	if err != nil {
		return Entry{}, err
	}
	node, err := d.vfs.Stat(p)
	if err != nil {
		return Entry{}, err
	}
	return entryOf(path.Dir("/" + p)[1:], node), nil
}

// File is a file opened for reading, with seeking.
type File interface {
	io.ReadSeekCloser
	io.ReaderAt
}

// OpenFile opens a file for reading.
func (d *Drive) OpenFile(p string) (File, os.FileInfo, error) { return d.open(p, false) }

// OpenBehind opens a file for a job in the background: as OpenFile, but its
// downloads leave the line to a player that waits (reading.go).
func (d *Drive) OpenBehind(p string) (File, os.FileInfo, error) { return d.open(p, true) }

// GiveWay is r for a job that sends it to the cloud: it slows down while a
// player waits.
func (d *Drive) GiveWay(ctx context.Context, r io.Reader) io.Reader {
	if d.reads == nil {
		return r
	}
	return yielding{ctx, d.reads, r}
}

type yielding struct {
	ctx context.Context
	r   *reads
	in  io.Reader
}

func (y yielding) Read(b []byte) (int, error) {
	n, err := y.in.Read(b)
	y.r.hold(y.ctx, n)
	return n, err
}

func (d *Drive) open(p string, behind bool) (File, os.FileInfo, error) {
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
	h, err := d.vfs.OpenFile(p, os.O_RDONLY, 0)
	if err != nil {
		return nil, nil, err
	}
	if d.reads != nil {
		return d.reads.follow(node.Path(), h, behind), node, nil
	}
	return h, node, nil
}

// Refresh forgets the cached listings, so the next listing reads the
// folders afresh (after changes made outside, for example by the cloud app).
func (d *Drive) Refresh() {
	d.vfs.FlushDirCache()
	// FlushDirCache keeps every folder above a file that waits for its
	// upload as it was (rclone's virtual entries): mark those stale too,
	// or one waiting file hides every change made elsewhere (0.29.14).
	if root, err := d.vfs.Root(); err == nil {
		for _, dir := range d.waitingDirs() {
			stale(root, dir)
		}
	}
	d.sizes.mu.Lock()
	d.sizes.m = nil
	d.sizes.mu.Unlock()
	d.index.changed()
	d.news.bump() // pages showing this vault look again
}

// Count is what a folder holds, counted through all its subfolders.
type Count struct {
	Files   int   `json:"files"`
	Folders int   `json:"folders"`
	Bytes   int64 `json:"bytes"`
	// Partial: the time ran out before every subfolder was read.
	Partial bool `json:"partial"`
}

// CountDir counts the files, folders and bytes under dir (the window
// "Info" and the folder sizes of the page). It asks the cloud for the whole
// tree in one listing where the cloud can (rclone's ListR: pCloud, Google
// Drive, OneDrive; one request per folder shown, not one per subfolder),
// else folder by folder. It stops when ctx ends and says so in Partial.
func (d *Drive) CountDir(ctx context.Context, dir string) (Count, error) {
	var c Count
	err := d.walk(ctx, dir, walk.ListAll, func(entries fs.DirEntries) error {
		for _, e := range entries {
			if d.notCounted(e.Remote()) {
				continue
			}
			switch x := e.(type) {
			case fs.Directory:
				c.Folders++
			case fs.Object:
				c.Files++
				if s := x.Size(); s > 0 {
					c.Bytes += s
				}
			}
		}
		return nil
	})
	if err != nil {
		if ctx.Err() != nil {
			c.Partial = true
			return c, nil
		}
		return c, err
	}
	return c, nil
}

// AllFiles hands every file below dir to add, in no order. It asks for the
// whole tree in one listing where the cloud can, as CountDir does. When ctx
// ends before everything was read it says so in partial.
func (d *Drive) AllFiles(ctx context.Context, dir string, add func(Entry)) (partial bool, err error) {
	err = d.walk(ctx, dir, walk.ListObjects, func(entries fs.DirEntries) error {
		for _, e := range entries {
			x, ok := e.(fs.Object)
			if !ok || d.notCounted(x.Remote()) {
				continue
			}
			name := path.Base(x.Remote())
			add(Entry{Name: name, Path: x.Remote(), Size: x.Size(), Modified: x.ModTime(ctx), Kind: KindOf(name)})
		}
		return nil
	})
	if err != nil && ctx.Err() != nil {
		return true, nil
	}
	return false, err
}
