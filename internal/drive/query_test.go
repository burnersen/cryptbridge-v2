// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package drive

import (
	"context"
	"sort"
	"strings"
	"testing"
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
		// Not a filter: searched as text.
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
		for _, e := range queryNames {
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
	res, err := d.Search(context.Background(), "", "(1)", true)
	if err != nil || len(res.Hits) != 2 || res.Hits[0].Path != "Films/Deep/clip(1).mkv" || res.Hits[1].Path != "Films/video.(1).mp4" {
		t.Fatalf("(1): %+v %v", res, err)
	}
	res, _ = d.Search(context.Background(), "", "(1).mp4", true)
	if len(res.Hits) != 1 || res.Hits[0].Path != "Films/video.(1).mp4" {
		t.Fatalf("(1).mp4: %+v", res)
	}
	res, _ = d.Search(context.Background(), "", "typ:ordner", true)
	if len(res.Hits) != 2 || !res.Hits[0].Dir || !res.Hits[1].Dir {
		t.Fatalf("folders: %+v", res)
	}
	res, _ = d.Search(context.Background(), "", "type:video size>1", true)
	if len(res.Hits) != 1 || res.Hits[0].Path != "Films/Deep/clip(1).mkv" {
		t.Fatalf("size: %+v", res)
	}
}
