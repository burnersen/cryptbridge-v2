// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package probe

import (
	"encoding/binary"
	"math"
	"strings"
)

// Matroska and WebM: EBML, a tree of elements, each an ID and a size of
// variable length. The tracks are in Segment/Tracks, which comes before
// the clusters in nearly every file; a file that has the clusters first
// gives an Info without tracks.

const (
	idEBML        = 0x1A45DFA3
	idDocType     = 0x4282
	idSegment     = 0x18538067
	idInfo        = 0x1549A966
	idTimecode    = 0x2AD7B1
	idDuration    = 0x4489
	idTracks      = 0x1654AE6B
	idTrackEntry  = 0xAE
	idTrackType   = 0x83
	idCodecID     = 0x86
	idLanguage    = 0x22B59C
	idLanguageBCP = 0x22B59D
	idName        = 0x536E
	idVideo       = 0xE0
	idPixelWidth  = 0xB0
	idPixelHeight = 0xBA
	idAudio       = 0xE1
	idSampling    = 0xB5
	idChannels    = 0x9F
	idDefaultDur  = 0x23E383
	idCluster     = 0x1F43B675
)

type element struct {
	id         uint32
	start, end int64 // the body
	unknown    bool  // size "unknown": runs to the end of its parent
}

// vint reads an EBML number at off: its value and its length. With id
// the marker bit stays (IDs are written with it).
func vint(b []byte, id bool) (uint64, int, bool) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0, false
	}
	n := 1
	for mask := byte(0x80); b[0]&mask == 0; mask >>= 1 {
		n++
	}
	if n > 8 || n > len(b) || (id && n > 4) {
		return 0, 0, false
	}
	v := uint64(b[0])
	if !id {
		v &= uint64(0xFF >> n)
	}
	for _, c := range b[1:n] {
		v = v<<8 | uint64(c)
	}
	return v, n, true
}

// next reads the element header at off, inside a parent ending at end.
func next(rd *reader, off, end int64) (element, error) {
	h, err := rd.at(off, int(min(12, end-off)))
	if err != nil {
		return element{}, err
	}
	id, n, ok := vint(h, true)
	if !ok {
		return element{}, ErrDamaged
	}
	size, m, ok := vint(h[n:], false)
	if !ok {
		return element{}, ErrDamaged
	}
	e := element{id: uint32(id), start: off + int64(n+m)}
	if size == (uint64(1)<<(7*m))-1 { // all ones: unknown
		e.end, e.unknown = end, true
	} else {
		if size > uint64(end-e.start) {
			return element{}, ErrDamaged
		}
		e.end = e.start + int64(size)
	}
	return e, nil
}

func readMatroska(r interface {
	ReadAt([]byte, int64) (int, error)
}, size int64, info *Info) error {
	rd := &reader{r: r, size: size}
	head, err := next(rd, 0, size)
	if err != nil || head.id != idEBML {
		return ErrDamaged
	}
	if b, err := rd.at(head.start, int(min(head.end-head.start, 256))); err == nil {
		mem := &reader{r: byteReader(b), size: int64(len(b))}
		for off := int64(0); off < mem.size; {
			e, err := next(mem, off, mem.size)
			if err != nil {
				break
			}
			if e.id == idDocType {
				if v, err := mem.at(e.start, int(e.end-e.start)); err == nil && string(v) == "webm" {
					info.Container = "webm"
				}
			}
			off = e.end
		}
	}
	seg, err := next(rd, head.end, size)
	if err != nil || seg.id != idSegment {
		return ErrDamaged
	}
	scale := uint64(1000000) // the default: milliseconds
	var duration float64
	for off := seg.start; off < seg.end; {
		e, err := next(rd, off, seg.end)
		if err != nil {
			break // a cut file: keep what was read
		}
		switch e.id {
		case idInfo:
			body, err := body(rd, e)
			if err != nil {
				return err
			}
			for _, c := range children(body) {
				switch c.id {
				case idTimecode:
					scale = uintOf(body, c)
				case idDuration:
					duration = floatOf(body, c)
				}
			}
		case idTracks:
			body, err := body(rd, e)
			if err != nil {
				return err
			}
			for _, t := range children(body) {
				if t.id == idTrackEntry && len(info.Streams) < maxTracks {
					if s, ok := mkvTrack(body, t); ok {
						info.Streams = append(info.Streams, s)
					}
				}
			}
		case idCluster:
			off = seg.end // the film itself: nothing more to learn
			continue
		}
		if e.unknown {
			break
		}
		off = e.end
	}
	if duration > 0 && scale > 0 {
		info.Duration = duration * float64(scale) / 1e9
	}
	return nil
}

