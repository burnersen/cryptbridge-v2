// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type memFile struct{ *bytes.Reader }

func (memFile) Close() error { return nil }

// A ranged request notes where it stopped, so the read ahead starts there.
func TestTrackedFileNotesTheEnd(t *testing.T) {
	data := bytes.Repeat([]byte("x"), 10000)
	tf := &trackedFile{File: memFile{bytes.NewReader(data)}}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Range", "bytes=2000-4999")
	w := httptest.NewRecorder()
	http.ServeContent(w, r, "", time.Time{}, tf)
	if w.Code != http.StatusPartialContent || w.Body.Len() != 3000 || tf.pos != 5000 {
		t.Fatalf("code %d, %d bytes, pos %d", w.Code, w.Body.Len(), tf.pos)
	}
	_, _ = io.Copy(io.Discard, tf) // ignore: only the position counts
	if tf.pos != 10000 {
		t.Fatalf("pos %d", tf.pos)
	}
}

// The read ahead covers playing time: the same 90 seconds of a small film
// and of a 4K one, within its bounds.
func TestPrefetchByPlayingTime(t *testing.T) {
	const mb = 1 << 20
	for _, c := range []struct {
		size    int64
		seconds float64
		want    int64
	}{
		{4000 * mb, 0, prefetchMin},         // length not known yet
		{4000 * mb, 7200, prefetchMin},      // 4.7 Mbit/s: 50 MB are less than the least
		{20000 * mb, 3600, 20000 * mb / 40}, // 47 Mbit/s: 500 MB
		{60000 * mb, 7200, prefetchMax},     // 70 Mbit/s 4K: the most
		{10 * mb, 600, prefetchMin},         // a song
		{0, 100, prefetchMin},               // size not known
		{4000 * mb, -1, prefetchMin},        // nonsense from a header
	} {
		if got := prefetchBytes(c.size, c.seconds); got != c.want {
			t.Errorf("%d bytes, %v s: %d, want %d", c.size, c.seconds, got, c.want)
		}
	}
}

// A length that comes while a read ahead runs lets it go further, never
// shorter.
func TestLengthWidensTheRunningRead(t *testing.T) {
	const mb = 1 << 20
	var p prefetcher
	size := int64(20000 * mb)
	mod := time.Unix(1700000000, 0)
	run := &prefetchRun{from: 100 * mb, to: 100*mb + prefetchMin, ahead: prefetchMin, cancel: func() {}}
	p.runs = map[prefetchKey]*prefetchRun{{"v", "a.mkv"}: run}
	p.noteLength("v", "a.mkv", size, mod, 3600)
	if want := int64(100*mb + 500*mb); run.to != want || run.ahead != 500*mb {
		t.Fatalf("to %d ahead %d, want %d", run.to, run.ahead, want)
	}
	p.noteLength("v", "a.mkv", size, mod, 36000) // a shorter read ahead
	if run.to != 600*mb {
		t.Fatalf("shortened to %d", run.to)
	}
	if p.lengths[lengthKey{"v", "a.mkv", size, mod.UnixNano()}] != 36000 {
		t.Fatal("length not kept")
	}
}

// A jump ends the read ahead of the place left, and a request that ended
// late starts none behind the player's back.
func TestJumpEndsTheReadAhead(t *testing.T) {
	var p prefetcher
	key := prefetchKey{"v", "/film.mkv"}
	ended := false
	p.runs = map[prefetchKey]*prefetchRun{key: {from: 0, at: 10 << 20, to: 64 << 20, ahead: 64 << 20, cancel: func() { ended = true }}}
	old := p.begin("v", "/film.mkv", 20<<20)
	if ended {
		t.Fatal("going on is no jump")
	}
	p.begin("v", "/film.mkv", 900<<20)
	if !ended || len(p.runs) != 0 {
		t.Fatal("the read ahead of the old place goes on after a jump")
	}
	p.after(nil, old, "v", "/film.mkv", 30<<20, 2<<30, time.Now()) // would need the drive, were it to begin
	if len(p.runs) != 0 {
		t.Fatal("a request from before the jump began to read ahead")
	}
}

// A link somebody watches through stays valid, but not for ever.
func TestLinkInUseStaysValid(t *testing.T) {
	now := time.Now()
	s := newStreams()
	s.now = func() time.Time { return now }
	token := func(u string) string { return strings.Split(u, "/")[2] }
	valid := func(tok string) bool { _, ok := s.lookup(tok); return ok }

	u, err := s.linkURL("v", "/film.mkv")
	if err != nil {
		t.Fatal(err)
	}
	unused, err := s.linkURL("v", "/other.mkv")
	if err != nil {
		t.Fatal(err)
	}
	tok := token(u)
	now = now.Add(29 * time.Minute)
	done := s.use(tok)
	now = now.Add(5 * time.Hour) // one long request
	if !valid(tok) {
		t.Fatal("ended while a request runs")
	}
	if valid(token(unused)) {
		t.Fatal("a link nobody used is valid after 30 minutes")
	}
	done()
	now = now.Add(linkUsedLife - time.Minute)
	if !valid(tok) {
		t.Fatal("ended in a pause")
	}
	now = now.Add(2 * time.Minute)
	if valid(tok) {
		t.Fatal("still valid long after the last use")
	}

	u, err = s.linkURL("v", "/film.mkv")
	if err != nil {
		t.Fatal(err)
	}
	for range 30 {
		s.use(token(u))()
		now = now.Add(time.Hour)
	}
	if valid(token(u)) {
		t.Fatal("valid for more than a day")
	}

	zip, err := s.zipURL("v", []string{"/a"}, "a.zip", true)
	if err != nil {
		t.Fatal(err)
	}
	s.use(token(zip))()
	now = now.Add(31 * time.Minute)
	if valid(token(zip)) {
		t.Fatal("a ZIP link lives longer by using it")
	}
}
