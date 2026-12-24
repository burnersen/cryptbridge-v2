// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package ffmpeg

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/probe"
)

func TestMKVArgs(t *testing.T) {
	film := func(container string, codecs ...string) probe.Info {
		info := probe.Info{Known: true, Container: container, Streams: []probe.Stream{{Type: "video", Codec: "h264"}, {Type: "audio", Codec: "aac"}}}
		for _, c := range codecs {
			info.Streams = append(info.Streams, probe.Stream{Type: "subtitle", Codec: strings.TrimPrefix(c, "#"), Chapters: strings.HasPrefix(c, "#")})
		}
		return info
	}
	for _, c := range []struct {
		info probe.Info
		want string
	}{
		{film("matroska", "subrip"), "-map 0 -c copy"},
		{film("webm", "webvtt"), "-map 0 -c copy"},
		{film("mp4"), "-map 0:V -map 0:a? -c copy"},
		// The names of chapters are no subtitles, and do not count.
		{film("mp4", "#text", "mov_text", "eia_608", "webvtt", "dvd_subtitle"),
			"-map 0:V -map 0:a? -c copy -map 0:s:0 -c:s:0 srt -map 0:s:3 -c:s:1 copy"},
	} {
		if got := strings.Join(mkvTracks(c.info, false), " "); got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", c.info.Container, got, c.want)
		}
	}
	if got := strings.Join(mkvTracks(film("mp4", "mov_text", "dvd_subtitle"), true), " "); got != "-map 0:V -map 0:a? -c copy -map 0:s:1 -c:s:0 copy" {
		t.Errorf("a cut: %s", got)
	}
	got := strings.Join(mkvArgs(probe.Info{Container: "avi"}, "IN", "OUT"), " ")
	if got != "-hide_banner -nostats -progress pipe:1 -y -fflags +genpts -i IN -map 0:V -map 0:a? -c copy -max_muxing_queue_size 4096 -f matroska OUT" {
		t.Errorf("unknown: %s", got)
	}
	if NameAs("My.Film.mp4", FormatMKV) != "My.Film.mkv" || NameAs("a.avi", FormatMP4) != "a.mp4" {
		t.Error("names")
	}
	lines := "  Stream #0:0[0x100]: Video: h264 (High)\n  Stream #0:2[0x102](ger): Subtitle: dvb_teletext ([6][0][0][0] / 0x0006)\n  Stream #0:3[0x103](ger): Subtitle: dvb_subtitle\n"
	if m := subtitleLine.FindAllStringSubmatch(lines, -1); len(m) != 2 || m[0][1] != "dvb_teletext" || m[1][1] != "dvb_subtitle" {
		t.Errorf("subtitles FFmpeg names: %v", m)
	}
}

