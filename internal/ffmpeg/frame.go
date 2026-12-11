// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package ffmpeg

// Frame: one picture of a film as a small JPEG, the preview picture of
// its row (0.30, package thumbs). FFmpeg jumps to the key frame before the
// second asked for (fast, only a few MB read from the cloud) and scales it.

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"time"
)

// frameArgs: the frame at second at, scaled to fit a square of side max.
func frameArgs(src string, at float64, max int) []string {
	m := strconv.Itoa(max)
	args := []string{"-hide_banner", "-nostats", "-loglevel", "error"}
	if at > 0 {
		args = append(args, "-ss", strconv.FormatFloat(at, 'f', 3, 64))
	}
	return append(args, "-i", src, "-map", "0:v:0", "-frames:v", "1", "-an", "-sn", "-dn",
		"-vf", "scale='min("+m+",iw)':'min("+m+",ih)':force_original_aspect_ratio=decrease:flags=bilinear,format=yuvj420p",
		"-q:v", "5", "-f", "image2pipe", "-c:v", "mjpeg", "pipe:1")
}

// ErrNoFrame: FFmpeg gave no picture at that second (the film is shorter,
// or has no picture).
var ErrNoFrame = errors.New("ffmpeg gave no frame")

// Frame gives the picture of the film at second at as a JPEG whose longer
// side is at most max pixels.
func (t *Tool) Frame(ctx context.Context, open Opener, modTime time.Time, at float64, max int) ([]byte, error) {
	exe, ok := t.Path()
	if !ok {
		return nil, ErrNotInstalled
	}
	src, stop, err := serve(open, modTime)
	if err != nil {
		return nil, err
	}
	defer stop()
	var out bytes.Buffer
	errs := &tail{max: 4 << 10}
	if err := runChild(ctx, childOptions{Stdout: &out, Stderr: errs, Silence: silence, Idle: true}, exe, frameArgs(src, at, max)...); err != nil {
		return nil, &Failed{Err: err, Output: errs.String()}
	}
	if out.Len() < 100 {
		return nil, ErrNoFrame
	}
	return out.Bytes(), nil
}
