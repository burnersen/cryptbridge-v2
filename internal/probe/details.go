// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package probe

import (
	"encoding/binary"
	"math"
	"strconv"
	"time"
)

// The details of a track that MP4 and Matroska both keep in the same
// form: the configuration records of the codecs (avcC, hvcC, av1C, vpcC),
// Dolby Vision's (dvcC), the colours as numbers of ITU-T H.273 and the
// first bytes of AAC (AudioSpecificConfig). Every reader takes what it is
// given and leaves a field empty when the bytes are too few.

// avcConfig reads an AVCDecoderConfigurationRecord (H.264).
func avcConfig(b []byte, s *Stream) {
	if len(b) < 4 || b[0] != 1 {
		return
	}
	profile, compat, level := b[1], b[2], b[3]
	s.Profile = map[byte]string{66: "Baseline", 77: "Main", 88: "Extended", 100: "High", 110: "High 10",
		122: "High 4:2:2", 244: "High 4:4:4"}[profile]
	if profile == 66 && compat&0x40 != 0 {
		s.Profile = "Constrained Baseline"
	}
	if s.Profile == "" {
		s.Profile = strconv.Itoa(int(profile))
	}
	if level == 9 || (level == 11 && compat&0x10 != 0 && profile <= 88) {
		s.Level = "1b"
	} else if level > 0 {
		s.Level = trimLevel(float64(level) / 10)
	}
	s.Chroma, s.BitDepth = "4:2:0", 8
	if profile == 110 {
		s.BitDepth = 10
	}
	// After the SPS and PPS lists, profiles from High on may add chroma and bit depth.
	i := 6
	if len(b) < i {
		return
	}
	for n := int(b[5] & 0x1F); n > 0; n-- {
		if i+2 > len(b) {
			return
		}
		i += 2 + int(binary.BigEndian.Uint16(b[i:]))
	}
	if i >= len(b) {
		return
	}
	pps := int(b[i])
	i++
	for ; pps > 0; pps-- {
		if i+2 > len(b) {
			return
		}
		i += 2 + int(binary.BigEndian.Uint16(b[i:]))
	}
	if (profile == 100 || profile == 110 || profile == 122 || profile == 244) && i+2 <= len(b) {
		s.Chroma = chromaName(int(b[i] & 3))
		s.BitDepth = int(b[i+1]&7) + 8
	}
}

// hevcConfig reads an HEVCDecoderConfigurationRecord (H.265).
func hevcConfig(b []byte, s *Stream) {
	if len(b) < 19 || b[0] != 1 {
		return
	}
	profile := b[1] & 0x1F
	s.Profile = map[byte]string{1: "Main", 2: "Main 10", 3: "Main Still Picture", 4: "Range Extensions"}[profile]
	if s.Profile == "" {
		s.Profile = strconv.Itoa(int(profile))
	}
	if b[12] > 0 {
		s.Level = trimLevel(float64(b[12]) / 30)
		if b[1]&0x20 != 0 {
			s.Level += " High tier"
		}
	}
	s.Chroma = chromaName(int(b[16] & 3))
	s.BitDepth = int(b[17]&7) + 8
}

// av1Config reads an AV1CodecConfigurationRecord.
func av1Config(b []byte, s *Stream) {
	if len(b) < 3 || b[0]&0x80 == 0 {
		return
	}
	s.Profile = map[byte]string{0: "Main", 1: "High", 2: "Professional"}[b[1]>>5]
	if idx := b[1] & 0x1F; idx < 31 {
		s.Level = strconv.Itoa(2+int(idx>>2)) + "." + strconv.Itoa(int(idx&3))
		if b[2]&0x80 != 0 {
			s.Level += " High tier"
		}
	}
	s.BitDepth = 8
	if b[2]&0x40 != 0 {
		s.BitDepth = 10
		if b[2]&0x20 != 0 {
			s.BitDepth = 12
		}
	}
	switch x, y := b[2]&0x08 != 0, b[2]&0x04 != 0; {
	case b[2]&0x10 != 0:
		s.Chroma = "4:0:0"
	case x && y:
		s.Chroma = "4:2:0"
	case x:
		s.Chroma = "4:2:2"
	default:
		s.Chroma = "4:4:4"
	}
}

