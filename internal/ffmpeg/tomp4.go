// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

// Many films into MP4s in one go (0.68, the user's wish of 01.01.2027: the
// program as the media player of every browser). What a film needs is
// decided from its header: mostly it is only packed anew (remux.go), often
// only the sound is in the way, and a few have a picture from the time
// before browsers played films, which has to be encoded. Subtitles that are
// pictures do not fit into an MP4: they come beside it, as with a cut.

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

// What a film needs to play in every browser.
const (
	MP4Fits   = "fits"   // nothing: it plays as it is
	MP4Repack = "repack" // another container, the picture as it is
	MP4Sound  = "sound"  // an MP4 already, only its sound does not play
	MP4Encode = "encode" // an old picture no browser plays: H.264
	MP4Unread = "unread" // the file could not be read, or there is no film in it
)

// MP4Plan is what becomes of a film.
type MP4Plan struct {
	What     string   `json:"what"`
	Codec    string   `json:"codec,omitempty"`
	Sound    []string `json:"sound,omitempty"`    // the sounds that become AAC, each kind once
	Surround bool     `json:"surround,omitempty"` // a track has more than two channels
	Beside   int      `json:"beside,omitempty"`   // subtitles that come beside the MP4
	Lost     int      `json:"lost,omitempty"`     // subtitles that cannot be kept at all

	info probe.Info
	gen  bool // its own times are not to be trusted (an AVI says none)
}

// browserVideo are the pictures browsers play in an MP4.
var browserVideo = map[string]bool{"h264": true, "hevc": true, "av1": true, "vp9": true}

// cover are the pictures that are no film: the cover of one.
var cover = map[string]bool{"png": true, "gif": true, "bmp": true, "webp": true}

// PlanMP4 says what a film needs; info is what its header says. What the
// program's own reader does not know (AVI, WMV, TS) FFmpeg is asked for.
func (t *Tool) PlanMP4(ctx context.Context, open Opener, modTime time.Time, info probe.Info) (MP4Plan, error) {
	gen := !info.Known
	if gen {
		if _, ok := t.Path(); !ok {
			return MP4Plan{What: MP4Unread}, ErrNotInstalled
		}
		src, stop, err := serve(open, modTime)
		if err != nil {
			return MP4Plan{What: MP4Unread}, err
		}
		defer stop()
		ctx, cancel := context.WithTimeout(ctx, inspectWait)
		defer cancel()
		info = t.withStreams(ctx, info, src)
		if ctx.Err() != nil {
			return MP4Plan{What: MP4Unread}, ctx.Err()
		}
		info.Known = len(info.Streams) > 0
	}
	p := planMP4(info)
	p.gen = gen
	return p, nil
}

func planMP4(info probe.Info) MP4Plan {
	p := MP4Plan{What: MP4Unread, info: info}
	var video *probe.Stream
	var audio []probe.Stream
	for i, s := range info.Streams {
		switch {
		case s.Type == "video" && video == nil && !cover[s.Codec]:
			video = &info.Streams[i]
		case s.Type == "audio":
			audio = append(audio, s)
			p.Surround = p.Surround || s.Channels > 2
			if s.Codec != "aac" && !slices.Contains(p.Sound, s.Codec) {
				p.Sound = append(p.Sound, s.Codec)
			}
		}
	}
	if !info.Known || video == nil || video.Codec == "" {
		return p
	}
	p.Codec = video.Codec
	tracks, lost := subTracks(info)
	p.Beside, p.Lost = len(besideMP4(tracks)), lost
	mp4 := info.Container == "mp4" || info.Container == "m4v"
	switch {
	case info.Container == "webm":
		p.What = MP4Fits // what a WebM holds every browser plays there
	case !browserVideo[video.Codec]:
		p.What = MP4Encode
	case !mp4:
		p.What = MP4Repack
	case !soundPlays(audio):
		p.What = MP4Sound
	case video.Codec == "hevc" && video.Tag != "" && video.Tag != "hvc1":
		p.What = MP4Repack // Apple shows only hvc1
	default:
		p.What = MP4Fits
	}
	return p
}

// soundPlays says whether a browser finds sound it plays in an MP4: it takes
// the first track, or the one marked; two marked ones leave Apple's player
// silent.
func soundPlays(audio []probe.Stream) bool {
	marked := 0
	for i, s := range audio {
		if s.Default {
			marked++
		}
		if (i == 0 || s.Default) && s.Codec != "aac" && s.Codec != "mp3" {
			return false
		}
	}
	return marked < 2
}

