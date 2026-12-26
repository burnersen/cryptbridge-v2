// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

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

// keyArgs are FFmpeg's arguments that name the times of the two key frames
// around start, seen from start. (-discard:v nokey would read less of an MP4,
// but FFmpeg then names times some pictures beside the right ones.)
func keyArgs(src string, start float64) []string {
	return []string{"-hide_banner", "-nostats", "-loglevel", "error",
		"-ss", seconds(start), "-t", seconds(keyReach), "-i", src, "-map", "0:v:0", "-c", "copy",
		"-bsf:v", "noise=drop=not(key)", "-frames:v", "2", "-f", "framecrc", "-"}
}

// keyTimes finds the key frames around start. seek is the start FFmpeg has
// to be given so that a part begins at the first.
func (t *Tool) keyTimes(ctx context.Context, src string, start float64) (keys KeyTimes, seek float64, err error) {
	exe, ok := t.Path()
	if !ok {
		return KeyTimes{}, 0, ErrNotInstalled
	}
	around := func(at float64) ([]float64, error) {
		var out strings.Builder
		errs := &tail{max: 4 << 10}
		if err := runChild(ctx, childOptions{Stdout: &out, Stderr: errs, Silence: silence}, exe, keyArgs(src, at)...); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, &Failed{Err: err, Output: errs.String()}
		}
		times, err := parseFrames(out.String())
		if err != nil {
			return nil, &Failed{Err: err}
		}
		return times, nil
	}
	seek = start
	times, err := around(seek)
	if err == nil && len(times) > 1 && times[1] <= keyExact {
		seek = start + seekAhead
		times, err = around(seek)
	}
	if err != nil {
		return KeyTimes{}, 0, err
	}
	ms := func(s float64) float64 { return math.Round((seek+s)*1000) / 1000 }
	keys.Begin = ms(times[0])
	if len(times) > 1 {
		keys.Next = ms(times[1])
	}
	return keys, seek, nil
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
		if all[i], _, err = t.keyTimes(ctx, src, start); err != nil {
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
		keys, seek, err := t.keyTimes(ctx, src, p.Start)
		if err != nil {
			return nil, err
		}
		spots = append(spots, spot{Part{Start: seek, End: p.End}, keys.Begin})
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
