// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

// No desktop trash inside a vault (0.29.13, decided with the user: deleting
// is for good, the cloud keeps its own trash). A file manager on Linux
// (Thunar, Nautilus: GIO) that deletes on a drive outside the home folder
// moves the file into a trash folder at the top of that drive, ".Trash-UID"
// (or ".Trash" when one is there). On a vault that kept every "deleted"
// file, encrypted, in the vault and in the cloud. The VFS of a vault
// therefore gets its file system through noTrash, which refuses to make
// such a folder at the top: the file manager then finds no trash, asks
// once and deletes for good. Folders of that kind made before are removed
// when the vault opens (DropTrashes), with the trash of the first
// CryptBridge (.trash).

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/operations"

	"github.com/burnersen/CryptCentral/internal/oldname"
	"github.com/burnersen/CryptCentral/internal/vault"
)

// noTrash is the file system of a vault as its VFS sees it: everything as
// f, but no trash folder at the top and no half uploads left behind.
type noTrash struct {
	fs.Fs
	half *partials // the uploads on their way (partial.go)
}

// Mkdir refuses the trash folders of file managers at the top.
func (n noTrash) Mkdir(ctx context.Context, dir string) error {
	if desktopTrash(dir) {
		return os.ErrPermission
	}
	return n.Fs.Mkdir(ctx, dir)
}

// Features are those of f; a folder still moves in one step.
func (n noTrash) Features() *fs.Features {
	ft := *n.Fs.Features()
	ft.DirMove, ft.Move, ft.ListP = dirMove(ft.DirMove), n.move(ft.Move), n.listP(ft.ListP)
	return &ft
}

// desktopTrash reports whether p is a trash folder of a file manager at the
// top of a vault: ".Trash" or ".Trash-" and a number (the user id).
func desktopTrash(p string) bool {
	if p == ".Trash" {
		return true
	}
	uid, ok := strings.CutPrefix(p, ".Trash-")
	if !ok || uid == "" {
		return false
	}
	for _, c := range uid {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// DropTrashes removes the trash folders at the top of the vault: those of
// file managers and the one of the first CryptBridge. Their files were
// deleted by the user; the cloud's own trash still has them. It gives the
// names of what was removed. With the same look at the top, the check file
// of a version before 1.0.0 becomes the one of today.
func (d *Drive) DropTrashes(ctx context.Context) ([]string, error) {
	if d.Plain() {
		return nil, nil // the trash of the computer, in use
	}
	f := d.Fs()
	entries, err := f.List(ctx, "")
	if err != nil {
		return nil, err
	}
	var gone []string
	var errs []error
	for _, e := range entries {
		name := e.Remote()
		if old, ok := e.(fs.Object); ok && name == oldname.CheckFile {
			if err := vault.RenewCheckFile(ctx, f, old); err != nil {
				errs = append(errs, err) // it stays as it is until the next time
				continue
			}
			gone = append(gone, name)
			continue
		}
		if _, ok := e.(fs.Directory); !ok || (name != TrashDir && !desktopTrash(name)) {
			continue
		}
		if err := operations.Purge(ctx, f, name); err != nil {
			errs = append(errs, err)
			continue
		}
		gone = append(gone, name)
	}
	if len(gone) > 0 {
		d.forget("", true)
		d.forgetSizes("")
	}
	return gone, errors.Join(errs...)
}