// besideMP4 are the subtitles an MP4 cannot hold, for files beside it.
func besideMP4(tracks []subTrack) []subTrack {
	var out []subTrack
	for _, s := range tracks {
		if !textSubtitles[s.stream.Codec] {
			out = append(out, s)
		}
	}
	return out
}

// toH264 encodes a picture no browser plays: good quality (these films are
// small and old), combed ones smoothed, an even number of lines.
var toH264 = []string{"-filter:v", "bwdif=mode=send_frame:deint=interlaced,scale=trunc(iw/2)*2:trunc(ih/2)*2",
	"-c:v", "libx264", "-preset", "medium", "-crf", "20", "-pix_fmt", "yuv420p"}

// toMP4Args are FFmpeg's arguments: those of remux.go, for an old picture
// with H.264 in the place of the copy, and the subtitles beside the MP4 (subs,
// one file for each of tracks).
func toMP4Args(p MP4Plan, src, dst, sound string, tracks []subTrack, subs []string) []string {
	args := remuxArgs(p.info, src, dst, sound)
	if p.What == MP4Encode {
		i := slices.Index(args, "-c:v")
		args = slices.Replace(args, i, i+2, toH264...)
	}
	// V: without the cover, which some films have in front of the picture.
	args[slices.Index(args, "0:v:0")] = "0:V:0"
	if p.gen {
		args = slices.Insert(args, slices.Index(args, "-i"), "-fflags", "+genpts")
	}
	for i, file := range subs {
		args = append(args, "-map", "0:s:"+strconv.Itoa(tracks[i].n))
		switch tracks[i].ext {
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

// ErrNotWhole: the MP4 was written, but it is not the whole film.
var ErrNotWhole = errors.New("the MP4 is not the whole film")

// ToMP4 makes the MP4 of a film at dst, with the subtitles that do not fit
// beside it, and checks it: the picture, the sound and the length. With an
// error nothing is left at dst.
func (t *Tool) ToMP4(ctx context.Context, open Opener, modTime time.Time, p MP4Plan, sound, dst string, progress func(float64)) ([]SubFile, error) {
	exe, ok := t.Path()
	if !ok {
		return nil, ErrNotInstalled
	}
	src, stop, err := serve(open, modTime)
	if err != nil {
		return nil, err
	}
	defer stop()
	all, _ := subTracks(p.info)
	tracks := besideMP4(all)
	var subs []string
	for i, s := range tracks {
		subs = append(subs, fmt.Sprintf("%s-%d%s", strings.TrimSuffix(dst, filepath.Ext(dst)), i, s.ext))
	}
	args := toMP4Args(p, src, dst, sound, tracks, subs)
	if p.What != MP4Encode && t.lost(ctx, src) {
		args = withOrder(args)
	}
	out := &tail{max: 4 << 10}
	prog := &progressWriter{duration: p.info.Duration, fn: progress, err: out}
	err = runChild(ctx, childOptions{Stdout: prog, Stderr: out, Silence: silence, Stop: ffmpegStop, Idle: true}, exe, args...)
	if err == nil {
		err = written(dst)
	}
	if err != nil {
		_ = os.Remove(dst) // ignore: nothing half done stays; the work folder goes too
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Failed{Err: err, Output: out.String()}
	}
	length := p.info.Duration
	if length <= 0 {
		length = out.duration()
	}
	if err := t.whole(ctx, src, dst, p, length); err != nil {
		_ = os.Remove(dst) // ignore: as above
		return nil, err
	}
	return besides(tracks, subs, nil)
}

// whole checks the MP4 at dst against the film it was made of.
func (t *Tool) whole(ctx context.Context, src, dst string, p MP4Plan, length float64) error {
	f, err := os.Open(dst)
	if err != nil {
		return err
	}
	defer f.Close() // read only
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	got, err := probe.File(f, fi.Size(), path.Base(filepath.ToSlash(dst)))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotWhole, err)
	}
	has := func(info probe.Info, kind string) bool {
		return slices.ContainsFunc(info.Streams, func(s probe.Stream) bool { return s.Type == kind })
	}
	if !has(got, "video") || (has(p.info, "audio") && !has(got, "audio")) {
		return fmt.Errorf("%w: picture or sound is missing", ErrNotWhole)
	}
	is := t.length(ctx, dst)
	enough := func(want float64) bool { return is > 0 && is >= want-max(2, want*0.01) }
	if !enough(length) {
		// The header may say more than there is (a subtitle after the
		// end, a download that broke off): what the film really has counts.
		if real := t.length(ctx, src); real <= 0 || !enough(real) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%w: %.0f of %.0f seconds", ErrNotWhole, is, max(real, length))
		}
	}
	return ctx.Err()
}
