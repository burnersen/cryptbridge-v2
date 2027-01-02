// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package shrink

import (
	"context"
	"errors"
	"path"
	"strconv"
	"strings"

	"github.com/burnersen/ShrinkForge/shrinkforge/kern"

	"github.com/burnersen/CryptCentral/internal/cleanname"
)

// Tools are FFmpeg and ffprobe of this computer.
type Tools struct {
	FFmpeg  string
	FFprobe string
}

// Converter converts the videos of one job, one after another, with
// CloudForge's core: measure (Auto-CQ with VMAF), probe the size, convert,
// check. The original is never touched here.
type Converter struct {
	s Settings
	e kern.Einstellungen
}

// NewConverter prepares a job: CloudForge's settings of s, and the encoder,
// once, as CloudForge does at every run: the NVIDIA card when "auto" finds
// one that works (H.265, and AV1 from RTX 40 on), with what it can do and
// its own quality scale (kern.GrafikkarteWaehlen, 0.36). work is the folder
// for its measuring.
func NewConverter(s Settings, t Tools, work string) *Converter {
	s = s.Clean()
	e := s.Kern(t.FFmpeg, t.FFprobe, work)
	kern.GrafikkarteWaehlen(&e)
	return &Converter{s: s, e: e}
}

// Probe is the ffprobe of the job.
func (c *Converter) Probe() string { return c.e.FFprobePfad }

// Settings are the settings of the job.
func (c *Converter) Settings() Settings { return c.s }

// Encoders as the page names them.
const (
	EncoderX265  = "x265"
	EncoderNVENC = "nvenc"
	EncoderSVT   = "svt-av1"
)

// Encoder names the encoder of the job and its preset, for the page.
func (c *Converter) Encoder() (name, preset string) {
	switch {
	case kern.AufKarte(c.e):
		return EncoderNVENC, kern.EncoderPreset(c.e)
	case c.e.Codec == kern.CodecAV1:
		return EncoderSVT, strconv.Itoa(c.e.Preset)
	}
	return EncoderX265, c.e.HEVCPreset
}

// Look reads the headers of the video name at src (a file, or an address
// that serves it) with ffprobe and judges it as Judge does. A video
// ffprobe cannot read stays (StaysUnread), as in CloudForge; the error is
// for the log.
func Look(ffprobe, src, name string, s Settings, a Ask) (Verdict, error) {
	info, err := kern.KopfdatenLesen(ffprobe, src)
	if err != nil {
		return Verdict{Reason: StaysUnread}, err
	}
	return Judge(info, name, s, a), nil
}

// Look is Look with the settings and the ffprobe of the job.
func (c *Converter) Look(src, name string, a Ask) (Verdict, error) {
	return Look(c.e.FFprobePfad, src, name, c.s, a)
}

// Extra is a file that goes beside an MP4 result: a picture subtitle,
// which MP4 cannot hold.
type Extra struct {
	File string // in the work folder
	Name string // its name beside the result
}

// Result is what became of one video.
type Result struct {
	Outcome         // Converted, Reason, Saving, Before, After, CRF, VMAF
	File    string  // the result in the work folder; "" when the original stays
	Target  string  // the name of the result, in the folder of the original
	Extras  []Extra // named after Target; rename them with ExtraName when it is saved under another name
	// Marked is the name the original gets after a measurement that did not
	// pay (StaysPays): its clean name with CloudForge's mark, so the next
	// look knows it at once (cleanname.Measured). "" when the name stays.
	Marked string
}

// Failure says in which part converting failed. Code is for the page
// (measure, probe, convert, check, frames, extras, read, other); what
// CloudForge said is in Err, for the log.
type Failure struct {
	Code string
	Err  error
}

func (f *Failure) Error() string { return "converting failed (" + f.Code + "): " + f.Err.Error() }
func (f *Failure) Unwrap() error { return f.Err }

// failures: the parts CloudForge's core names, by the start of its words.
var failures = []struct{ prefix, code string }{
	{"Qualitaetsmessung", "measure"},
	{"Groessenprobe", "probe"},
	{"Umwandeln fehlgeschlagen", "convert"},
	{"Pruefung nicht bestanden", "check"},
	{"beim Umwandeln fehlten Bilder", "frames"},
}

// failureOf makes a Failure of an error of the core.
func failureOf(err error) *Failure {
	var f *kern.Fehlschlag
	if errors.As(err, &f) {
		for _, x := range failures {
			if strings.HasPrefix(f.Teil, x.prefix) {
				return &Failure{Code: x.code, Err: err}
			}
		}
	}
	return &Failure{Code: "other", Err: err}
}

