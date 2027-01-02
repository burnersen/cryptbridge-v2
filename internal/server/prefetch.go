// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Reading ahead for players that ask in pieces (0.29.6).
//
// Firefox and Chrome read a film through one long request, and rclone's
// VFS reads ahead from the cloud while it runs. Safari (AVFoundation) asks
// in many short ranges and drops the connection between them: every new
// request started the cloud download anew and waited for it, so a film
// that plays smoothly on the computer stuttered on the iPhone with nothing
// loaded ahead. After a request of a film or song ends, prefetch goes on
// reading from where it stopped, a little ahead of the player, into the
// VFS cache, so Safari's next range comes from the disk. Video players
// over WebDAV (Infuse) ask in pieces too and get the same (0.38.4).
//
// How far ahead goes by playing time, not by bytes (0.38.4): a fixed
// 64 MB was a minute and a half of a 5 Mbit/s film but only seconds of a
// 4K one. The bit rate comes from the size and the length of the film,
// read from its header (package probe) once per file; the player's own
// /api/probe tells it too. While the length is not known, it is 64 MB.
//
// A jump ends the read ahead of the place left (begin, 0.41): it went on
// beside the film and took its share of the line. Chrome, Edge and Firefox
// get none: when their one long request ends, they jumped or closed the
// film.

import (
	"context"
	"io"
	"net/http"
	"path"
	"sync"
	"time"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/probe"
)

const (
	// prefetchTime is how much of the film is read ahead: enough for a
	// cloud that pauses for a few seconds (the user's server log of
	// December 2026 showed waits of 1 to 14 s for a new place).
	prefetchTime = 90 * time.Second
	prefetchMin  = 64 << 20        // about a minute and a half of a 5 Mbit/s film; also while the length is unknown
	prefetchMax  = 512 << 20       // 90 s of a 45 Mbit/s 4K film; the cache holds 10 GB by default
	prefetchIdle = 2 * time.Minute // a read that nobody follows ends
	// maxLengths files keep their length; then the list starts anew.
	maxLengths = 500
)

type prefetchKey struct{ vault, path string }

type prefetchRun struct {
	from, to int64 // to grows while the player follows (guarded by prefetcher.mu)
	at       int64 // read so far (guarded by prefetcher.mu)
	ahead    int64 // how far this run reads ahead of the player
	cancel   context.CancelFunc
}

// lengthKey is a file as it is now: a file written anew has another size
// (or time) and is looked at again.
type lengthKey struct {
	vault, path string
	size        int64
	mod         int64
}

type prefetcher struct {
	mu      sync.Mutex
	runs    map[prefetchKey]*prefetchRun
	lengths map[lengthKey]float64 // seconds; 0: no length in the header
	turn    int64
	latest  map[prefetchKey]begun // the newest request of a file
}

// begun is where a request began to read, and which one it was.
type begun struct{ turn, pos int64 }

// apart: a request at pos is a jump away from what was read from..at (the
// picture and the sound of a film may lie some way apart, that is none).
func apart(pos, from, at int64) bool { return pos < from-prefetchMin || pos > at+prefetchMin }

// begin is told that a request begins to read the file at byte pos. A read
// ahead somewhere else ends. The turn it gives goes to after.
func (p *prefetcher) begin(vault, file string, pos int64) int64 {
	k := prefetchKey{vault, file}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.latest == nil || len(p.latest) >= maxLengths {
		p.latest = map[prefetchKey]begun{}
	}
	p.turn++
	p.latest[k] = begun{p.turn, pos}
	if r, ok := p.runs[k]; ok && apart(pos, r.from, r.at) {
		r.cancel()
		delete(p.runs, k)
	}
	return p.turn
}

// prefetchBytes is prefetchTime of a film of size bytes and seconds long,
// within prefetchMin and prefetchMax.
func prefetchBytes(size int64, seconds float64) int64 {
	if seconds <= 0 || size <= 0 {
		return prefetchMin
	}
	n := int64(float64(size) / seconds * prefetchTime.Seconds())
	return min(max(n, prefetchMin), prefetchMax)
}

// noteLength keeps the length of a film. Called with the result of the
// player's /api/probe and by the read ahead itself.
func (p *prefetcher) noteLength(vault, file string, size int64, mod time.Time, seconds float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.setLength(lengthKey{vault, file, size, mod.UnixNano()}, seconds)
}

// setLength keeps a length and lets a running read of that file go
// further; call with p.mu held.
func (p *prefetcher) setLength(k lengthKey, seconds float64) {
	if p.lengths == nil || len(p.lengths) >= maxLengths {
		p.lengths = map[lengthKey]float64{}
	}
	p.lengths[k] = seconds
	if r, ok := p.runs[prefetchKey{k.vault, k.path}]; ok {
		if ahead := prefetchBytes(k.size, seconds); ahead > r.ahead {
			r.to = min(r.to+ahead-r.ahead, k.size)
			r.ahead = ahead
		}
	}
}

