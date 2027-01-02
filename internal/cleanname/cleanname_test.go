// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package cleanname

import (
	"testing"

	"github.com/burnersen/CryptCentral/internal/probe"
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
		if got := Plain(c.name, c.dir, Standard); got != c.want {
			t.Errorf("%q: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestVideo(t *testing.T) {
	f := Facts{Codec: "hevc", Breite: 1920, Hoehe: 1080, HDRBekannt: true, Behaelter: "mp4"}
	if got := Video("video.h265.mp4.av1.mp4", f, Standard); got != "video.1080p.h265.mp4" {
		t.Errorf("the user's case: %q", got)
	}
	if got := Video(".hidden.mkv", f, Standard); got != ".hidden.mkv" {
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
	if got := Video("Film 1080p x264.mkv", f, Standard); got != "Film.2160p.hdr.h265.mkv" {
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

// The owner's filter list decides which words go; a word of the title
// stays, also one of the list (0.35.1: "Web" fell out of titles).
func TestRules(t *testing.T) {
	f := Facts{Codec: "h264", Breite: 1920, Hoehe: 1080, HDRBekannt: true, Behaelter: "mp4"}
	own := "german, bluray"
	none := ""
	for _, c := range []struct {
		filter *string
		name   string
		want   string
	}{
		{nil, "Charlottes.Web.2006.1080p.WEB-DL.x264.mp4", "Charlottes.Web.2006.1080p.h264.mp4"},
		{nil, "Internal.Affairs.2019.German.DL.1080p.BluRay.x264-GRP.mkv", "Internal.Affairs.2019.1080p.h264.mp4"},
		{&own, "Film.2019.German.WEB.1080p.BluRay.x264.mkv", "Film.2019.German.WEB.1080p.h264.mp4"}, // German only beside a word that goes
		{&none, "Film.2019.German.1080p.x264.mkv", "Film.2019.German.1080p.h264.mp4"},
		{nil, "Film.2019.cf.1080p.x264.mp4", "Film.2019.cf.1080p.h264.mp4"}, // the mark stays
	} {
		if got := Video(c.name, f, RulesOf(c.filter)); got != c.want {
			t.Errorf("%q: %q, want %q", c.name, got, c.want)
		}
	}
	if got := Plain("Film.2019.German.1080p.WEB-DL", true, RulesOf(&own)); got != "Film.2019.WEB.DL.1080p" {
		t.Errorf("folder with the own list: %q", got)
	}
	if FilterText(nil) == "" || FilterText(&own) != "german, bluray" || FilterText(&none) != "" {
		t.Errorf("filter text: %q, %q, %q", FilterText(nil), FilterText(&own), FilterText(&none))
	}
}

// A measured video gets CloudForge's mark and the codec inside; a result of
// converting has none.
func TestMeasuredAndUnmarked(t *testing.T) {
	hd := Facts{Codec: "h264", Breite: 1920, Hoehe: 1080, HDRBekannt: true}
	for _, c := range []struct {
		name string
		f    Facts
		want string
	}{
		{"Film.2020.1080p.h264.mp4", hd, "Film.2020.cf.1080p.h264.mp4"},
		{"Film 2020 German 720p x264-GRP.mkv", hd, "Film.2020.cf.1080p.h264.mkv"},
		{"Film.mkv", Facts{Codec: "h264"}, "Film.cf.h264.mkv"},
		{"Film.2020.cf.1080p.h264.mp4", hd, "Film.2020.cf.1080p.h264.mp4"},
		{".hidden.mp4", hd, ".hidden.mp4"},
		{"Film.mp4", Facts{}, "Film.mp4"},
	} {
		if got := Measured(c.name, c.f, Standard); got != c.want {
			t.Errorf("Measured(%q): %q, want %q", c.name, got, c.want)
		}
	}
	if got := Unmarked("Film.2020.cf.1080p.h264.mp4"); got != "Film.2020.1080p.h264.mp4" {
		t.Errorf("Unmarked: %q", got)
	}
	if got := Unmarked("Film.cf.mp4"); got != "Film.cf.mp4" { // not at its place: part of the title
		t.Errorf("Unmarked without marks: %q", got)
	}
}
