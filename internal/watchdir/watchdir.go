// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package watchdir tells what changes in a folder and in all folders below
// it, as the system reports it (0.69, for the index of the search over the
// whole computer). Only Windows can do that for a whole drive without
// rights of an administrator; elsewhere Open says ErrNone.
package watchdir

import "errors"

// ErrNone: this system or this drive reports nothing.
var ErrNone = errors.New("changes are not reported here")

// Change is one report. Path is relative to the watched folder, as the
// system writes it.
type Change struct {
	Path string
	// Came: an entry with this name is new here; a folder may have come with
	// all that is in it, and nothing else is reported about that.
	Came bool
}
