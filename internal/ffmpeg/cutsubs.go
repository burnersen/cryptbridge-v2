// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package ffmpeg

// The subtitles of a cut (0.48, the user's wish: a cut is an MP4 unless one
// asks for an MKV, and no subtitle gets lost on the way). An MP4, MOV or
// WebM is saved without them; they come beside it under the same name, so
// that players find them: text as SRT, the pictures of a Blu-ray as .sup,
// those of a DVD or of television as .mks, unchanged.
//
// Their times have to follow the cut, which starts at a key frame before
// the mark and leaves things out. So every part is first copied with its
// subtitles into a file of its own (inner), and the last step takes them
// out of the joined parts: they moved with the picture.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/probe"
)

// SubFile is a subtitle beside a piece.
type SubFile struct {
	File   string
	Ending string // behind the name of the piece without its own ending: .srt, .eng.srt
}

// subTrack is a subtitle of the film that a cut takes with it.
type subTrack struct {
	n      int // 0:s:n
	ext    string
	stream probe.Stream
}

// besideExt says what a subtitle becomes beside a film; what is not here is
// left out (teletext, for example).
var besideExt = map[string]string{
	"subrip": ".srt", "ass": ".srt", "ssa": ".srt", "webvtt": ".srt", "mov_text": ".srt", "text": ".srt",
	"d_webvtt/subtitles": ".srt",
	"hdmv_pgs_subtitle":  ".sup",
	"dvd_subtitle":       ".mks", "dvb_subtitle": ".mks", "hdmv_text_subtitle": ".mks",
}

// inMP4 says whether the film is an MP4 or MOV by its header.
func inMP4(info probe.Info) bool {
	return info.Known && (info.Container == "mp4" || info.Container == "mov")
}

// subTracks are the subtitles of a film that can be taken along, and how
// many cannot.
func subTracks(info probe.Info) (tracks []subTrack, lost int) {
	n := 0
	for _, s := range info.Streams {
		if s.Type != "subtitle" || s.Chapters {
			continue
		}
		ext := besideExt[s.Codec]
		if s.Codec == "webvtt" && inMP4(info) {
			ext = "" // packed in boxes there, FFmpeg cannot write them anew
		}
		if ext == "" {
			lost++
		} else {
			tracks = append(tracks, subTrack{n: n, ext: ext, stream: s})
		}
		n++
	}
	return tracks, lost
}

// CutPlan says what a cut into a format does with the subtitles.
type CutPlan struct {
	Format  string `json:"format"`  // the format the cut gets
	Text    int    `json:"text"`    // subtitles that become SRT files beside it
	Picture int    `json:"picture"` // subtitles that lie beside it as they are
	Lost    int    `json:"lost"`    // subtitles that cannot be kept
	Unknown bool   `json:"unknown"` // not known without FFmpeg
}

// PlanCut looks at a film before it is cut.
func (t *Tool) PlanCut(ctx context.Context, open Opener, modTime time.Time, info probe.Info, format string) (CutPlan, error) {
	plan := CutPlan{Format: format}
	if !info.Known {
		if _, ok := t.Path(); !ok {
			plan.Unknown = true
			return plan, nil
		}
		src, stop, err := serve(open, modTime)
		if err != nil {
			return plan, err
		}
		defer stop()
		info = t.withStreams(ctx, info, src)
	}
	if format == FormatMP4 && !fitsMP4(info) {
		plan.Format = FormatMKV
	}
	if plan.Format == FormatMKV {
		return plan, nil // an MKV keeps them
	}
	tracks, lost := subTracks(info)
	plan.Lost = lost
	for _, s := range tracks {
		if s.ext == ".srt" {
			plan.Text++
		} else {
			plan.Picture++
		}
	}
	return plan, nil
}

// mp4Video are the pictures FFmpeg can put into an MP4.
var mp4Video = map[string]bool{"h264": true, "hevc": true, "av1": true, "vp9": true, "mpeg4": true,
	"mpeg2video": true, "mpeg1video": true, "vc1": true, "mjpeg": true, "vvc": true}

