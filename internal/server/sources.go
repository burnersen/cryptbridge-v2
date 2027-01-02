// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// The films a job makes something new of (a cut, an MP4, a conversion, a
// repair). Deleting is for good, and since 0.49.1 the player closes when a
// cut starts, so the next thing is often to delete the original. Deleted
// while the job still reads it, the film would be lost altogether. So the
// deleting waits until the job has saved its work, and does not happen if
// the job failed or was stopped.

import (
	"context"
	"net/http"
	"path"
	"strings"
	"sync"

	"github.com/burnersen/CryptCentral/internal/userr"
)

// source is one job at one film.
type source struct {
	vault, path string
	ended       chan struct{}
	saved       bool // set before ended is closed
}

type sources struct {
	mu  sync.Mutex
	all map[*source]struct{}
}

// begin says a job needs the film p from now on; end says it is over, and
// whether what it made is safe. Only the first end counts.
func (s *sources) begin(vault, p string) (end func(saved bool)) {
	one := &source{vault: vault, path: p, ended: make(chan struct{})}
	s.mu.Lock()
	if s.all == nil {
		s.all = map[*source]struct{}{}
	}
	s.all[one] = struct{}{}
	s.mu.Unlock()
	var once sync.Once
	return func(saved bool) {
		once.Do(func() {
			s.mu.Lock()
			delete(s.all, one)
			s.mu.Unlock()
			one.saved = saved
			close(one.ended)
		})
	}
}

// needed are the jobs that still need one of paths or something inside.
func (s *sources) needed(vault string, paths []string) (out []*source) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for one := range s.all {
		for _, p := range paths {
			p = path.Clean(strings.Trim(p, "/"))
			if one.vault == vault && (one.path == p || strings.HasPrefix(one.path, p+"/")) {
				out = append(out, one)
				break
			}
		}
	}
	return out
}

// free waits until no job needs paths any more; waits is called when there
// is something to wait for. An error says that one of the films must stay.
func (s *sources) free(ctx context.Context, vault string, paths []string, waits func()) error {
	for {
		list := s.needed(vault, paths)
		if len(list) == 0 {
			return nil
		}
		waits()
		for _, one := range list {
			select {
			case <-one.ended:
			case <-ctx.Done():
				return ctx.Err()
			}
			if !one.saved {
				return userr.New(http.StatusConflict, "Nothing was deleted: {name} was still needed.", "The task that made something new of it did not succeed, so the original stays.").
					With("name", path.Base(one.path))
			}
		}
	}
}
