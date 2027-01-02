// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"testing"
	"time"
)

// TestNewestPictureFirst: the newest waiting request gets the next place
// (the rows the user looks at now), a stopped one gives its turn away.
func TestNewestPictureFirst(t *testing.T) {
	g := newGate(1)
	ctx := context.Background()
	if !g.enter(ctx) {
		t.Fatal("first place refused")
	}
	got := make(chan int, 3)
	stopped, stop := context.WithCancel(ctx)
	for i := 1; i <= 3; i++ {
		c := ctx
		if i == 2 {
			c = stopped
		}
		go func(i int, c context.Context) {
			if g.enter(c) {
				got <- i
				g.leave()
			}
		}(i, c)
		waitFor(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return len(g.waiting) == i })
	}
	stop()
	waitFor(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return len(g.waiting) == 2 })
	g.leave()
	if a, b := <-got, <-got; a != 3 || b != 1 {
		t.Fatalf("order %d %d, want 3 then 1", a, b)
	}
	waitFor(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.free == 1 }) // every place back
}

// TestQuietPictureGivesWay: a request for the rest of a list waits while
// a row in view waits, and stops when one comes.
func TestQuietPictureGivesWay(t *testing.T) {
	var w thumbWork
	w.pics, w.quiet, w.stops = newGate(2), make(chan struct{}, 1), map[*int]context.CancelFunc{}
	done := w.inFront()
	turned := make(chan context.Context, 1)
	go func() {
		c, release, ok := w.quietTurn(context.Background(), w.pics)
		if ok {
			turned <- c
			<-c.Done()
			release()
		}
	}()
	select {
	case <-turned:
		t.Fatal("quiet request went ahead of a row in view")
	case <-time.After(400 * time.Millisecond):
	}
	done()
	var c context.Context
	select {
	case c = <-turned:
	case <-time.After(2 * time.Second):
		t.Fatal("quiet request never got its turn")
	}
	defer w.inFront()()
	select {
	case <-c.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("quiet request did not give way")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out")
}
