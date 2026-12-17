// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package cleanname

import (
	"testing"

	"github.com/burnersen/cryptbridge-v2/internal/probe"
)

func TestPlain(t *testing.T) {
	for _, c := range []struct {
		name string
		dir  bool
		want string
	}{
		{"Rechnung März (1).PDF", false, "Rechnung.März.1.pdf"},
		{"Urlaub 2024 - Bilder", true, "Urlaub.2024.Bilder"},
		{"Filme (2024)", true, "Filme.2024"},
		{"Schon.Sauber.txt", false, "Schon.Sauber.txt"},
		{".hidden file", false, ".hidden file"}, // hidden: stays
		{"---.txt", false, "---.txt"},           // nothing usable: stays
		{"Serie.S01.1080p.WEB-DL", true, "Serie.S01.1080p"},
	} {
		if got := Plain(c.name, c.dir); got != c.want {
			t.Errorf("%q: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestVideo(t *testing.T) {
	f := Facts{Codec: "hevc", Breite: 1920, Hoehe: 1080, HDRBekannt: true, Behaelter: "mp4"}
	if got := Video("video.h265.mp4.av1.mp4", f); got != "video.1080p.h265.mp4" {
		t.Errorf("the user's case: %q", got)
	}
	if got := Video(".hidden.mkv", f); got != ".hidden.mkv" {
		t.Errorf("hidden: %q", got)
	}
}

func TestFromProbe(t *testing.T) {
	info := probe.Info{Container: "matroska", Known: true, Streams: []probe.Stream{
		{Type: "audio", Codec: "aac"},
		{Type: "video", Codec: "hevc", Width: 3840, Height: 1600, Primaries: "BT.2020", HDR: "HDR10"},
	}}
	f, ok := FromProbe(info)
	if !ok || f.Codec != "hevc" || f.Breite != 3840 || f.Hoehe != 1600 || !f.HDR || !f.HDRBekannt || f.Behaelter != "mkv" {
		t.Fatalf("matroska: %+v %v", f, ok)
	}
	if got := Video("Film 1080p x264.mkv", f); got != "Film.2160p.hdr.h265.mkv" {
		t.Errorf("name: %q", got)
	}
	// Colours not named: HDR stays as the name says.
	f, _ = FromProbe(probe.Info{Container: "mp4", Known: true, Streams: []probe.Stream{{Type: "video", Codec: "h264", Width: 1280, Height: 720}}})
	if f.HDRBekannt || f.Behaelter != "mp4" {
		t.Errorf("mp4: %+v", f)
	}
	if _, ok := FromProbe(probe.Info{Container: "ts"}); ok {
		t.Error("an unread file gave facts")
	}
	if _, ok := FromProbe(probe.Info{Container: "mp4", Known: true, Streams: []probe.Stream{{Type: "audio", Codec: "aac"}}}); ok {
		t.Error("a file without a picture gave facts")
	}
}

func TestContainer(t *testing.T) {
	for _, c := range []struct{ format, name, want string }{
		{"mov,mp4,m4a,3gp,3g2,mj2", "x.mkv", "mp4"},
		{"matroska,webm", "x.mkv", "mkv"},
		{"matroska,webm", "x.WEBM", "webm"},
		{"mpegts", "x.ts", "ts"},
		{"avi", "x.avi", "avi"},
		{"asf", "x.wmv", "wmv"},
		{"mpeg", "x.vob", "mpg"},
		{"flv", "x.flv", "flv"},
		{"mp3", "x.mp3", ""},
	} {
		if got := Container(c.format, c.name); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.format, c.name, got, c.want)
		}
	}
}
