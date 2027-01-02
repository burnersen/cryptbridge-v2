// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package shrink makes videos smaller with CloudForge's core (0.35, the
// user's wish): H.265 or AV1 at the quality Auto-CQ measures with VMAF, the
// sound in CloudForge's order, the same check chain. The rules and the code
// of converting are CloudForge's package kern, imported by version and never
// copied here; this package is the program's side: the settings of the page,
// the verdict for the list before a start, the live state of a running file
// and the name of the result. Fetching from a vault and saving into it are
// the server's (internal/server/shrink.go).
package shrink

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"

	"github.com/burnersen/ShrinkForge/shrinkforge/kern"
)

// Settings are what the owner sets on the page. The defaults are CloudForge's
// (Defaults); the page shows the first group always and the rest under "For
// the experienced".
type Settings struct {
	Codec       string  `json:"codec"`       // "hevc" or "av1"
	Container   string  `json:"container"`   // "mp4" or "mkv"
	VMAF        float64 `json:"vmaf"`        // quality wanted on average
	VMAFLow     float64 `json:"vmafLow"`     // and in the worst 5 % of the pictures
	MinSaving   float64 `json:"minSaving"`   // percent smaller at least, or the original stays
	MaxRes      int     `json:"maxRes"`      // short edge at most; 0: as the source
	Language    string  `json:"language"`    // main language of the sound (ISO 639-2: ger, eng ...)
	Sound       string  `json:"sound"`       // SoundBoth, SoundCopy or SoundAAC (0.38)
	BitDepth    int     `json:"bitDepth"`    // 10 or 8
	Encoder     string  `json:"encoder"`     // "auto" (the NVIDIA card when it works, H.265 and AV1) or "cpu"
	PresetHEVC  string  `json:"presetHevc"`  // x265: ultrafast ... veryslow
	PresetAV1   int     `json:"presetAv1"`   // SVT-AV1: 0 (slowest, smallest) to 13
	PresetNVENC string  `json:"presetNvenc"` // the graphics card: p1 (fastest) to p7

	// For the experienced.
	Windows   int     `json:"windows"`   // measuring windows of Auto-CQ
	WindowSec float64 `json:"windowSec"` // seconds each
	FullCheck bool    `json:"fullCheck"` // decode the whole result before it is saved
	Keyframe  int     `json:"keyframe"`  // seconds between key frames
	FilmGrain int     `json:"filmGrain"` // AV1: film grain synthesis, 0 off
	Variance  bool    `json:"variance"`  // AV1: more bits for calm, dark areas
	MaxHours  int     `json:"maxHours"`  // a file that takes longer is stopped
	Sharpen   bool    `json:"sharpen"`   // sharpen after scaling down (0.37, off: it costs much time)
	Repair    bool    `json:"repair"`    // put faults of the video right on the way (0.46, repair.go of the server)
}

// Codecs, containers and the main encoders the page offers.
const (
	CodecHEVC    = kern.CodecHEVC
	CodecAV1     = kern.CodecAV1
	ContainerMP4 = kern.ContainerMP4
	ContainerMKV = kern.ContainerMKV
	EncoderAuto  = "auto"
	EncoderCPU   = "cpu"
	// The sound (0.38, the user's wish 18.12.2026, ShrinkForge 1.2's tonArt):
	// AAC stereo first and every original track after it, copied (CloudForge's
	// way until then); every track copied as it is (what an MP4 cannot hold
	// becomes AAC); or only AAC, which every player plays.
	SoundBoth     = kern.TonBeides
	SoundCopy     = kern.TonKopieren
	SoundAAC      = kern.TonAAC
	defaultLang   = "ger"
	minWindows    = 4 // CloudForge: with 3 the estimate was up to 10 points off
	maxWindows    = 8
	maxPresetAV1  = 13
	defaultMaxHrs = 8
)

// PresetsHEVC are x265's presets, fastest first.
var PresetsHEVC = []string{"ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow"}

// PresetsNVENC are the presets of the graphics card, fastest first.
var PresetsNVENC = kern.NVENCPresets

// Resolutions are the short edges the page offers; 0 keeps the source's.
var Resolutions = []int{0, 2160, 1440, 1080, 720}

var language = regexp.MustCompile(`^[a-z]{3}$`)

// Defaults are CloudForge's settings, the ones chosen on its own server.
func Defaults() Settings {
	e := kern.Standard()
	return Settings{
		Codec:       e.Codec,
		Container:   ContainerMP4, // the user's choice for CryptCentral (MP4 plays everywhere)
		VMAF:        e.ZielVMAF,
		VMAFLow:     e.ZielVMAFPerzentil,
		MinSaving:   e.MindestErsparnisProzent,
		MaxRes:      e.MaxAufloesung,
		Language:    defaultLang,
		Sound:       e.TonArt,
		BitDepth:    e.Bittiefe,
		Encoder:     EncoderAuto,
		PresetHEVC:  e.HEVCPreset,
		PresetAV1:   e.Preset,
		PresetNVENC: e.NVENCPreset,
		Windows:     e.MessfensterAnzahl,
		WindowSec:   e.MessfensterSek,
		FullCheck:   e.Vollpruefung,
		Keyframe:    e.KeyframeSek,
		FilmGrain:   e.FilmKorn,
		Variance:    e.VarianceBoost,
		MaxHours:    e.MaxStundenProDatei,
		Sharpen:     e.Nachschaerfen > 0,
		Repair:      true,
	}
}

