// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package shrink

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/burnersen/ShrinkForge/shrinkforge/kern"

	"github.com/burnersen/CryptCentral/internal/cleanname"
)

// adopted counts the long runs handed to Prepare's adopt.
var adopted atomic.Int64

func prepareForTests() { Prepare(func(*exec.Cmd) { adopted.Add(1) }) }

// Short runs stay as they are, long ones go through Prepare's hooks
// (prepare_linux_test.go: a session of their own).
func TestPrepare(t *testing.T) {
	prepareForTests()
	short := exec.Command("ffprobe", "-version")
	path := short.Path
	kern.BefehlAnpassen(short, false)
	if short.Path != path || short.SysProcAttr != nil {
		t.Fatalf("a short run changed: %s %+v", short.Path, short.SysProcAttr)
	}
	if kern.BefehlGestartet == nil {
		t.Fatal("adopt not set")
	}
}

func TestExtraNames(t *testing.T) {
	if got := ExtraName("film.1080p.h265.mp4", ".ger.forced.sup"); got != "film.1080p.h265.ger.forced.sup" {
		t.Fatal(got)
	}
	r := Result{Target: "film.1080p.h265.mp4", Extras: []Extra{
		{File: "/w/1.sup", Name: "film.1080p.h265.ger.sup"},
		{File: "/w/2.sup", Name: "film.1080p.h265.eng.forced.sup"},
	}}
	r.Renamed("film.1080p.h265 (2).mp4")
	if r.Target != "film.1080p.h265 (2).mp4" || r.Extras[0].Name != "film.1080p.h265 (2).ger.sup" ||
		r.Extras[1].Name != "film.1080p.h265 (2).eng.forced.sup" {
		t.Fatalf("%+v", r)
	}
}

// The parts CloudForge's core names become codes for the page.
func TestFailureOf(t *testing.T) {
	for teil, code := range map[string]string{
		"Qualitaetsmessung fehlgeschlagen":                        "measure",
		"Groessenprobe":                                           "probe",
		"Umwandeln fehlgeschlagen":                                "convert",
		"Pruefung nicht bestanden - Dauer":                        "check",
		"beim Umwandeln fehlten Bilder (x) - das Original bleibt": "frames",
		"Vor dem Umpacken":                                        "other",
	} {
		err := failureOf(&kern.Fehlschlag{Teil: teil, Err: errors.New("x")})
		if err.Code != code {
			t.Errorf("%s: %s, want %s", teil, err.Code, code)
		}
	}
	if failureOf(errors.New("plain")).Code != "other" {
		t.Error("plain error")
	}
}

// tools is the real FFmpeg of the tests (CRYPTCENTRAL_TEST_FFMPEG, with
// ffprobe beside it), as in package ffmpeg.
func tools(t *testing.T) Tools {
	t.Helper()
	exe := os.Getenv("CRYPTCENTRAL_TEST_FFMPEG")
	if exe == "" || exe == "original" {
		t.Skip("CRYPTCENTRAL_TEST_FFMPEG not set to an FFmpeg with ffprobe beside it")
	}
	probe := filepath.Join(filepath.Dir(exe), "ffprobe"+filepath.Ext(exe))
	if _, err := os.Stat(probe); err != nil {
		t.Skip("no ffprobe beside " + exe)
	}
	return Tools{FFmpeg: exe, FFprobe: probe}
}

