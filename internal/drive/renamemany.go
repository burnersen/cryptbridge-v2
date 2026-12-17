// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package drive

// Many renames at once, for clean names (0.34): a folder and what is in it
// can be renamed in one go. The deepest go first, so every path still
// names its entry when its turn comes; a name that is taken is never
// written over (Rename refuses it), that entry just keeps its name.

import (
	"context"
	"errors"
	"sort"
	"strings"
)

// Renaming is one rename: the entry at Path gets the name Name.
type Renaming struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// RenameOutcome is what became of one rename.
type RenameOutcome struct {
	Path  string // the entry as it was asked for
	To    string // its new path; "" when it kept its name
	Taken bool   // the name was taken already
	Err   error  // another reason it kept its name
}

// RenameMany renames the entries, the deepest first, and reports each.
// done is called after every rename that worked (positions follow it).
func (d *Drive) RenameMany(ctx context.Context, list []Renaming, prog *Progress, done func(from, to string)) []RenameOutcome {
	order := append([]Renaming(nil), list...)
	sort.SliceStable(order, func(i, j int) bool {
		return strings.Count(order[i].Path, "/") > strings.Count(order[j].Path, "/")
	})
	prog.add(int64(len(order)), 0)
	out := make([]RenameOutcome, 0, len(order))
	for _, r := range order {
		if ctx.Err() != nil {
			out = append(out, RenameOutcome{Path: r.Path, Err: ctx.Err()})
			continue
		}
		to, err := d.Rename(ctx, r.Path, r.Name)
		o := RenameOutcome{Path: r.Path}
		switch {
		case errors.Is(err, ErrExists):
			o.Taken = true
		case err != nil:
			o.Err = err
		default:
			o.To = to
			if done != nil && to != r.Path {
				done(r.Path, to)
			}
		}
		out = append(out, o)
		prog.step()
	}
	return out
}
