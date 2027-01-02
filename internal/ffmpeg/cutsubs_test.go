// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/probe"
)

func TestPlanCut(t *testing.T) {
	sub := func(codec string) probe.Stream { return probe.Stream{Type: "subtitle", Codec: codec} }
	film := func(container, video string, subs ...probe.Stream) probe.Info {
		return probe.Info{Known: true, Container: container, Streams: append([]probe.Stream{{Type: "video", Codec: video}}, subs...)}
	}
	chapters := sub("mov_text")
	chapters.Chapters = true
	tool := &Tool{}
	for _, c := range []struct {
		name   string
		info   probe.Info
		format string
		want   CutPlan
	}{
		{"no subtitles", film("matroska", "h264"), "mp4", CutPlan{Format: "mp4"}},
		{"text and pictures", film("matroska", "h264", sub("subrip"), sub("hdmv_pgs_subtitle"), sub("ass"), sub("dvb_teletext")), "mp4", CutPlan{Format: "mp4", Text: 2, Picture: 1, Lost: 1}},
		{"an MKV keeps them", film("matroska", "h264", sub("subrip")), "mkv", CutPlan{Format: "mkv"}},
		{"names of chapters are none", film("mp4", "h264", chapters, sub("mov_text")), "mp4", CutPlan{Format: "mp4", Text: 1}},
		{"no picture for an MP4", film("matroska", "vp8", sub("subrip")), "mp4", CutPlan{Format: "mkv"}},
		{"not known", probe.Info{Container: "ts"}, "mp4", CutPlan{Format: "mp4", Unknown: true}},
	} {
		got, err := tool.PlanCut(context.Background(), nil, time.Time{}, c.info, c.format)
		if err != nil || got != c.want {
			t.Errorf("%s: %+v, %v", c.name, got, err)
		}
	}
}

func TestCutSound(t *testing.T) {
	info := probe.Info{Known: true, Container: "matroska", Streams: []probe.Stream{
		{Type: "audio", Codec: "ac3", Channels: 6}, {Type: "audio", Codec: "truehd", Channels: 8}, {Type: "audio", Codec: "pcm_s16le", Channels: 2}}}
	if got := strings.Join(cutSound(info), " "); got != "-c:a:1 aac -b:a:1 384k -c:a:2 aac -b:a:2 192k" {
		t.Error(got)
	}
	info.Container = "mp4"
	if got := cutSound(info); got != nil {
		t.Error("an MP4 keeps its sound:", got)
	}
}

func TestEndWithParts(t *testing.T) {
	srt := "1\n00:00:01,000 --> 00:00:09,500\nLong\n\n2\n00:00:08,000 --> 00:00:09,000\nSecond\n\n"
	want := strings.Replace(srt, "00:00:09,500", "00:00:07,250", 1)
	if got := string(endWithParts([]byte(srt), []float64{7.25, 12})); got != want {
		t.Error(got)
	}
	if got := string(endWithParts([]byte(srt), []float64{0})); got != srt {
		t.Error("a length that is not known changes nothing:", got)
	}
}

