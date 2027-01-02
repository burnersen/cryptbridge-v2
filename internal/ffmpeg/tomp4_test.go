// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/probe"
)

func film(container string, streams ...probe.Stream) probe.Info {
	return probe.Info{Container: container, Known: true, Duration: 60, Streams: streams}
}

func TestPlanMP4(t *testing.T) {
	v := func(codec string) probe.Stream { return probe.Stream{Type: "video", Codec: codec} }
	a := func(codec string, ch int, def bool) probe.Stream {
		return probe.Stream{Type: "audio", Codec: codec, Channels: ch, Default: def}
	}
	s := func(codec string) probe.Stream { return probe.Stream{Type: "subtitle", Codec: codec} }
	hev1, hvc1 := v("hevc"), v("hevc")
	hev1.Tag, hvc1.Tag = "hev1", "hvc1"
	for name, c := range map[string]struct {
		info   probe.Info
		what   string
		sound  string
		beside int
		lost   int
	}{
		"mkv with DTS":             {film("matroska", v("h264"), a("dts", 6, true)), MP4Repack, "dts", 0, 0},
		"mkv with AAC":             {film("matroska", v("hevc"), a("aac", 2, true), s("subrip")), MP4Repack, "", 0, 0},
		"picture subtitles":        {film("matroska", v("h264"), a("ac3", 6, true), s("subrip"), s("hdmv_pgs_subtitle"), s("dvd_subtitle"), s("dvb_teletext")), MP4Repack, "ac3", 2, 1},
		"good mp4":                 {film("mp4", v("h264"), a("aac", 2, true)), MP4Fits, "", 0, 0},
		"good mp4, AC-3 second":    {film("mp4", v("h264"), a("aac", 2, true), a("ac3", 6, false)), MP4Fits, "ac3", 0, 0},
		"mp4 whose sound is AC-3":  {film("mp4", v("h264"), a("ac3", 6, true)), MP4Sound, "ac3", 0, 0},
		"mp4 with two marked ones": {film("mp4", v("h264"), a("aac", 2, true), a("aac", 6, true)), MP4Sound, "", 0, 0},
		"silent mp4":               {film("mp4", v("h264")), MP4Fits, "", 0, 0},
		"hev1":                     {film("mp4", hev1, a("aac", 2, true)), MP4Repack, "", 0, 0},
		"hvc1":                     {film("mp4", hvc1, a("aac", 2, true)), MP4Fits, "", 0, 0},
		"a camera's mov":           {film("mov", v("h264"), a("pcm_s16le", 2, true)), MP4Repack, "pcm_s16le", 0, 0},
		"webm":                     {film("webm", v("vp8"), a("vorbis", 2, true)), MP4Fits, "vorbis", 0, 0},
		"Xvid":                     {film("avi", v("mpeg4"), a("mp3", 2, false)), MP4Encode, "mp3", 0, 0},
		"DVD":                      {film("matroska", v("mpeg2video"), a("ac3", 6, true)), MP4Encode, "ac3", 0, 0},
		"a cover before the film":  {film("mp4", v("png"), v("h264"), a("aac", 2, true)), MP4Fits, "", 0, 0},
		"music":                    {film("mp4", a("aac", 2, true)), MP4Unread, "", 0, 0},
		"nothing known":            {probe.Info{Container: "avi"}, MP4Unread, "", 0, 0},
	} {
		p := planMP4(c.info)
		if p.What != c.what || strings.Join(p.Sound, " ") != c.sound || p.Beside != c.beside || p.Lost != c.lost {
			t.Errorf("%s: %+v", name, p)
		}
	}
}

func TestToMP4Args(t *testing.T) {
	p := planMP4(film("avi", probe.Stream{Type: "video", Codec: "mpeg4"}, probe.Stream{Type: "audio", Codec: "mp3", Channels: 2}))
	p.gen = true
	got := strings.Join(toMP4Args(p, "in", "out.mp4", SoundBoth, nil, nil), " ")
	for _, want := range []string{"-fflags +genpts -i in", "-map 0:V:0", "-c:v libx264", "-pix_fmt yuv420p", "-c:a:0 aac", "out.mp4"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing in %s", want, got)
		}
	}
	if strings.Contains(got, "-c:v copy") {
		t.Errorf("copied too: %s", got)
	}
}

