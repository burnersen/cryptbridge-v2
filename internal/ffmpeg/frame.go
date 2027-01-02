// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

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
// quick takes the key frame before it instead (0.40): FFmpeg then decodes
// one picture, not all from there to the second (up to ten seconds of a
// film, read from the cloud); without "passthrough" it would throw that
// picture away, as it lies before the second, and one thread does not
// collect the next pictures first. -request_size: FFmpeg asks for the film
// in parts, else several MB more than it needs run into its connection.
func frameArgs(src string, at float64, max int, quick bool) []string {
	m := strconv.Itoa(max)
	args := []string{"-hide_banner", "-nostats", "-loglevel", "error"}
	if quick {
		args = append(args, "-threads", "1", "-noaccurate_seek")
	}
	if at > 0 {
		args = append(args, "-ss", strconv.FormatFloat(at, 'f', 3, 64))
	}
	args = append(args, "-request_size", "1048576", "-i", src, "-map", "0:v:0", "-frames:v", "1", "-an", "-sn", "-dn")
	if quick {
		args = append(args, "-fps_mode", "passthrough")
	}
	return append(args,
		"-vf", "scale='min("+m+",iw)':'min("+m+",ih)':force_original_aspect_ratio=decrease:flags=bilinear,format=yuvj420p",
		"-q:v", "5", "-f", "image2pipe", "-c:v", "mjpeg", "pipe:1")
}

// ErrNoFrame: FFmpeg gave no picture at that second (the film is shorter,
// or has no picture).
var ErrNoFrame = errors.New("ffmpeg gave no frame")

// Frame gives the picture of the film at second at as a JPEG whose longer
// side is at most max pixels; quick is content with the key frame before.
func (t *Tool) Frame(ctx context.Context, open Opener, modTime time.Time, at float64, max int, quick bool) ([]byte, error) {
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
	if err := runChild(ctx, childOptions{Stdout: &out, Stderr: errs, Silence: silence, Idle: true}, exe, frameArgs(src, at, max, quick)...); err != nil {
		return nil, &Failed{Err: err, Output: errs.String()}
	}
	if out.Len() < 100 {
		return nil, ErrNoFrame
	}
	return out.Bytes(), nil
}