func TestBesides(t *testing.T) {
	dir := t.TempDir()
	line := "1\n00:00:01,000 --> 00:00:02,000\nHi\n\n"
	var tracks []subTrack
	var files []string
	for i, c := range []struct {
		ext, lang, text string
		def, forced     bool
	}{
		{".srt", "ger", line, true, true}, {".srt", "de", line, true, false}, {".srt", "eng", line, false, false}, {".srt", "eng", line, false, false},
		{".srt", "fre", "", false, false}, {".sup", "ger", "PG", false, false}, {".mks", "ger", "only a header", false, false},
	} {
		f := filepath.Join(dir, strconv.Itoa(i)+c.ext)
		if err := os.WriteFile(f, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
		tracks = append(tracks, subTrack{n: i, ext: c.ext, stream: probe.Stream{Lang: c.lang, Default: c.def, Forced: c.forced}})
	}
	subs, err := besides(tracks, files, []float64{10})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range subs {
		got = append(got, filepath.Base(s.File)+"="+s.Ending)
	}
	if want := "1.srt=.srt 5.sup=.sup 0.srt=.ger.forced.srt 2.srt=.eng.srt 3.srt=.eng.2.srt"; strings.Join(got, " ") != want {
		t.Errorf("%s, not %s", strings.Join(got, " "), want)
	}
}

// pgs is a .sup file with a small picture at each of the seconds, for half a
// second.
func pgs(at ...int) []byte {
	var out []byte
	part := func(ms int, kind byte, data ...byte) {
		out = append(out, 'P', 'G')
		out = binary.BigEndian.AppendUint32(out, uint32(ms*90))
		out = append(out, 0, 0, 0, 0, kind)
		out = binary.BigEndian.AppendUint16(out, uint16(len(data)))
		out = append(out, data...)
	}
	for i, s := range at {
		n := byte(2 * i)
		part(s*1000, 0x16, 1, 64, 0, 240, 0x10, 0, n, 0x80, 0, 0, 1, 0, 0, 0, 0, 0, 10, 0, 10)
		part(s*1000, 0x17, 1, 0, 0, 10, 0, 10, 0, 8, 0, 2)
		part(s*1000, 0x14, 0, 0, 1, 235, 128, 128, 255)
		part(s*1000, 0x15, 0, 0, 0, 0xC0, 0, 0, 14, 0, 8, 0, 2, 0, 0x88, 1, 0, 0, 0, 0x88, 1, 0, 0)
		part(s*1000, 0x80)
		part(s*1000+500, 0x16, 1, 64, 0, 240, 0x10, 0, n+1, 0, 0, 0, 0)
		part(s*1000+500, 0x17, 1, 0, 0, 10, 0, 10, 0, 8, 0, 2)
		part(s*1000+500, 0x80)
	}
	return out
}

// TestLiveCutPictureSubtitles: those of a Blu-ray and of a DVD come
// beside the film unchanged and move with it.
func TestLiveCutPictureSubtitles(t *testing.T) {
	exe := liveFFmpeg(t)
	dir := t.TempDir()
	sup := filepath.Join(dir, "s.sup")
	if err := os.WriteFile(sup, pgs(0, 5, 10, 21, 24, 30), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		var said, out bytes.Buffer
		if err := runChild(context.Background(), childOptions{Stderr: &said, Stdout: &out}, exe, append([]string{"-hide_banner", "-v", "error", "-y"}, args...)...); err != nil {
			t.Fatalf("%v: %v: %s", args, err, said.String())
		}
		return out.String()
	}
	vob := filepath.Join(dir, "s.mks")
	run("-i", sup, "-c:s", "dvdsub", "-s", "320x240", "-f", "matroska", vob)
	picture := []string{"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25:duration=40", "-f", "lavfi", "-i", "sine=duration=40", "-i", sup, "-i", vob,
		"-map", "0:v", "-map", "1:a", "-c:v", "libx264", "-g", "100", "-keyint_min", "100", "-sc_threshold", "0", "-c:a", "aac", "-metadata:s:s:0", "language=ger"}
	disc, dvd := filepath.Join(dir, "disc.mkv"), filepath.Join(dir, "dvd.mkv")
	run(append(picture, "-map", "2:s", "-c:s", "copy", disc)...)
	run(append(picture, "-map", "3:s", "-c:s", "copy", dvd)...)
	tool := &Tool{fixed: exe}
	for film, ending := range map[string]string{disc: ".sup", dvd: ".mks"} {
		open := func() (io.ReadSeekCloser, error) { return os.Open(film) }
		info := probeFile(t, film)
		if plan, err := tool.PlanCut(context.Background(), open, time.Now(), info, "mp4"); err != nil || plan != (CutPlan{Format: "mp4", Picture: 1}) {
			t.Errorf("%s: %+v, %v", ending, plan, err)
		}
		cut, err := tool.Cut(context.Background(), open, time.Now(), info, []Part{{Start: 6, End: 11}, {Start: 21, End: 26}}, true, "mp4", t.TempDir(), func(string, float64) {})
		if err != nil || cut.Format != "mp4" || len(cut.Pieces) != 1 || len(cut.Pieces[0].Subs) != 1 || cut.Pieces[0].Subs[0].Ending != ending {
			t.Errorf("%s: %+v, %v", ending, cut, err)
			continue
		}
		if got := probeFile(t, cut.Pieces[0].File); got.Duration < 12.5 || got.Duration > 14 {
			t.Errorf("%s: %.2f s", ending, got.Duration)
		}
		var at []float64
		for _, l := range strings.Split(run("-copyts", "-i", cut.Pieces[0].Subs[0].File, "-map", "0:s", "-c", "copy", "-f", "framecrc", "-"), "\n") {
			if f := strings.Split(l, ","); len(f) > 3 && !strings.HasPrefix(l, "#") {
				pts, _ := strconv.ParseFloat(strings.TrimSpace(f[2]), 64) // a wrong one is told below
				if film == disc {
					pts /= 90
				}
				if len(at) == 0 || pts/1000 > at[len(at)-1]+0.7 { // a picture comes in several packets
					at = append(at, pts/1000)
				}
			}
		}
		if len(at) != 4 {
			t.Errorf("%s: %v", film, at)
			continue
		}
		for i, want := range []float64{1, 6, 8, 11} { // 5, 10, 21 and 24 of the film
			if at[i] < want-0.05 || at[i] > want+0.35 {
				t.Errorf("%s: %v", film, at)
				break
			}
		}
	}
}

// TestLiveCutSubtitles cuts films with subtitles with the real FFmpeg (see
// TestLiveRemux). The line "Line n" stands at the second n and there is a
// key frame every 4 seconds, so where the lines are says whether they moved
// with the picture; one line lasts far beyond the end of the first part.
func TestLiveCutSubtitles(t *testing.T) {
	exe := liveFFmpeg(t)
	dir := t.TempDir()
	var srt strings.Builder
	for i := 1; i < 39; i++ {
		to := fmt.Sprintf("00:00:%02d,600", i)
		if i == 10 {
			to = "00:00:18,000"
		}
		fmt.Fprintf(&srt, "%d\n00:00:%02d,000 --> %s\nLine %d\n\n", i, i, to, i)
	}
	text := filepath.Join(dir, "s.srt")
	if err := os.WriteFile(text, []byte(srt.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	film := func(name string, args ...string) string {
		out := filepath.Join(dir, name)
		var said bytes.Buffer
		if err := runChild(context.Background(), childOptions{Stderr: &said}, exe, append(append([]string{"-hide_banner", "-v", "error", "-y",
			"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25:duration=40", "-f", "lavfi", "-i", "sine=duration=40", "-i", text}, args...), out)...); err != nil {
			t.Fatalf("%s: %v: %s", name, err, said.String())
		}
		return out
	}
	h264 := []string{"-map", "0:v", "-map", "1:a", "-map", "2:s", "-map", "2:s", "-c:v", "libx264", "-g", "100", "-keyint_min", "100", "-sc_threshold", "0",
		"-metadata:s:s:0", "language=eng", "-metadata:s:s:1", "language=ger", "-disposition:s:1", "default"}
	at := regexp.MustCompile(`(?m)^(\d\d:\d\d:\d\d,\d\d\d) --> (\d\d:\d\d:\d\d,\d\d\d)\n(?:<[^>]*>)*Line (\d+)`)
	sec := func(s string) float64 {
		d, err := time.ParseDuration(strings.NewReplacer(",", ".").Replace(s[:2] + "h" + s[3:5] + "m" + s[6:] + "s"))
		if err != nil {
			t.Fatal(err)
		}
		return d.Seconds()
	}
	tool := &Tool{fixed: exe}
	parts := []Part{{Start: 6, End: 11}, {Start: 21, End: 26}} // 4 to 11 and 20 to 26 by the key frames
	for _, c := range []struct {
		film, format string
		join         bool
		ends         string // of the subtitles beside each piece
		inside       int    // subtitles in it
	}{
		{film("a.mkv", append(h264, "-c:a", "ac3", "-c:s:0", "srt", "-c:s:1", "ass")...), "mp4", true, ".srt .eng.srt", 0},
		{filepath.Join(dir, "a.mkv"), "mp4", false, ".srt .eng.srt", 0},
		{filepath.Join(dir, "a.mkv"), "mkv", true, "", 2},
		{film("b.mp4", append(h264, "-c:a", "aac", "-c:s", "mov_text")...), "mp4", true, ".srt .eng.srt", 0},
		{filepath.Join(dir, "b.mp4"), "mkv", true, "", 2},
		{film("c.mov", append(h264, "-c:a", "pcm_s16be", "-c:s", "mov_text")...), "mp4", true, ".srt .2.srt", 0}, // a MOV says languages by numbers of its own
		{film("d.mkv", append(h264, "-c:a", "pcm_s16le", "-c:s", "srt")...), "mp4", true, ".srt .eng.srt", 0},
		{film("e.webm", "-map", "0:v", "-map", "1:a", "-map", "2:s", "-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "8", "-g", "100", "-keyint_min", "100", "-c:a", "libopus", "-c:s", "webvtt"), "webm", true, ".srt", 0},
		{filepath.Join(dir, "e.webm"), "mp4", true, ".srt", 0},
	} {
		name := filepath.Base(c.film) + " to " + c.format
		info := probeFile(t, c.film)
		cut, err := tool.Cut(context.Background(), func() (io.ReadSeekCloser, error) { return os.Open(c.film) }, time.Now(), info, parts, c.join, c.format, t.TempDir(), func(string, float64) {})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		lengths := []float64{13}
		lines := [][]int{{4, 5, 6, 7, 8, 9, 10, 20, 21, 22, 23, 24, 25}}
		if !c.join {
			lengths, lines = []float64{7, 6}, [][]int{lines[0][:7], lines[0][7:]}
		}
		if cut.Format != c.format || cut.Left || len(cut.Pieces) != len(lengths) {
			t.Errorf("%s: %+v", name, cut)
			continue
		}
		for i, piece := range cut.Pieces {
			got := probeFile(t, piece.File)
			inside, sound := 0, ""
			for _, s := range got.Streams {
				switch s.Type {
				case "subtitle":
					inside++
				case "audio":
					sound = s.Codec
				}
			}
			if got.Duration < lengths[i]-0.3 || got.Duration > lengths[i]+0.6+float64(inside)/4 || inside != c.inside || (strings.HasPrefix(sound, "pcm") && c.film != filepath.Join(dir, "c.mov")) {
				t.Errorf("%s, piece %d: %.2f s, not %.2f, subtitles %d, sound %s", name, i, got.Duration, lengths[i], inside, sound)
			}
			var ends []string
			for _, s := range piece.Subs {
				ends = append(ends, s.Ending)
			}
			if strings.Join(ends, " ") != c.ends {
				t.Errorf("%s, piece %d: %v beside it, not %s", name, i, ends, c.ends)
			}
			read := piece.Subs
			for k := range inside { // taken out to see their times
				f := filepath.Join(dir, "out.srt")
				if err := runChild(context.Background(), childOptions{}, exe, "-v", "error", "-y", "-i", piece.File, "-map", "0:s:"+strconv.Itoa(k), "-c:s", "srt", f); err != nil {
					t.Fatal(err)
				}
				read = append(read, SubFile{File: f})
			}
			for _, s := range read {
				b, err := os.ReadFile(s.File)
				if err != nil {
					t.Fatal(err)
				}
				found := at.FindAllStringSubmatch(strings.ReplaceAll(string(b), "\r", ""), -1)
				if len(found) != len(lines[i]) {
					t.Errorf("%s, piece %d: lines %v", name, i, found)
					continue
				}
				for k, m := range found {
					n := lines[i][k]
					want := float64(n - 4)
					if n >= 20 {
						want = float64(n - 20)
						if c.join {
							want += 7
						}
					}
					if m[3] != strconv.Itoa(n) || sec(m[1]) < want-0.05 || sec(m[1]) > want+0.35 {
						t.Errorf("%s, piece %d: line %s at %s, not %d at %.1f", name, i, m[3], m[1], n, want)
					}
					if n == 10 && s.Ending != "" && sec(m[2]) > 7.3 {
						t.Errorf("%s: a line stands over the next part: %s", name, m[2])
					}
				}
			}
		}
	}
}

// TestLiveCutNotForMP4: an old AVI whose picture no MP4 can hold becomes an
// MKV, also when an MP4 was asked for.
func TestLiveCutNotForMP4(t *testing.T) {
	exe := liveFFmpeg(t)
	src := filepath.Join(t.TempDir(), "old.avi")
	var said bytes.Buffer
	if err := runChild(context.Background(), childOptions{Stderr: &said}, exe, "-hide_banner", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25:duration=8",
		"-f", "lavfi", "-i", "sine=duration=8", "-c:v", "msmpeg4", "-g", "25", "-c:a", "wmav2", src); err != nil {
		t.Fatalf("%v: %s", err, said.String())
	}
	tool := &Tool{fixed: exe}
	info := probe.Info{Container: "avi"}
	open := func() (io.ReadSeekCloser, error) { return os.Open(src) }
	if plan, err := tool.PlanCut(context.Background(), open, time.Now(), info, "mp4"); err != nil || plan != (CutPlan{Format: "mkv"}) {
		t.Errorf("%+v, %v", plan, err)
	}
	cut, err := tool.Cut(context.Background(), open, time.Now(), info, []Part{{Start: 2, End: 4}, {Start: 5, End: 7}}, true, "mp4", t.TempDir(), func(string, float64) {})
	if err != nil || cut.Format != "mkv" || len(cut.Pieces) != 1 || !strings.HasSuffix(cut.Pieces[0].File, ".mkv") {
		t.Fatalf("%+v, %v", cut, err)
	}
	if got := probeFile(t, cut.Pieces[0].File); got.Duration < 3.5 || got.Duration > 6 {
		t.Errorf("%.2f s", got.Duration)
	}
}

// TestLiveCutGapInsideKeyFrames: with a key frame every 4 seconds the
// second of two parts begins before the first ends. Joined, that stretch
// played twice (0.48.0); now the two are one, and the gap is said.
func TestLiveCutGapInsideKeyFrames(t *testing.T) {
	exe := liveFFmpeg(t)
	dir := t.TempDir()
	srt := filepath.Join(dir, "s.srt")
	if err := os.WriteFile(srt, []byte("1\n00:00:05,000 --> 00:00:06,000\nHello\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	video := []string{"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25:duration=30", "-i", srt, "-map", "0", "-c:v", "libx264", "-g", "100", "-keyint_min", "100", "-sc_threshold", "0"}
	tool := &Tool{fixed: exe}
	for name, args := range map[string][]string{"plain.mp4": nil, "subs.mkv": {"-map", "1", "-c:s", "srt"}} {
		film := filepath.Join(dir, name)
		if err := runChild(context.Background(), childOptions{}, exe, append(append([]string{"-v", "error", "-y"}, append(video, args...)...), film)...); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			parts  []Part
			join   bool
			length []float64
			stayed int
		}{
			{[]Part{{6, 11}, {11.5, 15}}, true, []float64{11}, 1},             // 4 to 15
			{[]Part{{6, 11}, {11, 15}}, true, []float64{11}, 0},               // they touch: nothing stayed that should not
			{[]Part{{6, 11}, {12.5, 15}}, true, []float64{10}, 0},             // 4 to 11, 12 to 15
			{[]Part{{6, 8}, {8, 9}, {9.6, 10}}, true, []float64{6}, 1},        // 4 to 10
			{[]Part{{6, 11}, {11.5, 15}}, false, []float64{7, 7}, 0},          // two files: each as marked
			{[]Part{{8, 11}}, true, []float64{3}, 0},                          // right at a key frame: from there, not from the one before
			{[]Part{{0, 3}, {4, 7}, {25, 29}}, true, []float64{3 + 3 + 5}, 0}, // 24 to 29
		} {
			cut, err := tool.Cut(context.Background(), func() (io.ReadSeekCloser, error) { return os.Open(film) }, time.Now(), probeFile(t, film), c.parts, c.join, "mp4", t.TempDir(), func(string, float64) {})
			if err != nil {
				t.Errorf("%s %v: %v", name, c.parts, err)
				continue
			}
			if len(cut.Pieces) != len(c.length) || cut.Stayed != c.stayed {
				t.Errorf("%s %v: %d pieces, %d stayed", name, c.parts, len(cut.Pieces), cut.Stayed)
				continue
			}
			for i, piece := range cut.Pieces {
				if got := probeFile(t, piece.File).Duration; got < c.length[i]-0.15 || got > c.length[i]+0.15*float64(len(c.parts)+1) {
					t.Errorf("%s %v, piece %d: %.2f s, not %.2f", name, c.parts, i, got, c.length[i])
				}
			}
		}
	}
}
