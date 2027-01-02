// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package shrink

import (
	"fmt"
	"math"
	"sync"

	"github.com/burnersen/ShrinkForge/shrinkforge/kern"

	"github.com/burnersen/CryptCentral/internal/repair"
)

// The steps of a file, as the page names them. CloudForge's core tells
// measure, probe, convert and check; the server tells the rest.
const (
	StepFFmpeg  = "ffmpeg"  // FFmpeg (with ffprobe) is downloaded
	StepWait    = "wait"    // another conversion runs
	StepFetch   = "fetch"   // the video comes from the vault into the work folder
	StepRepair  = "repair"  // it has a fault that would go into the result (package repair)
	StepMeasure = "measure" // Auto-CQ measures the quality
	StepProbe   = "probe"   // a size probe decides whether it pays
	StepConvert = "convert"
	StepCheck   = "check"
	StepSave    = "save"   // the result goes into the vault
	StepDelete  = "delete" // the original goes, as asked
)

// Try is one measurement of Auto-CQ: this CRF gives this quality.
type Try struct {
	CRF  int     `json:"crf"`
	VMAF float64 `json:"vmaf"`
	Mean float64 `json:"mean"`
}

// Outcome is what became of one file of a job.
type Outcome struct {
	Name      string  `json:"name"`
	Result    string  `json:"result,omitempty"` // the name of the result in the vault
	Converted bool    `json:"converted"`
	Reason    string  `json:"reason,omitempty"` // why it stayed (Stays...)
	Saving    float64 `json:"saving,omitempty"` // percent: measured, or predicted when it stayed
	Before    int64   `json:"before"`
	After     int64   `json:"after,omitempty"`
	CRF       int     `json:"crf,omitempty"`
	VMAF      float64 `json:"vmaf,omitempty"`
	Seconds   float64 `json:"seconds"`
	Error     string  `json:"error,omitempty"`
	Deleted   bool    `json:"deleted,omitempty"` // the original went, as asked
	// Faults of the original (package repair): put right in the result, or,
	// when the original stays, still there.
	Faults []repair.Fault `json:"faults,omitempty"`
	Marked string         `json:"marked,omitempty"` // measured, not worth it: the original's path with CloudForge's mark
}

// Live is the state of a running job for the page: the file now, its
// step, and what became of the files before.
type Live struct {
	File    int    `json:"file"` // 1 for the first
	Files   int    `json:"files"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`              // of the source
	Encoder string `json:"encoder,omitempty"` // x265, nvenc, svt-av1
	Preset  string `json:"preset,omitempty"`
	// CardDecode: the graphics card decodes the source of this file (it
	// falls back to the processor by itself when that fails).
	CardDecode bool `json:"cardDecode,omitempty"`
	// Hardest: Auto-CQ measured at the hardest scenes of the file
	// (CloudForge 0.30, kern.AutoCQErgebnis.Gezielt).
	Hardest   bool      `json:"hardest,omitempty"`
	Step      string    `json:"step"`
	Share     float64   `json:"share"` // of the step, 0 to 1; -1 not known
	Speed     float64   `json:"speed,omitempty"`
	Left      float64   `json:"left,omitempty"` // seconds the step still takes
	Fps       float64   `json:"fps,omitempty"`
	Written   int64     `json:"written,omitempty"` // bytes of the result so far
	Tries     []Try     `json:"tries,omitempty"`
	Measuring int       `json:"measuring,omitempty"` // the CRF Auto-CQ measures now
	CRF       int       `json:"crf,omitempty"`       // chosen by Auto-CQ
	VMAF      float64   `json:"vmaf,omitempty"`
	VMAFMean  float64   `json:"vmafMean,omitempty"`
	Expect    int64     `json:"expect,omitempty"`    // expected size of the result
	Predicted float64   `json:"predicted,omitempty"` // percent smaller, from the size probe
	Done      []Outcome `json:"done,omitempty"`
}

// Reporter gets what CloudForge's core says and keeps it as Live; publish
// gets a copy after every change. Lines of text (German, CloudForge's) go
// to logf only. It is a kern.Wertemelder.
type Reporter struct {
	mu      sync.Mutex
	live    Live
	publish func(Live)
	logf    func(line string)
}

// NewReporter: publish and logf may be nil.
func NewReporter(files int, publish func(Live), logf func(string)) *Reporter {
	return &Reporter{live: Live{Files: files, Share: -1}, publish: publish, logf: logf}
}

var _ kern.Wertemelder = (*Reporter)(nil)

