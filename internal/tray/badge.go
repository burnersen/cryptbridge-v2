// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package tray

// The state in colour, as CryptBridge's tray icon has it: a dot at the
// bottom right of the icon, green while drives are connected, amber while
// files are on their way into a vault (do not switch the computer off),
// red when a drive or an upload has a problem; no dot when nothing runs.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"sync"

	"fyne.io/systray"
)

// The colours of the dot (CryptBridge's, its padlock had them).
var (
	dotOn      = color.NRGBA{R: 0x2e, G: 0xb8, B: 0x5c, A: 0xff} // green
	dotBusy    = color.NRGBA{R: 0xf0, G: 0xa0, B: 0x20, A: 0xff} // amber
	dotProblem = color.NRGBA{R: 0xe5, G: 0x48, B: 0x4d, A: 0xff} // red
)

// The states SetState knows (the words of app.State).
const (
	StateOff     = "off"
	StateOn      = "on"
	StateBusy    = "busy"
	StateProblem = "problem"
)

var (
	stateMu   sync.Mutex
	shown     string // state of the icon now
	iconCache = map[string][]byte{}
	running   bool // the tray is up; SetState before that does nothing
)

// SetState shows the state in the icon and the tooltip. Only a change of
// the state draws the icon anew.
func SetState(state, tooltip string) {
	stateMu.Lock()
	if !running {
		stateMu.Unlock()
		return
	}
	changed := state != shown
	shown = state
	data, ok := iconCache[state]
	if changed && !ok {
		var err error
		data, err = IconFor(icon, state)
		if err != nil {
			data = icon // the plain icon is better than none
		}
		iconCache[state] = data
	}
	stateMu.Unlock()
	if changed {
		systray.SetIcon(data)
	}
	systray.SetTooltip(tooltip)
}

func markRunning() {
	stateMu.Lock()
	running = true
	shown = StateOff
	stateMu.Unlock()
}

// IconFor gives the icon (PNG, or ICO with PNG images inside) with the
// dot of the state; "off" or an unknown state gives it as it is.
func IconFor(data []byte, state string) ([]byte, error) {
	var c color.NRGBA
	switch state {
	case StateOn:
		c = dotOn
	case StateBusy:
		c = dotBusy
	case StateProblem:
		c = dotProblem
	default:
		return data, nil
	}
	if bytes.HasPrefix(data, []byte("\x89PNG")) {
		return dottedPNG(data, c)
	}
	return dottedICO(data, c)
}

func dottedPNG(data []byte, c color.NRGBA) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, withDot(img, c)); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// dottedICO puts the dot on every image of an icon file whose images are
// PNG (Windows Vista and later read those).
func dottedICO(data []byte, c color.NRGBA) ([]byte, error) {
	if len(data) < 6 || binary.LittleEndian.Uint16(data[2:]) != 1 {
		return nil, errors.New("not an icon file")
	}
	n := int(binary.LittleEndian.Uint16(data[4:]))
	if len(data) < 6+16*n {
		return nil, errors.New("icon file too short")
	}
	images := make([][]byte, n)
	for i := 0; i < n; i++ {
		e := data[6+16*i:]
		size := int(binary.LittleEndian.Uint32(e[8:]))
		off := int(binary.LittleEndian.Uint32(e[12:]))
		if off < 0 || size < 0 || off+size > len(data) {
			return nil, errors.New("icon file damaged")
		}
		img, err := dottedPNG(data[off:off+size], c)
		if err != nil {
			return nil, err
		}
		images[i] = img
	}
	head := make([]byte, 6+16*n)
	copy(head, data[:6+16*n])
	off := len(head)
	var body bytes.Buffer
	for i, img := range images {
		e := head[6+16*i:]
		binary.LittleEndian.PutUint32(e[8:], uint32(len(img)))
		binary.LittleEndian.PutUint32(e[12:], uint32(off))
		off += len(img)
		body.Write(img)
	}
	return append(head, body.Bytes()...), nil
}

// withDot draws a round dot with a white rim at the bottom right,
// smoothed at its edge.
func withDot(src image.Image, c color.NRGBA) *image.NRGBA {
	b := src.Bounds()
	img := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(img, img.Bounds(), src, b.Min, draw.Src)
	size := float64(min(b.Dx(), b.Dy()))
	r := size * 0.21
	rim := math.Max(1, size*0.06)
	cx, cy := size-r-rim, size-r-rim
	white := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			if outer := clamp(r + rim - d + 0.5); outer > 0 {
				img.SetNRGBA(x, y, blend(img.NRGBAAt(x, y), white, outer))
			}
			if inner := clamp(r - d + 0.5); inner > 0 {
				img.SetNRGBA(x, y, blend(img.NRGBAAt(x, y), c, inner))
			}
		}
	}
	return img
}

func clamp(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// blend lays top over bottom with the share amount (0 to 1).
func blend(bottom, top color.NRGBA, amount float64) color.NRGBA {
	a := float64(bottom.A) / 255
	outA := amount + a*(1-amount)
	if outA == 0 {
		return color.NRGBA{}
	}
	mix := func(t, u uint8) uint8 {
		v := (float64(t)*amount + float64(u)*a*(1-amount)) / outA
		return uint8(math.Round(v))
	}
	return color.NRGBA{R: mix(top.R, bottom.R), G: mix(top.G, bottom.G), B: mix(top.B, bottom.B), A: uint8(math.Round(outA * 255))}
}
