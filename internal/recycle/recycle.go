// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package recycle moves files and folders of this computer into its trash:
// the recycle bin of Windows, the trash of the desktop on Linux (the
// specification of freedesktop.org, which Nautilus, Thunar and Dolphin
// read). Only for the folders without encryption (drive.LocalFolder); in a
// vault deleting is for good.
package recycle

import "errors"

// ErrNoTrash: the place has no trash (a network drive, most USB sticks).
var ErrNoTrash = errors.New("no trash for this place")

// Has reports whether what lies in the folder dir can go into the trash.
func Has(dir string) bool { return has(dir) }

// Move moves the file or folder path into the trash. It never deletes: on
// any error path is where it was.
func Move(path string) error { return move(path) }
