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
	"testing"
	"time"
)

// FFmpeg's report of -i, as FFmpeg 9 prints it.
func TestParseInspection(t *testing.T) {
	for _, c := range []struct {
		name, out string
		want      Inspection
		found     bool
	}{
		{"ts", `Input #0, mpegts, from 'http://127.0.0.1:41234/x/film':
  Duration: 00:00:02.02, start: 1.456778, bitrate: 237 kb/s
  Program 1
  Stream #0:0[0x100]: Video: h264 (High) ([27][0][0][0] / 0x001B), yuv420p(tv, bt709, progressive), 1920x1080 [SAR 1:1 DAR 16:9], 25 fps, 25 tbr, 90k tbn
  Stream #0:1[0x101]: Audio: aac (LC) ([15][0][0][0] / 0x000F), 44100 Hz, stereo, fltp, 71 kb/s
At least one output file must be specified`, Inspection{Format: "mpegts", Codec: "h264", Width: 1920, Height: 1080, HDRKnown: true, Duration: 2.02, FPS: 25}, true},
		{"avi without colours", `Input #0, avi, from 'x':
  Stream #0:0: Video: mpeg4 (Simple Profile) (xvid / 0x64697678), yuv420p, 720x576 [SAR 1:1 DAR 5:4], 25 fps, 25 tbr, 25 tbn`,
			Inspection{Format: "avi", Codec: "mpeg4", Width: 720, Height: 576, FPS: 25}, true},
		{"hdr", `Input #0, matroska,webm, from 'x':
  Stream #0:0: Video: hevc (Main 10), yuv420p10le(tv, bt2020nc/bt2020/smpte2084, progressive), 3840x2160 [SAR 1:1 DAR 16:9], 23.98 fps`,
			Inspection{Format: "matroska,webm", Codec: "hevc", Width: 3840, Height: 2160, HDR: true, HDRKnown: true, FPS: 23.98}, true},
		{"cover first", `Input #0, mov,mp4,m4a,3gp,3g2,mj2, from 'x':
  Stream #0:0[0x1](und): Video: mjpeg (Baseline), yuvj420p(pc, bt470bg/unknown/unknown), 600x600, 90k tbn (attached pic)
  Stream #0:1[0x2](und): Video: av1 (Main) (av01 / 0x31307661), yuv420p(tv, bt709), 1280x536, 24 fps`,
			Inspection{Format: "mov,mp4,m4a,3gp,3g2,mj2", Codec: "av1", Width: 1280, Height: 536, HDRKnown: true, FPS: 24}, true},
		{"sound only", `Input #0, mp3, from 'x':
  Stream #0:0: Audio: mp3, 44100 Hz, stereo, fltp, 128 kb/s`, Inspection{Format: "mp3"}, false},
		{"nothing", `x: Invalid data found when processing input`, Inspection{}, false},
	} {
		got, found := parseInspection(c.out)
		if got != c.want || found != c.found {
			t.Errorf("%s: %+v %v, want %+v %v", c.name, got, found, c.want, c.found)
		}
	}
}

// With a real FFmpeg: a .ts and an AVI are read through the local serve.
func TestLiveInspect(t *testing.T) {
	exe := liveFFmpeg(t)
	dir := t.TempDir()
	for _, c := range []struct {
		file string
		args []string
		want Inspection
	}{
		{"film.ts", []string{"-c:v", "libx264", "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709"},
			Inspection{Format: "mpegts", Codec: "h264", Width: 640, Height: 360, HDRKnown: true, Duration: 2, FPS: 25}},
		{"film.avi", []string{"-c:v", "mpeg4"}, Inspection{Format: "avi", Codec: "mpeg4", Width: 640, Height: 360, Duration: 2, FPS: 25}},
	} {
		film := filepath.Join(dir, c.file)
		args := append([]string{"-hide_banner", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25:duration=2"}, c.args...)
		if out, err := exec.Command(exe, append(args, film)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		open := func() (io.ReadSeekCloser, error) { return os.Open(film) }
		got, found, err := Fixed(exe).Inspect(context.Background(), open, time.Now())
		if err != nil || !found || got != c.want {
			t.Errorf("%s: %+v %v %v, want %+v", c.file, got, found, err, c.want)
		}
	}
}