// fitsMP4 says whether the picture of the film can be in an MP4; one that is
// not known is tried.
func fitsMP4(info probe.Info) bool {
	for _, s := range info.Streams {
		if s.Type == "video" {
			return s.Codec == "" || mp4Video[s.Codec]
		}
	}
	return true
}

// mp4Sound are the sounds a cut leaves in an MP4 as they are. What an MP4
// cannot hold, or no player finds there (PCM, TrueHD, WMA), becomes AAC.
var mp4Sound = map[string]bool{"": true, "aac": true, "mp3": true, "mp2": true, "ac3": true, "eac3": true,
	"dts": true, "opus": true, "flac": true, "alac": true, "vorbis": true}

// cutSound are the arguments that make AAC of the sounds that do not fit
// into an MP4; none when all do.
func cutSound(info probe.Info) []string {
	if inMP4(info) {
		return nil // it is in one already
	}
	var args []string
	n := 0
	for _, s := range info.Streams {
		if s.Type != "audio" {
			continue
		}
		if !mp4Sound[s.Codec] {
			i, rate := strconv.Itoa(n), "192k"
			if s.Channels > 2 {
				rate = "384k"
			}
			args = append(args, "-c:a:"+i, "aac", "-b:a:"+i, rate)
		}
		n++
	}
	return args
}

// partArgs are FFmpeg's arguments that copy part of src with these
// subtitles into the file dst of the format inner. begin is where its
// picture starts, seen from part.Start (partBegin).
func partArgs(info probe.Info, src string, part Part, begin float64, dst, inner string, tracks []subTrack) []string {
	args := cutStart(info, src, part, inner)
	args = append(args, "-map", "0:v:0", "-map", "0:a?")
	for _, s := range tracks {
		args = append(args, "-map", "0:s:"+strconv.Itoa(s.n))
	}
	// A subtitle from before the first picture goes: the whole part would
	// begin with it, and the picture stand still until its own time. In an
	// MP4 such a one is always there, an empty one that fills the gap.
	return append(append(args, "-c", "copy", "-bsf:s", "noise=drop=lt(pts*tb\\,"+seconds(begin-0.005)+")"), cutEnd(dst, inner)...)
}

// partBegin is where the picture of a part starts, seen from its Start: at
// the key frame before it, so 0 or less.
func (t *Tool) partBegin(ctx context.Context, src string, part Part) (float64, error) {
	exe, ok := t.Path()
	if !ok {
		return 0, ErrNotInstalled
	}
	var out strings.Builder
	errs := &tail{max: 4 << 10}
	if err := runChild(ctx, childOptions{Stdout: &out, Stderr: errs, Silence: silence}, exe, "-hide_banner", "-nostats", "-loglevel", "error",
		"-ss", seconds(part.Start), "-i", src, "-map", "0:v:0", "-c", "copy", "-frames:v", "1", "-f", "framecrc", "pipe:1"); err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, &Failed{Err: err, Output: errs.String()}
	}
	at, err := parseFrameCRC(out.String())
	if err != nil {
		return 0, &Failed{Err: err}
	}
	return at, nil
}

// splitArgs are the arguments of the last step: input (the list of the
// parts) becomes the film dst, and every subtitle a file of its own. An MKV
// keeps them inside, as SRT.
func splitArgs(info probe.Info, list, dst, format string, tracks []subTrack, subs []string) []string {
	args := []string{"-hide_banner", "-nostats", "-progress", "pipe:1", "-y", "-f", "concat", "-safe", "0", "-i", list,
		"-map", "0:v:0", "-map", "0:a?"}
	if format == FormatMKV {
		args = append(args, "-map", "0:s?", "-c", "copy")
		for i, s := range tracks {
			if s.ext == ".srt" {
				args = append(args, "-c:s:"+strconv.Itoa(i), "srt")
			}
		}
	} else {
		args = append(args, "-c", "copy")
	}
	if format == FormatMP4 {
		args = append(args, cutSound(info)...)
	}
	args = append(append(args, mp4Flags(info, format)...), "-max_muxing_queue_size", "4096", "-f", cutFormats[format][0], dst)
	for i, file := range subs {
		args = append(args, "-map", "0:s:"+strconv.Itoa(i))
		switch filepath.Ext(file) {
		case ".srt":
			args = append(args, "-c:s", "srt", "-f", "srt", file)
		case ".sup":
			args = append(args, "-c", "copy", "-f", "sup", file)
		default:
			args = append(args, "-c", "copy", "-f", "matroska", file)
		}
	}
	return args
}