// Convert converts the fetched copy local of the video name in the work
// folder work (its own, emptied by the caller). The result is checked as
// CloudForge checks it; where it would not pay (less than the minimum
// saving), the original stays, nothing new is made, and Marked is the name
// the original gets. a.Taken is not asked here.
func (c *Converter) Convert(ctx context.Context, local, name, work string, r *Reporter, a Ask) (Result, error) {
	info, err := kern.KopfdatenLesen(c.e.FFprobePfad, local)
	if err != nil {
		return Result{}, &Failure{Code: "read", Err: err}
	}
	info.Pfad = name // CloudForge reads its mark (.cf) from the name
	out := Result{Outcome: Outcome{Name: name, Before: info.GroesseBytes}}
	ce := c.e
	ce.PruefzeichenUebergehen = a.Force
	if a.Source.Cycle > 0 {
		info.Dopplung = kern.Dopplung{Takt: a.Source.Cycle, FPS: a.Source.Rate}
	}
	k := kern.InhaltPruefen(info, ce)
	if a.Must {
		k = kern.KandidatErzwingen(info)
	}
	if !k.Lohnt() {
		out.Reason = reasonOf(k.Grund)
		return out, nil
	}
	e := kern.Vorbereiten(k, ce, local, r)
	r.SetCardDecode(kern.KarteEntpacken(e, info))
	res, err := kern.Verarbeiten(ctx, kern.Auftrag{
		Quelle: local, Arbeitsplatz: work, Kandidat: k, Einstellungen: e, Melder: r,
		OhneUmpacken:    true, // making an MP4 is a job of its own ("MP4 in one click")
		QuelleRepariert: a.Source.Repaired,
	})
	if err != nil {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return Result{}, failureOf(err)
	}
	if res.Ausgang != kern.Umgewandelt {
		out.Reason, out.Saving = StaysOther, res.Ersparnis
		switch res.Bleibt {
		case kern.BleibtLohntNicht:
			out.Reason = StaysPays
			facts := cleanname.Facts{Codec: info.VideoCodec, Breite: info.Breite, Hoehe: info.Hoehe, HDRBekannt: true, HDR: hdr(info)}
			if marked := cleanname.Measured(name, facts, a.Rules); marked != name {
				out.Marked = marked
			}
		case kern.BleibtBilderFehlen:
			out.Reason = StaysFrames
		case kern.BleibtSchon:
			out.Reason = reasonOf(k.Grund)
		}
		return out, nil
	}

	// The name tells what is inside: the size as converted.
	w, h := scaled(info.Breite, info.Hoehe, c.s.MaxRes)
	if made, err := kern.KopfdatenLesen(c.e.FFprobePfad, res.Datei); err == nil && made.Breite > 0 {
		w, h = made.Breite, made.Hoehe
	}
	container := ContainerMKV
	if kern.IstMP4(res.Endung) {
		container = ContainerMP4
	}
	out.Target = ResultName(name, info, e.Codec, container, w, h, a.Rules)
	out.File, out.Converted, out.After = res.Datei, true, res.Bytes
	out.Saving = kern.ProzentKleiner(info.GroesseBytes, res.Bytes)
	out.CRF, out.VMAF = res.AutoCQ.CRF, res.AutoCQ.ErwarteterWert()
	if container == ContainerMP4 {
		extras, err := kern.BeilagenSchreiben(ctx, local, work, info, e)
		if err != nil {
			if ctx.Err() != nil {
				return Result{}, ctx.Err()
			}
			return Result{}, &Failure{Code: "extras", Err: err}
		}
		for _, x := range extras {
			out.Extras = append(out.Extras, Extra{File: x.Lokal, Name: ExtraName(out.Target, x.Zusatz)})
		}
	}
	return out, nil
}

// ExtraName is the name of a file beside the result named result:
// film.1080p.h265.mp4 with ".ger.forced.sup" gives
// film.1080p.h265.ger.forced.sup.
func ExtraName(result, suffix string) string {
	return strings.TrimSuffix(result, path.Ext(result)) + suffix
}

// extraSuffix is what ExtraName added to result.
func extraSuffix(extra, result string) string {
	return strings.TrimPrefix(extra, strings.TrimSuffix(result, path.Ext(result)))
}

// Renamed gives the extras the name of the result as it was saved
// (UploadKeep finds a free name when the name is taken).
func (r *Result) Renamed(saved string) {
	for i, x := range r.Extras {
		r.Extras[i].Name = ExtraName(saved, extraSuffix(x.Name, r.Target))
	}
	r.Target = saved
}
