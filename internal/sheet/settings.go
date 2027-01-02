// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package sheet draws the overview of a film (the user's wish of
// 31.12.2026): pictures from all of it in a grid the user chooses, the time
// under each, and above them what one wants to know about the film (codec,
// length, frame rate ...), each of it by choice. It knows nothing about
// vaults and FFmpeg: internal/server/overview.go hands it the pictures and
// keeps what comes out, sealed as the preview pictures of the rows.
package sheet

import (
	"math"
	"reflect"
	"slices"
)

// The limits of a grid.
const (
	MaxCols  = 10
	MaxRows  = 30
	MaxCells = 150
	maxEvery = 3600 // seconds between two pictures
)

// Where the overviews are also saved as files; "" keeps them in the
// program alone.
const (
	SaveBeside = "beside" // next to the film
	SaveFolder = "folder" // in a folder of their own next to it
)

// Facts are what can stand above the pictures, in this order.
var Facts = []string{"name", "length", "size", "bitrate", "container", "date", "chapters", "codec", "resolution", "fps", "colour", "sound", "subtitles", "folder"}

// Settings are what the user chose.
type Settings struct {
	Cols  int      `json:"cols"`
	Rows  int      `json:"rows"`
	Every int      `json:"every"` // seconds: one picture every so often, as many rows as that needs; 0: Rows counts
	Show  []string `json:"show"`  // of Facts
	Light bool     `json:"light"`
	Times bool     `json:"times"` // the time under each picture
	Black bool     `json:"black"` // take black pictures as they come; else a brighter one near by
	Exact bool     `json:"exact"` // the very second, not the key frame before it
	Save  string   `json:"save"`
	Lang  string   `json:"lang"` // de or en: the words in the picture

	// Big makes everything so many times larger, for a picture the user
	// saves himself (Large); 0 as always. Never kept, never from outside.
	Big float64 `json:"-"`
}

// Defaults are the settings nobody changed yet.
func Defaults() Settings {
	return Settings{Cols: 4, Rows: 5, Show: []string{"name", "length", "size", "bitrate", "container", "codec", "resolution", "fps", "colour", "sound", "subtitles"}, Times: true, Lang: "en"}
}

// Clean brings settings from outside into their limits.
func (s Settings) Clean() Settings {
	s.Cols = min(max(s.Cols, 1), MaxCols)
	s.Rows = min(max(s.Rows, 1), MaxRows, MaxCells/s.Cols)
	s.Every = min(max(s.Every, 0), maxEvery)
	show := []string{} // never null for the page
	for _, f := range Facts {
		if slices.Contains(s.Show, f) {
			show = append(show, f)
		}
	}
	s.Show = show
	if s.Save != SaveBeside && s.Save != SaveFolder {
		s.Save = ""
	}
	if s.Lang != "de" {
		s.Lang = "en"
	}
	return s
}

// SameLook: an overview made with o looks as one made with s; where it is
// saved does not show.
func (s Settings) SameLook(o Settings) bool {
	s, o = s.Clean(), o.Clean()
	if s.Every > 0 && o.Every > 0 {
		s.Rows, o.Rows = 0, 0 // as many as it needs
	}
	show, other := s.Show, o.Show
	s.Show, o.Show, s.Save, o.Save = nil, nil, "", ""
	return slices.Equal(show, other) && reflect.DeepEqual(s, o)
}

// Times are the seconds the pictures of a film of this length are taken at.
// Neither the first nor the last moment: both are often black.
func (s Settings) TimesOf(length float64) []float64 {
	if length <= 0 {
		return nil
	}
	if s.Every > 0 && float64(s.Every) < length {
		step := float64(s.Every)
		// A long film in short steps: wider apart instead of a picture nobody can open.
		if most := float64(min(MaxCells, s.Cols*MaxRows)); length/step > most {
			step = length / most
		}
		var out []float64
		for t := step; t < length-0.5 && len(out) < MaxCells; t += step {
			out = append(out, t)
		}
		if len(out) > 0 {
			return out
		}
	}
	n := s.Cols * s.Rows
	if s.Every > 0 {
		n = 1 // shorter than one step
	}
	out := make([]float64, n)
	for i := range out {
		out[i] = length * float64(i+1) / float64(n+1)
	}
	return out
}

// Step is how far two pictures are apart.
func Step(times []float64, length float64) float64 {
	if len(times) > 1 {
		return times[1] - times[0]
	}
	return math.Max(length/2, 1)
}
