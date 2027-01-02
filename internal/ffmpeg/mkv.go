// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

// A film into an MKV (0.47, the user's wish: films with many subtitles or
// sound tracks are better kept as an MKV). Everything is copied as it is.
// What an MKV cannot hold, FFmpeg refuses with the whole film: the time code
// of a camera, the text subtitles of an MP4 (they become SRT, which says the
// same), teletext. So the tracks of a film that is not an MKV already are
// named one by one.

import (
	"strconv"

	"github.com/burnersen/CryptCentral/internal/probe"
)

// mkvSubtitles says what becomes of a subtitle in an MKV; what is not here
// stays out.
var mkvSubtitles = map[string]string{
	"mov_text": "srt", "text": "srt",
	"subrip": "copy", "ass": "copy", "ssa": "copy", "webvtt": "copy",
	"hdmv_pgs_subtitle": "copy", "hdmv_text_subtitle": "copy", "dvd_subtitle": "copy", "dvb_subtitle": "copy",
}

// mkvTracks are FFmpeg's arguments that take every track an MKV can hold. A
// cut (part) leaves out the text subtitles of an MP4: FFmpeg does not end
// subtitles it rewrites with the part, they went on to the end of the film
// and moved its start. Such a cut goes another way (cutsubs.go).
func mkvTracks(info probe.Info, part bool) []string {
	if info.Known && (info.Container == "matroska" || info.Container == "webm") {
		return []string{"-map", "0", "-c", "copy"}
	}
	// V: the pictures without the cover, which would become a film of its own.
	args := []string{"-map", "0:V", "-map", "0:a?", "-c", "copy"}
	in, out := 0, 0 // the subtitles of the film and of the MKV
	for _, s := range info.Streams {
		if s.Type != "subtitle" || s.Chapters {
			continue
		}
		how := mkvSubtitles[s.Codec]
		if s.Codec == "webvtt" && info.Container == "mp4" {
			how = "" // packed in boxes there: FFmpeg would copy the boxes
		}
		if how != "" && (how == "copy" || !part) {
			args = append(args, "-map", "0:s:"+strconv.Itoa(in), "-c:s:"+strconv.Itoa(out), how)
			out++
		}
		in++
	}
	return args
}

// mkvArgs are FFmpeg's arguments that turn src into an MKV at dst.
func mkvArgs(info probe.Info, src, dst string) []string {
	args := []string{"-hide_banner", "-nostats", "-progress", "pipe:1", "-y"}
	if !info.Known {
		args = append(args, "-fflags", "+genpts") // an AVI says no times, an MKV needs them
	}
	args = append(append(args, "-i", src), mkvTracks(info, false)...)
	return append(args, "-max_muxing_queue_size", "4096", "-f", "matroska", dst)
}
