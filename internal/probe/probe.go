// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package probe reads what is inside a film before it plays: which kind
// of picture and which sound, in which languages. The page then asks the
// browser whether it can play them, and says so before the film stays
// black or silent (as vault-player does with ffprobe).
//
// Only the headers are read, from MP4 and MOV (the box "moov", also at the
// end of the file) and from Matroska and WebM (the element "Tracks"),
// through io.ReaderAt, so a film in a cloud costs a few small reads. Other
// containers give an Info with only the container's name. The codec names
// are those of ffprobe, so the page can use vault-player's table.
package probe

import (
	"errors"
	"io"
	"path"
	"strings"
)

// Stream is one track of a film.
type Stream struct {
	Type       string  `json:"type"`          // video, audio, subtitle
	Codec      string  `json:"codec"`         // ffprobe's name: h264, hevc, aac, ac3 ...
	Tag        string  `json:"tag,omitempty"` // the sample entry of an MP4 picture: hvc1 or hev1 (Apple shows only hvc1)
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	Channels   int     `json:"channels,omitempty"`
	SampleRate int     `json:"sample_rate,omitempty"`
	Lang       string  `json:"lang,omitempty"`
	Title      string  `json:"title,omitempty"`
	FPS        float64 `json:"fps,omitempty"`

	// The details of "More details" on the page; the jobs of FFmpeg do
	// not use them. Each is left out when the header does not say it.
	Profile       string  `json:"profile,omitempty"`   // High, Main 10, LC, HE-AAC
	Level         string  `json:"level,omitempty"`     // 4.1, 5.1 High tier
	BitDepth      int     `json:"bit_depth,omitempty"` // 8, 10; of the sound: 16, 24
	Chroma        string  `json:"chroma,omitempty"`    // 4:2:0
	Primaries     string  `json:"primaries,omitempty"` // BT.709, BT.2020
	FullRange     bool    `json:"full_range,omitempty"`
	HDR           string  `json:"hdr,omitempty"`            // HDR10, HLG, Dolby Vision 8.1
	DolbyCompat   string  `json:"dv_compat,omitempty"`      // what a player without Dolby Vision shows: HDR10, SDR, HLG
	MaxCLL        int     `json:"max_cll,omitempty"`        // nits
	MaxFALL       int     `json:"max_fall,omitempty"`       // nits
	DisplayWidth  int     `json:"display_width,omitempty"`  // when the pixels are not square
	DisplayHeight int     `json:"display_height,omitempty"` // (anamorphic)
	Rotation      int     `json:"rotation,omitempty"`       // degrees, films of phones
	VFR           bool    `json:"vfr,omitempty"`            // the frame rate changes
	Frames        int64   `json:"frames,omitempty"`
	Bitrate       int64   `json:"bitrate,omitempty"`           // bits per second
	Keyframes     float64 `json:"keyframe_interval,omitempty"` // seconds between key frames, on average
	Atmos         bool    `json:"atmos,omitempty"`             // Dolby Atmos in E-AC-3
	Default       bool    `json:"default,omitempty"`
	Forced        bool    `json:"forced,omitempty"`
	Untimed       bool    `json:"untimed,omitempty"`  // an MP4 without the times its pictures are shown at: usual without B pictures, else a fault (ffmpeg.OrderLost tells)
	Chapters      bool    `json:"chapters,omitempty"` // an MP4 text track with the names of chapters, not subtitles
}

// Info is what a film holds.
type Info struct {
	Container string   `json:"container"` // mp4, matroska, webm, or the file's ending
	Duration  float64  `json:"duration,omitempty"`
	Size      int64    `json:"size"`
	Streams   []Stream `json:"streams"`
	Known     bool     `json:"known"` // the tracks could be read

	// For "More details", as with Stream.
	Title     string `json:"title,omitempty"`
	App       string `json:"app,omitempty"`     // the program that wrote the file
	Created   string `json:"created,omitempty"` // RFC 3339, as the file says
	Brand     string `json:"brand,omitempty"`   // MP4: isom, mp42, M4V, qt
	Chapters  int    `json:"chapters,omitempty"`
	Faststart *bool  `json:"faststart,omitempty"` // MP4: the header before the film, so it plays while it loads
}

// ErrDamaged: the header could not be read as it says it is.
var ErrDamaged = errors.New("the header of the film cannot be read")

// limits keep a damaged or hostile file from making the program read or
// hold much.
const (
	maxHeader = 64 << 20 // the largest moov or Tracks element read
	maxBoxes  = 10000    // boxes or elements looked at
	maxTracks = 64
)

// File reads a film of size bytes; name gives the container when the
// header is not one of the known ones.
func File(r io.ReaderAt, size int64, name string) (Info, error) {
	info := Info{Size: size, Streams: []Stream{}, Container: strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")}
	head := make([]byte, 12)
	n, err := r.ReadAt(head, 0)
	if n < len(head) {
		if err == nil || errors.Is(err, io.EOF) {
			return info, nil // too short to hold anything
		}
		return info, err
	}
	switch {
	case string(head[4:8]) == "ftyp" || string(head[4:8]) == "moov" || string(head[4:8]) == "wide" || string(head[4:8]) == "mdat" || string(head[4:8]) == "free":
		info.Container = "mp4"
		err = readMP4(r, size, &info)
	case head[0] == 0x1A && head[1] == 0x45 && head[2] == 0xDF && head[3] == 0xA3:
		info.Container = "matroska"
		err = readMatroska(r, size, &info)
	default:
		return info, nil
	}
	if err != nil {
		return info, err
	}
	info.Known = len(info.Streams) > 0
	return info, nil
}

// reader reads at positions of a file and counts what it looked at.
type reader struct {
	r     io.ReaderAt
	size  int64
	steps int
}

func (rd *reader) at(off int64, n int) ([]byte, error) {
	if off < 0 || n < 0 || off+int64(n) > rd.size {
		return nil, ErrDamaged
	}
	rd.steps++
	if rd.steps > maxBoxes {
		return nil, ErrDamaged
	}
	b := make([]byte, n)
	if _, err := rd.r.ReadAt(b, off); err != nil && !(errors.Is(err, io.EOF) && off+int64(n) == rd.size) {
		return nil, err
	}
	return b, nil
}
