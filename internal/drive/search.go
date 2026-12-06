// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package drive

import (
	"context"
	"path"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Limits of a search through all subfolders. A vault in a cloud lists every
// folder over the network; these keep a search from running for minutes.
const (
	SearchMaxHits    = 500
	searchMaxEntries = 100000
)

// Normalize makes names comparable: lower case, accents removed, every
// character that is not a letter or digit becomes a space. "Breaking.Bad"
// and "breaking bad" become the same.
func Normalize(s string) string {
	var b strings.Builder
	space := true
	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
			space = false
		case !space:
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

// Matcher finds names that contain the parts of a query in their order:
// "break bad" finds "Breaking.Bad.S01E01.mkv".
type Matcher []string

// NewMatcher splits a query into its parts.
func NewMatcher(query string) Matcher { return strings.Fields(Normalize(query)) }

// Match reports whether name contains all parts in order.
func (m Matcher) Match(name string) bool {
	if len(m) == 0 {
		return false
	}
	n := Normalize(name)
	at := 0
	for _, part := range m {
		i := strings.Index(n[at:], part)
		if i < 0 {
			return false
		}
		at += i + len(part)
	}
	return true
}

// SearchResult are the hits of a search.
type SearchResult struct {
	Hits      []Entry `json:"hits"`
	Truncated bool    `json:"truncated"` // stopped at a limit; there may be more
}

// Search looks for names in dir and, with deep, in all folders below it.
// Folders come first, then files, each sorted by path.
func (d *Drive) Search(ctx context.Context, dir, query string, deep bool) (SearchResult, error) {
	var res SearchResult
	dir, err := Clean(dir)
	if err != nil {
		return res, err
	}
	m := NewMatcher(query)
	if len(m) == 0 {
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
			if m.Match(e.Name) {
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
