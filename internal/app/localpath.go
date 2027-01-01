// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package app

import (
	"errors"
	"io/fs"
	"net/http"
	"path/filepath"

	"github.com/burnersen/cryptbridge-v2/internal/drive"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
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