// clip makes a test video with FFmpeg's own pictures and sound.
func clip(t *testing.T, ffmpeg, file, codec string, seconds int) {
	t.Helper()
	cmd := exec.Command(ffmpeg, "-hide_banner", "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=25:duration="+strconv.Itoa(seconds),
		"-f", "lavfi", "-i", "sine=frequency=440:duration="+strconv.Itoa(seconds),
		"-c:v", codec, "-b:v", "8M", "-c:a", "aac", "-ac", "2", "-metadata:s:a:0", "language=ger", file)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// steps records the steps the core reports.
func steps() (*Reporter, func() []string) {
	var mu sync.Mutex
	var seen []string
	r := NewReporter(1, func(l Live) {
		mu.Lock()
		if len(seen) == 0 || seen[len(seen)-1] != l.Step {
			seen = append(seen, l.Step)
		}
		mu.Unlock()
	}, nil)
	return r, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

// An MPEG-2 video is always converted (CloudForge: neither the target nor
// H.264); a short one with CloudForge's fixed CRF, without measuring. The
// result is H.265 in MP4, checked, named after what is inside, and the
// long runs went through Prepare's hooks.
func TestConvertWithRealFFmpeg(t *testing.T) {
	tl := tools(t)
	prepareForTests()
	dir := t.TempDir()
	src := filepath.Join(dir, "Clip (2026).mkv")
	clip(t, tl.FFmpeg, src, "mpeg2video", 12)
	work := filepath.Join(dir, "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	c := NewConverter(Defaults(), tl, work)
	if name, preset := c.Encoder(); name != EncoderX265 && name != EncoderNVENC || preset == "" {
		t.Fatalf("encoder %q %q", name, preset)
	}
	v, err := c.Look(src, filepath.Base(src), Ask{Rules: cleanname.Standard})
	if err != nil || !v.Convert || !v.Always || v.Target != "Clip.2026.720p.h265.mp4" {
		t.Fatalf("look: %+v %v", v, err)
	}
	before := adopted.Load()
	r, seen := steps()
	res, err := c.Convert(context.Background(), src, filepath.Base(src), work, r, Ask{Rules: cleanname.Standard})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Converted || res.Target != "Clip.2026.720p.h265.mp4" || res.Reason != "" || res.CRF == 0 || res.After <= 0 || res.Before <= 0 {
		t.Fatalf("%+v", res)
	}
	info, err := kern.KopfdatenLesen(tl.FFprobe, res.File)
	if err != nil || info.VideoCodec != "hevc" || info.Breite != 1280 || info.VideoKennung != "hvc1" || len(info.Tonspuren) == 0 {
		t.Fatalf("result: %+v %v", info, err)
	}
	if got := seen(); !slices.Contains(got, StepConvert) || !slices.Contains(got, StepCheck) {
		t.Fatalf("steps %v", got)
	}
	if adopted.Load() == before {
		t.Fatal("the long runs did not go through adopt")
	}
}

// A short H.264 video stays (too short to measure): nothing is made.
func TestConvertLeavesAShortH264(t *testing.T) {
	tl := tools(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "short.mp4")
	clip(t, tl.FFmpeg, src, "libx264", 10)
	c := NewConverter(Defaults(), tl, dir)
	res, err := c.Convert(context.Background(), src, "short.mp4", dir, NewReporter(1, nil, nil), Ask{})
	if err != nil || res.Converted || res.Reason != StaysShort || res.File != "" {
		t.Fatalf("%+v %v", res, err)
	}
	if v, err := c.Look(src, "short.mp4", Ask{}); err != nil || v.Convert || v.Reason != StaysShort {
		t.Fatalf("look: %+v %v", v, err)
	}
	text := filepath.Join(dir, "notes.mkv")
	if err := os.WriteFile(text, []byte("not a video"), 0o600); err != nil {
		t.Fatal(err)
	}
	if v, err := c.Look(text, "notes.mkv", Ask{}); err == nil || v.Reason != StaysUnread {
		t.Fatalf("not a video: %+v %v", v, err)
	}
	if _, err := c.Convert(context.Background(), text, "notes.mkv", dir, NewReporter(1, nil, nil), Ask{}); err == nil {
		t.Fatal("converted a text")
	} else if f := (*Failure)(nil); !errors.As(err, &f) || f.Code != "read" {
		t.Fatalf("got %v", err)
	}
}

// noise makes a test video of noise: hardly smaller in any codec, so
// converting it never pays.
func noise(t *testing.T, ffmpeg, file string, seconds int) {
	t.Helper()
	cmd := exec.Command(ffmpeg, "-hide_banner", "-v", "error", "-y",
		"-f", "lavfi", "-i", "nullsrc=size=1280x720:rate=8:duration="+strconv.Itoa(seconds)+",geq=lum='random(1)*255':cb=128:cr=128",
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "30", "-pix_fmt", "yuv420p", "-an", file)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// A measured H.264 that would not save enough stays, nothing is made, and
// Marked is its name with CloudForge's mark (0.35.1: the next look knows it
// at once). With the mark the look says "checked"; asked to convert anyway
// (Force), it is measured again.
func TestConvertMarksWhatDoesNotPay(t *testing.T) {
	tl := tools(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "Noise.2026.1080p.x264.mp4")
	noise(t, tl.FFmpeg, src, 30)
	s := Defaults()
	s.MinSaving, s.Windows, s.WindowSec, s.PresetHEVC, s.Encoder = 80, 4, 5, "ultrafast", EncoderCPU
	s.VMAF, s.VMAFLow = 80, 70 // reached soon: measuring noise takes long
	c := NewConverter(s, tl, dir)
	res, err := c.Convert(context.Background(), src, filepath.Base(src), dir, NewReporter(1, nil, nil), Ask{Rules: cleanname.Standard})
	if err != nil || res.Converted || res.Reason != StaysPays || res.File != "" {
		t.Fatalf("%+v %v", res, err)
	}
	if res.Marked != "Noise.2026.cf.720p.h264.mp4" { // the clean name of what is inside, with the mark
		t.Fatalf("marked %q", res.Marked)
	}
	if v, err := c.Look(src, res.Marked, Ask{}); err != nil || v.Convert || v.Reason != StaysChecked {
		t.Fatalf("look with the mark: %+v %v", v, err)
	}
	if v, err := c.Look(src, res.Marked, Ask{Force: true}); err != nil || !v.Convert || strings.Contains(v.Target, ".cf.") {
		t.Fatalf("look with the mark, forced: %+v %v", v, err)
	}
	if v, err := c.Look(src, "Noise.2026.1080p.h264.mp4", Ask{}); err != nil || !v.Convert {
		t.Fatalf("a plain .h264 is measured: %+v %v", v, err)
	}
}

// The page names the encoder that really works (0.36): the card for H.265,
// for AV1 only where the card has it (RTX 40), with the card's preset.
func TestEncoderNames(t *testing.T) {
	s := Defaults()
	s.PresetNVENC, s.PresetHEVC, s.PresetAV1 = "p6", "slow", 7
	conv := func(codec, hevc, av1 string) *Converter {
		e := s.Kern("", "", "")
		e.Codec, e.HEVCEncoderAktiv, e.AV1EncoderAktiv = codec, hevc, av1
		return &Converter{s: s, e: e}
	}
	cases := []struct {
		c            *Converter
		name, preset string
	}{
		{conv(kern.CodecHEVC, kern.EncoderHEVCNVENC, kern.EncoderSVTAV1), EncoderNVENC, "p6"},
		{conv(kern.CodecHEVC, kern.EncoderX265, kern.EncoderSVTAV1), EncoderX265, "slow"},
		{conv(kern.CodecHEVC, "", ""), EncoderX265, "slow"},
		{conv(kern.CodecAV1, kern.EncoderHEVCNVENC, kern.EncoderAV1NVENC), EncoderNVENC, "p6"},
		{conv(kern.CodecAV1, kern.EncoderHEVCNVENC, kern.EncoderSVTAV1), EncoderSVT, "7"}, // RTX 20: no AV1 on the card
	}
	for i, c := range cases {
		if name, preset := c.c.Encoder(); name != c.name || preset != c.preset {
			t.Errorf("%d: %q %q, want %q %q", i, name, preset, c.name, c.preset)
		}
	}
}

// Without a card that works (as on every test machine), NewConverter stays
// on the processor for both formats.
func TestNewConverterWithoutCard(t *testing.T) {
	for _, codec := range []string{CodecHEVC, CodecAV1} {
		s := Defaults()
		s.Codec = codec
		c := NewConverter(s, Tools{FFmpeg: filepath.Join(t.TempDir(), "no-ffmpeg")}, t.TempDir())
		if kern.AufKarte(c.e) || c.e.Karte != (kern.Karte{}) {
			t.Fatalf("%s: on the card without one: %+v", codec, c.e.Karte)
		}
		if codec == CodecHEVC && c.e.AnkerNiedrig != kern.Standard().HEVCAnkerNiedrig {
			t.Fatalf("x265's scale changed: %d", c.e.AnkerNiedrig)
		}
	}
	s := Defaults()
	s.Encoder = EncoderCPU
	if c := NewConverter(s, Tools{}, t.TempDir()); kern.AufKarte(c.e) {
		t.Fatal("only the processor")
	}
}
