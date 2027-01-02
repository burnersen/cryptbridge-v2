// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package watchdir

import "context"

// Watcher is a watched folder.
type Watcher struct{}

// Open begins to watch root: what changes from now on is reported by Run.
func Open(string) (*Watcher, error) { return nil, ErrNone }

// Run hands the changes to fn until ctx ends or the folder is gone. lost:
// there were too many, and some are not among them.
func (*Watcher) Run(context.Context, func(changes []Change, lost bool)) error { return ErrNone }
