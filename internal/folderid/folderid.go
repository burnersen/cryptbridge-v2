// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package folderid tells folders apart that have the same path: the vault
// on a USB stick and its copy on another stick that got the same drive
// letter, or a vault folder that was moved away and replaced. The program
// remembers the ID of the folder a vault was last opened in and asks
// before it works on another one (as CryptBridge does), so two copies do
// not drift apart unnoticed.
//
// Windows: the serial number of the volume and the file index of the
// folder, which stay the same when the stick is plugged in again, also
// under another letter. Linux: the UUID of the file system (FAT and exFAT
// sticks give no stable inode numbers there, so the folder itself is not
// told apart from a replacement on the same stick).
package folderid

import (
	"errors"
	"io/fs"
)

// ID identifies a folder. Comparable reports whether the ID can be
// trusted to tell copies apart: only on disks and sticks, not on network
// drives or the virtual drives of cloud apps, which may change their
// serial number at every start.
type ID struct {
	Volume     string `json:"volume"`
	Index      uint64 `json:"index,omitempty"`
	Comparable bool   `json:"-"`
}

// Same reports whether a and b are the very same folder.
func (a ID) Same(b ID) bool { return a.Volume == b.Volume && a.Index == b.Index }

// ErrMissing: the folder or its disk is not there (a stick that is not
// plugged in, a card reader without a card).
var ErrMissing = fs.ErrNotExist

// Of returns the ID of the folder at path. A missing folder or disk gives
// an error that matches ErrMissing.
func Of(path string) (ID, error) {
	id, err := of(path)
	if err != nil && errors.Is(err, fs.ErrNotExist) {
		return ID{}, err
	}
	return id, err
}
