// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package ffmpeg

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/burnersen/VideoCatcher/order"
)

// Films that stutter everywhere because the order of their pictures got
// lost (0.44.4, a film of the user). How they are known and repaired is
// VideoCatcher's package order, never copied here: only a film that is
// proved to have the fault is touched, and nothing is encoded.

// lost says whether the order of the pictures of src (a file or an address
// of serve) got lost. A film that cannot be looked at counts as sound.
func (t *Tool) lost(ctx context.Context, src string) bool {
	exe, ok := t.Path()
	if !ok {
		return false
	}
	return order.Lost(ctx, func(ctx context.Context, args []string, line func(string)) error {
		var out strings.Builder
		err := runChild(ctx, childOptions{Stdout: &out, Silence: silence}, exe, args...)
		for l := range strings.Lines(out.String()) {
			line(strings.TrimSpace(l))
		}
		return err
	}, src)
}

// OrderLost is lost for a film of a vault.
func (t *Tool) OrderLost(ctx context.Context, open Opener, modTime time.Time) (bool, error) {
	src, stop, err := serve(open, modTime)
	if err != nil {
		return false, err
	}
	defer stop()
	return t.lost(ctx, src), nil
}

// withOrder gives FFmpeg's arguments the filter that puts the pictures back
// in order; the last argument is the file that is written.
func withOrder(args []string) []string {
	return slices.Insert(slices.Clone(args), len(args)-1, "-bsf:v:0", order.Filter)
}

// MendOrder looks at a film in a work folder and repairs it if it needs it;
// begin is called first. The repaired copy takes the place of file only when
// it is whole; with an error file is as it was.
func (t *Tool) MendOrder(ctx context.Context, file string, begin func()) (mended bool, err error) {
	if !order.MayBe(file) || !t.lost(ctx, file) {
		return false, nil
	}
	begin()
	before, err := os.Stat(file)
	if err != nil {
		return false, err
	}
	dot := strings.LastIndexByte(file, '.')
	work := file[:dot] + ".mended" + strings.ToLower(file[dot:])
	defer os.Remove(work) // ignore the error: it took the place of file, or goes with the work folder
	args := append([]string{"-nostats", "-progress", "pipe:1"}, order.RepairArgs(file, work)...)
	if err := t.run(ctx, args, 0, nil); err != nil {
		return false, err
	}
	after, err := os.Stat(work)
	if err != nil {
		return false, err
	}
	// The same pictures and the same sound: about the same size.
	if after.Size() < before.Size()/10*9 {
		return false, errors.New("the repaired film is not whole")
	}
	if t.lost(ctx, work) {
		return false, errors.New("the pictures are still in the wrong order")
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	return true, os.Rename(work, file)
}
