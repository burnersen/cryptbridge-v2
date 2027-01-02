// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/image/webp"
)

// TestLiveStills: a picture and the second it really stands at, from the
// films that are not like the others: held upright, pixels that are not
// square, HDR, a file without an index, a start that is not zero.
func TestLiveStills(t *testing.T) {
	exe := liveFFmpeg(t)
	dir := t.TempDir()
	film := func(name, size string, args ...string) string {
		out := filepath.Join(dir, name)
		args = append([]string{"-hide_banner", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=" + size + ":rate=25:duration=12"}, args...)
		var stderr bytes.Buffer
		if err := runChild(context.Background(), childOptions{Stderr: &stderr}, exe, append(args, out)...); err != nil {
			t.Fatalf("making %s: %v: %s", name, err, stderr.String())
		}
		return out
	}
	h264 := []string{"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-g", "50", "-bf", "2"}
	with := func(args ...string) []string { return append(append([]string{}, h264...), args...) }
	flat := film("flat.mp4", "640x360", h264...)
	turned := filepath.Join(dir, "turned.mp4")
	if err := runChild(context.Background(), childOptions{}, exe, "-v", "error", "-display_rotation", "90", "-i", flat, "-c", "copy", turned); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		file string
		w, h int
		hdr  bool
	}{
		{flat, 300, 168, false},
		{turned, 300, 532, false},
		{film("upright.mkv", "360x640", h264...), 300, 532, false},
		{film("dvd.mkv", "720x576", with("-vf", "setsar=64/45")...), 300, 168, false},
		{film("stream.ts", "640x360", h264...), 300, 168, false},
		{film("hdr.mkv", "640x360", "-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le", "-g", "50", "-x265-params", "log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc"), 300, 168, true},
		// Said to be HDR and is not: then without bringing colours down.
		{film("no-hdr.mkv", "640x360", h264...), 300, 168, true},
	} {
		s, err := Fixed(exe).OpenStills(func() (io.ReadSeekCloser, error) { return os.Open(c.file) }, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for _, exact := range []bool{false, true} {
			still, err := s.At(context.Background(), StillAsk{At: 7.4, Width: c.w, Exact: exact, HDR: c.hdr})
			if err != nil {
				t.Errorf("%s: %v", filepath.Base(c.file), err)
				continue
			}
			img, err := jpeg.Decode(bytes.NewReader(still.JPEG))
			if err != nil {
				t.Fatal(err)
			}
			if b := img.Bounds(); b.Dx() != c.w || math.Abs(float64(b.Dy()-c.h)) > 2 {
				t.Errorf("%s: %v", filepath.Base(c.file), b)
			}
			// A key frame every 2 s: the one before 7.4.
			want := 6.0
			if exact {
				want = 7.4
			}
			off := 0.05
			if filepath.Ext(c.file) == ".ts" {
				off = 2.1 // no index: FFmpeg may land at the key frame after it
			}
			if math.Abs(still.At-want) > off {
				t.Errorf("%s, exact %v: stands at %.2f, want %.1f", filepath.Base(c.file), exact, still.At, want)
			}
		}
		if _, err := s.At(context.Background(), StillAsk{At: 60, Width: 300, Exact: true}); err == nil {
			t.Errorf("%s: a picture from after the end", filepath.Base(c.file))
		}
		s.Close()
	}

	var pic bytes.Buffer
	if err := jpeg.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 640, 400)), nil); err != nil {
		t.Fatal(err)
	}
	raw, err := Fixed(exe).WebP(context.Background(), pic.Bytes(), 60)
	if err != nil {
		t.Fatal(err)
	}
	if img, err := webp.Decode(bytes.NewReader(raw)); err != nil || img.Bounds().Dx() != 640 {
		t.Errorf("WebP: %v", err)
	}
	if _, err := (&Tool{}).OpenStills(nil, time.Now()); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("without FFmpeg: %v", err)
	}
}
