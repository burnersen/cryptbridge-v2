// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/burnersen/CryptCentral/internal/probe"
)

// Two things the player asks for while a film plays (0.29):
//
//   - Subtitle: one subtitle track inside the film as WebVTT, for browsers
//     that do not show the subtitles of a film themselves (Chrome, Edge,
//     Firefox; Safari does).
//   - Sound: the film with another sound track, made on the fly. Only
//     Safari switches the sound tracks of a film; for every other browser
//     FFmpeg copies the picture and the chosen sound into a fragmented MP4
//     that plays while it is made. The sound becomes AAC stereo when the
//     browser could not play it (AC-3, DTS); the picture is never touched.
//     A jump starts it anew at that point (start, in seconds).

// SubtitleText reports whether a subtitle codec is text (a picture
// subtitle, PGS or VobSub, cannot become WebVTT).
func SubtitleText(codec string) bool { return textSubtitles[codec] }

// subtitleArgs: the subtitle track n (counted among the subtitles) from
// second start on, for dur seconds (0: to the end), as WebVTT on stdout, every cue as soon as it is read and
// with the times of the film (-copyts).
func subtitleArgs(src string, n int, start, dur float64) []string {
	args := []string{"-hide_banner", "-nostats", "-loglevel", "error"}
	if start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(start, 'f', 3, 64))
	}
	args = append(args, "-i", src, "-copyts")
	if dur > 0 {
		// In the film's time (-copyts); FFmpeg stops reading there.
		args = append(args, "-to", strconv.FormatFloat(start+dur, 'f', 3, 64))
	}
	return append(args, "-map", "0:s:"+strconv.Itoa(n),
		"-c:s", "webvtt", "-flush_packets", "1", "-f", "webvtt", "pipe:1")
}

// Subtitle writes the subtitle track n of the film from second start on as
// WebVTT to w, each cue as soon as FFmpeg has it: the subtitles are spread
// through the film, and reading all of it from a cloud takes minutes, so
// the player starts where it is and gets the first cue in seconds.
func (t *Tool) Subtitle(ctx context.Context, open Opener, modTime time.Time, n int, start, dur float64, w io.Writer) error {
	exe, ok := t.Path()
	if !ok {
		return ErrNotInstalled
	}
	src, stop, err := serve(open, modTime)
	if err != nil {
		return err
	}
	defer stop()
	errs := &tail{max: 4 << 10}
	err = runChild(ctx, childOptions{Stdout: w, Stderr: errs, Silence: silence, Idle: true}, exe, subtitleArgs(src, n, start, dur)...)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &Failed{Err: err, Output: errs.String()}
	}
	return nil
}

// keyframeArgs: the first picture frame from second start on, as Sound's
// FFmpeg begins (-noaccurate_seek), with its time in the film (framecrc:
// "#tb 0: 1/1000", then "0, dts, pts, ...").
func keyframeArgs(src string, start float64) []string {
	return []string{"-hide_banner", "-nostats", "-loglevel", "error", "-noaccurate_seek",
		"-ss", strconv.FormatFloat(start, 'f', 3, 64), "-i", src,
		"-map", "0:v:0", "-c", "copy", "-copyts", "-frames:v", "1", "-f", "framecrc", "pipe:1"}
}

// Keyframe reports the second of the film where Sound from start begins:
// the key frame at or before start.
func (t *Tool) Keyframe(ctx context.Context, open Opener, modTime time.Time, start float64) (float64, error) {
	exe, ok := t.Path()
	if !ok {
		return 0, ErrNotInstalled
	}
	if start <= 0 {
		return 0, nil
	}
	src, stop, err := serve(open, modTime)
	if err != nil {
		return 0, err
	}
	defer stop()
	var out strings.Builder
	errs := &tail{max: 4 << 10}
	if err := runChild(ctx, childOptions{Stdout: &out, Stderr: errs, Silence: silence}, exe, keyframeArgs(src, start)...); err != nil {
		return 0, &Failed{Err: err, Output: errs.String()}
	}
	return parseFrameCRC(out.String())
}

// parseFrameCRC reads the time of the first packet of framecrc's output.
func parseFrameCRC(out string) (float64, error) {
	times, err := parseFrames(out)
	if err != nil {
		return 0, err
	}
	return times[0], nil
}

// parseFrames reads the times of the packets of framecrc's output, at least
// one.
func parseFrames(out string) (times []float64, err error) {
	num, den := 0.0, 0.0
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "#tb 0:") {
			a, b, ok := strings.Cut(strings.TrimSpace(strings.TrimPrefix(line, "#tb 0:")), "/")
			n, err1 := strconv.ParseFloat(a, 64)
			d, err2 := strconv.ParseFloat(b, 64)
			if ok && err1 == nil && err2 == nil && d > 0 {
				num, den = n, d
			}
			continue
		}
		if strings.HasPrefix(line, "#") || den == 0 {
			continue
		}
		f := strings.Split(line, ",")
		if len(f) < 3 {
			continue
		}
		pts, err := strconv.ParseFloat(strings.TrimSpace(f[2]), 64)
		if err != nil {
			continue
		}
		times = append(times, pts*num/den)
	}
	if times == nil {
		return nil, errors.New("ffmpeg named no frame")
	}
	return times, nil
}

// soundArgs: the first picture and sound track n of info from start on, as
// a fragmented MP4 on stdout.
func soundArgs(info probe.Info, src string, n int, start float64) []string {
	args := []string{"-hide_banner", "-nostats", "-loglevel", "error"}
	if start > 0 {
		// From the key frame before start, picture and sound alike: the
		// picture is copied and can only begin at a key frame, and a
		// fragmented MP4 cannot start a track before zero, so with the
		// sound cut exactly at start the picture ran ahead by up to the
		// distance of two key frames. Keyframe tells the page where it is.
		args = append(args, "-noaccurate_seek", "-ss", strconv.FormatFloat(start, 'f', 3, 64))
	}
	args = append(args, "-i", src, "-map", "0:v:0", "-map", "0:a:"+strconv.Itoa(n), "-sn", "-dn", "-c:v", "copy")
	var video *probe.Stream
	for i, s := range info.Streams {
		if s.Type == "video" {
			video = &info.Streams[i]
			break
		}
	}
	if video != nil && video.Codec == "hevc" {
		args = append(args, "-tag:v", "hvc1")
	}
	// The sound always as AAC, padded or cut to begin with the picture
	// (first_pts=0): a fragmented MP4 starts every track at zero, so a
	// sound that begins later than the picture in the film (a delay, common
	// in MKV files) would otherwise play early by that much.
	args = append(args, "-af", "aresample=async=1:first_pts=0", "-c:a", "aac", "-ac", "2", "-b:a", "192k")
	return append(args, "-max_muxing_queue_size", "4096",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof", "-f", "mp4", "pipe:1")
}

// Sound writes the film with sound track n to w, from start on, until the
// film ends or ctx is cancelled (the player went on or closed).
func (t *Tool) Sound(ctx context.Context, open Opener, modTime time.Time, info probe.Info, n int, start float64, w io.Writer) error {
	exe, ok := t.Path()
	if !ok {
		return ErrNotInstalled
	}
	src, stop, err := serve(open, modTime)
	if err != nil {
		return err
	}
	defer stop()
	errs := &tail{max: 4 << 10}
	// No watchdog: a paused film writes nothing for a long time. It ends
	// with the request.
	err = runChild(ctx, childOptions{Stdout: w, Stderr: errs}, exe, soundArgs(info, src, n, start)...)
	if err != nil && ctx.Err() == nil {
		return &Failed{Err: err, Output: errs.String()}
	}
	return nil
}
