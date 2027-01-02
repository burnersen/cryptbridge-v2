// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

// Folders without encryption (0.42, the user's wish: everything the page
// can do with a vault, also for the ordinary folders of this computer).
//
// Such a folder is opened through the same Drive as a vault, only the
// file system below it is another one: rclone's local backend instead of
// crypt. Copying into a vault therefore encrypts by itself. Three things
// differ, and all of them hang on Drive.plain:
//
//   - Deleting goes into the trash of the computer (package recycle); for
//     good only where a place has none.
//   - The trash folders in it are the user's and in use: they are never
//     removed (DropTrashes) and never shown.
//   - Nothing in it belongs to the program: no check file, no .trash.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	_ "github.com/rclone/rclone/backend/local" // the folders of this computer
	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/walk"

	"github.com/burnersen/CryptCentral/internal/recycle"
)

// localFolder is an ordinary folder of this computer as a file system,
// without the folders of the system at its top.
type localFolder struct {
	rfs.Fs
	dir    string
	guard  *Guard // a whole disk (disk.go); nil: a folder
	follow rfs.Fs // of a disk: the same, but links lead where they lead
}

// LocalFolder opens the folder dir of this computer without encryption.
// Links in it are left out: they may lead anywhere, also in circles.
func LocalFolder(ctx context.Context, dir string) (rfs.Fs, error) {
	st, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, rfs.ErrorDirNotFound
		}
		return nil, err
	}
	if !st.IsDir() {
		return nil, rfs.ErrorIsFile
	}
	f, err := rfs.NewFs(ctx, ":local,skip_links=true:"+dir)
	if err != nil {
		return nil, err
	}
	return localFolder{Fs: f, dir: dir}, nil
}

func (l localFolder) List(ctx context.Context, dir string) (rfs.DirEntries, error) {
	if l.guard != nil {
		entries, err := l.listDisk(ctx, dir, false)
		return l.withoutSystem(dir, entries), err
	}
	entries, err := l.Fs.List(ctx, dir)
	return l.withoutSystem(dir, entries), err
}

func (l localFolder) withoutSystem(dir string, entries rfs.DirEntries) rfs.DirEntries {
	if dir != "" {
		return entries
	}
	kept := entries[:0]
	for _, e := range entries {
		if !systemFolder(e.Remote()) {
			kept = append(kept, e)
		}
	}
	return kept
}

// Features are those of the local backend; listing goes through List.
func (l localFolder) Features() *rfs.Features {
	ft := *l.Fs.Features()
	ft.ListP, ft.ListR = nil, nil
	ft.DirMove = dirMove(ft.DirMove)
	return &ft
}

// systemFolder reports whether p is, or lies in, a folder at the top that
// Windows or the desktop keeps for itself.
func systemFolder(p string) bool {
	top, _, _ := strings.Cut(p, "/")
	return strings.EqualFold(top, "$RECYCLE.BIN") || strings.EqualFold(top, "System Volume Information") || desktopTrash(top)
}

// clutter are the small files Windows and macOS leave everywhere.
func clutter(name string) bool {
	switch strings.ToLower(name) {
	case "desktop.ini", "thumbs.db", ".ds_store":
		return true
	}
	return false
}

// Plain reports whether this is a folder without encryption.
func (d *Drive) Plain() bool { return d.plain != "" }

// HasTrash reports whether what is deleted here goes into the trash of the
// computer.
func (d *Drive) HasTrash() bool { return d.Plain() && recycle.Has(d.plain) }

// diskPath is where p lies on the disk (a folder without encryption).
func (d *Drive) diskPath(p string) string {
	return fullPath(d.plain, p)
}

// LocalPath is the same for the other programs of this computer; the folder
// of the program stays closed.
func (d *Drive) LocalPath(p string) (string, error) {
	if !d.Plain() {
		return "", ErrNotFound
	}
	if d.closed(p) {
		return "", d.refused()
	}
	return d.diskPath(p), nil
}

// deletePlain puts one file or folder into the trash of the computer, or
// deletes it where there is none. Whoever asks the user before says which
// of both it will be (recycle.Has).
func (d *Drive) deletePlain(p string) error {
	full := d.diskPath(p)
	st, err := os.Lstat(full)
	defer d.forget(parentOf(p), true)
	defer d.forget(p, true)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if runtime.GOOS == "windows" && isLink(full, st.Mode()) {
		return os.Remove(full) // the link alone: the shell might follow it
	}
	if !recycle.Has(filepath.Dir(full)) {
		return os.RemoveAll(full) // does not follow links
	}
	return recycle.Move(full)
}

// hidden reports whether the entry name of the folder dir is not shown.
func (d *Drive) hidden(dir, name string) bool {
	if d.Plain() {
		return (d.guard == nil && clutter(name)) || (dir == "" && systemFolder(name))
	}
	return dir == "" && (isCheckFile(name) || name == TrashDir)
}

// protected are the paths the user can not change.
func (d *Drive) protected(p string) bool {
	if d.guard != nil {
		return p == "" || d.diskProtected(p)
	}
	if d.Plain() {
		return p == "" || systemFolder(path.Clean(p))
	}
	return protected(p)
}

// Internal reports whether p is no file of the user: the check file or in
// the trash. Never shown or changed from outside (WebDAV).
func (d *Drive) Internal(p string) bool {
	if d.guard != nil {
		return d.diskInternal(p)
	}
	return p != "" && d.protected(p)
}

// closed reports whether nothing may be put into the folder p.
func (d *Drive) closed(p string) bool {
	if d.guard != nil {
		return d.diskClosed(p)
	}
	return d.Internal(p)
}

// mayNotLeave reports whether p is not moved, or not copied, elsewhere.
func (d *Drive) mayNotLeave(p string, moving bool) bool {
	if d.guard != nil && !moving {
		return p == "" || d.Internal(p) || d.ofSystem(p)
	}
	return d.protected(p)
}

// refused is the error for a protected path.
func (d *Drive) refused() error {
	if d.guard != nil {
		return ErrDiskProtected
	}
	return ErrProtected
}

// notCounted are the paths that do not count as the user's files.
func (d *Drive) notCounted(p string) bool {
	if d.Plain() {
		return systemFolder(p)
	}
	return protected(p)
}

// walk hands everything below dir to fn, in one listing where the cloud
// can; of a disk only the files the user sees, unless folders count too.
func (d *Drive) walk(ctx context.Context, dir string, what walk.ListType, fn func(rfs.DirEntries) error) error {
	if d.guard == nil {
		return walk.ListR(ctx, d.Fs(), dir, true, -1, what, fn)
	}
	return d.walkDisk(ctx, dir, what == walk.ListAll, false, fn)
}

// bare is the file system below the program's own layers.
func bare(f rfs.Fs) rfs.Fs {
	for {
		switch x := f.(type) {
		case noTrash:
			f = x.Fs
		case diskView:
			f = x.localFolder
		case localFolder:
			f = x.Fs
		case cloud:
			f = x.Fs
		default:
			return f
		}
	}
}

// dirMove moves a folder in one step. The backend takes only a file system
// of its own kind as the source: without bare, every folder went file by
// file (since 0.29.13).
func dirMove(do func(context.Context, rfs.Fs, string, string) error) func(context.Context, rfs.Fs, string, string) error {
	if do == nil {
		return nil
	}
	return func(ctx context.Context, src rfs.Fs, from, to string) error { return do(ctx, bare(src), from, to) }
}
