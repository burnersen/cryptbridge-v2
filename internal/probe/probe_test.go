// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package probe

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The files in testdata were made with ffmpeg (0.2 s, 64x48); what ffprobe
// says about them is written here as one line per film.
var want = map[string]string{
	"h264-aac.mp4":           "mp4 | video h264 64x48 | audio aac 1ch 48000 ger",
	"h264-aac-faststart.mp4": "mp4 | video h264 64x48 | audio aac 1ch 48000",
	"h264-mp3.mp4":           "mp4 | video h264 64x48 | audio mp3 1ch 48000",
	"h264-mp3.mov":           "mov | video h264 64x48 | audio mp3 1ch 48000",
	"hevc-ac3.mp4":           "mp4 | video hevc 64x48 | audio ac3 1ch 48000",
	"h264-ac3.mkv":           "matroska | video h264 64x48 | audio ac3 6ch 48000 ger Kino",
	"hevc-eac3.mkv":          "matroska | video hevc 64x48 | audio eac3 1ch 48000",
	"h264-dts.mkv":           "matroska | video h264 64x48 | audio dts 1ch 48000",
	"vp9-opus.webm":          "webm | video vp9 64x48 | audio opus 1ch 48000",
	"film.avi":               "avi",
}

func describe(info Info) string {
	parts := []string{info.Container}
	for _, s := range info.Streams {
		line := s.Type + " " + s.Codec
		if s.Width > 0 {
			line += fmt.Sprintf(" %dx%d", s.Width, s.Height)
		}
		if s.Channels > 0 {
			line += fmt.Sprintf(" %dch %d", s.Channels, s.SampleRate)
		}
		if s.Lang != "" {
			line += " " + s.Lang
		}
		if s.Title != "" {
			line += " " + s.Title
		}
		parts = append(parts, line)
	}
	return strings.Join(parts, " | ")
}

func TestFilms(t *testing.T) {
	for name, w := range want {
		raw, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		info, err := File(bytes.NewReader(raw), int64(len(raw)), name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := describe(info); got != w {
			t.Errorf("%s:\n got  %s\n want %s", name, got, w)
		}
		if info.Known != (len(info.Streams) > 0) {
			t.Errorf("%s: Known %v", name, info.Known)
		}
		if info.Known && (info.Duration < 0.15 || info.Duration > 0.4) {
			t.Errorf("%s: duration %v", name, info.Duration)
		}
	}
}

// A damaged or cut file must never crash the program or read wildly: every
// prefix and a few flipped bytes of every film.
func TestDamagedFilms(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("testdata", "*"))
	for _, f := range files {
		raw, _ := os.ReadFile(f)
		for n := 0; n < len(raw); n += 1 + n/16 {
			cut := raw[:n]
			_, _ = File(bytes.NewReader(cut), int64(len(cut)), f) // ignore: only must not panic
		}
		for i := 0; i < len(raw) && i < 4000; i += 7 {
			bad := bytes.Clone(raw)
			bad[i] ^= 0xFF
			_, _ = File(bytes.NewReader(bad), int64(len(bad)), f) // ignore: only must not panic
		}
	}
}
