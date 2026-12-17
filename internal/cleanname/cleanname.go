// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

// Package cleanname gives files and folders clean names (0.34, the user's
// wish: every file named the same way). The rules are CloudForge's, taken
// from its package namen (github.com/burnersen/cloudForge/cloudforge/namen),
// so they are kept in one place: every character that is not a letter or a
// digit becomes a dot, never two in a row, "#1" becomes "Nr1", origin and
// old container at the end go (web, bluray, ts, mkv ...). A video is named
// after what is really inside: resolution, "hdr", codec and the ending of
// its container replace what its name said ("video.h265.mp4.av1.mp4" with
// H.265 in 1080p in MP4 becomes "video.1080p.h265.mp4").
//
// This package only works out names; reading a file and renaming are the
// server's (internal/server/cleanname.go) and the drive's.
package cleanname

import (
	"path"
	"strings"

	"github.com/burnersen/cloudForge/cloudforge/namen"

	"github.com/burnersen/cryptbridge-v2/internal/drive"
	"github.com/burnersen/cryptbridge-v2/internal/probe"
)

// Facts are what is inside a video. The zero value knows nothing: the name
// keeps what it said.
type Facts = namen.Inhalt

// Plain is the clean name of a folder or of a file that is no video: the
// characters only; a file keeps its ending, in lower case. A name that
// starts with a dot (hidden) stays as it is, and so does one of which
// nothing usable would be left.
func Plain(name string, dir bool) string {
	if strings.HasPrefix(name, ".") {
		return name
	}
	ext := ""
	if !dir {
		ext = path.Ext(name)
	}
	base := strings.TrimSuffix(name, ext)
	clean := namen.Bereinigen(base)
	if clean == "" {
		clean = base
	}
	return valid(clean+strings.ToLower(ext), name)
}

// Video is the clean name of a video after what is inside it.
func Video(name string, f Facts) string {
	if strings.HasPrefix(name, ".") {
		return name
	}
	return valid(namen.Videoname(name, f), name)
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
