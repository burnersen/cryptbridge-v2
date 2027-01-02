// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"context"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// The names every case of TestQuery searches through.
var queryNames = []Entry{
	{Name: "video.(1).mp4", Size: 700e6},
	{Name: "video (1).mp4", Size: 1.5e9},
	{Name: "video(1).mkv", Size: 2e9},
	{Name: "abc1.mp4", Size: 10e6},
	{Name: "other1 mp4.txt", Size: 100},
	{Name: "Breaking.Bad.S01E01.mkv", Size: 3e9},
	{Name: "Breaking Bad S01E02 sample.mkv", Size: 50e6},
	{Name: "Bad.Breaking.mkv", Size: 1e9},
	{Name: "Spider-Man_Homecoming.ts", Size: 4e9},
	{Name: "Café Crème.jpg", Size: 2e6},
	{Name: "Ein Titel, Teil 2.mp4", Size: 800e6},
	{Name: "Ein.Titel.Teil.2.mp4", Size: 900e6},
	{Name: "#1 Hits.mp3", Size: 5e6},
	{Name: "Fotos", Dir: true},
	{Name: "Filme (2024)", Dir: true},
}

func TestQuery(t *testing.T) {
	now = func() time.Time { return time.Date(2025, 6, 10, 15, 0, 0, 0, time.Local) }
	defer func() { now = time.Now }()
	names := slices.Clone(queryNames)
	for i, at := range map[int]time.Time{0: now().Add(-time.Hour), 1: now().AddDate(0, 0, -1), 3: time.Date(2024, 3, 14, 23, 0, 0, 0, time.Local), 5: time.Date(2024, 5, 31, 23, 0, 0, 0, time.Local)} {
		names[i].Modified = at
	}
	names[5].Path = "Meine Serien/Staffel 1/" + names[5].Name
	for _, c := range []struct {
		q    string
		want string // the names found, sorted, joined by |
	}{
		// The user's case: brackets count, dot and space are the same.
		{"(1).mp4", "video (1).mp4|video.(1).mp4"},
		{"(1)", "video (1).mp4|video(1).mkv|video.(1).mp4"},
		{"VIDEO.(1)", "video (1).mp4|video.(1).mp4"},
		// Words in their order, separators all the same, as before.
		{"break bad", "Breaking Bad S01E02 sample.mkv|Breaking.Bad.S01E01.mkv"},
		{"breaking.bad", "Breaking Bad S01E02 sample.mkv|Breaking.Bad.S01E01.mkv"},
		{"spider man", "Spider-Man_Homecoming.ts"},
		{"spider_man homecoming", "Spider-Man_Homecoming.ts"},
		{"cafe creme", "Café Crème.jpg"},
		{"#1", "#1 Hits.mp3"},
		{"(2024)", "Filme (2024)"},
		// Quotes: exactly this text.
		{`"titel, teil"`, "Ein Titel, Teil 2.mp4"},
		{`"Titel.Teil"`, "Ein.Titel.Teil.2.mp4"},
		{`„titel, teil“`, "Ein Titel, Teil 2.mp4"},
		{"titel teil", "Ein Titel, Teil 2.mp4|Ein.Titel.Teil.2.mp4"},
		// Leaving out.
		{"breaking -sample", "Bad.Breaking.mkv|Breaking.Bad.S01E01.mkv"},
		{`titel -"teil 2"`, "Ein.Titel.Teil.2.mp4"},
		// Wildcards.
		{"S01E*.mkv", "Breaking Bad S01E02 sample.mkv|Breaking.Bad.S01E01.mkv"},
		{"s01e0?", "Breaking Bad S01E02 sample.mkv|Breaking.Bad.S01E01.mkv"},
		{"video?(1)?mp4", "video (1).mp4|video.(1).mp4"},
		{"*", ""},
		// Filters, English and German.
		{"type:video", "Bad.Breaking.mkv|Breaking Bad S01E02 sample.mkv|Breaking.Bad.S01E01.mkv|Ein Titel, Teil 2.mp4|Ein.Titel.Teil.2.mp4|Spider-Man_Homecoming.ts|abc1.mp4|video (1).mp4|video(1).mkv|video.(1).mp4"},
		{"typ:ordner", "Filme (2024)|Fotos"},
		{"typ:bild", "Café Crème.jpg"},
		{"typ:musik", "#1 Hits.mp3"},
		{"type:video,image breaking", "Bad.Breaking.mkv|Breaking Bad S01E02 sample.mkv|Breaking.Bad.S01E01.mkv"},
		{"endung:ts", "Spider-Man_Homecoming.ts"},
		{"ext:.MKV,ts video", "video(1).mkv"},
		{"size>1gb", "Breaking.Bad.S01E01.mkv|Spider-Man_Homecoming.ts|video (1).mp4|video(1).mkv"},
		{"größe>=2GB ext:mkv", "Breaking.Bad.S01E01.mkv|video(1).mkv"},
		{"size<1kb", "other1 mp4.txt"},
		{"groesse<1,5gb video", "video.(1).mp4"},
		{"size>500mb size<1gb", "Ein Titel, Teil 2.mp4|Ein.Titel.Teil.2.mp4|video.(1).mp4"},
		// From, to and about.
		{"size:1gb..2gb", "Bad.Breaking.mkv|video (1).mp4|video(1).mkv"},
		{"größe:3gb..", "Breaking.Bad.S01E01.mkv|Spider-Man_Homecoming.ts"},
		{"größe:..1kb", "other1 mp4.txt"},
		{"size:>3gb", "Spider-Man_Homecoming.ts"},
		{"size:1gb", "Bad.Breaking.mkv"},
		// When.
		{"date:today", "video.(1).mp4"},
		{"datum:gestern", "video (1).mp4"},
		{"datum:woche", "video (1).mp4|video.(1).mp4"},
		{"date:2d", "video (1).mp4|video.(1).mp4"},
		{"datum:2024", "Breaking.Bad.S01E01.mkv|abc1.mp4"},
		{"date:2024-03", "abc1.mp4"},
		{"datum:14.03.2024", "abc1.mp4"},
		{"datum:03.2024", "abc1.mp4"},
		{"date:2024-03..2024-05", "Breaking.Bad.S01E01.mkv|abc1.mp4"},
		{"date:..2024-04", "abc1.mp4"},
		{"datum<2024-05", "abc1.mp4"},
		{"datum>2024", "video (1).mp4|video.(1).mp4"},
		{"date>=yesterday", "video (1).mp4|video.(1).mp4"},
		// In a folder.
		{"ordner:serien", "Breaking.Bad.S01E01.mkv"},
		{`folder:"meine serien" bad`, "Breaking.Bad.S01E01.mkv"},
		{"in:staffel*1", "Breaking.Bad.S01E01.mkv"},
		{"in:bad", ""},
		// One or the other.
		{"spider|creme", "Café Crème.jpg|Spider-Man_Homecoming.ts"},
		{"spider | creme", "Café Crème.jpg|Spider-Man_Homecoming.ts"},
		{"breaking s01e01|s01e02", "Breaking Bad S01E02 sample.mkv|Breaking.Bad.S01E01.mkv"},
		{`"teil 2"|"teil.2"`, "Ein Titel, Teil 2.mp4|Ein.Titel.Teil.2.mp4"},
		{"breaking -s01e01|sample", "Bad.Breaking.mkv"},
		{"hits|", "#1 Hits.mp3"},
		{"|", ""},
		// Only films have an overview; which, the search is told (below).
		{"overview:no breaking", "Bad.Breaking.mkv|Breaking Bad S01E02 sample.mkv|Breaking.Bad.S01E01.mkv"},
		{"übersicht:nein typ:bild", ""},
		// Not a filter: searched as text.
		{"overview:maybe", ""},
		{"date:soon", ""},
		{"datum:31.02.2024", ""},
		{"size:..", ""},
		{"typ:", ""},
		{"type:nonsense", ""},
		{"S01:E01", ""},
		{"size>lots", ""},
		// Nothing asked: nothing found.
		{"", ""},
		{"   ", ""},
		{"...", ""},
	} {
		q := ParseQuery(c.q)
		var got []string
		for _, e := range names {
			if q.Match(e) {
				got = append(got, e.Name)
			}
		}
		sort.Strings(got)
		if strings.Join(got, "|") != c.want {
			t.Errorf("%q found\n  %s\nwanted\n  %s", c.q, strings.Join(got, "|"), c.want)
		}
	}
}

