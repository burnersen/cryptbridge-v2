// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"context"
	"strings"
	"sync"
	"time"
)

// sizeLife is how long a counted folder size is kept when nothing in it
// changes through the program (a change on the drive or in WebDAV is seen
// after this time at the latest).
const sizeLife = time.Hour

// sizes keeps the counted sizes of folders (the column of the page), so
// the cloud is asked once per folder, not at every look at a list.
type sizes struct {
	mu sync.Mutex
	m  map[string]sizeEntry
}

type sizeEntry struct {
	c  Count
	at time.Time
}

// FolderSize gives the size of dir: from what was counted before, else
// counted now (CountDir) and kept unless the time ran out.
func (d *Drive) FolderSize(ctx context.Context, dir string) (Count, error) {
	d.sizes.mu.Lock()
	e, ok := d.sizes.m[dir]
	d.sizes.mu.Unlock()
	if ok && time.Since(e.at) < sizeLife {
		return e.c, nil
	}
	c, err := d.CountDir(ctx, dir)
	if err != nil || c.Partial {
		return c, err
	}
	d.sizes.mu.Lock()
	if d.sizes.m == nil {
		d.sizes.m = map[string]sizeEntry{}
	}
	d.sizes.m[dir] = sizeEntry{c: c, at: time.Now()}
	d.sizes.mu.Unlock()
	return c, nil
}

// forgetSizes drops the kept sizes a change of paths touches: the folders
// above them and the folders in them. All others stay.
func (d *Drive) forgetSizes(paths ...string) {
	defer d.news.bump() // every change ends here: pages showing this vault look again
	d.index.mark(paths...)
	d.sizes.mu.Lock()
	defer d.sizes.mu.Unlock()
	for k := range d.sizes.m {
		for _, p := range paths {
			if within(p, k) || within(k, p) {
				delete(d.sizes.m, k)
				break
			}
		}
	}
}

// within reports whether p is dir or lies in it ("" is the top).
func within(p, dir string) bool {
	return dir == "" || p == dir || strings.HasPrefix(p, dir+"/")
}
