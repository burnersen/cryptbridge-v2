// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package drive

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/rclone/rclone/fs"
)

// Limits of a search. The first answer has at most SearchFirstHits, so it is
// quick while one types; the page asks for all right after (0.58), at most
// SearchMaxHits, as many as one action takes. searchMaxEntries is for
// walkSearch, which asks folder by folder.
const (
	SearchFirstHits  = 500
	SearchMaxHits    = 10000
	searchMaxEntries = 100000
)

// SearchHow is how a search is done.
type SearchHow struct {
	Deep  bool   // also in all folders below
	Sort  string // as the page names its orders ("size-desc"); decides what is shown when there is too much
	Mixed bool   // folders among the files, not before them
	All   bool   // up to SearchMaxHits, not only the first
	// Hidden: also what the system hides (a disk).
	Hidden bool
	May    func(p string) bool // nil: everything may be seen
	// Overview tells whether a film has its overview (overview:yes, overview:no);
	// nil: none has.
	Overview func(Entry) bool
}

func (how SearchHow) most() int {
	if how.All {
		return SearchMaxHits
	}
	return SearchFirstHits
}

// SearchResult are the hits of a search.
type SearchResult struct {
	Hits      []Entry `json:"hits"`
	Found     int     `json:"found"`     // how many there are
	Truncated bool    `json:"truncated"` // not all are in Hits, or not all of the vault was looked at
	Updating  bool    `json:"updating"`  // the index is being read: ask again in a moment
	Files     int     `json:"files"`     // how many entries the index knows
}

// takes is what decides beside the query itself.
func (how SearchHow) takes(q *Query, e Entry) bool {
	if how.May != nil && !how.May(e.Path) {
		return false
	}
	return q.overview == "" || (how.Overview != nil && how.Overview(e)) == (q.overview == "yes")
}

// Search looks for names in dir and, with Deep, in all folders below it;
// the query is read by ParseQuery (query.go). It looks into the index
// (index.go) and never waits long.
func (d *Drive) Search(ctx context.Context, dir, query string, how SearchHow) (SearchResult, error) {
	var res SearchResult
	dir, err := Clean(dir)
	if err != nil {
		return res, err
	}
	q := ParseQuery(query)
	if q.Empty() {
		return res, nil
	}
	if d.guard != nil && how.Deep {
		return d.searchDisk(ctx, dir, q, how)
	}
	if !how.Deep && (!q.NeedsTree() || d.guard != nil) {
		entries, err := d.ListAll(dir)
		if err != nil {
			return res, err
		}
		for _, e := range entries {
			if (how.Hidden || !e.Hidden) && q.Match(e) && how.takes(q, e) {
				res.Hits = append(res.Hits, e)
			}
		}
		how.cut(&res)
		return res, nil
	}
	if res.Updating, err = d.index.ready(ctx); err != nil {
		fs.Logf(nil, "search: the vault could not be read in one go, looking folder by folder: %v", err)
		return d.walkSearch(ctx, dir, q, how)
	}
	if dir != "" && !d.index.knows(dir) {
		if _, err := d.List(dir); err != nil {
			return res, err
		}
		return d.walkSearch(ctx, dir, q, how) // new, and not read yet
	}
	d.index.each(dir, func(in string, x indexed, empty bool) {
		if !how.Deep && in != dir {
			return
		}
		e := x.entry(in)
		if q.match(e, in, x.fold, empty) && how.takes(q, e) {
			res.Hits = append(res.Hits, e)
		}
	})
	d.index.mu.RLock()
	res.Files, res.Truncated = d.index.count, d.index.partial
	d.index.mu.RUnlock()
	how.cut(&res)
	return res, nil
}

// WarmSearch gets the index ready, so the first search has it.
func (d *Drive) WarmSearch() {
	if d.guard != nil {
		return // a disk has no index
	}
	go func() { _, _ = d.index.ready(d.index.ctx) }() // ignore: the search says it
}

// walkSearch looks folder by folder, for a vault that does not let itself be
// read in one go.
func (d *Drive) walkSearch(ctx context.Context, dir string, q *Query, how SearchHow) (SearchResult, error) {
	var res SearchResult
	seen := 0
	queue := []string{dir}
	for len(queue) > 0 {
		if ctx.Err() != nil || len(res.Hits) >= how.most() || seen >= searchMaxEntries {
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
			if q.Match(e) && how.takes(q, e) {
				res.Hits = append(res.Hits, e)
			}
			if e.Dir && how.Deep {
				queue = append(queue, path.Join(current, e.Name))
			}
		}
	}
	how.cut(&res)
	return res, nil
}

// cut sorts the hits as the page does and keeps the first of them.
func (how SearchHow) cut(res *SearchResult) {
	res.Found = len(res.Hits)
	by, down := strings.CutSuffix(how.Sort, "-desc")
	by = strings.TrimSuffix(by, "-asc")
	name := func(a, b Entry) int { return strings.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path)) }
	slices.SortStableFunc(res.Hits, func(a, b Entry) int {
		if a.Dir != b.Dir && !how.Mixed {
			if a.Dir {
				return -1
			}
			return 1
		}
		c := 0
		switch by {
		case "size":
			c = int(max(-1, min(1, a.Size-b.Size)))
		case "date":
			c = a.Modified.Compare(b.Modified)
		case "type":
			c = strings.Compare(a.Kind+path.Ext(a.Name), b.Kind+path.Ext(b.Name))
		case "name":
			c = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		}
		if down {
			c = -c
		}
		if c == 0 {
			c = name(a, b)
		}
		return c
	})
	if most := how.most(); len(res.Hits) > most {
		res.Hits, res.Truncated = res.Hits[:most:most], true
	}
}