// through cuts by way of parts that hold the subtitles too. step as in Cut.
func (t *Tool) through(ctx context.Context, src string, info probe.Info, parts []Part, join bool, format, dir string, lost bool, tracks []subTrack, step func(string, float64)) ([]Piece, error) {
	inner := FormatMKV
	if inMP4(info) {
		inner = info.Container
	}
	begins := map[Part]float64{}
	for _, p := range parts {
		at, err := t.partBegin(ctx, src, p)
		if err != nil {
			return nil, err
		}
		begins[p] = at
	}
	files, err := t.cutParts(ctx, parts, dir, "with", cutFormats[inner][1], step, func(p Part, file string) []string {
		args := partArgs(info, src, p, begins[p], file, inner, tracks)
		if lost {
			args = withOrder(args)
		}
		return args
	})
	if err != nil {
		return nil, err
	}
	groups := [][]string{files}
	if !join {
		groups = nil
		for _, f := range files {
			groups = append(groups, []string{f})
		}
	}
	var pieces []Piece
	for i, group := range groups {
		var lengths, ends []float64
		total := 0.0
		for _, f := range group {
			l := t.length(ctx, f)
			total += l
			lengths, ends = append(lengths, l), append(ends, total)
		}
		list := filepath.Join(dir, fmt.Sprintf("list%d.txt", i))
		if err := os.WriteFile(list, []byte(concatList(group, lengths)), 0o600); err != nil {
			return nil, err
		}
		piece := Piece{File: filepath.Join(dir, fmt.Sprintf("piece%d%s", i, cutFormats[format][1]))}
		var subs []string
		if format != FormatMKV {
			for k, s := range tracks {
				subs = append(subs, filepath.Join(dir, fmt.Sprintf("piece%d-%d%s", i, k, s.ext)))
			}
		}
		step("join", float64(i)/float64(len(groups)))
		err := t.run(ctx, splitArgs(info, list, piece.File, format, tracks, subs), total, func(f float64) { step("join", (float64(i)+f)/float64(len(groups))) })
		if err == nil {
			err = written(piece.File)
		}
		if err != nil {
			return nil, err
		}
		if piece.Subs, err = besides(tracks, subs, ends); err != nil {
			return nil, err
		}
		pieces = append(pieces, piece)
		for _, f := range group {
			_ = os.Remove(f) // ignore: the work folder goes anyway; this only frees space early
		}
	}
	return pieces, nil
}

// length is how long picture and sound of a file in the work folder are; 0
// when FFmpeg does not say it. The length an MKV names itself goes on to
// the end of its last subtitle: joined by it, the film stood still between
// two parts until the subtitle would have ended.
func (t *Tool) length(ctx context.Context, file string) float64 {
	const most = 1e6 // the progress is a share of this many seconds
	length := 0.0
	err := t.run(ctx, []string{"-hide_banner", "-nostats", "-progress", "pipe:1", "-i", file,
		"-map", "0:v:0", "-map", "0:a?", "-c", "copy", "-f", "null", "-"}, most, func(f float64) {
		if f < 1 { // 1 is only "it is over"
			length = f * most
		}
	})
	if err != nil {
		return 0
	}
	return length
}

// mkvCluster is the mark every piece of content of a Matroska file has.
var mkvCluster = []byte{0x1F, 0x43, 0xB6, 0x75}

