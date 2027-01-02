// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package cleanname

import (
	"path"
	"strings"
	"testing"

	"github.com/burnersen/CryptCentral/internal/drive"
)

func TestTitle(t *testing.T) {
	for name, want := range map[string]string{
		// The user's own examples.
		"datei123.cf.1080p.h265.mp4":                   "datei123",
		"datei123.1080p.h265.mp4":                      "datei123",
		"datei123.1080p.h264.mp4":                      "datei123",
		"datei123.1080p.av1.mp4":                       "datei123",
		"Datei123.mkv":                                 "datei123",
		"datei123.cf.mp4":                              "datei123",
		"Film 2019 German DL 720p BluRay x264-GRP.mkv": "film.2019",
		"Film.2019.2160p.hdr.h265.mkv":                 "film.2019",
		"Serie.S01E02.1080p.h264.mkv":                  "serie.s01e02",
		"Blade.Runner.2049.mkv":                        "blade.runner.2049",
		"1080p.h264.mp4":                               "", // no title: like nothing
	} {
		if got := Title(name, Standard); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func TestAlike(t *testing.T) {
	file := func(p string, size int64) drive.Entry {
		return drive.Entry{Name: path.Base(p), Path: p, Size: size, Kind: drive.KindOf(p)}
	}
	groups := Alike([]drive.Entry{
		file("A/datei123.cf.1080p.h265.mp4", 700e6),
		file("A/datei123.1080p.h264.mp4", 2000e6),
		file("B/Datei123.720p.av1.mkv", 300e6),
		file("A/other.1080p.h264.mp4", 2000e6), // the same size alone says nothing about a video
		file("Serie.S01E01.1080p.h264.mkv", 500e6),
		file("Serie.S01E02.1080p.h264.mkv", 500e6),
		file("Holiday.mp4", 100e6),
		file("Holiday (1).mp4", 100e6), // as large: a copy
		file("Holiday (2).mp4", 90e6),  // not as large: another day
		file("docs/Book.pdf", 5e6),
		file("old/book - Kopie.PDF", 5e6),
		file("x/cover.jpg", 200e3),
		file("y/cover.jpg", 210e3), // another picture of the same name
		file("x/tiny.txt", 10),
		file("y/tiny.txt", 10), // takes no room
		file("a/.hidden.mp4", 100e6),
		file("b/.hidden.mp4", 100e6),
		{Name: "Film", Path: "Film", Dir: true},
	}, Standard)
	var got []string
	for _, g := range groups {
		var names []string
		for _, f := range g.Files {
			names = append(names, f.Path)
		}
		got = append(got, g.Title+": "+strings.Join(names, ", "))
	}
	want := []string{
		"datei123: A/datei123.1080p.h264.mp4, A/datei123.cf.1080p.h265.mp4, B/Datei123.720p.av1.mkv",
		"Holiday: Holiday (1).mp4, Holiday.mp4",
		"Book.pdf: docs/Book.pdf, old/book - Kopie.PDF",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if groups[0].Spare != 2700e6 || !groups[0].Video || groups[2].Video {
		t.Fatalf("%+v", groups)
	}
}

func TestMarks(t *testing.T) {
	if got := Marks(Facts{Codec: "hevc", Breite: 3840, Hoehe: 1600, HDR: true}); got != "2160p hdr h265" {
		t.Fatal(got)
	}
	if got := Marks(Facts{}); got != "" {
		t.Fatal(got)
	}
}
