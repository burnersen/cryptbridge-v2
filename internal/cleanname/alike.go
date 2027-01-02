// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package cleanname

// Files that are there more than once (0.51, the user's wish: space in a
// cloud is limited). Two videos are alike when their clean names have the
// same title: the mark ".cf", resolution, HDR, codec and ending do not
// count, so "Film.cf.1080p.h265.mp4", "Film.1080p.h264.mp4" and
// "Film.720p.av1.mkv" are one film. Any other file must also have the same
// size, or every "cover.jpg" would be one. This is about names only: whether
// two films are equally long, the server looks up (internal/server/doubles.go).

import (
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/burnersen/ShrinkForge/shrinkforge/namen"

	"github.com/burnersen/CryptCentral/internal/drive"
)

// alikeMin: a file that is no video and smaller than this is left out, it
// takes no room worth the look.
const alikeMin = 100_000

// titleFacts are given to every name, so its end is known and can be cut
// off: what is left is the title.
var titleFacts = Facts{Codec: "h264", Breite: 1920, Hoehe: 1080, HDRBekannt: true}

// titleEnd is what titleFacts put behind a title.
const titleEnd = ".1080p.h264"

// copyMark is what a system puts behind the name of a copy: "Film (2)",
// "Film - Kopie", "Film - Copy (3)".
var copyMark = regexp.MustCompile(`(?i)(?:\s*-\s*(?:kopie|copy))?(?:\s*\(\d{1,3}\))?$`)

// Title is the title of a video in small letters, without everything that
// may differ between two versions of it; "" when nothing else is in the name.
func Title(name string, r Rules) string { return strings.ToLower(title(name, r)) }

func title(name string, r Rules) string {
	stem := strings.TrimSuffix(name, path.Ext(name))
	full := strings.TrimSuffix(r.Videoname(stem+".mp4", titleFacts), ".mp4")
	t, ok := strings.CutSuffix("."+namen.OhnePruefzeichen(full), titleEnd)
	if !ok {
		return ""
	}
	return strings.Trim(t, ".")
}

// Marks says in few words what is inside a video: "1080p hdr h265".
func Marks(f Facts) string {
	out := []string{}
	if a := namen.Aufloesung(f.Breite, f.Hoehe); a != "" {
		out = append(out, a)
	}
	if f.HDR {
		out = append(out, "hdr")
	}
	if f.Codec != "" {
		out = append(out, namen.Codec(f.Codec))
	}
	return strings.Join(out, " ")
}

// Group is one thing that is there more than once.
type Group struct {
	Title string        `json:"title"`
	Video bool          `json:"video"`
	Files []drive.Entry `json:"files"` // the largest first
	Spare int64         `json:"spare"` // bytes of all but the smallest
}

// Alike finds what is there more than once, what takes the most room first.
func Alike(files []drive.Entry, r Rules) []Group {
	videos := map[string][]drive.Entry{}
	marked := []drive.Entry{} // videos that carry the mark of a copy
	bySize := map[int64][]drive.Entry{}
	for _, f := range files {
		if f.Dir || f.Size <= 0 || strings.HasPrefix(f.Name, ".") {
			continue
		}
		switch {
		case !IsVideo(f.Name):
			if f.Size >= alikeMin {
				bySize[f.Size] = append(bySize[f.Size], f)
			}
		case withoutCopyMark(f.Name) != f.Name:
			marked = append(marked, f)
		default:
			if t := Title(f.Name, r); t != "" {
				videos[t] = append(videos[t], f)
			}
		}
	}
	// "Film (2).mp4" is a copy only when it is exactly as large as "Film.mp4";
	// else it may be the second part, or another day of a holiday.
	for _, f := range marked {
		t := Title(withoutCopyMark(f.Name), r)
		twin := false
		for _, x := range videos[t] {
			twin = twin || x.Size == f.Size
		}
		if !twin {
			t = Title(f.Name, r)
		}
		if t != "" {
			videos[t] = append(videos[t], f)
		}
	}
	out := []Group{}
	for t, list := range videos {
		if len(list) > 1 {
			out = append(out, group(t, true, list))
		}
	}
	for size, same := range bySize {
		if len(same) < 2 {
			continue
		}
		byName := map[string][]drive.Entry{}
		for _, f := range same {
			n := strings.ToLower(Plain(withoutCopyMark(f.Name), false, r))
			byName[n] = append(byName[n], f)
		}
		for n, list := range byName {
			if len(list) > 1 {
				out = append(out, group(n+"/"+strconv.FormatInt(size, 10), false, list))
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Spare != out[j].Spare {
			return out[i].Spare > out[j].Spare
		}
		return out[i].Title < out[j].Title
	})
	for i := range out {
		g := &out[i]
		if g.Title = g.Files[0].Name; g.Video { // as it is written, for the page
			g.Title = title(withoutCopyMark(g.Title), r)
		}
	}
	return out
}

func withoutCopyMark(name string) string {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	bare := strings.TrimSpace(copyMark.ReplaceAllString(stem, ""))
	if bare == "" || bare == stem {
		return name
	}
	return bare + ext
}

func group(title string, video bool, list []drive.Entry) Group {
	sort.Slice(list, func(i, j int) bool {
		if list[i].Size != list[j].Size {
			return list[i].Size > list[j].Size
		}
		return list[i].Path < list[j].Path
	})
	g := Group{Title: title, Video: video, Files: list}
	for _, f := range list[:len(list)-1] {
		g.Spare += f.Size
	}
	return g
}