// body reads an element whole, into memory, not too large.
func body(rd *reader, e element) ([]byte, error) {
	if e.unknown || e.end-e.start > maxHeader {
		return nil, ErrDamaged
	}
	return rd.at(e.start, int(e.end-e.start))
}

// children lists the elements inside b (positions relative to b); for an
// element given, those inside it.
func children(b []byte, in ...element) []element {
	start, end := int64(0), int64(len(b))
	if len(in) > 0 {
		start, end = in[0].start, in[0].end
	}
	mem := &reader{r: byteReader(b), size: int64(len(b))}
	var out []element
	for off := start; off < end && len(out) < maxBoxes; {
		e, err := next(mem, off, end)
		if err != nil || e.end <= off {
			break
		}
		out = append(out, e)
		off = e.end
	}
	return out
}

func uintOf(b []byte, e element) uint64 {
	var v uint64
	for _, c := range b[e.start:e.end] {
		v = v<<8 | uint64(c)
	}
	return v
}

func floatOf(b []byte, e element) float64 {
	switch e.end - e.start {
	case 4:
		return float64(math.Float32frombits(binary.BigEndian.Uint32(b[e.start:e.end])))
	case 8:
		return math.Float64frombits(binary.BigEndian.Uint64(b[e.start:e.end]))
	}
	return 0
}

func stringOf(b []byte, e element) string {
	return strings.TrimRight(string(b[e.start:e.end]), "\x00")
}

func mkvTrack(b []byte, t element) (Stream, bool) {
	var s Stream
	var codec string
	lang := "eng" // Matroska's default language
	for _, c := range children(b, t) {
		switch c.id {
		case idTrackType:
			switch uintOf(b, c) {
			case 1:
				s.Type = "video"
			case 2:
				s.Type = "audio"
			case 17:
				s.Type = "subtitle"
			}
		case idCodecID:
			codec = stringOf(b, c)
		case idLanguage:
			lang = stringOf(b, c)
		case idLanguageBCP:
			lang = stringOf(b, c)
		case idName:
			s.Title = stringOf(b, c)
		case idDefaultDur:
			if ns := uintOf(b, c); ns > 0 {
				s.FPS = math.Round(1e9/float64(ns)*1000) / 1000
			}
		case idVideo:
			for _, v := range children(b, c) {
				switch v.id {
				case idPixelWidth:
					s.Width = int(uintOf(b, v))
				case idPixelHeight:
					s.Height = int(uintOf(b, v))
				}
			}
		case idAudio:
			for _, a := range children(b, c) {
				switch a.id {
				case idSampling:
					s.SampleRate = int(floatOf(b, a))
				case idChannels:
					s.Channels = int(uintOf(b, a))
				}
			}
		}
	}
	if s.Type == "" {
		return Stream{}, false
	}
	if s.Type != "video" {
		s.FPS = 0
	}
	if lang != "und" {
		s.Lang = lang
	}
	s.Codec = mkvCodec(codec)
	return s, true
}

var mkvCodecs = map[string]string{
	"V_MPEG4/ISO/AVC": "h264", "V_MPEGH/ISO/HEVC": "hevc", "V_AV1": "av1", "V_VP9": "vp9", "V_VP8": "vp8",
	"V_MPEG2": "mpeg2video", "V_MPEG1": "mpeg1video", "V_THEORA": "theora", "V_MJPEG": "mjpeg", "V_PRORES": "prores",
	"V_MPEG4/ISO/SP": "mpeg4", "V_MPEG4/ISO/ASP": "mpeg4", "V_MPEG4/ISO/AP": "mpeg4", "V_MS/VFW/FOURCC": "vfw",
	"A_MPEG/L3": "mp3", "A_MPEG/L2": "mp2", "A_OPUS": "opus", "A_FLAC": "flac", "A_VORBIS": "vorbis",
	"A_AC3": "ac3", "A_EAC3": "eac3", "A_TRUEHD": "truehd", "A_ALAC": "alac", "A_MLP": "truehd",
	"S_TEXT/UTF8": "subrip", "S_TEXT/ASS": "ass", "S_TEXT/SSA": "ass", "S_TEXT/WEBVTT": "webvtt",
	"S_HDMV/PGS": "hdmv_pgs_subtitle", "S_VOBSUB": "dvd_subtitle", "S_DVBSUB": "dvb_subtitle",
}

func mkvCodec(id string) string {
	if c, ok := mkvCodecs[id]; ok {
		return c
	}
	switch {
	case strings.HasPrefix(id, "A_AAC"):
		return "aac"
	case strings.HasPrefix(id, "A_DTS"):
		return "dts"
	case strings.HasPrefix(id, "A_PCM"):
		return "pcm"
	case strings.HasPrefix(id, "A_AC3"):
		return "ac3"
	}
	return strings.ToLower(id)
}
