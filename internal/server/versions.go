// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// A film that is about to load and is in the vault already in another
// version (the user's wish of 31.12.2026: room in a cloud is limited). The
// titles are compared as in "Find duplicates" (cleanname.Title), and the
// length tells the same film from two that only share a name: in another
// folder it counts only when both are known to be equally long. The vault is
// listed once per job, beside the loading, so nobody waits for it; what
// could not be read in versionsTime is not known.

import (
	"context"
	"math"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/burnersen/CryptCentral/internal/cleanname"
	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/userr"
	"github.com/burnersen/CryptCentral/internal/ytdlp"
)

const (
	versionsTime = 20 * time.Second // for the list of the vault, and again to look at films
	versionsLast = 3 * time.Second  // what a video that is loaded still waits for the answer
	versionsMax  = 6                // films of one title that are looked at
)

// vaultFilms are the videos of a vault by their titles.
type vaultFilms struct {
	d     *drive.Drive
	rules cleanname.Rules
	sees  func(p string) bool // what the user who loads may see

	mu      sync.Mutex
	byTitle map[string][]drive.Entry
	done    chan struct{} // closed when the list is there, or as much as could be read
}

func newVaultFilms(d *drive.Drive, rules cleanname.Rules, sees func(string) bool) *vaultFilms {
	return &vaultFilms{d: d, rules: rules, sees: sees, byTitle: map[string][]drive.Entry{}, done: make(chan struct{})}
}

// read lists the vault; it is called once.
func (f *vaultFilms) read(ctx context.Context) {
	defer close(f.done)
	ctx, cancel := context.WithTimeout(ctx, versionsTime)
	defer cancel()
	// ignore the error: what was read by then counts, and the loading itself tells of a cloud that is away
	_, _ = f.d.AllFiles(ctx, "", func(e drive.Entry) {
		if !cleanname.IsVideo(e.Name) || strings.HasPrefix(e.Name, ".") || !f.sees(e.Path) {
			return
		}
		if t := cleanname.Title(e.Name, f.rules); t != "" {
			f.mu.Lock()
			f.byTitle[t] = append(f.byTitle[t], e)
			f.mu.Unlock()
		}
	})
}

// called gives the films with the title of a video that is about to load,
// those of folder first.
func (f *vaultFilms) called(title, folder string) []drive.Entry {
	if !ytdlp.MediaName(title) {
		title += ".mp4" // a dot in a title is no ending
	}
	want := cleanname.Title(title, f.rules)
	f.mu.Lock()
	defer f.mu.Unlock()
	list := slices.Clone(f.byTitle[want])
	slices.SortStableFunc(list, func(a, b drive.Entry) int {
		switch near, also := inFolder(a.Path, folder), inFolder(b.Path, folder); {
		case near == also:
			return strings.Compare(a.Path, b.Path)
		case near:
			return -1
		}
		return 1
	})
	return list[:min(len(list), versionsMax)]
}

func inFolder(p, folder string) bool { return strings.TrimPrefix(path.Dir("/"+p), "/") == folder }

// sameLength: two seconds or half a percent come from cutting and other
// frame rates, as in "Find duplicates" (doubles.js).
func sameLength(a, b float64) bool { return math.Abs(a-b) <= max(2, max(a, b)*0.005) }

// otherFilm is where the other version is and what tells the two apart.
type otherFilm struct {
	in    string
	marks string
	lines int // of the new one
}

// otherVersion is an error (thereError) when the vault has this film
// already in another version.
func (s *Server) otherVersion(ctx context.Context, t fetchTask, title string, r ytdlp.Report) error {
	select {
	case <-t.films.done:
	case <-ctx.Done():
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, versionsTime)
	defer cancel()
	for _, e := range t.films.called(title, t.folder) {
		look, err := s.lookAtFilm(ctx, t.d, t.vault, e.Path, true)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			continue // gone meanwhile, or the cloud does not give it
		}
		known := r.Seconds > 0 && look.Known && look.Seconds > 0
		if known && !sameLength(r.Seconds, look.Seconds) || !known && !inFolder(e.Path, t.folder) {
			continue
		}
		return userr.Wrap(&thereError{
			file:  drive.NamedFile{Name: e.Name, Size: e.Size},
			other: &otherFilm{in: strings.TrimPrefix(path.Dir("/"+e.Path), "/"), marks: look.Marks, lines: r.Lines},
		}, http.StatusConflict, "You have this film already, in another version.", "It was not loaded, and nothing was changed. You choose what happens.")
	}
	return nil
}

// dropOther deletes the version that v replaces, now that v is in the
// vault, when it still is the file the user was asked about.
func (t fetchTask) dropOther(ctx context.Context, v wanted) error {
	files, err := t.d.FilesIn(ctx, v.In)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(files, func(f drive.NamedFile) bool { return f.Name == v.There && f.Size == v.Size }) {
		return nil
	}
	return t.d.Delete(ctx, []string{path.Join(v.In, v.There)}, &drive.Progress{})
}
