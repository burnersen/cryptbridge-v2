// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package drive

import (
	"context"
	"path"
	"sort"
	"strings"
)

// Limits of a search through all subfolders. A vault in a cloud lists every
// folder over the network; these keep a search from running for minutes.
const (
	SearchMaxHits    = 500
	searchMaxEntries = 100000
)

// SearchResult are the hits of a search.
type SearchResult struct {
	Hits      []Entry `json:"hits"`
	Truncated bool    `json:"truncated"` // stopped at a limit; there may be more
}

// Search looks for names in dir and, with deep, in all folders below it;
// the query is read by ParseQuery (query.go).
// Folders come first, then files, each sorted by path.
func (d *Drive) Search(ctx context.Context, dir, query string, deep bool) (SearchResult, error) {
	var res SearchResult
	dir, err := Clean(dir)
	if err != nil {
		return res, err
	}
	q := ParseQuery(query)
	if q.Empty() {
		return res, nil
	}
	seen := 0
	queue := []string{dir}
	for len(queue) > 0 {
		if ctx.Err() != nil {
			res.Truncated = true
			break
		}
		current := queue[0]
		queue = queue[1:]
		entries, err := d.List(current)
		if err != nil {
			if current == dir {
				return res, err
			}
			continue // a folder that vanished meanwhile: search on
		}
		for _, e := range entries {
			seen++
			if q.Match(e) {
				res.Hits = append(res.Hits, e)
			}
			if e.Dir && deep {
				queue = append(queue, path.Join(current, e.Name))
			}
		}
		if len(res.Hits) >= SearchMaxHits || seen >= searchMaxEntries {
			res.Truncated = len(queue) > 0 || len(res.Hits) > SearchMaxHits
			break
		}
	}
	if len(res.Hits) > SearchMaxHits {
		res.Hits = res.Hits[:SearchMaxHits]
	}
	sort.SliceStable(res.Hits, func(i, j int) bool {
		if res.Hits[i].Dir != res.Hits[j].Dir {
			return res.Hits[i].Dir
		}
		return strings.ToLower(res.Hits[i].Path) < strings.ToLower(res.Hits[j].Path)
	})
	return res, nil
}