// The search through a vault reads the query the same way, also in
// subfolders.
func TestSearchQueryInAVault(t *testing.T) {
	d := testDrive(t, map[string][]byte{
		"Films/video.(1).mp4":    []byte("x"),
		"Films/abc1.mp4":         []byte("x"),
		"Films/Deep/clip(1).mkv": []byte("xx"),
	})
	res, err := d.Search(context.Background(), "", "(1)", SearchHow{Deep: true})
	if err != nil || len(res.Hits) != 2 || res.Hits[0].Path != "Films/Deep/clip(1).mkv" || res.Hits[1].Path != "Films/video.(1).mp4" {
		t.Fatalf("(1): %+v %v", res, err)
	}
	res, _ = d.Search(context.Background(), "", "(1).mp4", SearchHow{Deep: true})
	if len(res.Hits) != 1 || res.Hits[0].Path != "Films/video.(1).mp4" {
		t.Fatalf("(1).mp4: %+v", res)
	}
	res, _ = d.Search(context.Background(), "", "typ:ordner", SearchHow{Deep: true})
	if len(res.Hits) != 2 || !res.Hits[0].Dir || !res.Hits[1].Dir {
		t.Fatalf("folders: %+v", res)
	}
	res, _ = d.Search(context.Background(), "", "type:video size>1", SearchHow{Deep: true})
	if len(res.Hits) != 1 || res.Hits[0].Path != "Films/Deep/clip(1).mkv" {
		t.Fatalf("size: %+v", res)
	}
}

// Which films have an overview, the search is told by who asks; one film
// has it, a picture never counts.
func TestSearchOverview(t *testing.T) {
	d := testDrive(t, map[string][]byte{"a.mp4": []byte("1"), "b.mp4": []byte("22"), "c.jpg": []byte("333"), "deep/d.mkv": []byte("4444")})
	has := func(e Entry) bool { return e.Name == "a.mp4" }
	for _, c := range []struct {
		q    string
		how  SearchHow
		want string
	}{
		{"overview:yes", SearchHow{Deep: true, Overview: has}, "a.mp4"},
		{"overview:no", SearchHow{Deep: true, Overview: has}, "b.mp4|d.mkv"},
		{"übersicht:nein", SearchHow{Overview: has}, "b.mp4"},
		{"overview:no", SearchHow{Deep: true, Overview: has, May: func(p string) bool { return p != "b.mp4" }}, "d.mkv"},
		{"overview:yes", SearchHow{Deep: true}, ""},
	} {
		res, err := d.Search(context.Background(), "", c.q, c.how)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range res.Hits {
			got = append(got, e.Name)
		}
		sort.Strings(got)
		if strings.Join(got, "|") != c.want {
			t.Errorf("%s: %s, wanted %s", c.q, strings.Join(got, "|"), c.want)
		}
	}
}
