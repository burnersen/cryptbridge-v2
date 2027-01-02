// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package shrink

import (
	"encoding/json"
	"math"
	"slices"
	"testing"

	"github.com/burnersen/ShrinkForge/shrinkforge/kern"
)

// The defaults are CloudForge's, with the user's choices for
// CryptCentral: MP4, German as the main language, the graphics card
// where there is one.
func TestDefaults(t *testing.T) {
	d, e := Defaults(), kern.Standard()
	if d.Codec != CodecHEVC || d.Container != ContainerMP4 || d.Language != "ger" || d.Encoder != EncoderAuto {
		t.Fatalf("choices: %+v", d)
	}
	if d.VMAF != 95 || d.VMAFLow != 92 || d.MinSaving != 7 || d.MaxRes != 0 || d.BitDepth != 10 {
		t.Fatalf("CloudForge's targets changed: %+v (tell the user before raising the version)", d)
	}
	if d.PresetHEVC != e.HEVCPreset || d.PresetAV1 != e.Preset || d.Windows != e.MessfensterAnzahl ||
		d.WindowSec != e.MessfensterSek || d.FullCheck != e.Vollpruefung || d.Keyframe != e.KeyframeSek ||
		d.FilmGrain != e.FilmKorn || d.Variance != e.VarianceBoost || d.MaxHours != e.MaxStundenProDatei {
		t.Fatalf("not CloudForge's: %+v", d)
	}
	if d.Clean() != d {
		t.Fatalf("the defaults are not clean: %+v", d.Clean())
	}
}

