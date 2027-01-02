// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package shrink

import (
	"encoding/json"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/burnersen/ShrinkForge/shrinkforge/kern"
)

// The reporter turns what CloudForge's core says into the page's live
// state, and every change reaches the page as a copy of its own.
func TestReporter(t *testing.T) {
	var mu sync.Mutex
	var seen []Live
	var lines []string
	r := NewReporter(2, func(l Live) { mu.Lock(); seen = append(seen, l); mu.Unlock() }, func(s string) { lines = append(lines, s) })
	r.SetEncoder(EncoderX265, "superfast")
	r.StartFile(1, "a.mkv", 1000)
	r.SetCardDecode(true)
	if l := r.Live(); !l.CardDecode {
		t.Fatalf("card decode: %+v", l)
	}
	r.Gewaehlt(kern.AutoCQErgebnis{CRF: 24, Gezielt: true})
	if l := r.Live(); !l.Hardest || l.CRF != 24 {
		t.Fatalf("measured at the hardest scenes: %+v", l)
	}
	r.StartFile(1, "a.mkv", 1000) // a new file starts without both
	if l := r.Live(); l.Hardest || l.CardDecode {
		t.Fatalf("not reset: %+v", l)
	}
	r.SetCardDecode(true)
	r.SetStep(StepFetch, 0.5)
	r.Stand(kern.Stand{Anteil: 0.25, Tempo: 3})
	r.Schritt(kern.SchrittMessen, kern.SchritteGesamt, kern.NameMessen)
	if l := r.Live(); l.Step != StepMeasure || l.Share != -1 || l.Speed != 0 || l.Encoder != EncoderX265 || l.Preset != "superfast" {
		t.Fatalf("measuring: %+v", l)
	}
	r.Messung(24, -1, -1)
	if l := r.Live(); l.Measuring != 24 || len(l.Tries) != 0 {
		t.Fatalf("measuring: %+v", l)
	}
	r.Messung(24, 93.5, 96.1)
	r.Messung(26, -1, -1)
	r.Messung(26, 91.0, 94.8)
	if l := r.Live(); l.Measuring != 0 {
		t.Fatalf("measured: %+v", l)
	}
	r.Gewaehlt(kern.AutoCQErgebnis{CRF: 25, AnteilQuelle: 0.4})
	r.Schritt(kern.SchrittMessen, kern.SchritteGesamt, kern.NameGroesse)
	r.Vorhergesagt(58.5)
	if l := r.Live(); l.Step != StepProbe || l.CRF != 25 || l.Expect != 400 || l.Predicted != 58.5 || len(l.Tries) != 2 || l.Tries[1].CRF != 26 {
		t.Fatalf("after Auto-CQ: %+v", l)
	}
	r.Schritt(kern.SchrittWandeln, kern.SchritteGesamt, kern.NameWandeln)
	r.Stand(kern.Stand{Anteil: 0.5, Tempo: 2.5, Rest: 90 * time.Second, BilderProSek: 60, Bytes: 200})
	if l := r.Live(); l.Step != StepConvert || l.Share != 0.5 || l.Left != 90 || l.Fps != 60 || l.Written != 200 || l.Speed != 2.5 {
		t.Fatalf("converting: %+v", l)
	}
	r.Schritt(kern.SchrittPruefen, kern.SchritteGesamt, kern.NamePruefen)
	if l := r.Live(); l.Step != StepCheck || l.Written != 0 {
		t.Fatalf("checking: %+v", l)
	}
	r.Finish(Outcome{Name: "a.mkv", Converted: true, Saving: 60})
	r.StartFile(2, "b.mkv", 2000)
	l := r.Live()
	if l.File != 2 || l.Files != 2 || l.Name != "b.mkv" || l.Size != 2000 || l.CRF != 0 || len(l.Tries) != 0 ||
		l.Encoder != EncoderX265 || len(l.Done) != 1 || !l.Done[0].Converted || l.CardDecode {
		t.Fatalf("second file: %+v", l)
	}
	r.SchrittFertig("alles in Ordnung")
	r.Zeile("  Wird MKV statt MP4 - Grund: %s.", "Schriften")
	if got := strings.Join(lines, "|"); !strings.Contains(got, "2/5 Qualitaet messen") || !strings.Contains(got, "Grund: Schriften.") {
		t.Fatalf("log: %s", got)
	}

	// Copies: what the page got before does not change afterwards.
	mu.Lock()
	first := seen[len(seen)-1]
	mu.Unlock()
	r.Finish(Outcome{Name: "b.mkv"})
	if len(first.Done) != 1 {
		t.Fatalf("a copy changed: %+v", first.Done)
	}
	l.Done[0].Name = "changed"
	if r.Live().Done[0].Name != "a.mkv" {
		t.Fatal("the live state shares its list")
	}
}

// Without publish and log it still keeps the state.
func TestReporterAlone(t *testing.T) {
	r := NewReporter(1, nil, nil)
	r.Zeile("x %d", 1)
	r.Messung(20, 95, 97)
	if l := r.Live(); len(l.Tries) != 1 || l.Files != 1 || l.Share != -1 {
		t.Fatalf("%+v", l)
	}
}

// What the page gets is always valid JSON: a NaN or an infinity from a
// measurement becomes 0.
func TestReporterKeepsJSONValid(t *testing.T) {
	r := NewReporter(1, nil, nil)
	nan, inf := math.NaN(), math.Inf(1)
	r.StartFile(1, "a.mkv", 100)
	r.SetStep(StepFetch, nan)
	r.Stand(kern.Stand{Anteil: nan, Tempo: inf, BilderProSek: nan})
	r.Messung(24, nan, inf)
	r.Gewaehlt(kern.AutoCQErgebnis{CRF: 24, AnteilQuelle: nan})
	r.Vorhergesagt(inf)
	r.Finish(Outcome{Name: "a.mkv", Saving: nan, VMAF: inf, Seconds: nan})
	if _, err := json.Marshal(r.Live()); err != nil {
		t.Fatal(err)
	}
}
