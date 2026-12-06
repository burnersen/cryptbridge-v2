// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package probe

import (
	"encoding/binary"
	"strings"
)

// MP4 and MOV (ISO/IEC 14496-12): a file is a row of boxes, each with its
// size and a four letter type. The tracks are in moov/trak; each says in
// mdia/hdlr whether it is picture or sound, and in mdia/minf/stbl/stsd
// with which codec.

type box struct {
	typ        string
	start, end int64 // the body, without the header
}

// boxes lists the boxes between start and end.
func boxes(rd *reader, start, end int64) ([]box, error) {
	var out []box
	for off := start; off+8 <= end; {
		h, err := rd.at(off, 8)
		if err != nil {
			return nil, err
		}
		size := int64(binary.BigEndian.Uint32(h))
		typ := string(h[4:8])
		hdr := int64(8)
		switch size {
		case 0: // to the end
			size = end - off
		case 1: // 64 bit size follows
			l, err := rd.at(off+8, 8)
			if err != nil {
				return nil, err
			}
			size = int64(binary.BigEndian.Uint64(l))
			hdr = 16
		}
		if size < hdr || off+size > end {
			if len(out) > 0 && typ != "moov" {
				break // a cut file: keep what came before
			}
			return nil, ErrDamaged
		}
		out = append(out, box{typ: typ, start: off + hdr, end: off + size})
		off += size
	}
	return out, nil
}

func child(rd *reader, b box, typ string) (box, bool) {
	list, err := boxes(rd, b.start, b.end)
	if err != nil {
		return box{}, false
	}
	for _, c := range list {
		if c.typ == typ {
			return c, true
		}
	}
	return box{}, false
}

func readMP4(r interface {
	ReadAt([]byte, int64) (int, error)
}, size int64, info *Info) error {
	rd := &reader{r: r, size: size}
	top, err := boxes(rd, 0, size)
	if err != nil {
		return err
	}
	var moov box
	found := false
	for _, b := range top {
		if b.typ == "ftyp" {
			if h, err := rd.at(b.start, 4); err == nil && string(h) == "qt  " {
				info.Container = "mov"
			}
		}
		if b.typ == "moov" {
			moov, found = b, true
		}
	}
	if !found {
		return nil // a file still being written, or a fragment: nothing known
	}
	if moov.end-moov.start > maxHeader {
		return ErrDamaged
	}
	// Read moov at once: one read instead of many small ones in a cloud.
	body, err := rd.at(moov.start, int(moov.end-moov.start))
	if err != nil {
		return err
	}
	mem := &reader{r: byteReader(body), size: int64(len(body))}
	all := box{start: 0, end: int64(len(body))}
	if mvhd, ok := child(mem, all, "mvhd"); ok {
		info.Duration = mvhdDuration(mem, mvhd)
	}
	list, err := boxes(mem, 0, all.end)
	if err != nil {
		return err
	}
	for _, trak := range list {
		if trak.typ != "trak" || len(info.Streams) >= maxTracks {
			continue
		}
		if s, ok := mp4Track(mem, trak); ok {
			info.Streams = append(info.Streams, s)
		}
	}
	return nil
}

type byteReader []byte

func (b byteReader) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(b)) {
		return 0, ErrDamaged
	}
	return copy(p, b[off:]), nil
}

func mvhdDuration(rd *reader, b box) float64 {
	v, err := rd.at(b.start, 1)
	if err != nil {
		return 0
	}
	if v[0] == 1 {
		d, err := rd.at(b.start+4+16, 12)
		if err != nil {
			return 0
		}
		return seconds(uint64(binary.BigEndian.Uint32(d)), binary.BigEndian.Uint64(d[4:]))
	}
	d, err := rd.at(b.start+4+8, 8)
	if err != nil {
		return 0
	}
	return seconds(uint64(binary.BigEndian.Uint32(d)), uint64(binary.BigEndian.Uint32(d[4:])))
}

func seconds(scale, dur uint64) float64 {
	if scale == 0 || dur == 0 || dur == 0xFFFFFFFF || dur == 0xFFFFFFFFFFFFFFFF {
		return 0
	}
	return float64(dur) / float64(scale)
}

func mp4Track(rd *reader, trak box) (Stream, bool) {
	mdia, ok := child(rd, trak, "mdia")
	if !ok {
		return Stream{}, false
	}
	var s Stream
	hdlr, ok := child(rd, mdia, "hdlr")
	if !ok {
		return Stream{}, false
	}
	h, err := rd.at(hdlr.start+8, 4)
	if err != nil {
		return Stream{}, false
	}
	switch string(h) {
	case "vide":
		s.Type = "video"
	case "soun":
		s.Type = "audio"
	case "sbtl", "text", "subt":
		s.Type = "subtitle"
	default:
		return Stream{}, false // chapters, time codes, hints
	}
	if mdhd, ok := child(rd, mdia, "mdhd"); ok {
		s.Lang = mdhdLanguage(rd, mdhd)
	}
	minf, ok := child(rd, mdia, "minf")
	if !ok {
		return Stream{}, false
	}
	stbl, ok := child(rd, minf, "stbl")
	if !ok {
		return Stream{}, false
	}
	stsd, ok := child(rd, stbl, "stsd")
	if !ok {
		return Stream{}, false
	}
	// stsd: version and flags (4), count (4), then the first sample entry.
	entries, err := boxes(rd, stsd.start+8, stsd.end)
	if err != nil || len(entries) == 0 {
		return Stream{}, false
	}
	e := entries[0]
	s.Codec = mp4Codec(rd, e)
	switch s.Type {
	case "video":
		// SampleEntry (8) + 16 bytes, then width and height.
		if d, err := rd.at(e.start+24, 4); err == nil {
			s.Width, s.Height = int(binary.BigEndian.Uint16(d)), int(binary.BigEndian.Uint16(d[2:]))
		}
	case "audio":
		// SampleEntry (8) + 8 reserved, then channels, sample size, 4 bytes, rate 16.16.
		if d, err := rd.at(e.start+16, 12); err == nil {
			s.Channels = int(binary.BigEndian.Uint16(d))
			s.SampleRate = int(binary.BigEndian.Uint32(d[8:]) >> 16)
		}
	}
	return s, true
}

