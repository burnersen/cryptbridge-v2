// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package probe

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func readFilm(t *testing.T, name string) Info {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	info, err := File(bytes.NewReader(raw), int64(len(raw)), name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return info
}

// The details of "More details", as ffprobe says them for the same files
// (made with ffmpeg: 64x48, 0.2 s, 24000/1001 frames per second).
func TestDetails(t *testing.T) {
	check := func(name, what string, got, want any) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %s %v, want %v", name, what, got, want)
		}
	}

	// H.264 with a sample aspect ratio of 4:3, turned by 90 degrees, two
	// chapters in a text track; header after the film.
	info := readFilm(t, "h264-chapters.mp4")
	v, a := info.Streams[0], info.Streams[1]
	check("chapters.mp4", "fps", v.FPS, 23.976)
	check("chapters.mp4", "vfr", v.VFR, false)
	check("chapters.mp4", "frames", v.Frames, int64(5))
	check("chapters.mp4", "profile", v.Profile, "High")
	check("chapters.mp4", "bit depth", v.BitDepth, 8)
	check("chapters.mp4", "chroma", v.Chroma, "4:2:0")
	check("chapters.mp4", "display", [2]int{v.DisplayWidth, v.DisplayHeight}, [2]int{85, 48})
	check("chapters.mp4", "rotation", v.Rotation, 90)
	check("chapters.mp4", "aac", a.Profile, "LC")
	check("chapters.mp4", "chapters", info.Chapters, 2)
	check("chapters.mp4", "chapter track", info.Streams[2].Chapters, true)
	check("chapters.mp4", "faststart", *info.Faststart, false)
	check("chapters.mp4", "brand", info.Brand, "isom")
	if v.Bitrate <= 0 || a.Bitrate <= 0 || v.Keyframes <= 0 {
		t.Errorf("chapters.mp4: bit rates %d %d, key frames %v", v.Bitrate, a.Bitrate, v.Keyframes)
	}

	// HEVC Main 10 with HDR10 (PQ, BT.2020), header first, a title.
	info = readFilm(t, "hevc10-hdr10.mp4")
	v = info.Streams[0]
	check("hdr10.mp4", "profile", v.Profile, "Main 10")
	check("hdr10.mp4", "bit depth", v.BitDepth, 10)
	check("hdr10.mp4", "primaries", v.Primaries, "BT.2020")
	check("hdr10.mp4", "hdr", v.HDR, "HDR10")
	check("hdr10.mp4", "faststart", *info.Faststart, true)
	check("hdr10.mp4", "title", info.Title, "HDR test")
	if info.App == "" {
		t.Error("hdr10.mp4: no program")
	}

	// HEVC Main 10 with HLG in Matroska, two chapters.
	info = readFilm(t, "hevc10-hlg-chapters.mkv")
	v = info.Streams[0]
	check("hlg.mkv", "profile", v.Profile, "Main 10")
	check("hlg.mkv", "bit depth", v.BitDepth, 10)
	check("hlg.mkv", "hdr", v.HDR, "HLG")
	check("hlg.mkv", "chapters", info.Chapters, 2)
	check("hlg.mkv", "fps", v.FPS, 23.976)
	check("hlg.mkv", "sound bit depth", info.Streams[1].BitDepth, 0)
	if info.Faststart != nil {
		t.Error("hlg.mkv: faststart is a thing of MP4")
	}

	// The films of TestFilms: a constant frame rate in MP4 too.
	info = readFilm(t, "h264-aac.mp4")
	if info.Streams[0].FPS <= 0 {
		t.Error("h264-aac.mp4: no frame rate")
	}
}

// Dolby Vision cannot be made with ffmpeg alone: its configuration as
// bytes. Profile 8, level 6, RPU and base layer, compatible with HDR10.
func TestDolbyVision(t *testing.T) {
	var s Stream
	doviConfig([]byte{1, 0, 8<<1 | 6>>5, (6&31)<<3 | 1<<2 | 1, 1 << 4, 0, 0, 0}, &s)
	if s.HDR != "Dolby Vision 8.1" || s.DolbyCompat != "HDR10" {
		t.Errorf("got %q %q", s.HDR, s.DolbyCompat)
	}
	colours(9, 16, &s) // the PQ of the base layer does not hide Dolby Vision
	if s.HDR != "Dolby Vision 8.1" || s.Primaries != "BT.2020" {
		t.Errorf("after colours: %q %q", s.HDR, s.Primaries)
	}
	var five Stream
	doviConfig([]byte{1, 0, 5 << 1, 6 << 3, 0}, &five)
	if five.HDR != "Dolby Vision 5" || five.DolbyCompat != "" {
		t.Errorf("profile 5: %q %q", five.HDR, five.DolbyCompat)
	}
	doviConfig([]byte{1}, &five) // too short: nothing changes, no panic
}

// Dolby Atmos in dec3: the flag after one substream without dependents.
func TestAtmos(t *testing.T) {
	build := func(atmos bool) []byte {
		var w []bool
		put := func(v uint32, n int) {
			for i := n - 1; i >= 0; i-- {
				w = append(w, v>>i&1 == 1)
			}
		}
		put(768, 13) // data rate
		put(0, 3)    // one substream
		put(0, 19)   // fscod ... reserved
		put(0, 4)    // no dependent substreams
		put(0, 1)    // reserved
		put(0, 7)    // reserved
		if atmos {
			put(1, 1)
			put(16, 8) // complexity index
		} else {
			put(0, 1)
		}
		out := make([]byte, (len(w)+7)/8)
		for i, b := range w {
			if b {
				out[i/8] |= 0x80 >> (i % 8)
			}
		}
		return out
	}
	if !eac3Atmos(build(true)) {
		t.Error("Atmos not found")
	}
	if eac3Atmos(build(false)) {
		t.Error("Atmos found where there is none")
	}
	if eac3Atmos([]byte{0x30, 0x00, 0x00}) { // cut short: no flag to read
		t.Error("Atmos found in a cut box")
	}
}

func TestCodecConfigs(t *testing.T) {
	var s Stream
	av1Config([]byte{0x81, 1<<5 | 13, 0x40 | 0x0C}, &s) // High, 5.1, 10 bit, 4:2:0
	if s.Profile != "High" || s.Level != "5.1" || s.BitDepth != 10 || s.Chroma != "4:2:0" {
		t.Errorf("av1: %+v", s)
	}
	s = Stream{}
	vp9Config([]byte{2, 41, 10<<4 | 1<<1 | 1, 9, 16, 9}, &s)
	if s.Profile != "2" || s.Level != "4.1" || s.BitDepth != 10 || s.Chroma != "4:2:0" || !s.FullRange || s.HDR != "HDR10" {
		t.Errorf("vp9: %+v", s)
	}
	for p, want := range map[string]string{"\x12\x10": "LC", "\x2b\x10": "HE-AAC", "\xe8\x80": "HE-AAC v2", "": ""} {
		if got := aacProfile([]byte(p)); got != want {
			t.Errorf("aac %x: %q, want %q", p, got, want)
		}
	}
	// Nothing read from too few bytes, and no panic.
	for _, f := range []func([]byte, *Stream){avcConfig, hevcConfig, av1Config, vp9Config, doviConfig} {
		var e Stream
		f([]byte{1, 2}, &e)
		f(nil, &e)
	}
}