// besides puts the subtitles in order that have something in them and gives
// each its ending. The first of a kind (the film's default one) gets
// exactly the name of the film, the others their language.
func besides(tracks []subTrack, files []string, ends []float64) ([]SubFile, error) {
	type sub struct {
		file  string
		track subTrack
	}
	var have []sub
	for i, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		switch tracks[i].ext {
		case ".srt":
			if b = endWithParts(b, ends); len(b) > 0 {
				err = os.WriteFile(file, b, 0o600)
			}
		case ".mks":
			if !bytes.Contains(b, mkvCluster) {
				b = nil
			}
		}
		if err != nil {
			return nil, err
		}
		if len(b) > 0 {
			have = append(have, sub{file, tracks[i]})
		}
	}
	first := map[string]int{}
	for _, fits := range []func(probe.Stream) bool{
		func(s probe.Stream) bool { return s.Default && !s.Forced },
		func(s probe.Stream) bool { return !s.Forced },
		func(probe.Stream) bool { return true },
	} {
		for i, h := range have {
			if _, ok := first[h.track.ext]; !ok && fits(h.track.stream) {
				first[h.track.ext] = i
			}
		}
	}
	var out []SubFile
	for i, h := range have {
		if first[h.track.ext] == i {
			out = append(out, SubFile{h.file, h.track.ext})
		}
	}
	for i, h := range have {
		if first[h.track.ext] == i {
			continue
		}
		name := ""
		if l := iso639(h.track.stream.Lang); l != "" {
			name = "." + l
		}
		if h.track.stream.Forced {
			name += ".forced"
		}
		ending := name + h.track.ext
		for n := 2; slices.ContainsFunc(out, func(s SubFile) bool { return s.Ending == ending }); n++ {
			ending = name + "." + strconv.Itoa(n) + h.track.ext
		}
		out = append(out, SubFile{h.file, ending})
	}
	return out, nil
}

var srtTimes = regexp.MustCompile(`(?m)^(\d+):(\d\d):(\d\d),(\d\d\d) --> (\d+):(\d\d):(\d\d),(\d\d\d)`)

// endWithParts lets a line of an SRT end with the part it is in (ends: when
// each part ends): cut off there, it would stand over the next part.
func endWithParts(srt []byte, ends []float64) []byte {
	return srtTimes.ReplaceAllFunc(srt, func(line []byte) []byte {
		m := srtTimes.FindSubmatch(line)
		at := func(i int) float64 {
			v := 0
			for k, mul := range []int{3600000, 60000, 1000, 1} {
				n, _ := strconv.Atoi(string(m[i+k])) // digits only, by the expression
				v += n * mul
			}
			return float64(v) / 1000
		}
		from, to := at(1), at(5)
		for _, end := range ends {
			if from < end {
				if to > end {
					to = end
				}
				break
			}
		}
		return []byte(srtTime(from) + " --> " + srtTime(to))
	})
}

func srtTime(s float64) string {
	ms := int(s*1000 + 0.5)
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

var manyChannels = regexp.MustCompile(`, (?:[5-7]\.\d|quad)`)

var streamLine = regexp.MustCompile(`(?m)^\s*Stream #0:\d+(?:\[0x[0-9a-fA-F]+\])?(?:\((\w+)\))?: (Video|Audio|Subtitle): ([a-z0-9_]+)([^\n]*)`)

// withStreams adds the tracks of a film the program's own reader does not
// know (a .ts or an .avi, for example), as FFmpeg names them.
func (t *Tool) withStreams(ctx context.Context, info probe.Info, src string) probe.Info {
	if info.Known {
		return info
	}
	info.Streams = nil
	for _, m := range streamLine.FindAllStringSubmatch(t.report(ctx, src), -1) {
		s := probe.Stream{Type: strings.ToLower(m[2]), Codec: m[3], Lang: m[1]}
		if s.Type == "audio" && manyChannels.MatchString(m[4]) {
			s.Channels = 6 // only: more than two
		}
		info.Streams = append(info.Streams, s)
	}
	return info
}