// vp9Config reads the body of vpcC (after its version and flags).
func vp9Config(b []byte, s *Stream) {
	if len(b) < 6 {
		return
	}
	s.Profile = strconv.Itoa(int(b[0]))
	if b[1] > 0 {
		s.Level = trimLevel(float64(b[1]) / 10)
	}
	s.BitDepth = int(b[2] >> 4)
	s.Chroma = map[byte]string{0: "4:2:0", 1: "4:2:0", 2: "4:2:2", 3: "4:4:4"}[b[2]>>1&7]
	s.FullRange = b[2]&1 != 0
	colours(int(b[3]), int(b[4]), s)
}

// doviConfig reads Dolby Vision's configuration (dvcC, dvvC, dvwC).
func doviConfig(b []byte, s *Stream) {
	if len(b) < 5 {
		return
	}
	profile := int(b[2] >> 1)
	compat := int(b[4] >> 4)
	s.HDR = "Dolby Vision " + strconv.Itoa(profile)
	if compat > 0 {
		s.HDR += "." + strconv.Itoa(compat)
	}
	s.DolbyCompat = map[int]string{1: "HDR10", 2: "SDR", 4: "HLG", 6: "HDR10"}[compat]
}

// colours names the primaries and, from the transfer, the HDR of a film
// (ITU-T H.273); Dolby Vision, read before, stays.
func colours(primaries, transfer int, s *Stream) {
	if name := map[int]string{1: "BT.709", 5: "BT.601 PAL", 6: "BT.601 NTSC", 9: "BT.2020", 11: "DCI-P3", 12: "Display P3"}[primaries]; name != "" {
		s.Primaries = name
	}
	if s.HDR != "" {
		return
	}
	switch transfer {
	case 16:
		s.HDR = "HDR10"
	case 18:
		s.HDR = "HLG"
	}
}

// aacProfile reads the audio object type of an AudioSpecificConfig.
func aacProfile(b []byte) string {
	if len(b) < 1 {
		return ""
	}
	aot := int(b[0] >> 3)
	if aot == 31 && len(b) >= 2 {
		aot = 32 + int(b[0]&7)<<3 | int(b[1]>>5)
	}
	return map[int]string{1: "Main", 2: "LC", 3: "SSR", 4: "LTP", 5: "HE-AAC", 29: "HE-AAC v2", 23: "LD", 39: "ELD", 42: "xHE-AAC"}[aot]
}

// eac3Atmos reads dec3 (the E-AC-3 box of MP4): Dolby Atmos is the flag
// after the substreams (ETSI TS 102 366, F.6).
func eac3Atmos(b []byte) bool {
	r := bits{b: b}
	r.read(13) // data rate
	n := int(r.read(3)) + 1
	for i := 0; i < n; i++ {
		r.read(2 + 5 + 1 + 1 + 3 + 3 + 1 + 3) // fscod, bsid, reserved, asvc, bsmod, acmod, lfeon, reserved
		if r.read(4) > 0 {                    // dependent substreams
			r.read(9)
		} else {
			r.read(1)
		}
	}
	r.read(7)
	return !r.short && r.read(1) == 1 && !r.short
}

type bits struct {
	b     []byte
	pos   int
	short bool // more was read than there is
}

func (r *bits) read(n int) uint32 {
	var v uint32
	for ; n > 0; n-- {
		if r.pos/8 >= len(r.b) {
			r.short = true
			return v
		}
		v = v<<1 | uint32(r.b[r.pos/8]>>(7-r.pos%8)&1)
		r.pos++
	}
	return v
}

func chromaName(format int) string {
	return map[int]string{0: "4:0:0", 1: "4:2:0", 2: "4:2:2", 3: "4:4:4"}[format]
}

// trimLevel writes 4.0 as 4 and 4.1 as 4.1.
func trimLevel(v float64) string {
	v = math.Round(v*10) / 10
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// fps rounds a frame rate to three places (23.976).
func fps(v float64) float64 {
	if v <= 0 || v > 1000 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*1000) / 1000
}

// stamp writes a time of a file as RFC 3339, nothing for times that
// cannot be real (before 1990, more than a day ahead).
func stamp(t time.Time) string {
	if t.Year() < 1990 || t.After(time.Now().Add(24*time.Hour)) {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
