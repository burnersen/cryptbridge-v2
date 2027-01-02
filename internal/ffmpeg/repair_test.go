// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/repair"
)

func TestWithOrder(t *testing.T) {
	args := []string{"-i", "in", "-c", "copy", "out"}
	if got := strings.Join(withOrder(args), " "); got != "-i in -c copy -bsf:v:0 dts2pts out" {
		t.Error(got)
	}
	if strings.Join(args, " ") != "-i in -c copy out" {
		t.Error("the arguments were changed")
	}
}

// TestLiveOrder: a film whose container lost the times of its pictures is
// found and comes out right by every way, and a sound film is not touched.
func TestLiveOrder(t *testing.T) {
	exe := liveFFmpeg(t)
	tool, dir := Fixed(exe), t.TempDir()
	do := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(exe, append([]string{"-v", "error", "-y"}, args...)...).Output()
		if err != nil {
			t.Fatalf("ffmpeg %v: %v", args, err)
		}
		return string(out)
	}
	good, bad := filepath.Join(dir, "good.mp4"), filepath.Join(dir, "bad.mp4")
	do("-f", "lavfi", "-i", "testsrc2=s=320x180:r=25", "-f", "lavfi", "-i", "sine", "-t", "20", "-c:v", "libx264", "-preset", "veryfast",
		"-bf", "3", "-g", "50", "-c:a", "aac", "-ac", "2", good)
	do("-i", good, "-c", "copy", "-bsf:v", "setts=pts=DTS", bad)
	opener := func(f string) Opener { return func() (io.ReadSeekCloser, error) { return os.Open(f) } }
	ctx := context.Background()
	for f, want := range map[string]bool{good: false, bad: true} {
		if lost, err := tool.OrderLost(ctx, opener(f), time.Now()); err != nil || lost != want {
			t.Errorf("%s: lost %v, %v", filepath.Base(f), lost, err)
		}
		if got := probeFile(t, f).Streams[0].Untimed; got != want {
			t.Errorf("%s: untimed %v", filepath.Base(f), got)
		}
	}
	// pictures are the checksums of the pictures as they are shown.
	pictures := func(f string) (p []string) {
		for l := range strings.Lines(do("-i", f, "-map", "0:v:0", "-fps_mode", "passthrough", "-f", "framemd5", "-")) {
			if c := strings.Split(l, ","); len(c) == 6 && !strings.HasPrefix(l, "#") {
				p = append(p, strings.TrimSpace(c[5]))
			}
		}
		return p
	}
	want := pictures(good)
	right := func(name, f string, from, to int) {
		t.Helper()
		if tool.lost(ctx, f) {
			t.Errorf("%s: still in the wrong order", name)
		}
		got := pictures(f)
		if len(got) < to-from-1 || len(got) > to-from+5 {
			t.Fatalf("%s: %d pictures, want %d", name, len(got), to-from)
		}
		for i := range to - from - 8 { // the filter may misplace the very last one
			if got[i] != want[from+i] {
				t.Fatalf("%s: picture %d is another one", name, i)
			}
		}
	}

	out := filepath.Join(dir, "out.mp4")
	if err := tool.Remux(ctx, opener(bad), time.Now(), probeFile(t, bad), FormatMP4, SoundBoth, out, nil); err != nil {
		t.Fatal(err)
	}
	right("remux", out, 0, len(want))

	cut, err := tool.Cut(ctx, opener(bad), time.Now(), probeFile(t, bad), []Part{{Start: 4, End: 10}}, false, "mp4", dir, func(string, float64) {})
	if err != nil {
		t.Fatal(err)
	}
	if tool.lost(ctx, cut.Pieces[0].File) {
		t.Error("cut: still in the wrong order")
	}

	// An FFmpeg of 0.34 or earlier has no ffprobe beside it: the order of the
	// pictures is put right all the same, nothing else is looked at.
	old := filepath.Join(dir, "ffmpeg")
	if err := os.Symlink(exe, old); err != nil {
		t.Fatal(err)
	}
	again := filepath.Join(dir, "again.mp4")
	do("-i", bad, "-c", "copy", again)
	if mended, _, err := Fixed(old).Mend(ctx, again, nil, false, func() {}); !slices.Equal(mended, []repair.Fault{repair.Order}) || err != nil {
		t.Errorf("without ffprobe: %v, %v", mended, err)
	}
	right("mend without ffprobe", again, 0, len(want))
	if mended, _, err := Fixed(old).Mend(ctx, good, nil, true, func() {}); len(mended) > 0 || err != nil {
		t.Errorf("a sound film without ffprobe: %v, %v", mended, err)
	}

	began := 0
	begin := func() { began++ }
	if mended, _, err := tool.Mend(ctx, good, nil, false, begin); len(mended) > 0 || err != nil || began != 0 {
		t.Errorf("a sound film: %v, %v", mended, err)
	}
	if mended, _, err := tool.Mend(ctx, bad, []repair.Fault{repair.Speed}, false, begin); len(mended) > 0 || err != nil || began != 0 {
		t.Errorf("only the speed was asked for: %v, %v", mended, err)
	}
	if mended, _, err := tool.Mend(ctx, bad, nil, false, begin); !slices.Equal(mended, []repair.Fault{repair.Order}) || err != nil || began != 1 {
		t.Errorf("a film with the fault: %v, %v", mended, err)
	}
	right("mend", bad, 0, len(want))
	if left, err := filepath.Glob(filepath.Join(dir, "*.mended*")); err != nil || len(left) > 0 {
		t.Error("left behind:", left, err)
	}
}

func TestLines(t *testing.T) {
	var got []string
	w := &lines{to: func(l string) { got = append(got, l) }}
	for _, s := range []string{"on", "e\r\ntw", "o\n\nthr", "ee"} {
		if n, err := w.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatal(n, err)
		}
	}
	w.end()
	w.end()
	if strings.Join(got, "|") != "one|two||three" {
		t.Errorf("%q", got)
	}
}
