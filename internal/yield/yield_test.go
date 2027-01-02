// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package yield

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

// fake is a gate with a clock of its own that counts its pauses.
func fake() (*Gate, *time.Time, *time.Duration) {
	now := time.Date(2026, 12, 18, 1, 0, 0, 0, time.UTC)
	var slept time.Duration
	g := New()
	g.now = func() time.Time { return now }
	g.sleep = func(ctx context.Context, d time.Duration) error {
		slept += d
		return ctx.Err()
	}
	return g, &now, &slept
}

func TestStreamingLingers(t *testing.T) {
	g, now, _ := fake()
	if g.Streaming() {
		t.Fatal("streaming before any stream")
	}
	end := g.Begin()
	end2 := g.Begin()
	end()
	end() // a second call changes nothing
	if !g.Streaming() {
		t.Fatal("one of two streams still runs")
	}
	end2()
	*now = now.Add(Linger - time.Second)
	if !g.Streaming() {
		t.Fatal("the pause of a player ended the streaming")
	}
	*now = now.Add(2 * time.Second)
	if g.Streaming() {
		t.Fatal("still streaming long after the last stream")
	}
	var none *Gate
	none.Begin()()
	if none.Streaming() {
		t.Fatal("a nil gate streams")
	}
}

// The background reads at full speed, at a crawl while a film streams,
// and fast again once it ended.
func TestReaderGivesWayToAStream(t *testing.T) {
	g, now, slept := fake()
	data := bytes.Repeat([]byte("x"), 4<<20)
	r := g.Reader(context.Background(), bytes.NewReader(data))
	buf := make([]byte, 1<<20)
	if n, _ := io.ReadFull(r, buf); n != len(buf) || *slept != 0 {
		t.Fatalf("read %d, slept %v without a stream", n, *slept)
	}
	end := g.Begin()
	n, err := r.Read(buf)
	if err != nil || n > piece {
		t.Fatalf("read %d at a crawl (at most %d), %v", n, piece, err)
	}
	if _, err := io.ReadFull(r, buf); err != nil {
		t.Fatal(err)
	}
	if want := time.Duration(n+len(buf)) * time.Second / Crawl; *slept != want {
		t.Fatalf("slept %v, want %v", *slept, want)
	}
	end()
	*now = now.Add(Linger)
	before := *slept
	if n, _ := r.Read(buf); n != len(buf) || *slept != before {
		t.Fatalf("read %d, slept %v more after the stream", n, *slept-before)
	}
}

// A stop ends the pause at once.
func TestReaderStops(t *testing.T) {
	g := New()
	defer g.Begin()()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := g.Reader(ctx, bytes.NewReader(make([]byte, 1<<20)))
	began := time.Now()
	_, err := io.ReadAll(r)
	if !errors.Is(err, context.Canceled) || time.Since(began) > time.Second {
		t.Fatalf("got %v after %v", err, time.Since(began))
	}
}
