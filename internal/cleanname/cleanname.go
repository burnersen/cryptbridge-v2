// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package cleanname gives files and folders clean names (0.34, the user's
// wish: every file named the same way). The rules are CloudForge's, taken
// from its package namen (github.com/burnersen/ShrinkForge/shrinkforge/namen),
// so they are kept in one place: every character that is not a letter or a
// digit becomes a dot, never two in a row, "#1" becomes "Nr1". Since 0.35.1
// a name keeps only its title (with year or episode), CloudForge's mark
// ".cf", the resolution, "hdr" and the codec, each once at the end; the
// words of the owner's filter list (Rules) go when they stand behind the
// title. A video is named after what is really inside: resolution, "hdr",
// codec and the ending of its container replace what its name said
// ("video.h265.mp4.av1.mp4" with H.265 in 1080p in MP4 becomes
// "video.1080p.h265.mp4").
//
// This package only works out names; reading a file and renaming are the
// server's (internal/server/cleanname.go) and the drive's.
package cleanname

import (
	"path"
	"strings"

	"github.com/burnersen/ShrinkForge/shrinkforge/namen"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/probe"
)

// Facts are what is inside a video. The zero value knows nothing: the name
// keeps what it said.
type Facts = namen.Inhalt

// Rules are the rules of a clean name: the words of the filter list.
type Rules = namen.Regeln

// Standard are CloudForge's rules with its filter list.
var Standard = namen.Standard

// RulesOf makes the rules of a filter list as the owner typed it (words
// split by commas, spaces or lines); nil gives the standard list, an empty
// text none at all.
func RulesOf(filter *string) Rules {
	if filter == nil {
		return Standard
	}
	return Rules{Filter: namen.FilterLesen(*filter)}
}

// FilterText is a filter list as the page shows it ("web, bluray, ...");
// the standard list for nil.
func FilterText(filter *string) string {
	return namen.FilterText(RulesOf(filter).Filter)
}

// Plain is the clean name of a folder or of a file that is no video, after
// the rules r; a file keeps its ending, in lower case. A name that starts
// with a dot (hidden) stays as it is, and so does one of which nothing
// usable would be left.
func Plain(name string, dir bool, r Rules) string {
	if strings.HasPrefix(name, ".") {
		return name
	}
	ext := ""
	if !dir {
		ext = path.Ext(name)
	}
	base := strings.TrimSuffix(name, ext)
	clean := r.Bereinigen(base)
	if clean == "" {
		clean = base
	}
	return valid(clean+strings.ToLower(ext), name)
}

// Video is the clean name of a video after what is inside it, after the
// rules r. CloudForge's mark (".cf") stays where the name had it.
func Video(name string, f Facts, r Rules) string {
	if strings.HasPrefix(name, ".") {
		return name
	}
	return valid(r.Videoname(name, f), name)
}

// Unmarked is the name without CloudForge's mark: a converted video is new,
// nobody has measured it ("Film.cf.1080p.h264.mkv" -> "Film.1080p.h264.mkv").
func Unmarked(name string) string {
	ext := path.Ext(name)
	return namen.OhnePruefzeichen(strings.TrimSuffix(name, ext)) + ext
}

// Measured is the name of a video that was measured and stays as it is,
// because converting it would not save enough: its clean name after what
// is inside (f) and the rules r, with CloudForge's mark before the marks at
// the end, so the next look knows it at once ("Film 2020 1080p x264.mp4"
// with H.264 in 1080p -> "Film.2020.cf.1080p.h264.mp4"). The mark is set by
// CloudForge's rule (namen.Gemessen); the name stays when the new one could
// not be a name.
func Measured(name string, f Facts, r Rules) string {
	if strings.HasPrefix(name, ".") {
		return name
	}
	clean := Video(name, f, r)
	ext := path.Ext(clean)
	return valid(namen.Gemessen(strings.TrimSuffix(clean, ext), f.Codec)+ext, name)
}

// valid keeps the old name when the new one could not be a name.
func valid(name, old string) string {
	if !drive.ValidName(name) {
		return old
	}
	return name
}

// IsVideo reports whether a file is named like a video.
func IsVideo(name string) bool { return drive.KindOf(name) == "video" }

// FromProbe reads the facts from the program's own reader of MP4, MOV,
// Matroska and WebM headers; ok is false when it could not read them.
func FromProbe(info probe.Info) (Facts, bool) {
	if !info.Known {
		return Facts{}, false
	}
	f := Facts{}
	switch info.Container {
	case "mp4":
		f.Behaelter = "mp4"
	case "matroska":
		f.Behaelter = "mkv"
	case "webm":
		f.Behaelter = "webm"
	}
	for _, s := range info.Streams {
		if s.Type != "video" {
			continue
		}
		f.Codec, f.Breite, f.Hoehe = s.Codec, s.Width, s.Height
		// HDR is known when the header told the colours of the picture:
		// a film whose header says nothing keeps what its name says.
		f.HDRBekannt = s.HDR != "" || s.Primaries != ""
		f.HDR = s.HDR != ""
		return f, true
	}
	return Facts{}, false // no picture: not a video after all
}

// Container gives the family of a container as FFmpeg names its format
// ("mov,mp4,m4a,3gp,3g2,mj2", "matroska,webm", "mpegts" ...); name decides
// between Matroska and WebM, which FFmpeg reads as one.
func Container(format, name string) string {
	first := strings.ToLower(strings.SplitN(format, ",", 2)[0])
	switch first {
	case "mov":
		return "mp4"
	case "matroska":
		if strings.EqualFold(path.Ext(name), ".webm") {
			return "webm"
		}
		return "mkv"
	case "mpegts":
		return "ts"
	case "avi":
		return "avi"
	case "asf":
		return "wmv"
	case "mpeg":
		return "mpg"
	case "flv":
		return "flv"
	}
	return ""
}
