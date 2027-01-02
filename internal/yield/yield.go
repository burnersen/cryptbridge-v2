// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package yield lets work in the background give way to streaming (0.35,
// the user's wish: a film plays at once while a conversion runs). The
// handlers that stream a film or a song say so (Begin), and the background
// reads through Reader, which slows down to a crawl while one streams and
// for a while after: a player reads in pieces, with pauses between them.
// The computing gives way by itself (the lowest priority, see package
// shrink); this is for the line to the cloud.
package yield

import (
	"context"
	"io"
	"sync"
	"time"
)

const (
	// Linger: after a stream ended, the background stays slow this long.
	Linger = 30 * time.Second
	// Crawl is how fast the background reads while a stream runs, in bytes
	// a second: it goes on, but leaves the line to the film.
	Crawl = 1 << 20
	// piece: the most one Read takes at a crawl, so a stream that begins
	// waits for no large piece.
	piece = 64 << 10
)

// Gate knows whether something streams now.
type Gate struct {
	mu     sync.Mutex
	active int
	last   time.Time // when the last stream ended

	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
}

// New makes a gate.
func New() *Gate { return &Gate{now: time.Now, sleep: sleep} }

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Begin says a stream starts; end says it ended (calling it again does
// nothing). A nil gate does nothing.
func (g *Gate) Begin() (end func()) {
	if g == nil {
		return func() {}
	}
	g.mu.Lock()
	g.active++
	g.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			g.active--
			g.last = g.now()
			g.mu.Unlock()
		})
	}
}

// Streaming says whether a stream runs, or ended less than Linger ago.
func (g *Gate) Streaming() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active > 0 || (!g.last.IsZero() && g.now().Sub(g.last) < Linger)
}

// Reader reads r at full speed while nothing streams, and at Crawl while
// something does. A stop of ctx ends a pause at once.
func (g *Gate) Reader(ctx context.Context, r io.Reader) io.Reader {
	return &reader{g: g, ctx: ctx, r: r}
}

type reader struct {
	g   *Gate
	ctx context.Context
	r   io.Reader
}

func (y *reader) Read(p []byte) (int, error) {
	if !y.g.Streaming() {
		return y.r.Read(p)
	}
	if len(p) > piece {
		p = p[:piece]
	}
	n, err := y.r.Read(p)
	if n > 0 {
		if serr := y.g.sleep(y.ctx, time.Duration(n)*time.Second/Crawl); serr != nil && err == nil {
			err = serr
		}
	}
	return n, err
}
