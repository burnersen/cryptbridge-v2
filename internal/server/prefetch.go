// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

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
// VFS cache, so Safari's next range comes from the disk.

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/drive"
)

const (
	prefetchSize = 64 << 20        // about a minute and a half of a 5 Mbit/s film
	prefetchIdle = 2 * time.Minute // a read that nobody follows ends
)

type prefetchKey struct{ vault, path string }

type prefetchRun struct {
	from, to int64 // to grows while the player follows (guarded by prefetcher.mu)
	cancel   context.CancelFunc
}

type prefetcher struct {
	mu   sync.Mutex
	runs map[prefetchKey]*prefetchRun
}

// after is told that a request of the file ended at byte pos (of size).
// Safari asks for picture and sound in turns at places some way apart, so
// a place near the running read extends it instead of starting anew; only
// a jump far away starts a new one.
func (p *prefetcher) after(d *drive.Drive, vault, file string, pos, size int64) {
	if pos <= 0 || pos >= size {
		return
	}
	k := prefetchKey{vault, file}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.runs == nil {
		p.runs = map[prefetchKey]*prefetchRun{}
	}
	if r, ok := p.runs[k]; ok {
		if pos >= r.from-prefetchSize && pos <= r.to {
			r.to = max(r.to, min(pos+prefetchSize, size))
			return
		}
		r.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), prefetchIdle)
	run := &prefetchRun{from: pos, to: min(pos+prefetchSize, size), cancel: cancel}
	p.runs[k] = run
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

// trackedFile notes how far a request read, and how long its first read
// waited (for the cloud).
type trackedFile struct {
	drive.File
	pos       int64
	reads     int
	firstWait time.Duration
	readTime  time.Duration // all reads together
}

func (t *trackedFile) Read(b []byte) (int, error) {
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