// TestLiveToMP4 makes MP4s of what films come in with the real FFmpeg (see
// TestLiveRemux): every one has picture, AAC and its whole length, and the
// subtitles that are pictures lie beside it.
func TestLiveToMP4(t *testing.T) {
	exe := liveFFmpeg(t)
	dir := t.TempDir()
	srt := filepath.Join(dir, "s.srt")
	if err := os.WriteFile(srt, []byte("1\n00:00:00,500 --> 00:00:02,000\nHello\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	make1 := func(name string, args ...string) string {
		t.Helper()
		out := filepath.Join(dir, name)
		if b, err := exec.Command(exe, append(append([]string{"-hide_banner", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=321x240:rate=25:duration=4",
			"-f", "lavfi", "-i", "sine=frequency=440:duration=4", "-i", srt}, args...), out)...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, b)
		}
		return out
	}
	tool := &Tool{fixed: exe}
	sup := filepath.Join(dir, "s.sup")
	if err := os.WriteFile(sup, pgs(0, 1, 3), 0o600); err != nil {
		t.Fatal(err)
	}
	even := "scale=320:240,format=yuv420p"
	for _, c := range []struct {
		file, what, codec, subs string
	}{
		{make1("dts.mkv", "-map", "0:v", "-map", "1:a", "-map", "2:s", "-vf", even, "-c:v", "libx264", "-c:a", "ac3", "-ac", "6", "-c:s", "srt"), MP4Repack, "h264", ""},
		{make1("disc.mkv", "-i", sup, "-map", "0:v", "-map", "1:a", "-map", "2:s", "-map", "3:s", "-map", "3:s", "-vf", even, "-c:v", "libx264", "-c:a", "ac3",
			"-c:s", "copy", "-metadata:s:s:1", "language=ger", "-metadata:s:s:2", "language=eng", "-disposition:s:0", "0"), MP4Repack, "h264", ".sup .eng.sup"},
		{make1("sound.mp4", "-map", "0:v", "-map", "1:a", "-vf", even, "-c:v", "libx264", "-c:a", "ac3"), MP4Sound, "h264", ""},
		{make1("tv.ts", "-map", "0:v", "-map", "1:a", "-vf", even, "-c:v", "libx264", "-bf", "2", "-c:a", "mp2"), MP4Repack, "h264", ""},
		{make1("new.avi", "-map", "0:v", "-map", "1:a", "-vf", even, "-c:v", "libx264", "-bf", "2", "-c:a", "mp3"), MP4Repack, "h264", ""},
		{make1("old.avi", "-map", "0:v", "-map", "1:a", "-vf", even, "-c:v", "mpeg4", "-vtag", "XVID", "-c:a", "mp3"), MP4Encode, "h264", ""},
		{make1("old.wmv", "-map", "0:v", "-map", "1:a", "-c:v", "wmv2", "-c:a", "wmav2"), MP4Encode, "h264", ""},
		{make1("dvd.mpg", "-map", "0:v", "-map", "1:a", "-vf", even, "-c:v", "mpeg2video", "-c:a", "mp2"), MP4Encode, "h264", ""},
	} {
		name := filepath.Base(c.file)
		open := func() (io.ReadSeekCloser, error) { return os.Open(c.file) }
		info := headerOf(t, c.file)
		p, err := tool.PlanMP4(context.Background(), open, time.Time{}, info)
		if err != nil || p.What != c.what {
			t.Errorf("%s: %+v %v", name, p, err)
			continue
		}
		dst := filepath.Join(dir, "out-"+name+".mp4")
		subs, err := tool.ToMP4(context.Background(), open, time.Time{}, p, SoundBoth, dst, func(float64) {})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var endings []string
		for _, s := range subs {
			endings = append(endings, s.Ending)
			if fi, err := os.Stat(s.File); err != nil || fi.Size() < 200 {
				t.Errorf("%s: subtitle %s: %v", name, s.File, err)
			}
		}
		if strings.Join(endings, " ") != c.subs {
			t.Errorf("%s: beside it %q", name, endings)
		}
		got := probeFile(t, dst)
		after := planMP4(got)
		if after.What != MP4Fits || after.Codec != c.codec || len(after.Sound) != 0 || got.Duration < 3.9 || got.Duration > 4.3 {
			t.Errorf("%s became %+v, %.2f s", name, after, got.Duration)
		}
	}

	// Half a film is not taken for a whole one.
	p := planMP4(probeFile(t, filepath.Join(dir, "dts.mkv")))
	half := make1("half.mp4", "-map", "0:v", "-map", "1:a", "-vf", even, "-c:v", "libx264", "-c:a", "aac", "-t", "1")
	if err := tool.whole(context.Background(), filepath.Join(dir, "dts.mkv"), half, p, 4); !errors.Is(err, ErrNotWhole) {
		t.Errorf("half a film: %v", err)
	}
	// A header that says more than there is does not stop it.
	if err := tool.whole(context.Background(), filepath.Join(dir, "sound.mp4"), filepath.Join(dir, "out-sound.mp4.mp4"), p, 400); err != nil {
		t.Errorf("a header that says too much: %v", err)
	}
}

// headerOf is probeFile, also for films the program's own reader does not know.
func headerOf(t *testing.T, file string) probe.Info {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	info, err := probe.File(f, fi.Size(), file)
	if err != nil {
		t.Fatal(err)
	}
	return info
}
