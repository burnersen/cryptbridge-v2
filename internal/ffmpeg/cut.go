// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/burnersen/CryptCentral/internal/probe"
)

// Cutting without loss, by the rules of the first CryptBridge (cut_args)
// and kit 12: -ss and -to before -i (fast; a part starts at the key frame
// before its start), every track copied, -avoid_negative_ts make_zero,
// several parts joined with the concat demuxer. An MKV keeps every track it
// can hold (mkvTracks); MP4, MOV and WebM keep the first picture and every
// sound, and get their subtitles beside them (cutsubs.go).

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

// cutStart are FFmpeg's arguments up to the input src of a part.
func cutStart(info probe.Info, src string, part Part, format string) []string {
	args := []string{"-hide_banner", "-nostats", "-progress", "pipe:1", "-y"}
	if !info.Known && (format == "mkv" || strings.EqualFold(info.Container, "avi")) {
		args = append(args, "-fflags", "+genpts") // an AVI says no times
	}
	return append(args, "-ss", seconds(part.Start), "-to", seconds(part.End), "-i", src)
}

// cutEnd are the arguments behind the tracks of a part.
func cutEnd(dst, format string) []string {
	return []string{"-avoid_negative_ts", "make_zero", "-max_muxing_queue_size", "4096", "-f", cutFormats[format][0], dst}
}

// mp4Flags are the arguments an MP4 or MOV needs; none for the others.
func mp4Flags(info probe.Info, format string) (args []string) {
	if format != "mp4" && format != "mov" {
		return nil
	}
	for _, s := range info.Streams {
		if s.Type == "video" && s.Codec == "hevc" {
			args = append(args, "-tag:v", "hvc1") // Safari plays H.265 only with it
			break
		}
	}
	return append(args, "-movflags", "+faststart")
}

// cutArgs are FFmpeg's arguments that copy part of src to dst.
func cutArgs(info probe.Info, src string, part Part, dst, format string) []string {
	args := cutStart(info, src, part, format)
	if format == "mkv" {
		args = append(args, mkvTracks(info, true)...)
	} else {
		args = append(append(args, "-map", "0:v:0", "-map", "0:a?", "-c", "copy"), mp4Flags(info, format)...)
	}
	return append(args, cutEnd(dst, format)...)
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

// concatList is the text of the concat demuxer's list of files; lengths
// (seconds, 0: not known) may be nil.
func concatList(files []string, lengths []float64) string {
	var b strings.Builder
	for i, f := range files {
		b.WriteString("file '" + strings.ReplaceAll(filepath.ToSlash(f), "'", `'\''`) + "'\n")
		if i < len(lengths) && lengths[i] > 0 {
			b.WriteString("duration " + seconds(lengths[i]) + "\n")
		}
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

// Piece is a film a cut made and the subtitles that belong beside it.
type Piece struct {
	File string
	Subs []SubFile
}

// CutResult is what Cut made.
type CutResult struct {
	Format string // as asked, or MKV for a film that does not fit into an MP4
	Pieces []Piece
	// Left: subtitles are missing that the plan (PlanCut) had promised.
	Left bool
	// Stayed: how many gaps between two parts stayed in (closeGaps).
	Stayed int
}

// Cut copies the parts of the film that open reads into files in dir: one
// film when join is set or there is one part, else one per part. step says
// what runs ("cut" or "join") and how far it is. A film that does not fit
// into an MP4 becomes an MKV. On an error the caller removes dir.
func (t *Tool) Cut(ctx context.Context, open Opener, modTime time.Time, info probe.Info, parts []Part, join bool, format, dir string, step func(string, float64)) (CutResult, error) {
	if len(parts) == 0 || !KnownCutFormat(format) {
		return CutResult{}, errors.New("nothing to cut")
	}
	src, stop, err := serve(open, modTime)
	if err != nil {
		return CutResult{}, err
	}
	defer stop()
	lost := t.lost(ctx, src)
	info = t.withStreams(ctx, info, src)
	if format == FormatMP4 && !fitsMP4(info) {
		format = FormatMKV
	}
	tracks, _ := subTracks(info)
	split := len(tracks) > 0 || format == FormatMP4 && cutSound(info) != nil
	if format == FormatMKV { // only the text subtitles of an MP4 need the way through
		split = inMP4(info) && slices.ContainsFunc(tracks, func(s subTrack) bool { return s.ext == ".srt" })
	}
	var failed *Failed
	stayed := 0
	spots, unknown := t.place(ctx, src, parts)
	switch {
	case unknown == nil:
		if join {
			spots, stayed = closeGaps(spots)
		}
		parts = nil
		for _, s := range spots {
			parts = append(parts, s.Part)
		}
	case !errors.As(unknown, &failed):
		return CutResult{}, unknown
	}
	left := false
	if split {
		var pieces []Piece
		err := unknown // where they begin has to be known for the subtitles
		if err == nil {
			pieces, err = t.through(ctx, src, info, spots, join, format, dir, lost, tracks, step)
		}
		if err == nil || !errors.As(err, &failed) {
			return CutResult{Format: format, Pieces: pieces, Stayed: stayed}, err
		}
		// Its subtitles are in the way. An MKV takes them as they are; only
		// a film that is an MP4 already does without.
		if format == FormatMP4 && !inMP4(info) {
			format = FormatMKV
		} else {
			left = len(tracks) > 0
		}
	}
	files, err := t.plain(ctx, src, info, parts, join, format, dir, lost, step)
	if format == FormatMP4 && errors.As(err, &failed) { // nearly everything fits into an MKV
		format = FormatMKV
		files, err = t.plain(ctx, src, info, parts, join, format, dir, lost, step)
	}
	return CutResult{Format: format, Pieces: piecesOf(files), Left: left, Stayed: stayed}, err
}

func piecesOf(files []string) (out []Piece) {
	for _, f := range files {
		out = append(out, Piece{File: f})
	}
	return out
}

// cutParts makes one file per part in dir with the arguments args gives.
func (t *Tool) cutParts(ctx context.Context, parts []Part, dir, name, ext string, step func(string, float64), args func(p Part, file string) []string) ([]string, error) {
	var total, done float64
	for _, p := range parts {
		total += p.End - p.Start
	}
	var files []string
	for i, p := range parts {
		file := filepath.Join(dir, fmt.Sprintf("%s%d%s", name, i, ext))
		length := p.End - p.Start
		err := t.run(ctx, args(p, file), length, func(f float64) { step("cut", (done+f*length)/total) })
		if err == nil {
			err = written(file)
		}
		if err != nil {
			return nil, err
		}
		done += length
		files = append(files, file)
	}
	return files, nil
}

// plain cuts without looking after subtitles.
func (t *Tool) plain(ctx context.Context, src string, info probe.Info, parts []Part, join bool, format, dir string, lost bool, step func(string, float64)) ([]string, error) {
	ext := cutFormats[format][1]
	files, err := t.cutParts(ctx, parts, dir, "part", ext, step, func(p Part, file string) []string {
		args := cutArgs(info, src, p, file, format)
		if lost {
			args = withOrder(args)
		}
		return args
	})
	if err != nil || !join || len(files) == 1 {
		return files, err
	}
	total := 0.0
	for _, p := range parts {
		total += p.End - p.Start
	}
	var lengths []float64
	if tracks, _ := subTracks(info); format == FormatMKV && len(tracks) > 0 {
		for _, f := range files {
			lengths = append(lengths, t.length(ctx, f))
		}
	}
	list := filepath.Join(dir, "list.txt")
	if err := os.WriteFile(list, []byte(concatList(files, lengths)), 0o600); err != nil {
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
