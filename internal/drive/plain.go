// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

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
	"strings"

	_ "github.com/rclone/rclone/backend/local" // the folders of this computer
	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/lib/encoder"

	"github.com/burnersen/cryptbridge-v2/internal/recycle"
)

// localFolder is an ordinary folder of this computer as a file system,
// without the folders of the system at its top.
type localFolder struct {
	rfs.Fs
	dir string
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
	entries, err := l.Fs.List(ctx, dir)
	if dir != "" {
		return entries, err
	}
	kept := entries[:0]
	for _, e := range entries {
		if !systemFolder(e.Remote()) {
			kept = append(kept, e)
		}
	}
	return kept, err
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
	return filepath.Join(d.plain, filepath.FromSlash(encoder.OS.FromStandardPath(p)))
}

// deletePlain puts one file or folder into the trash of the computer, or
// deletes it where there is none. Whoever asks the user before says which
// of both it will be (recycle.Has).
func (d *Drive) deletePlain(p string) error {
	full := d.diskPath(p)
	_, err := os.Lstat(full)
	defer d.forget(parentOf(p), true)
	defer d.forget(p, true)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !recycle.Has(filepath.Dir(full)) {
		return os.RemoveAll(full) // does not follow links
	}
	return recycle.Move(full)
}

// hidden reports whether the entry name of the folder dir is not shown.
func (d *Drive) hidden(dir, name string) bool {
	if d.Plain() {
		return clutter(name) || (dir == "" && systemFolder(name))
	}
	return dir == "" && (name == checkFile || name == TrashDir)
}

// protected are the paths the user can not change.
func (d *Drive) protected(p string) bool {
	if d.Plain() {
		return p == "" || systemFolder(path.Clean(p))
	}
	return protected(p)
}

// Internal reports whether p is no file of the user: the check file or in
// the trash. Never shown or changed from outside (WebDAV).
func (d *Drive) Internal(p string) bool { return p != "" && d.protected(p) }

// bare is the file system below the program's own layers.
func bare(f rfs.Fs) rfs.Fs {
	for {
		switch x := f.(type) {
		case noTrash:
			f = x.Fs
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
