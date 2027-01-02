// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// Key frames at 0, 3, 4, 11 and 13 s, also asked for right at one, close to
// one and behind the last, in an MP4 and in an MKV with B-frames.
func TestLiveKeyTimes(t *testing.T) {
	exe := liveFFmpeg(t)
	tool := &Tool{fixed: exe}
	starts := []float64{0, 2.9, 3, 3.5, 4.2, 10, 11, 12.96, 14, 19.5}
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

// Looking for the key frames of a mark takes the line the player wants at
// that moment. 0.48.1 read 24 to 30 MB for every mark; it may never be more
// again than the stretch between two key frames.
func TestLiveKeyTimesReadLittle(t *testing.T) {
	exe := liveFFmpeg(t)
	dir := t.TempDir()
	one, film := filepath.Join(dir, "one.mp4"), filepath.Join(dir, "film.mp4")
	// 10 s between two key frames, about 15 MB as in a film in 1080p, six times.
	for _, args := range [][]string{
		{"-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=25:duration=10,noise=alls=40:allf=t", "-c:v", "libx264", "-preset", "ultrafast",
			"-pix_fmt", "yuv420p", "-b:v", "12M", "-maxrate", "12M", "-bufsize", "12M", "-g", "250", "-sc_threshold", "0", one},
		{"-v", "error", "-stream_loop", "5", "-i", one, "-c", "copy", "-movflags", "+faststart", film},
	} {
		if err := runChild(context.Background(), childOptions{}, exe, args...); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(film)
	if err != nil {
		t.Fatal(err)
	}
	stretch := info.Size() / 6
	if stretch < 10<<20 {
		t.Fatalf("the film is too small to show anything: %d bytes between two key frames", stretch)
	}
	var read atomic.Int64
	got, err := (&Tool{fixed: exe}).KeyTimes(context.Background(), func() (io.ReadSeekCloser, error) {
		f, err := os.Open(film)
		return countedFile{f, &read}, err
	}, time.Now(), []float64{23})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != (KeyTimes{20, 30}) {
		t.Errorf("%v, not {20 30}", got)
	}
	t.Logf("%.1f MB read, %.1f MB between two key frames", float64(read.Load())/1e6, float64(stretch)/1e6)
	if read.Load() > stretch {
		t.Errorf("%d bytes read for one mark, more than the %d between two key frames", read.Load(), stretch)
	}
}

// countedFile holds only what an Opener gives: an *os.File inside would send
// itself past Read (sendfile).
type countedFile struct {
	io.ReadSeekCloser
	read *atomic.Int64
}

func (f countedFile) Read(p []byte) (int, error) {
	n, err := f.ReadSeekCloser.Read(p)
	f.read.Add(int64(n))
	return n, err
}
