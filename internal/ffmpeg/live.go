// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/probe"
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

// subtitleArgs: the subtitle track n (counted among the subtitles) as
// WebVTT on stdout.
func subtitleArgs(src string, n int) []string {
	return []string{"-hide_banner", "-nostats", "-loglevel", "error", "-i", src,
		"-map", "0:s:" + strconv.Itoa(n), "-c:s", "webvtt", "-f", "webvtt", "pipe:1"}
}

// Subtitle gives the subtitle track n of the film as WebVTT. FFmpeg reads
// the whole film for it (the subtitles are spread through it).
func (t *Tool) Subtitle(ctx context.Context, open Opener, modTime time.Time, n int) ([]byte, error) {
	exe, ok := t.Path()
	if !ok {
		return nil, ErrNotInstalled
	}
	src, stop, err := serve(open, modTime)
	if err != nil {
		return nil, err
	}
	defer stop()
	var out bytes.Buffer
	errs := &tail{max: 4 << 10}
	err = runChild(ctx, childOptions{Stdout: &out, Stderr: errs, Silence: silence, Idle: true}, exe, subtitleArgs(src, n)...)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Failed{Err: err, Output: errs.String()}
	}
	if out.Len() == 0 {
		return nil, &Failed{Err: errors.New("ffmpeg gave no subtitles")}
	}
	return out.Bytes(), nil
}

// soundArgs: the first picture and sound track n of info from start on, as
// a fragmented MP4 on stdout.
func soundArgs(info probe.Info, src string, n int, start float64) []string {
	args := []string{"-hide_banner", "-nostats", "-loglevel", "error"}
	if start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(start, 'f', 3, 64))
	}
	args = append(args, "-i", src, "-map", "0:v:0", "-map", "0:a:"+strconv.Itoa(n), "-sn", "-dn", "-c:v", "copy")
	var video, audio *probe.Stream
	k := 0
	for i, s := range info.Streams {
		switch s.Type {
		case "video":
			if video == nil {
				video = &info.Streams[i]
			}
		case "audio":
			if k == n {
				audio = &info.Streams[i]
			}
			k++
		}
	}
	if video != nil && video.Codec == "hevc" {
		args = append(args, "-tag:v", "hvc1")
	}
	if audio != nil && browserAudio[audio.Codec] {
		args = append(args, "-c:a", "copy")
	} else {
		args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "192k")
	}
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