// after is told that a request of the file ended at byte pos (of size).
// Safari asks for picture and sound in turns at places some way apart, so
// a place near the running read extends it instead of starting anew; only
// a jump far away starts a new one. turn is what begin gave the request:
// when a newer one reads somewhere else, the player jumped away from here.
func (p *prefetcher) after(d *drive.Drive, turn int64, vault, file string, pos, size int64, mod time.Time) {
	if pos <= 0 || pos >= size {
		return
	}
	k := prefetchKey{vault, file}
	lk := lengthKey{vault, file, size, mod.UnixNano()}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.runs == nil {
		p.runs = map[prefetchKey]*prefetchRun{}
	}
	seconds, known := p.lengths[lk]
	ahead := prefetchBytes(size, seconds)
	if l, ok := p.latest[k]; ok && l.turn > turn && apart(l.pos, pos, pos) {
		return
	}
	if r, ok := p.runs[k]; ok {
		if pos >= r.from-r.ahead && pos <= r.to {
			r.to = max(r.to, min(pos+r.ahead, size))
			return
		}
		r.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), prefetchIdle)
	run := &prefetchRun{from: pos, at: pos, to: min(pos+ahead, size), ahead: ahead, cancel: cancel}
	p.runs[k] = run
	if !known && isFilm(file) {
		go p.lookLength(d, lk)
	}
	go func() {
		defer cancel()
		defer func() {
			p.mu.Lock()
			if p.runs[k] == run {
				delete(p.runs, k)
			}
			p.mu.Unlock()
		}()
		f, _, err := d.OpenFile(file)
		if err != nil {
			return
		}
		defer f.Close() // read only
		if _, err := f.Seek(pos, io.SeekStart); err != nil {
			return
		}
		at := pos
		buf := make([]byte, 1<<20)
		for ctx.Err() == nil {
			p.mu.Lock()
			run.at = at
			to := run.to
			p.mu.Unlock()
			if at >= to {
				return
			}
			n, err := f.Read(buf[:min(int64(len(buf)), to-at)])
			at += int64(n)
			if err != nil {
				return
			}
		}
	}()
}

// isFilm: only films and songs have a length worth reading.
func isFilm(file string) bool {
	kind := drive.KindOf(path.Base(file))
	return kind == "video" || kind == "audio"
}

// lookLength reads the length of a film from its header, beside the read
// ahead (WebDAV players never ask /api/probe). The header of a film made
// for streaming is at its start, already in the cache. The length is kept
// even when the read ahead ended first: the next piece uses it.
func (p *prefetcher) lookLength(d *drive.Drive, k lengthKey) {
	f, _, err := d.OpenFile(k.path)
	if err != nil {
		return
	}
	info, _ := probe.File(f, k.size, k.path) // ignore: a header not read leaves 0, the 64 MB stay
	_ = f.Close()                            // ignore: read only, nothing to lose
	p.mu.Lock()
	defer p.mu.Unlock()
	p.setLength(k, info.Duration)
}

// trackedFile notes how far a request read, and how long its first read
// waited (for the cloud).
type trackedFile struct {
	drive.File
	begin     func(pos int64) // called before the first read; may be nil
	pos       int64
	reads     int
	firstWait time.Duration
	readTime  time.Duration // all reads together
}

func (t *trackedFile) Read(b []byte) (int, error) {
	if t.reads == 0 && t.begin != nil {
		t.begin(t.pos)
	}
	start := time.Now()
	n, err := t.File.Read(b)
	took := time.Since(start)
	t.readTime += took
	if t.reads == 0 {
		t.firstWait = took
	}
	t.reads++
	t.pos += int64(n)
	return n, err
}

func (t *trackedFile) Seek(off int64, whence int) (int64, error) {
	n, err := t.File.Seek(off, whence)
	if err == nil {
		t.pos = n
	}
	return n, err
}

// timedWriter notes how long the writes to the player took: a long time
// means the network (or the player) took the film slowly, a long readTime
// the cloud.
type timedWriter struct {
	http.ResponseWriter
	bytes     int64
	writeTime time.Duration
}

func (t *timedWriter) Write(b []byte) (int, error) {
	start := time.Now()
	n, err := t.ResponseWriter.Write(b)
	t.writeTime += time.Since(start)
	t.bytes += int64(n)
	return n, err
}

// Unwrap lets http.ResponseController reach the writer below.
func (t *timedWriter) Unwrap() http.ResponseWriter { return t.ResponseWriter }