// TestLiveMKV makes MKVs with the real FFmpeg (see TestLiveRemux) of what
// films come in, and cuts them into one: nothing may be lost, and what an MKV
// cannot hold must not stop it.
func TestLiveMKV(t *testing.T) {
	exe := liveFFmpeg(t)
	dir := t.TempDir()
	srt, meta := filepath.Join(dir, "s.srt"), filepath.Join(dir, "chapters.txt")
	for name, text := range map[string]string{
		srt:  "1\n00:00:00,500 --> 00:00:02,000\nHello\n\n2\n00:00:02,500 --> 00:00:03,500\nLater\n\n",
		meta: ";FFMETADATA1\n[CHAPTER]\nTIMEBASE=1/1\nSTART=0\nEND=2\ntitle=One\n[CHAPTER]\nTIMEBASE=1/1\nSTART=2\nEND=4\ntitle=Two\n",
	} {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) string {
		t.Helper()
		var said bytes.Buffer
		if err := runChild(context.Background(), childOptions{Stderr: &said}, exe, args...); err != nil {
			t.Fatalf("%v: %v: %s", args, err, said.String())
		}
		return said.String()
	}
	film := func(name string, args ...string) string {
		out := filepath.Join(dir, name)
		run(append(append([]string{"-hide_banner", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25:duration=4",
			"-f", "lavfi", "-i", "sine=frequency=440:duration=4", "-i", srt, "-i", meta}, args...), out)...)
		return out
	}
	two := []string{"-map", "0:v", "-map", "1:a", "-map", "1:a", "-map", "2:s", "-map", "2:s", "-metadata:s:a:0", "language=ger", "-metadata:s:a:1", "language=eng"}
	tool := &Tool{fixed: exe}
	for _, c := range []struct {
		film  string
		audio string // of the MKV, in order
		subs  string
	}{
		{film("chapters.mp4", append(two, "-map_chapters", "3", "-c:v", "libx265", "-tag:v", "hvc1", "-c:a:0", "aac", "-c:a:1", "ac3", "-c:s", "mov_text")...), "aac ac3", "subrip subrip"},
		{film("camera.mov", "-map", "0:v", "-map", "1:a", "-c:v", "libx264", "-c:a", "pcm_s16be", "-timecode", "01:00:00:00"), "pcm", ""},
		{film("web.webm", "-map", "0:v", "-map", "1:a", "-map", "2:s", "-c:v", "libvpx", "-c:a", "libopus", "-c:s", "webvtt"), "opus", "d_webvtt/subtitles"},
		{film("old.avi", "-map", "0:v", "-map", "1:a", "-c:v", "mpeg4", "-bf", "2", "-c:a", "mp3"), "mp3", ""},
		{film("tv.ts", "-map", "0:v", "-map", "1:a", "-c:v", "libx264", "-c:a", "aac"), "aac", ""},
	} {
		f, err := os.Open(c.film)
		if err != nil {
			t.Fatal(err)
		}
		fi, _ := f.Stat()
		info, err := probe.File(f, fi.Size(), c.film)
		_ = f.Close() // ignore: read only
		if err != nil {
			t.Fatal(err)
		}
		open := func() (io.ReadSeekCloser, error) { return os.Open(c.film) }
		dst := filepath.Join(dir, filepath.Base(c.film)+".mkv")
		if err := tool.Remux(context.Background(), open, time.Now(), info, FormatMKV, "", dst, nil); err != nil {
			t.Errorf("%s: %v", c.film, err)
			continue
		}
		check := func(file, wanted string, length float64) {
			t.Helper()
			got := probeFile(t, file)
			var audio, subs []string
			for _, s := range got.Streams {
				switch s.Type {
				case "audio":
					audio = append(audio, s.Codec)
				case "subtitle":
					subs = append(subs, s.Codec)
				}
			}
			if got.Container != "matroska" || strings.Join(audio, " ") != c.audio || strings.Join(subs, " ") != wanted || got.Duration < length-0.3 || got.Duration > length+0.5 {
				t.Errorf("%s: %+v", file, got)
			}
			if said := run("-v", "error", "-i", file, "-map", "0:v", "-map", "0:a", "-f", "null", "-"); said != "" {
				t.Errorf("%s does not decode: %s", file, said)
			}
		}
		check(dst, c.subs, 4)
		files, err := tool.Cut(context.Background(), open, time.Now(), info, []Part{{Start: 0, End: 2}}, true, FormatMKV, t.TempDir(), func(string, float64) {})
		if err != nil {
			t.Errorf("cut of %s: %v", c.film, err)
			continue
		}
		wanted := c.subs
		if strings.HasSuffix(c.film, ".mp4") {
			wanted = "" // text subtitles of an MP4 stay out of a cut
		}
		check(files[0], wanted, 2)
	}
	// Back to an MP4: chapters must not be taken for subtitles.
	src := filepath.Join(dir, "chapters.mp4")
	out := filepath.Join(dir, "again.mp4")
	if err := tool.Remux(context.Background(), func() (io.ReadSeekCloser, error) { return os.Open(src) }, time.Now(), probeFile(t, src), FormatMP4, SoundBoth, out, nil); err != nil {
		t.Errorf("an MP4 with chapters: %v", err)
	}
}
