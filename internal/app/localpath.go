// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"errors"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// LocalPath is where file or folder p of the vault, folder or disk id lies
// for the other programs of this computer (0.67): on the disk, or on the
// drive a vault is connected as. A vault without a drive has no such place.
func (a *App) LocalPath(id, p string) (string, error) {
	d, err := a.Drive(id)
	if err != nil {
		return "", err
	}
	if p, err = drive.Clean(p); err != nil {
		return "", err
	}
	if p != "" {
		if _, err := d.Stat(p); errors.Is(err, fs.ErrNotExist) {
			return "", drive.ErrNotFound
		} else if err != nil {
			return "", err
		}
	}
	if d.Plain() {
		return d.LocalPath(p)
	}
	point := a.driveOf(id)
	if point == "" {
		return "", userr.New(http.StatusConflict, "Other programs reach this vault only as a drive.", "Connect it first: \"Connect as drive\" on its card on the start page.")
	}
	if len(point) == 2 && point[1] == ':' {
		point += `\`
	}
	return filepath.Join(point, filepath.FromSlash(p)), nil
}

// Find is the way back (0.70, "Open with" in the Explorer): the file or
// folder at path of this computer as the page names it. On the drive of a
// vault it is that of the vault, everywhere else that of the disk.
func (a *App) Find(path string) (id, p string, dir bool, err error) {
	if !filepath.IsAbs(path) {
		return "", "", false, drive.ErrNotFound
	}
	path = filepath.Clean(path)
	inside := func(root string) (string, bool) {
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", false
		}
		if rel == "." {
			rel = ""
		}
		return filepath.ToSlash(rel), true
	}
	a.mu.Lock()
	for vault, m := range a.mounts {
		point := m.Point
		if len(point) == 2 && point[1] == ':' {
			point += `\`
		}
		if rel, ok := inside(point); ok {
			id, p = vault, rel
		}
	}
	a.mu.Unlock()
	if id == "" {
		if id = diskID(path); a.opt.DiskRoot != "" { // on Windows, too
			id = diskRoot
		}
		root := a.rootOfDisk(id)
		rel, ok := inside(root)
		if root == "" || !ok {
			return "", "", false, userr.New(http.StatusNotFound, "This place is on no drive of this computer.", "A folder of the network needs a drive letter first.")
		}
		p = rel
	}
	if p == "" {
		return id, "", true, nil
	}
	d, err := a.Drive(id)
	if err != nil {
		return "", "", false, err
	}
	node, err := d.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", "", false, drive.ErrNotFound
	} else if err != nil {
		return "", "", false, err
	}
	return id, p, node.Dir, nil
}