// Whatever a page sends, Clean puts it into its range; what is unknown
// becomes the default, and a page of an older version sends fewer fields.
func TestClean(t *testing.T) {
	d := Defaults()
	bad := Settings{Codec: "h264", Container: "avi", VMAF: 120, VMAFLow: math.NaN(), MinSaving: -3, MaxRes: 900,
		Language: "deutsch", BitDepth: 12, Encoder: "gpu", PresetHEVC: "placebo", PresetAV1: 14, PresetNVENC: "p9",
		Windows: 3, WindowSec: 60, Keyframe: 0, FilmGrain: 51, MaxHours: 49}
	if got := bad.Clean(); got != (Settings{
		Codec: d.Codec, Container: d.Container, VMAF: d.VMAF, VMAFLow: d.VMAFLow, MinSaving: d.MinSaving,
		MaxRes: d.MaxRes, Language: d.Language, Sound: d.Sound, BitDepth: d.BitDepth, Encoder: d.Encoder,
		PresetHEVC: d.PresetHEVC, PresetAV1: d.PresetAV1, PresetNVENC: d.PresetNVENC, Windows: d.Windows, WindowSec: d.WindowSec,
		Keyframe: d.Keyframe, FilmGrain: d.FilmGrain, MaxHours: d.MaxHours,
	}) {
		t.Fatalf("got %+v", got)
	}
	if got := (Settings{}).Clean(); got.Codec != d.Codec || got.VMAF != d.VMAF || got.Windows != d.Windows {
		t.Fatalf("empty: %+v", got)
	}
	var old Settings
	if err := json.Unmarshal([]byte(`{"codec":"av1","vmaf":93}`), &old); err != nil {
		t.Fatal(err)
	}
	want := d
	want.Codec, want.VMAF = CodecAV1, 93
	if old != want || old.Clean() != want {
		t.Fatalf("older page: %+v", old)
	}
	var zero Settings
	if err := json.Unmarshal([]byte(`{"presetAv1":0,"minSaving":0,"fullCheck":false}`), &zero); err != nil {
		t.Fatal(err)
	}
	if zero.PresetAV1 != 0 || zero.MinSaving != 0 || zero.Clean().PresetAV1 != 0 || zero.Codec != d.Codec {
		t.Fatalf("zero is a value: %+v", zero)
	}
	good := Settings{Codec: CodecAV1, Container: ContainerMKV, VMAF: 96, VMAFLow: 97, MinSaving: 0, MaxRes: 1080,
		Language: "eng", Sound: SoundAAC, BitDepth: 8, Encoder: EncoderCPU, PresetHEVC: "slow", PresetAV1: 0, PresetNVENC: "p7",
		Windows: 8, WindowSec: 5, FullCheck: true, Keyframe: 10, FilmGrain: 0, Variance: true, MaxHours: 48}
	want = good
	want.VMAFLow = 96 // never above the average
	if got := good.Clean(); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// Kern hands every choice to CloudForge's core and leaves the rest as
// CloudForge has it.
func TestKern(t *testing.T) {
	s := Settings{Codec: CodecHEVC, Container: ContainerMKV, VMAF: 96, VMAFLow: 93, MinSaving: 10, MaxRes: 1080,
		Language: "eng", BitDepth: 8, Encoder: EncoderCPU, PresetHEVC: "slow", PresetAV1: 4, PresetNVENC: "p3",
		Windows: 6, WindowSec: 8, FullCheck: true, Keyframe: 4, FilmGrain: 8, Variance: true, MaxHours: 12}
	e := s.Kern("/x/ffmpeg", "/x/ffprobe", "/work")
	if e.FFmpegPfad != "/x/ffmpeg" || e.FFprobePfad != "/x/ffprobe" || e.ArbeitsOrdner != "/work" {
		t.Fatalf("programs: %+v", e)
	}
	if e.Codec != kern.CodecHEVC || e.Container != kern.ContainerMKV || e.ZielVMAF != 96 || e.ZielVMAFPerzentil != 93 ||
		e.MindestErsparnisProzent != 10 || e.MaxAufloesung != 1080 || e.TonSprache != "eng" || e.Bittiefe != 8 ||
		e.HEVCEncoder != kern.HEVCEncoderX265 || e.HEVCPreset != "slow" || e.Preset != 4 ||
		e.MessfensterAnzahl != 6 || e.MessfensterSek != 8 || !e.Vollpruefung || e.KeyframeSek != 4 ||
		e.FilmKorn != 8 || !e.VarianceBoost || e.MaxStundenProDatei != 12 || e.NVENCPreset != "p3" {
		t.Fatalf("not handed on: %+v", e)
	}
	if e.ParallelDateien != 1 || e.PlatzReserveGB != 0 {
		t.Fatalf("one file at a time, the server checks the space: %+v", e)
	}
	std := kern.Standard()
	if e.AnkerNiedrig == 0 || e.CRFMin == 0 || e.WechselZielVMAF != std.WechselZielVMAF {
		t.Fatalf("CloudForge's values for H.265 missing: %+v", e)
	}
	s.Encoder = EncoderAuto
	if e := s.Kern("", "", ""); e.HEVCEncoder != kern.HEVCEncoderAuto {
		t.Fatalf("auto: %q", e.HEVCEncoder)
	}
	s.Codec = CodecAV1
	if e := s.Kern("", "", ""); e.Codec != kern.CodecAV1 || e.Preset != 4 {
		t.Fatalf("AV1: %+v", e)
	}
}

// The graphics card's preset (0.36): CloudForge's p5 by default, and a
// saved setting of 0.35 (without it) gets it.
func TestPresetNVENC(t *testing.T) {
	if d := Defaults(); d.PresetNVENC != "p5" || !slices.Contains(PresetsNVENC, d.PresetNVENC) {
		t.Fatalf("default %q", d.PresetNVENC)
	}
	var old Settings
	if err := json.Unmarshal([]byte(`{"codec":"hevc","presetHevc":"slow"}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.PresetNVENC != "p5" || old.Clean().PresetNVENC != "p5" {
		t.Fatalf("settings of 0.35: %q", old.PresetNVENC)
	}
}

// Sharpening (0.37, the user's wish 18.12.2026): off by default, NVENCForge's
// strength when on, and settings of 0.36 keep it off.
func TestSharpen(t *testing.T) {
	if Defaults().Sharpen {
		t.Fatal("sharpening must be off by default")
	}
	var old Settings
	if err := json.Unmarshal([]byte(`{"codec":"hevc","maxRes":1080}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.Sharpen || old.Kern("ffmpeg", "ffprobe", "work").Nachschaerfen != 0 {
		t.Fatalf("settings of 0.36 sharpen: %+v", old)
	}
	on := Defaults()
	on.Sharpen = true
	if e := on.Kern("ffmpeg", "ffprobe", "work"); e.Nachschaerfen != kern.NachschaerfenNVENCForge {
		t.Fatalf("sharpening on: %v", e.Nachschaerfen)
	}
	if !Defaults().Kern("ffmpeg", "ffprobe", "work").MessfensterGezielt {
		t.Fatal("the windows lie on the hardest scenes, as in CloudForge")
	}
}

// The sound (0.38, ShrinkForge 1.2's tonArt): CloudForge's way by default,
// settings of 0.37 keep it, the other two reach the core, nonsense does not.
func TestSound(t *testing.T) {
	if Defaults().Sound != SoundBoth {
		t.Fatalf("default sound %q", Defaults().Sound)
	}
	var old Settings
	if err := json.Unmarshal([]byte(`{"codec":"hevc"}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.Kern("ffmpeg", "ffprobe", "work").TonArt != kern.TonBeides {
		t.Fatalf("settings of 0.37: %q", old.Sound)
	}
	for _, want := range []string{SoundCopy, SoundAAC} {
		s := Defaults()
		s.Sound = want
		if got := s.Kern("ffmpeg", "ffprobe", "work").TonArt; got != want {
			t.Fatalf("sound %q reached the core as %q", want, got)
		}
	}
	bad := Defaults()
	bad.Sound = "dolby"
	if bad.Clean().Sound != SoundBoth {
		t.Fatalf("unknown sound kept: %q", bad.Clean().Sound)
	}
}
