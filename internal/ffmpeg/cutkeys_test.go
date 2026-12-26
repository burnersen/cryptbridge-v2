// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package ffmpeg

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// Key frames at 0, 3, 4, 11 and 13 s, also asked for right at one, close to
// one and behind the last, in an MP4 and in an MKV with B-frames.
func TestLiveKeyTimes(t *testing.T) {
	exe := liveFFmpeg(t)
	tool := &Tool{fixed: exe}
	starts := []float64{0, 2.9, 3, 3.5, 4.04, 10, 11, 12.96, 14, 19.5}
	want := []KeyTimes{{0, 3}, {0, 3}, {3, 4}, {3, 4}, {4, 11}, {4, 11}, {11, 13}, {11, 13}, {13, 0}, {13, 0}}
	for _, name := range []string{"film.mp4", "film.mkv"} {
		film := filepath.Join(t.TempDir(), name)
		if err := runChild(context.Background(), childOptions{}, exe, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25:duration=20",
			"-c:v", "libx264", "-bf", "3", "-g", "1000", "-sc_threshold", "0", "-force_key_frames", "0,3,4,11,13", film); err != nil {
			t.Fatal(err)
		}
		got, err := tool.KeyTimes(context.Background(), func() (io.ReadSeekCloser, error) { return os.Open(film) }, time.Now(), starts)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n%v, not\n%v", name, got, want)
		}
	}
}