// UnmarshalJSON starts from the defaults: a field the JSON does not have
// (a page or saved settings of an older version) keeps its default, while
// zero stays a value of its own where it is one (preset 0 of SVT-AV1, a
// minimum saving of 0).
func (s *Settings) UnmarshalJSON(b []byte) error {
	type plain Settings // without this method
	p := plain(Defaults())
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*s = Settings(p)
	return nil
}

// Clean puts every value into its range; what is unknown becomes the
// default.
func (s Settings) Clean() Settings {
	d := Defaults()
	if s.Codec != CodecHEVC && s.Codec != CodecAV1 {
		s.Codec = d.Codec
	}
	if s.Container != ContainerMP4 && s.Container != ContainerMKV {
		s.Container = d.Container
	}
	s.VMAF = within(s.VMAF, 80, 99, d.VMAF)
	s.VMAFLow = within(s.VMAFLow, 70, 99, d.VMAFLow)
	if s.VMAFLow > s.VMAF {
		s.VMAFLow = s.VMAF
	}
	if s.MinSaving < 0 || s.MinSaving > 80 || math.IsNaN(s.MinSaving) {
		s.MinSaving = d.MinSaving
	}
	if !slices.Contains(Resolutions, s.MaxRes) {
		s.MaxRes = d.MaxRes
	}
	if !language.MatchString(s.Language) {
		s.Language = d.Language
	}
	if s.Sound != SoundBoth && s.Sound != SoundCopy && s.Sound != SoundAAC {
		s.Sound = d.Sound
	}
	if s.BitDepth != 8 && s.BitDepth != 10 {
		s.BitDepth = d.BitDepth
	}
	if s.Encoder != EncoderAuto && s.Encoder != EncoderCPU {
		s.Encoder = d.Encoder
	}
	if !slices.Contains(PresetsHEVC, s.PresetHEVC) {
		s.PresetHEVC = d.PresetHEVC
	}
	if s.PresetAV1 < 0 || s.PresetAV1 > maxPresetAV1 {
		s.PresetAV1 = d.PresetAV1
	}
	if !slices.Contains(PresetsNVENC, s.PresetNVENC) {
		s.PresetNVENC = d.PresetNVENC
	}
	if s.Windows < minWindows || s.Windows > maxWindows {
		s.Windows = d.Windows
	}
	s.WindowSec = within(s.WindowSec, 5, 20, d.WindowSec)
	if s.Keyframe < 1 || s.Keyframe > 10 {
		s.Keyframe = d.Keyframe
	}
	if s.FilmGrain < 0 || s.FilmGrain > 50 {
		s.FilmGrain = d.FilmGrain
	}
	if s.MaxHours < 1 || s.MaxHours > 48 {
		s.MaxHours = d.MaxHours
	}
	return s
}

// within keeps v when it is a number in [lo, hi], otherwise def.
func within(v, lo, hi, def float64) float64 {
	if math.IsNaN(v) || v < lo || v > hi {
		return def
	}
	return v
}

// Kern makes CloudForge's settings of these, with the programs and the work
// folder of this computer. Everything not set here stays as in CloudForge.
func (s Settings) Kern(ffmpeg, ffprobe, work string) kern.Einstellungen {
	s = s.Clean()
	e := kern.Standard()
	e.FFmpegPfad, e.FFprobePfad, e.ArbeitsOrdner = ffmpeg, ffprobe, work
	e.Codec, e.Container = s.Codec, s.Container
	e.ZielVMAF, e.ZielVMAFPerzentil = s.VMAF, s.VMAFLow
	e.MindestErsparnisProzent = s.MinSaving
	e.MaxAufloesung = s.MaxRes
	e.TonSprache = s.Language
	e.TonArt = s.Sound
	e.Bittiefe = s.BitDepth
	e.HEVCEncoder = kern.HEVCEncoderAuto
	if s.Encoder == EncoderCPU {
		e.HEVCEncoder = kern.HEVCEncoderX265
	}
	e.HEVCPreset, e.Preset, e.NVENCPreset = s.PresetHEVC, s.PresetAV1, s.PresetNVENC
	e.MessfensterAnzahl, e.MessfensterSek = s.Windows, s.WindowSec
	e.Vollpruefung = s.FullCheck
	e.KeyframeSek = s.Keyframe
	e.FilmKorn = s.FilmGrain
	e.VarianceBoost = s.Variance
	e.MaxStundenProDatei = s.MaxHours
	e.Nachschaerfen = 0
	if s.Sharpen {
		e.Nachschaerfen = kern.NachschaerfenNVENCForge // only where MaxRes scales down
	}
	// One file at a time, and the server checks the space itself.
	e.ParallelDateien, e.PlatzReserveGB = 1, 0
	kern.CodecWerteAnwenden(&e)
	return e
}