// change runs fn under the lock and publishes a copy.
func (r *Reporter) change(fn func(l *Live)) {
	r.mu.Lock()
	fn(&r.live)
	out := r.copyLocked()
	r.mu.Unlock()
	if r.publish != nil {
		r.publish(out)
	}
}

func (r *Reporter) copyLocked() Live {
	out := r.live
	out.Tries = append([]Try(nil), r.live.Tries...)
	out.Done = append([]Outcome(nil), r.live.Done...)
	return out
}

// Live is the state now.
func (r *Reporter) Live() Live {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.copyLocked()
}

func (r *Reporter) log(line string) {
	if r.logf != nil {
		r.logf(line)
	}
}

// StartFile begins the next file: number counts from 1.
func (r *Reporter) StartFile(number int, name string, size int64) {
	r.change(func(l *Live) {
		*l = Live{File: number, Files: l.Files, Name: name, Size: size, Encoder: l.Encoder, Preset: l.Preset, Share: -1, Done: l.Done}
	})
}

// SetEncoder names the encoder of the job and its preset (Converter.Encoder).
func (r *Reporter) SetEncoder(name, preset string) {
	r.change(func(l *Live) { l.Encoder, l.Preset = name, preset })
}

// SetCardDecode says whether the card decodes the file now.
func (r *Reporter) SetCardDecode(on bool) {
	r.change(func(l *Live) { l.CardDecode = on })
}

// SetStep is a step of the server's (StepFetch, StepSave ...).
func (r *Reporter) SetStep(step string, share float64) {
	r.change(func(l *Live) {
		if l.Step != step {
			l.Speed, l.Left, l.Fps = 0, 0, 0
		}
		l.Step, l.Share = step, finite(share)
	})
}

// Finish adds the outcome of the file now.
func (r *Reporter) Finish(o Outcome) {
	o.Saving, o.VMAF, o.Seconds = finite(o.Saving), finite(o.VMAF), finite(o.Seconds)
	r.change(func(l *Live) { l.Done = append(l.Done, o) })
}

// finite keeps a number the page can get: JSON has no NaN or infinity,
// and one of them would break the whole list of jobs.
func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// Schritt: CloudForge's step; the probe shares the number of measuring.
func (r *Reporter) Schritt(nummer, gesamt int, name string) {
	step := StepMeasure
	switch {
	case name == kern.NameGroesse:
		step = StepProbe
	case nummer == kern.SchrittWandeln:
		step = StepConvert
	case nummer == kern.SchrittPruefen:
		step = StepCheck
	}
	r.log(fmt.Sprintf("%d/%d %s", nummer, gesamt, name))
	r.change(func(l *Live) {
		l.Step, l.Share, l.Speed, l.Left, l.Fps, l.Written, l.Measuring = step, -1, 0, 0, 0, 0, 0
	})
}

// SchrittFertig only goes to the log.
func (r *Reporter) SchrittFertig(ergebnis string) { r.log("  " + ergebnis) }

// Zeile only goes to the log.
func (r *Reporter) Zeile(format string, werte ...any) { r.log(fmt.Sprintf(format, werte...)) }

// Stand is the progress of the step now.
func (r *Reporter) Stand(s kern.Stand) {
	r.change(func(l *Live) {
		l.Share, l.Speed, l.Left = finite(s.Anteil), finite(s.Tempo), finite(s.Rest.Seconds())
		l.Fps, l.Written = finite(s.BilderProSek), s.Bytes
	})
}

// Messung is one CRF Auto-CQ tried; a VMAF below 0 says it measures it now.
func (r *Reporter) Messung(crf int, vmaf, mittel float64) {
	r.change(func(l *Live) {
		if vmaf < 0 {
			l.Measuring = crf
			return
		}
		l.Measuring = 0
		l.Tries = append(l.Tries, Try{CRF: crf, VMAF: finite(vmaf), Mean: finite(mittel)})
	})
}

// Gewaehlt is the CRF the file is converted with.
func (r *Reporter) Gewaehlt(a kern.AutoCQErgebnis) {
	r.change(func(l *Live) {
		l.CRF, l.VMAF, l.VMAFMean = a.CRF, finite(a.ErwarteterWert()), finite(a.ErwarteterMittelwert())
		l.Hardest = a.Gezielt
		if finite(a.AnteilQuelle) > 0 {
			l.Expect = int64(a.AnteilQuelle * float64(l.Size))
		}
	})
}

// Vorhergesagt is the saving the size probe expects.
func (r *Reporter) Vorhergesagt(prozent float64) {
	r.change(func(l *Live) { l.Predicted = finite(prozent) })
}
