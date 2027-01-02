// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

// Inspect: what is inside a video the program's own reader (internal/probe,
// MP4 and Matroska) cannot read, such as a .ts of a download, an AVI or a
// WMV (0.34, for clean names). FFmpeg is asked with -i alone: it reads the
// head of the file (a few MB through the local serve), prints what it found
// and ends; nothing is written.

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Inspection is what FFmpeg says about a file.
type Inspection struct {
	Format   string // as FFmpeg names it: "mpegts", "mov,mp4,m4a,3gp,3g2,mj2" ...
	Codec    string // of the first picture: h264, hevc, mpeg2video ...
	Width    int
	Height   int
	HDR      bool
	HDRKnown bool    // the colours of the picture were named
	Duration float64 // seconds; 0: not said
	FPS      float64 // 0: not said
}

var (
	inputLine = regexp.MustCompile(`(?m)^Input #0, ([^ ]+), from `)
	videoLine = regexp.MustCompile(`(?m)^\s*Stream #0:[^\n]*?: Video: ([^\n]*)$`)
	fpsWord   = regexp.MustCompile(`, ([0-9]+(?:\.[0-9]+)?) fps(?:,|$)`)
	sizeWord  = regexp.MustCompile(`(?:^|[ ,])([1-9][0-9]{1,4})x([1-9][0-9]{1,4})(?:[ ,\[]|$)`)
)

// hdrWords mark an HDR picture in FFmpeg's line (PQ of HDR10 and Dolby
// Vision, HLG); colourWords say the colours were named at all.
var (
	hdrWords    = []string{"smpte2084", "arib-std-b67"}
	colourWords = []string{"bt709", "bt2020", "smpte170m", "bt470bg", "smpte240m", "bt470m", "smpte2084", "arib-std-b67"}
)

// parseInspection reads FFmpeg's report of -i.
func parseInspection(out string) (Inspection, bool) {
	var in Inspection
	if m := inputLine.FindStringSubmatch(out); m != nil {
		in.Format = m[1]
	}
	in.Duration = durationIn([]byte(out))
	for _, m := range videoLine.FindAllStringSubmatch(out, -1) {
		line := m[1]
		if strings.Contains(line, "(attached pic)") {
			continue // the cover of a film, not its picture
		}
		codec := strings.Fields(line)
		if len(codec) == 0 {
			continue
		}
		in.Codec = strings.TrimRight(codec[0], ",")
		if s := sizeWord.FindStringSubmatch(line); s != nil {
			in.Width, _ = strconv.Atoi(s[1])  // ignore: the pattern has digits only
			in.Height, _ = strconv.Atoi(s[2]) // ignore: as above
		}
		if f := fpsWord.FindStringSubmatch(line); f != nil {
			in.FPS, _ = strconv.ParseFloat(f[1], 64) // ignore: the pattern has digits only
		}
		for _, w := range hdrWords {
			if strings.Contains(line, w) {
				in.HDR = true
			}
		}
		for _, w := range colourWords {
			if strings.Contains(line, w) {
				in.HDRKnown = true
			}
		}
		return in, true
	}
	return in, false
}

// inspectWait is the longest FFmpeg may take to read the head of a file.
const inspectWait = 2 * time.Minute

// Inspect asks FFmpeg what is inside a file; ok is false when it found no
// picture in it.
func (t *Tool) Inspect(ctx context.Context, open Opener, modTime time.Time) (Inspection, bool, error) {
	if _, ok := t.Path(); !ok {
		return Inspection{}, false, ErrNotInstalled
	}
	src, stop, err := serve(open, modTime)
	if err != nil {
		return Inspection{}, false, err
	}
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, inspectWait)
	defer cancel()
	report := t.report(ctx, src)
	if ctx.Err() != nil {
		return Inspection{}, false, ctx.Err()
	}
	in, found := parseInspection(report)
	return in, found, nil
}

// report is what FFmpeg says about src when it is asked with -i alone.
func (t *Tool) report(ctx context.Context, src string) string {
	exe, ok := t.Path()
	if !ok {
		return ""
	}
	out := &tail{max: 64 << 10}
	// FFmpeg ends with an error, as no output is named: its report is the answer.
	_ = runChild(ctx, childOptions{Stderr: out, Silence: silence, Idle: true}, exe, "-hide_banner", "-nostdin", "-request_size", "1048576", "-i", src) // ignore: see above
	return out.String()
}
