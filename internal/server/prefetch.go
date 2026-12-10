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
	from, to int64
	cancel   context.CancelFunc
}

type prefetcher struct {
	mu   sync.Mutex
	runs map[prefetchKey]*prefetchRun
}

// after is told that a request of the file ended at byte pos (of size).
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
		if pos >= r.from && pos+prefetchSize/2 <= r.to {
			return // the running read is ahead of the player already
		}
		r.cancel()
	}
	to := min(pos+prefetchSize, size)
	ctx, cancel := context.WithTimeout(context.Background(), prefetchIdle)
	run := &prefetchRun{from: pos, to: to, cancel: cancel}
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
		_, _ = io.CopyN(io.Discard, ctxReader{ctx, f}, to-pos) // ignore: only the cache was wanted
	}()
}

// ctxReader stops reading once ctx ends.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	if len(b) > 1<<20 {
		b = b[:1<<20]
	}
	return c.r.Read(b)
}

// trackedFile notes how far a request read.
type trackedFile struct {
	drive.File
	pos int64
}

func (t *trackedFile) Read(b []byte) (int, error) {
	n, err := t.File.Read(b)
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
