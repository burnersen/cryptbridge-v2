// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"cmp"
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
	// Once: not what lies on a disk mounted at a folder that has a letter,
	// too; the one who asks searches that letter beside this disk.
	Once bool
	May  func(p string) bool // nil: everything may be seen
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
	// Of the index of a disk: when it was last compared with the disk (Unix
	// seconds), and whether folders of the system are left out of it.
	Checked int64 `json:"checked,omitempty"`
	LeftOut bool  `json:"leftOut,omitempty"`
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
		if ix := d.disk.Load(); ix != nil {
			if res, ok := ix.search(ctx, dir, q, how); ok {
				return res, nil
			}
		}
		return d.searchDisk(ctx, dir, q, how) // no index, or not of this folder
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
	most := newBest(how)
	d.index.each(dir, how.Deep, func(in string, list []indexed, empty func(indexed) bool) {
		if !q.inFolder(in) {
			return
		}
		for _, x := range list {
			if q.fits(facts{name: x.name, folded: x.fold, dir: x.dir, empty: q.empty && empty(x), size: x.size, modified: x.modified}) {
				if e := x.entry(in); how.takes(q, e) {
					most.add(e)
				}
			}
		}
	})
	most.into(&res)
	d.index.mu.RLock()
	res.Files, res.Truncated = d.index.count, res.Truncated || d.index.partial
	d.index.mu.RUnlock()
	return res, nil
}

// WarmSearch gets the index ready, so the first search has it.
func (d *Drive) WarmSearch() {
	if d.guard != nil {
		if ix := d.disk.Load(); ix != nil {
			ix.Hurry()
		}
		return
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
	most := newBest(how)
	for _, e := range res.Hits {
		most.add(e)
	}
	most.into(res)
}

// best takes hits one by one and keeps the first ones in the order of the
// page. However many there are (a single letter finds half of a disk), only
// those kept are compared with each other.
type best struct {
	how   SearchHow
	by    string
	down  bool
	most  int
	found int
	kept  []ranked // a heap once it is full: the last one in the order on top
}

type ranked struct {
	e   Entry
	key string // what the order compares, for a name or a type
}

func newBest(how SearchHow) *best {
	by, down := strings.CutSuffix(how.Sort, "-desc")
	return &best{how: how, by: strings.TrimSuffix(by, "-asc"), down: down, most: how.most()}
}

func (b *best) compare(x, y ranked) int {
	if x.e.Dir != y.e.Dir && !b.how.Mixed {
		if x.e.Dir {
			return -1
		}
		return 1
	}
	c := 0
	switch b.by {
	case "size":
		c = cmp.Compare(x.e.Size, y.e.Size)
	case "date":
		c = x.e.Modified.Compare(y.e.Modified)
	case "type", "name":
		c = strings.Compare(x.key, y.key)
	}
	if b.down {
		c = -c
	}
	if c == 0 {
		c = strings.Compare(strings.ToLower(x.e.Path), strings.ToLower(y.e.Path))
	}
	return c
}

func (b *best) add(e Entry) {
	b.found++
	x := ranked{e: e}
	switch b.by {
	case "type":
		x.key = e.Kind + path.Ext(e.Name)
	case "name":
		x.key = strings.ToLower(e.Name)
	}
	b.put(x)
}

func (b *best) put(x ranked) {
	switch {
	case len(b.kept) < b.most:
		b.kept = append(b.kept, x)
		if len(b.kept) == b.most {
			for i := len(b.kept)/2 - 1; i >= 0; i-- {
				b.sink(i)
			}
		}
	case b.compare(x, b.kept[0]) < 0:
		b.kept[0] = x
		b.sink(0)
	}
}

func (b *best) sink(i int) {
	for {
		last := i
		for _, c := range []int{2*i + 1, 2*i + 2} {
			if c < len(b.kept) && b.compare(b.kept[c], b.kept[last]) > 0 {
				last = c
			}
		}
		if last == i {
			return
		}
		b.kept[i], b.kept[last] = b.kept[last], b.kept[i]
		i = last
	}
}

// join adds what another one found.
func (b *best) join(other *best) {
	b.found += other.found
	for _, x := range other.kept {
		b.put(x)
	}
}

// into puts the hits into res, in their order.
func (b *best) into(res *SearchResult) {
	slices.SortFunc(b.kept, b.compare)
	res.Found, res.Hits = b.found, nil
	for _, x := range b.kept {
		res.Hits = append(res.Hits, x.e)
	}
	res.Truncated = res.Truncated || b.found > len(b.kept)
}