// mdhdLanguage: ISO 639-2 in three times five bits; the code for "undetermined" when unknown.
func mdhdLanguage(rd *reader, b box) string {
	v, err := rd.at(b.start, 1)
	if err != nil {
		return ""
	}
	off := b.start + 4 + 16
	if v[0] == 1 {
		off = b.start + 4 + 28
	}
	d, err := rd.at(off, 2)
	if err != nil {
		return ""
	}
	code := binary.BigEndian.Uint16(d)
	if code == 0 || code == 0x7FFF {
		return ""
	}
	l := []byte{byte(code>>10&31) + 0x60, byte(code>>5&31) + 0x60, byte(code&31) + 0x60}
	for _, c := range l {
		if c < 'a' || c > 'z' {
			return ""
		}
	}
	if string(l) == "und" {
		return ""
	}
	return string(l)
}

var mp4Codecs = map[string]string{
	"avc1": "h264", "avc3": "h264", "hvc1": "hevc", "hev1": "hevc", "dvh1": "hevc", "dvhe": "hevc",
	"av01": "av1", "vp09": "vp9", "vp08": "vp8", "mp4v": "mpeg4", "mp2v": "mpeg2video", "s263": "h263", "apcn": "prores",
	"apch": "prores", "apcs": "prores", "apco": "prores", "ap4h": "prores", "jpeg": "mjpeg", "mjpa": "mjpeg",
	"ac-3": "ac3", "ec-3": "eac3", "Opus": "opus", "fLaC": "flac", "dtsc": "dts", "dtsh": "dts", "dtsl": "dts", "dtse": "dts",
	"mlpa": "truehd", "alac": "alac", ".mp3": "mp3", "lpcm": "pcm", "sowt": "pcm", "twos": "pcm", "ipcm": "pcm", "fpcm": "pcm",
	"samr": "amr_nb", "sawb": "amr_wb",
	"tx3g": "mov_text", "wvtt": "webvtt", "stpp": "ttml", "c608": "eia_608",
}

func mp4Codec(rd *reader, e box) string {
	if e.typ == "mp4a" {
		return mp4aCodec(rd, e)
	}
	if c, ok := mp4Codecs[e.typ]; ok {
		return c
	}
	return strings.TrimSpace(e.typ)
}

// mp4aCodec looks into the esds box: object type 0x40 is AAC, 0x69 and
// 0x6B are MP3 (MPEG-1/2 layer 3), 0xA5 and 0xA6 AC-3 and E-AC-3.
func mp4aCodec(rd *reader, e box) string {
	// AudioSampleEntry body is 28 bytes; version 1 (QuickTime) adds 16, version 2 adds 36.
	skip := int64(28)
	if v, err := rd.at(e.start+8, 2); err == nil {
		switch binary.BigEndian.Uint16(v) {
		case 1:
			skip += 16
		case 2:
			skip += 36
		}
	}
	inner, err := boxes(rd, e.start+skip, e.end)
	if err != nil {
		return "aac"
	}
	for _, b := range inner {
		if b.typ == "wave" { // QuickTime keeps esds one level deeper
			if esds, ok := child(rd, b, "esds"); ok {
				return esdsCodec(rd, esds)
			}
		}
		if b.typ == "esds" {
			return esdsCodec(rd, b)
		}
	}
	return "aac"
}

func esdsCodec(rd *reader, b box) string {
	d, err := rd.at(b.start, int(min(b.end-b.start, 128)))
	if err != nil {
		return "aac"
	}
	// version and flags (4), then ES_Descriptor (tag 3) with its size,
	// ES_ID (2) and flags (1) and what the flags add, then the
	// DecoderConfigDescriptor (tag 4) with its size: the object type.
	i := 4
	descriptor := func(tag byte) bool {
		if i >= len(d) || d[i] != tag {
			return false
		}
		i++
		for n := 0; n < 4 && i < len(d); n++ { // the size: up to four bytes
			more := d[i]&0x80 != 0
			i++
			if !more {
				break
			}
		}
		return i < len(d)
	}
	if !descriptor(3) || i+3 > len(d) {
		return "aac"
	}
	flags := d[i+2]
	i += 3
	if flags&0x80 != 0 {
		i += 2
	}
	if flags&0x40 != 0 && i < len(d) {
		i += 1 + int(d[i])
	}
	if flags&0x20 != 0 {
		i += 2
	}
	if !descriptor(4) {
		return "aac"
	}
	switch d[i] {
	case 0x69, 0x6B:
		return "mp3"
	case 0xA5:
		return "ac3"
	case 0xA6:
		return "eac3"
	case 0xA9, 0xAC:
		return "dts"
	case 0xAD:
		return "opus"
	}
	return "aac"
}
