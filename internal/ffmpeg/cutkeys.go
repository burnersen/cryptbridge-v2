// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"context"
	"math"
	"strings"
	"time"
)

// Where a part of a cut really begins: at the key frame before its start,
// because a copied picture can begin nowhere else. The page shows it and
// offers the next one, the cut works with it (0.48.1).

// KeyTimes says where a part from a second of the film on begins, in seconds
// of the film.
type KeyTimes struct {
	Begin float64 `json:"begin"`
	Next  float64 `json:"next"` // the key frame after the start; 0: none within keyReach
}

const (
	// keyReach: so many seconds behind the start a key frame is looked for.
	keyReach = 30
	// seekAhead: for a film that may hold B-frames in anything but an MP4,
	// FFmpeg looks for the key frame 3/23 s before the place asked for. A
	// start right at a key frame then began at the one before, 10 s too early
	// on many films. Asked for this much later, it finds the right one.
	seekAhead = 0.14
	// keyExact: what times rounded to milliseconds may differ by.
	keyExact = 0.005
)

// keyArgs are FFmpeg's arguments that name the time of the key frame a part
// from start on begins with, seen from start. Only its place is read, by
// the megabyte: 0.48.1 read on to the next key frame, 24 to 30 MB of a film
// in 1080p for every mark, on the line the player wanted at that moment.
func keyArgs(src string, start float64) []string {
	return []string{"-hide_banner", "-nostats", "-loglevel", "error", "-request_size", "1048576",
		"-ss", seconds(start), "-t", seconds(keyReach), "-i", src, "-map", "0:v:0", "-c", "copy",
		"-bsf:v", "noise=drop=not(key)", "-frames:v", "1", "-f", "framecrc", "-"}
}

// keyAt is the time of the key frame FFmpeg begins with when it is given at.
func (t *Tool) keyAt(ctx context.Context, src string, at float64) (float64, error) {
	exe, ok := t.Path()
	if !ok {
		return 0, ErrNotInstalled
	}
	var out strings.Builder
	errs := &tail{max: 4 << 10}
	if err := runChild(ctx, childOptions{Stdout: &out, Stderr: errs, Silence: silence}, exe, keyArgs(src, at)...); err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, &Failed{Err: err, Output: errs.String()}
	}
	times, err := parseFrames(out.String())
	if err != nil {
		return 0, &Failed{Err: err}
	}
	return math.Round((at+times[0])*1000) / 1000, nil
}

// beginOf finds the key frame a part from start on begins with. seek is the
// start FFmpeg has to be given for it.
func (t *Tool) beginOf(ctx context.Context, src string, start float64) (begin, seek float64, err error) {
	begin, err = t.keyAt(ctx, src, start)
	if err != nil || begin >= start-keyExact {
		return begin, start, err
	}
	// The one before, though one stands right at start?
	late, err := t.keyAt(ctx, src, start+seekAhead)
	if ctx.Err() != nil {
		return 0, 0, ctx.Err()
	}
	if err == nil && math.Abs(late-start) <= keyExact {
		return late, start + seekAhead, nil
	}
	return begin, start, nil // an error: too close to the end of the film
}

// nextAfter finds the first key frame after start, 0 for none within
// keyReach. It looks at a few places further on and goes back from the
// first one found, so what lies between them is never read.
func (t *Tool) nextAfter(ctx context.Context, src string, start float64) (float64, error) {
	next := 0.0
	for _, ahead := range []float64{2, 6, 15, keyReach} {
		key, err := t.keyAt(ctx, src, start+ahead)
		if err != nil {
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			break // beyond the end of the film
		}
		if key > start+keyExact {
			next = key
			break
		}
	}
	for next > 0 {
		key, err := t.keyAt(ctx, src, next-0.02)
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if err != nil || key <= start+keyExact || key >= next {
			break
		}
		next = key
	}
	return next, nil
}

// KeyTimes says for every start where a part of the film would begin.
func (t *Tool) KeyTimes(ctx context.Context, open Opener, modTime time.Time, starts []float64) ([]KeyTimes, error) {
	src, stop, err := serve(open, modTime)
	if err != nil {
		return nil, err
	}
	defer stop()
	all := make([]KeyTimes, len(starts))
	for i, start := range starts {
		if all[i].Begin, _, err = t.beginOf(ctx, src, start); err != nil {
			return nil, err
		}
		if all[i].Next, err = t.nextAfter(ctx, src, start); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// spot is a part as FFmpeg is asked for it, and where its picture begins in
// the film.
type spot struct {
	Part
	begin float64
}

// place finds where the parts begin.
func (t *Tool) place(ctx context.Context, src string, parts []Part) ([]spot, error) {
	var spots []spot
	for _, p := range parts {
		begin, seek, err := t.beginOf(ctx, src, p.Start)
		if err != nil {
			return nil, err
		}
		spots = append(spots, spot{Part{Start: seek, End: p.End}, begin})
	}
	return spots, nil
}

// closeGaps makes one part of two when the second would begin at a key
// frame inside the first: joined, the stretch from there on would play
// twice. What lies between the two stays in either way, because nothing can
// be left out that lies between two key frames; stayed counts these gaps.
func closeGaps(spots []spot) (joined []spot, stayed int) {
	const gap = seekAhead + 0.02 // less is none: parts that touch
	for i, s := range spots {
		if i > 0 {
			last := &joined[len(joined)-1]
			if s.begin < last.End-0.02 {
				if s.Start > last.End+gap {
					stayed++
				}
				last.End = s.End
				continue
			}
		}
		joined = append(joined, s)
	}
	return joined, stayed
}
