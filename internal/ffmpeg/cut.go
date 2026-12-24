// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package ffmpeg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/probe"
)

// Cutting without loss, by the rules of the first CryptBridge (cut_args)
// and kit 12: -ss and -to before -i (fast; a part starts at the key frame
// before its start), every track copied, -avoid_negative_ts make_zero,
// several parts joined with the concat demuxer. An MKV keeps every track it
// can hold (mkvTracks); MP4, MOV and WebM keep the first picture and every
// sound.

// Part is a piece of a film, in seconds from its start.
type Part struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// MinPart is the shortest part that can be cut, in seconds.
const MinPart = 0.5

// cutFormats: FFmpeg's name of the format and the ending of its files.
var cutFormats = map[string][2]string{
	"mkv":  {"matroska", ".mkv"},
	"mp4":  {"mp4", ".mp4"},
	"mov":  {"mov", ".mov"},
	"webm": {"webm", ".webm"},
}

// CutFormat is the format a cut of name gets when the user wants "the
// same as the original": its own when FFmpeg can write it without loss,
// else MKV, which takes everything.
func CutFormat(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".mp4", ".m4v":
		return "mp4"
	case ".mov":
		return "mov"
	case ".webm":
		return "webm"
	}
	return "mkv"
}

// KnownCutFormat says whether format is one a cut can have.
func KnownCutFormat(format string) bool {
	_, ok := cutFormats[format]
	return ok
}

// CutNames are the names of the files a cut of name makes: NAME-cut.EXT,
// or NAME-cut1.EXT, NAME-cut2.EXT … for n parts that are not joined.
func CutNames(name, format string, n int) []string {
	stem, ext := strings.TrimSuffix(name, path.Ext(name)), cutFormats[format][1]
	if n <= 1 {
		return []string{stem + "-cut" + ext}
	}
	names := make([]string, n)
	for i := range names {
		names[i] = stem + "-cut" + strconv.Itoa(i+1) + ext
	}
	return names
}

func seconds(s float64) string { return strconv.FormatFloat(s, 'f', 3, 64) }

// cutArgs are FFmpeg's arguments that copy part of src to dst.
func cutArgs(info probe.Info, src string, part Part, dst, format string) []string {
	args := []string{"-hide_banner", "-nostats", "-progress", "pipe:1", "-y"}
	if format == "mkv" && !info.Known {
		args = append(args, "-fflags", "+genpts") // an AVI says no times, an MKV needs them
	}
	args = append(args, "-ss", seconds(part.Start), "-to", seconds(part.End), "-i", src)
	if format == "mkv" {
		args = append(args, mkvTracks(info, true)...)
	} else {
		args = append(args, "-map", "0:v:0", "-map", "0:a?", "-c", "copy")
		if format != "webm" {
			for _, s := range info.Streams {
				if s.Type == "video" && s.Codec == "hevc" {
					args = append(args, "-tag:v", "hvc1") // Safari plays H.265 only with it
					break
				}
			}
			args = append(args, "-movflags", "+faststart")
		}
	}
	return append(args, "-avoid_negative_ts", "make_zero", "-max_muxing_queue_size", "4096", "-f", cutFormats[format][0], dst)
}

// joinArgs are FFmpeg's arguments that join the parts named in list.
func joinArgs(list, dst, format string) []string {
	args := []string{"-hide_banner", "-nostats", "-progress", "pipe:1", "-y",
		"-f", "concat", "-safe", "0", "-i", list, "-map", "0", "-c", "copy"}
	if format == "mp4" || format == "mov" {
		args = append(args, "-movflags", "+faststart")
	}
	return append(args, "-f", cutFormats[format][0], dst)
}

// concatList is the text of the concat demuxer's list of files.
func concatList(files []string) string {
	var b strings.Builder
	for _, f := range files {
		b.WriteString("file '" + strings.ReplaceAll(filepath.ToSlash(f), "'", `'\''`) + "'\n")
	}
	return b.String()
}

// run starts FFmpeg with args and waits; progress gets the share of
// duration it has written.
func (t *Tool) run(ctx context.Context, args []string, duration float64, progress func(float64)) error {
	exe, ok := t.Path()
	if !ok {
		return ErrNotInstalled
	}
	out := &tail{max: 4 << 10}
	prog := &progressWriter{duration: duration, fn: progress, err: out}
	err := runChild(ctx, childOptions{Stdout: prog, Stderr: out, Silence: silence, Stop: ffmpegStop, Idle: true}, exe, args...)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &Failed{Err: err, Output: out.String()}
	}
	return nil
}

func written(file string) error {
	if fi, err := os.Stat(file); err != nil || fi.Size() == 0 {
		return &Failed{Err: errors.New("ffmpeg wrote no file")}
	}
	return nil
}

// Cut copies the parts of the film that open reads into files in dir and
// gives their paths: one file when join is set or there is one part, else
// one per part. step says what runs ("cut" or "join") and how far it is.
// On an error the caller removes dir.
func (t *Tool) Cut(ctx context.Context, open Opener, modTime time.Time, info probe.Info, parts []Part, join bool, format, dir string, step func(string, float64)) ([]string, error) {
	if len(parts) == 0 || !KnownCutFormat(format) {
		return nil, errors.New("nothing to cut")
	}
	src, stop, err := serve(open, modTime)
	if err != nil {
		return nil, err
	}
	defer stop()
	var total, done float64
	for _, p := range parts {
		total += p.End - p.Start
	}
	ext := cutFormats[format][1]
	lost := t.lost(ctx, src)
	if format == FormatMKV {
		info = t.withSubtitles(ctx, info, src)
	}
	var files []string
	for i, p := range parts {
		file := filepath.Join(dir, fmt.Sprintf("part%d%s", i, ext))
		length := p.End - p.Start
		args := cutArgs(info, src, p, file, format)
		if lost {
			args = withOrder(args)
		}
		err := t.run(ctx, args, length, func(f float64) { step("cut", (done+f*length)/total) })
		if err == nil {
			err = written(file)
		}
		if err != nil {
			return nil, err
		}
		done += length
		files = append(files, file)
	}
	if !join || len(files) == 1 {
		return files, nil
	}
	list := filepath.Join(dir, "list.txt")
	if err := os.WriteFile(list, []byte(concatList(files)), 0o600); err != nil {
		return nil, err
	}
	joined := filepath.Join(dir, "joined"+ext)
	step("join", 0)
	if err := t.run(ctx, joinArgs(list, joined, format), total, func(f float64) { step("join", f) }); err != nil {
		return nil, err
	}
	if err := written(joined); err != nil {
		return nil, err
	}
	for _, f := range files {
		_ = os.Remove(f) // ignore: the work folder goes anyway; this only frees space early
	}
	return []string{joined}, nil
}
