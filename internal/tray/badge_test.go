// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package tray

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

//go:embed icon.ico
var testICO []byte

//go:embed icon.png
var testPNG []byte

// The dot has the colour of the state at the bottom right, the rest of
// the icon stays; "off" leaves the icon as it is.
func TestIconForPNG(t *testing.T) {
	for state, want := range map[string]struct{ r, g, b uint8 }{StateOn: {0x2e, 0xb8, 0x5c}, StateBusy: {0xf0, 0xa0, 0x20}, StateProblem: {0xe5, 0x48, 0x4d}} {
		out, err := IconFor(testPNG, state)
		if err != nil {
			t.Fatal(state, err)
		}
		img, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(state, err)
		}
		size := img.Bounds().Dx()
		r := float64(size) * 0.21
		rim := float64(size) * 0.06
		c := int(float64(size) - r - rim)
		got := img.At(c, c)
		cr, cg, cb, _ := got.RGBA()
		if uint8(cr>>8) != want.r || uint8(cg>>8) != want.g || uint8(cb>>8) != want.b {
			t.Errorf("%s: centre of the dot is %v", state, got)
		}
		orig, _ := png.Decode(bytes.NewReader(testPNG))
		if img.At(2, 2) != orig.At(2, 2) {
			t.Errorf("%s: the top left changed", state)
		}
	}
	if out, _ := IconFor(testPNG, StateOff); !bytes.Equal(out, testPNG) {
		t.Error("off must leave the icon as it is")
	}
}

// Every image of the icon file gets the dot, and the file stays readable.
func TestIconForICO(t *testing.T) {
	out, err := IconFor(testICO, StateBusy)
	if err != nil {
		t.Fatal(err)
	}
	n := int(binary.LittleEndian.Uint16(out[4:]))
	if n != int(binary.LittleEndian.Uint16(testICO[4:])) {
		t.Fatalf("%d images", n)
	}
	for i := 0; i < n; i++ {
		e := out[6+16*i:]
		size := int(binary.LittleEndian.Uint32(e[8:]))
		off := int(binary.LittleEndian.Uint32(e[12:]))
		img, err := png.Decode(bytes.NewReader(out[off : off+size]))
		if err != nil {
			t.Fatalf("image %d: %v", i, err)
		}
		w := int(e[0])
		if w == 0 {
			w = 256
		}
		if img.Bounds().Dx() != w {
			t.Errorf("image %d: %d wide, the entry says %d", i, img.Bounds().Dx(), w)
		}
	}
	if os.Getenv("TRAY_PREVIEW") != "" {
		for _, s := range []string{StateOn, StateBusy, StateProblem} {
			b, _ := IconFor(testPNG, s)
			_ = os.WriteFile(filepath.Join(os.Getenv("TRAY_PREVIEW"), s+".png"), b, 0o644) // a look by eye only
		}
	}
}

func TestIconForDamaged(t *testing.T) {
	if _, err := IconFor([]byte{0, 0, 1, 0, 9, 0}, StateOn); err == nil {
		t.Error("a short icon file must fail")
	}
}
