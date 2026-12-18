// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package shrink

import (
	"testing"

	"github.com/burnersen/cloudForge/cloudforge/kern"
)

// film is a video of two hours in 1080p with the picture codec, at 10
// Mbit/s, as ffprobe would read it.
func film(codec string) kern.VideoInfo {
	return kern.VideoInfo{
		GroesseBytes: 9_000_000_000, DauerSek: 7200, VideoCodec: codec,
		Breite: 1920, Hoehe: 1080, FPS: 24, VideoBitrateKbps: 10000,
	}
}

// Judge says what CloudForge's core would do, with the page's reasons.
func TestJudge(t *testing.T) {
	hevc, av1 := Defaults(), Defaults()
	av1.Codec = CodecAV1
	small := hevc
	small.MaxRes = 1080
	none := func(string) bool { return false }
	cases := []struct {
		name   string
		info   func() kern.VideoInfo
		file   string
		s      Settings
		reason string
		always bool
		target string
	}{
		{"H.264 converts", func() kern.VideoInfo { return film("h264") }, "Film (2020).mkv", hevc, "", false, "Film.2020.1080p.h265.mp4"},
		{"already H.265", func() kern.VideoInfo { return film("hevc") }, "film.mkv", hevc, StaysTarget, false, ""},
		{"MPEG-2 always", func() kern.VideoInfo { return film("mpeg2video") }, "tv.ts", hevc, "", true, "tv.1080p.h265.mp4"},
		{"H.265 to AV1 always", func() kern.VideoInfo { return film("hevc") }, "film.h265.mp4", av1, "", true, "film.1080p.av1.mp4"},
		{"under 720p", func() kern.VideoInfo { i := film("h264"); i.Breite, i.Hoehe = 720, 576; return i }, "dvd.mkv", hevc, StaysSmall, false, ""},
		{"too short", func() kern.VideoInfo { i := film("h264"); i.DauerSek = 20; return i }, "clip.mp4", hevc, StaysShort, false, ""},
		{"checked before", func() kern.VideoInfo { return film("h264") }, "film.h264.mp4", hevc, StaysChecked, false, ""},
		{"slim", func() kern.VideoInfo { i := film("h264"); i.VideoBitrateKbps = 300; return i }, "thin.mp4", hevc, StaysSlim, false, ""},
		{"interlaced", func() kern.VideoInfo { i := film("h264"); i.Halbbilder = true; return i }, "tv.mkv", hevc, StaysInterlaced, false, ""},
		{"Dolby Vision 5", func() kern.VideoInfo { i := film("hevc"); i.DolbyVision, i.DolbyVisionProfil = true, 5; return i }, "dv.mp4", hevc, StaysDolby, false, ""},
		{"4K H.265 made smaller", func() kern.VideoInfo {
			i := film("hevc")
			i.Breite, i.Hoehe, i.VideoBitrateKbps = 3840, 2160, 40000
			i.FarbKurve = "smpte2084"
			return i
		}, "Film.2160p.HDR.mkv", small, "", false, "Film.1080p.hdr.h265.mp4"},
	}
	for _, c := range cases {
		v := Judge(c.info(), c.file, c.s, none)
		if v.Reason != c.reason || v.Convert != (c.reason == "") || v.Always != c.always || v.Target != c.target {
			t.Errorf("%s: got %+v, want reason %q always %v target %q", c.name, v, c.reason, c.always, c.target)
		}
	}
}

// A converted version beside it: nothing to do. The name of the video
// itself never counts as taken (film.h265.mp4 with H.264 inside).
func TestJudgeSeesADoneResult(t *testing.T) {
	asked := ""
	v := Judge(film("h264"), "Film.mkv", Defaults(), func(name string) bool { asked = name; return true })
	if v.Convert || v.Reason != StaysDone || asked != "Film.1080p.h265.mp4" {
		t.Fatalf("got %+v, asked %q", v, asked)
	}
	v = Judge(film("h264"), "Film.1080p.h265.mp4", Defaults(), func(string) bool { return true })
	if !v.Convert || v.Target != "Film.1080p.h265.mp4" {
		t.Fatalf("its own name: %+v", v)
	}
	if v := Judge(film("h264"), "Film.mkv", Defaults(), nil); !v.Convert {
		t.Fatalf("without a list: %+v", v)
	}
}

// scaled gives the size CloudForge's core gives (kern/bildformat.go).
func TestScaled(t *testing.T) {
	for _, c := range []struct{ w, h, res, ww, wh int }{
		{3840, 2160, 1080, 1920, 1080},
		{3840, 1600, 1080, 1920, 800},
		{1920, 800, 720, 1280, 532}, // rounded down to even, as CloudForge does
		{1080, 1920, 720, 720, 1280},
		{1280, 720, 1080, 1280, 720}, // never grows
		{1920, 1080, 0, 1920, 1080},
		{0, 0, 1080, 0, 0},
		{4096, 2160, 1440, 2560, 1350},
	} {
		if w, h := scaled(c.w, c.h, c.res); w != c.ww || h != c.wh {
			t.Errorf("%dx%d at %d: %dx%d, want %dx%d", c.w, c.h, c.res, w, h, c.ww, c.wh)
		}
	}
}

// The name of a result tells what is inside, after CloudForge's rules.
func TestResultName(t *testing.T) {
	for _, c := range []struct {
		name      string
		info      kern.VideoInfo
		codec     string
		container string
		w, h      int
		want      string
	}{
		{"Film (2020).mkv", kern.VideoInfo{}, CodecHEVC, ContainerMP4, 1920, 1080, "Film.2020.1080p.h265.mp4"},
		{"video.h265.mp4.av1.mp4", kern.VideoInfo{}, CodecHEVC, ContainerMP4, 1920, 1080, "video.1080p.h265.mp4"},
		{"Film.2160p.HDR.x265.mkv", kern.VideoInfo{FarbKurve: "smpte2084"}, CodecHEVC, ContainerMP4, 1920, 1080, "Film.1080p.hdr.h265.mp4"},
		{"hlg.mkv", kern.VideoInfo{FarbKurve: "arib-std-b67"}, CodecAV1, ContainerMKV, 3840, 2160, "hlg.2160p.hdr.av1.mkv"},
		{"film.1080p.h265.mp4", kern.VideoInfo{}, CodecAV1, ContainerMKV, 1920, 1080, "film.1080p.av1.mkv"},
	} {
		if got := ResultName(c.name, c.info, c.codec, c.container, c.w, c.h); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
