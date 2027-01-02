// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package shrink

import (
	"math"
	"strings"

	"github.com/burnersen/ShrinkForge/shrinkforge/kern"

	"github.com/burnersen/CryptCentral/internal/cleanname"
)

// Why a video stays as it is. The page has the words for each.
const (
	StaysTarget     = "target"     // the picture is in the target format already
	StaysChecked    = "checked"    // CloudForge's mark .cf in the name: measured before, it did not pay
	StaysSlim       = "slim"       // the bit rate is too low to gain anything
	StaysSmall      = "small"      // smaller than 720p
	StaysInterlaced = "interlaced" // fields: until ShrinkForge 0.31 the picture stayed; since then bwdif makes full frames
	StaysShort      = "short"      // under 30 seconds, too short to measure
	StaysDolby      = "dolby"      // Dolby Vision without an HDR10 base
	StaysUnread     = "unread"     // ffprobe could not read it: no picture, damaged, or not reachable
	StaysDone       = "done"       // a converted version lies beside it already
	StaysPays       = "pays"       // measured: it would save too little (Result.Saving)
	StaysFrames     = "frames"     // converted, pictures were missing: the original stays
	StaysOther      = "other"
)

// reasons maps CloudForge's verdicts to the page's.
var reasons = map[kern.Uebersprungen]string{
	kern.SchonZielBild:    StaysTarget,
	kern.SchonGeprueft:    StaysChecked,
	kern.SchonSchlank:     StaysSlim,
	kern.KleineAufloesung: StaysSmall,
	kern.Halbbilder:       StaysInterlaced,
	kern.ZuKurz:           StaysShort,
	kern.DolbyVision:      StaysDolby,
	kern.KeineVideospur:   StaysUnread,
}

func reasonOf(g kern.Uebersprungen) string {
	if r, ok := reasons[g]; ok {
		return r
	}
	return StaysOther
}

// Verdict is what the list before a start shows of one video.
type Verdict struct {
	Convert bool   `json:"convert"`
	Always  bool   `json:"always,omitempty"` // no H.264 (AV1, MPEG-2 ...): converted even when it saves little
	Reason  string `json:"reason,omitempty"` // why it stays (Stays...)
	Codec   string `json:"codec,omitempty"`  // the picture now, as FFmpeg names it
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
	Target  string `json:"target,omitempty"` // the name the result will most likely get
}

// Ask is what a look at one video or its conversion is asked with besides
// the settings.
type Ask struct {
	Rules cleanname.Rules   // the rules of names (the owner's filter list)
	Force bool              // measure even when the name carries CloudForge's mark (.cf): the tick "Convert anyway"
	Taken func(string) bool // is a name in the folder already (case does not count); nil: none is
	// Source is what a look at the fetched video found (Convert only).
	Source Source
	// Must: convert in any case, also when it does not get smaller (doubled
	// pictures go no other way). Only Dolby Vision without an HDR10 base stays.
	Must bool
}

// Source is what was found in a video before it is converted.
type Source struct {
	Repaired bool // the work copy was repaired, it is not the original any more
	// Of Cycle pictures one is there twice, at Rate pictures a second; the
	// result comes without it. 0: none.
	Cycle int
	Rate  float64
}

// core makes CloudForge's settings of s for this ask.
func (a Ask) core(s Settings, ffmpeg, ffprobe, work string) kern.Einstellungen {
	e := s.Kern(ffmpeg, ffprobe, work)
	e.PruefzeichenUebergehen = a.Force
	return e
}

// Judge says what converting would do with the video name, whose headers
// are info, with the settings s. A converted version beside it (a.Taken)
// means nothing to do.
func Judge(info kern.VideoInfo, name string, s Settings, a Ask) Verdict {
	info.Pfad = name // CloudForge reads its mark (.cf) from the name
	k := kern.InhaltPruefen(info, a.core(s, "", "", ""))
	v := Verdict{Codec: info.VideoCodec, Width: info.Breite, Height: info.Hoehe}
	if !k.Lohnt() {
		v.Reason = reasonOf(k.Grund)
		return v
	}
	w, h := scaled(info.Breite, info.Hoehe, s.Clean().MaxRes)
	v.Target = ResultName(name, info, s.Clean().Codec, s.Clean().Container, w, h, a.Rules)
	if a.Taken != nil && v.Target != name && a.Taken(v.Target) {
		v.Reason = StaysDone
		return v
	}
	v.Convert, v.Always = true, k.ImmerUmwandeln
	return v
}

// ResultName is the clean name of a result: what is inside it, after
// CloudForge's rules r (film.1080p.h265.mp4). A result is new: it never
// carries CloudForge's mark, nobody has measured it.
func ResultName(name string, source kern.VideoInfo, codec, container string, width, height int, r cleanname.Rules) string {
	return cleanname.Video(cleanname.Unmarked(name), cleanname.Facts{
		Codec: codec, Breite: width, Hoehe: height,
		HDRBekannt: true, HDR: hdr(source),
		Behaelter: container,
	}, r)
}

// hdr: HDR10, HLG and Dolby Vision stay HDR when converted (as HDR10).
func hdr(info kern.VideoInfo) bool {
	curve := strings.ToLower(info.FarbKurve)
	return info.DolbyVision || curve == "smpte2084" || curve == "arib-std-b67"
}

// scaled is the size of the result, exactly as CloudForge's core makes it
// (ergebnisMasse in kern/bildformat.go, not exported): with a short edge
// of at most maxRes it fits a 16:9 box (1080: 1920 x 1080, upright 1080 x
// 1920), keeps its shape, never grows, and is rounded down to even
// numbers; 0 keeps the source's size.
func scaled(w, h, maxRes int) (int, int) {
	if maxRes <= 0 || w <= 0 || h <= 0 {
		return w, h
	}
	boxW, boxH := float64(maxRes*16/9), float64(maxRes)
	if h > w {
		boxW, boxH = boxH, boxW
	}
	f := math.Min(boxW/float64(w), boxH/float64(h))
	if f >= 1 {
		return w, h
	}
	even := func(v float64) int { return int(math.Floor(v/2+1e-9)) * 2 }
	return even(float64(w) * f), even(float64(h) * f)
}
