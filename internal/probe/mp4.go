// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package probe

import (
	"encoding/binary"
	"math"
	"strings"
	"time"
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
	found, film := false, false
	for _, b := range top {
		if b.typ == "ftyp" {
			if h, err := rd.at(b.start, 4); err == nil {
				if string(h) == "qt  " {
					info.Container = "mov"
				}
				info.Brand = strings.TrimSpace(string(h))
			}
		}
		if b.typ == "moov" && !found {
			moov, found = b, true
			first := !film // the header before the film itself
			info.Faststart = &first
		}
		if b.typ == "mdat" {
			film = true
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
		info.Created = mvhdCreated(mem, mvhd)
	}
	list, err := boxes(mem, 0, all.end)
	if err != nil {
		return err
	}
	ids := map[uint32]int{} // track ID: its place in info.Streams
	var chapterTracks []uint32
	for _, trak := range list {
		if trak.typ == "udta" {
			mp4UserData(mem, trak, info)
		}
		if trak.typ != "trak" || len(info.Streams) >= maxTracks {
			continue
		}
		if s, ok := mp4Track(mem, trak); ok {
			id, chap := trackRefs(mem, trak)
			ids[id] = len(info.Streams)
			chapterTracks = append(chapterTracks, chap...)
			info.Streams = append(info.Streams, s)
		}
	}
	// A text track another track names as its chapters holds their names.
	for _, id := range chapterTracks {
		if i, ok := ids[id]; ok && id != 0 && info.Streams[i].Type == "subtitle" && !info.Streams[i].Chapters {
			info.Streams[i].Chapters = true
			if info.Chapters == 0 {
				info.Chapters = int(info.Streams[i].Frames)
			}
		}
	}
	return nil
}

// mvhdCreated: the time the film was made, in seconds since 1904.
func mvhdCreated(rd *reader, b box) string {
	v, err := rd.at(b.start, 1)
	if err != nil {
		return ""
	}
	var t uint64
	if v[0] == 1 {
		d, err := rd.at(b.start+4, 8)
		if err != nil {
			return ""
		}
		t = binary.BigEndian.Uint64(d)
	} else {
		d, err := rd.at(b.start+4, 4)
		if err != nil {
			return ""
		}
		t = uint64(binary.BigEndian.Uint32(d))
	}
	const since1904 = 2082844800
	if t <= since1904 || t > since1904+1<<40 {
		return ""
	}
	return stamp(time.Unix(int64(t-since1904), 0))
}

// mp4UserData reads moov/udta: the chapters of Nero (chpl), the title and
// the program that wrote the file (meta/ilst: ©nam, ©too).
func mp4UserData(rd *reader, udta box, info *Info) {
	list, err := boxes(rd, udta.start, udta.end)
	if err != nil {
		return
	}
	for _, b := range list {
		switch b.typ {
		case "chpl":
			v, err := rd.at(b.start, 1)
			if err != nil {
				continue
			}
			off := b.start + 4
			if v[0] == 1 {
				off += 4
			}
			if n, err := rd.at(off, 1); err == nil && info.Chapters == 0 {
				info.Chapters = int(n[0])
			}
		case "meta":
			start := b.start
			if h, err := rd.at(start, 4); err == nil && binary.BigEndian.Uint32(h) == 0 {
				start += 4 // a full box (MP4); QuickTime's has no version
			}
			items, err := boxes(rd, start, b.end)
			if err != nil {
				continue
			}
			for _, it := range items {
				if it.typ == "ilst" {
					mp4Tags(rd, it, info)
				}
			}
		}
	}
}

func mp4Tags(rd *reader, ilst box, info *Info) {
	items, err := boxes(rd, ilst.start, ilst.end)
	if err != nil {
		return
	}
	for _, it := range items {
		if it.typ != "\xa9nam" && it.typ != "\xa9too" {
			continue
		}
		data, ok := child(rd, it, "data")
		if !ok || data.end-data.start <= 8 || data.end-data.start > 1024 {
			continue
		}
		v, err := rd.at(data.start+8, int(data.end-data.start-8))
		if err != nil {
			continue
		}
		text := strings.TrimSpace(strings.ToValidUTF8(string(v), ""))
		if it.typ == "\xa9nam" {
			info.Title = text
		} else {
			info.App = text
		}
	}
}

// trackRefs: the ID of a track (tkhd) and the tracks it names as its
// chapters (tref/chap).
func trackRefs(rd *reader, trak box) (uint32, []uint32) {
	var id uint32
	if tkhd, ok := child(rd, trak, "tkhd"); ok {
		if v, err := rd.at(tkhd.start, 1); err == nil {
			off := tkhd.start + 4 + 8
			if v[0] == 1 {
				off = tkhd.start + 4 + 16
			}
			if d, err := rd.at(off, 4); err == nil {
				id = binary.BigEndian.Uint32(d)
			}
		}
	}
	var chap []uint32
	if tref, ok := child(rd, trak, "tref"); ok {
		if c, ok := child(rd, tref, "chap"); ok && c.end-c.start <= 4*maxTracks {
			if d, err := rd.at(c.start, int(c.end-c.start)); err == nil {
				for i := 0; i+4 <= len(d); i += 4 {
					chap = append(chap, binary.BigEndian.Uint32(d[i:]))
				}
			}
		}
	}
	return id, chap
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
		s.Tag = e.typ
		// SampleEntry (8) + 16 bytes, then width and height.
		if d, err := rd.at(e.start+24, 4); err == nil {
			s.Width, s.Height = int(binary.BigEndian.Uint16(d)), int(binary.BigEndian.Uint16(d[2:]))
		}
	case "audio":
		// SampleEntry (8) + 8 reserved, then channels, sample size, 4 bytes, rate 16.16.
		if d, err := rd.at(e.start+16, 12); err == nil {
			s.Channels = int(binary.BigEndian.Uint16(d))
			s.SampleRate = int(binary.BigEndian.Uint32(d[8:]) >> 16)
			if s.Codec == "pcm" || s.Codec == "alac" || s.Codec == "flac" {
				s.BitDepth = int(binary.BigEndian.Uint16(d[2:]))
			}
		}
	}
	mp4More(rd, trak, mdia, stbl, e, &s)
	return s, true
}

// mp4More reads the details of a track: its flags and turn (tkhd), its
// timing (mdhd, stts: frame rate, frames), its size (stsz: bit rate),
// its key frames (stss) and what the sample entry holds besides the codec.
func mp4More(rd *reader, trak, mdia, stbl, e box, s *Stream) {
	if tkhd, ok := child(rd, trak, "tkhd"); ok {
		if v, err := rd.at(tkhd.start, 4); err == nil {
			s.Default = v[3]&1 != 0 // "enabled", as ffprobe reads it
			// The matrix comes after 4+20 (version 0) or 4+32 (version 1)
			// bytes and 16 more: a, b, u, c, d in 16.16.
			off := tkhd.start + 4 + 20 + 16
			if v[0] == 1 {
				off = tkhd.start + 4 + 32 + 16
			}
			if s.Type == "video" {
				if m, err := rd.at(off, 16); err == nil {
					a := float64(int32(binary.BigEndian.Uint32(m[0:])))
					b := float64(int32(binary.BigEndian.Uint32(m[4:])))
					// Clockwise, as ffprobe says it.
					if deg := int(math.Round(-math.Atan2(b, a)*180/math.Pi)) % 360; deg != 0 {
						s.Rotation = (deg + 360) % 360
					}
				}
			}
		}
	}
	var scale, duration uint64
	if mdhd, ok := child(rd, mdia, "mdhd"); ok {
		if v, err := rd.at(mdhd.start, 1); err == nil {
			if v[0] == 1 {
				if d, err := rd.at(mdhd.start+4+16, 12); err == nil {
					scale, duration = uint64(binary.BigEndian.Uint32(d)), binary.BigEndian.Uint64(d[4:])
				}
			} else if d, err := rd.at(mdhd.start+4+8, 8); err == nil {
				scale, duration = uint64(binary.BigEndian.Uint32(d)), uint64(binary.BigEndian.Uint32(d[4:]))
			}
		}
	}
	samples, ticks, steady := sttsTimes(rd, stbl)
	if ticks > 0 {
		duration = ticks
	}
	length := seconds(scale, duration)
	if s.Type == "video" && samples > 1 && (s.Codec == "h264" || s.Codec == "hevc") {
		_, times := child(rd, stbl, "ctts")
		s.Untimed = !times
	}
	if s.Type == "video" && samples > 0 {
		s.Frames = int64(samples)
		if length > 0 {
			if steady > 0 {
				s.FPS = fps(float64(scale) / float64(steady))
			} else {
				s.FPS = fps(float64(samples) / length)
				s.VFR = true
			}
		}
	}
	if s.Type == "subtitle" && samples > 0 {
		s.Frames = int64(samples) // for a chapter track: the chapters
	}
	if bytes := stszBytes(rd, stbl); bytes > 0 && length > 0 {
		s.Bitrate = int64(math.Round(float64(bytes) * 8 / length))
	}
	if s.Type == "video" && samples > 0 && length > 0 {
		keys := uint64(samples) // without stss every frame is a key frame
		if stss, ok := child(rd, stbl, "stss"); ok {
			if d, err := rd.at(stss.start+4, 4); err == nil {
				keys = uint64(binary.BigEndian.Uint32(d))
			}
		}
		if keys > 0 && keys <= uint64(samples) {
			s.Keyframes = math.Round(length/float64(keys)*100) / 100
		}
	}
	mp4Entry(rd, e, s)
}

// sttsTimes adds up the time to sample table: the samples, their ticks,
// and the duration of one when all but the last have the same (steady).
func sttsTimes(rd *reader, stbl box) (samples uint32, ticks uint64, steady uint32) {
	stts, ok := child(rd, stbl, "stts")
	if !ok {
		return 0, 0, 0
	}
	h, err := rd.at(stts.start+4, 4)
	if err != nil {
		return 0, 0, 0
	}
	n := int64(binary.BigEndian.Uint32(h))
	if n <= 0 || stts.start+8+n*8 > stts.end {
		return 0, 0, 0
	}
	d, err := rd.at(stts.start+8, int(n*8))
	if err != nil {
		return 0, 0, 0
	}
	same := true
	var delta uint32
	for i := int64(0); i < n; i++ {
		count, dur := binary.BigEndian.Uint32(d[i*8:]), binary.BigEndian.Uint32(d[i*8+4:])
		samples += count
		ticks += uint64(count) * uint64(dur)
		if i == n-1 && count == 1 && n > 1 {
			continue // the last frame often lasts as long as the film needs
		}
		if delta == 0 {
			delta = dur
		} else if dur != delta {
			same = false
		}
	}
	if same {
		steady = delta
	}
	return samples, ticks, steady
}

// stszBytes adds up the sizes of all samples of a track.
func stszBytes(rd *reader, stbl box) uint64 {
	stsz, ok := child(rd, stbl, "stsz")
	if !ok {
		return 0
	}
	h, err := rd.at(stsz.start+4, 8)
	if err != nil {
		return 0
	}
	size, n := binary.BigEndian.Uint32(h), int64(binary.BigEndian.Uint32(h[4:]))
	if size > 0 {
		return uint64(size) * uint64(n)
	}
	if n <= 0 || stsz.start+12+n*4 > stsz.end {
		return 0
	}
	d, err := rd.at(stsz.start+12, int(n*4))
	if err != nil {
		return 0
	}
	var sum uint64
	for i := int64(0); i < n; i++ {
		sum += uint64(binary.BigEndian.Uint32(d[i*4:]))
	}
	return sum
}

// mp4Entry reads the boxes inside a sample entry: the configuration of
// the codec, the colours, the shape of the pixels, Dolby Vision, light
// levels, and of the sound AAC's profile and Dolby Atmos.
func mp4Entry(rd *reader, e box, s *Stream) {
	var start int64
	switch s.Type {
	case "video":
		start = e.start + 78 // VisualSampleEntry
	case "audio":
		start = e.start + 28 // AudioSampleEntry; QuickTime's versions add more
		if v, err := rd.at(e.start+8, 2); err == nil {
			switch binary.BigEndian.Uint16(v) {
			case 1:
				start += 16
			case 2:
				start += 36
			}
		}
	default:
		return
	}
	inner, err := boxes(rd, start, e.end)
	if err != nil {
		return
	}
	read := func(b box, max int64) []byte {
		if b.end-b.start > max {
			return nil
		}
		d, err := rd.at(b.start, int(b.end-b.start))
		if err != nil {
			return nil
		}
		return d
	}
	var primaries, transfer int
	for _, b := range inner {
		switch b.typ {
		case "avcC":
			avcConfig(read(b, 1<<16), s)
		case "hvcC":
			hevcConfig(read(b, 1<<16), s)
		case "av1C":
			av1Config(read(b, 1<<16), s)
		case "vpcC":
			if d := read(b, 64); len(d) > 4 {
				vp9Config(d[4:], s)
			}
		case "dvcC", "dvvC", "dvwC":
			doviConfig(read(b, 64), s)
		case "colr":
			if d := read(b, 64); len(d) >= 10 && (string(d[:4]) == "nclx" || string(d[:4]) == "nclc") {
				primaries, transfer = int(binary.BigEndian.Uint16(d[4:])), int(binary.BigEndian.Uint16(d[6:]))
				if string(d[:4]) == "nclx" && len(d) >= 11 {
					s.FullRange = d[10]&0x80 != 0
				}
			}
		case "clli":
			if d := read(b, 16); len(d) >= 4 {
				s.MaxCLL, s.MaxFALL = int(binary.BigEndian.Uint16(d)), int(binary.BigEndian.Uint16(d[2:]))
			}
		case "pasp":
			if d := read(b, 16); len(d) >= 8 {
				h, v := binary.BigEndian.Uint32(d), binary.BigEndian.Uint32(d[4:])
				if h > 0 && v > 0 && h != v && s.Width > 0 {
					s.DisplayWidth, s.DisplayHeight = int(math.Round(float64(s.Width)*float64(h)/float64(v))), s.Height
				}
			}
		case "esds":
			if p := esdsProfile(read(b, 1024)); p != "" {
				s.Profile = p
			}
		case "wave":
			if esds, ok := child(rd, b, "esds"); ok {
				if p := esdsProfile(read(esds, 1024)); p != "" {
					s.Profile = p
				}
			}
		case "dec3":
			s.Atmos = eac3Atmos(read(b, 64))
		}
	}
	if primaries > 0 || transfer > 0 {
		colours(primaries, transfer, s)
	}
}

// esdsProfile reads the profile of AAC from the body of esds: the
// ES_Descriptor (tag 3), in it the DecoderConfigDescriptor (tag 4) of
// object type 0x40 and 13 bytes, then the DecoderSpecificInfo (tag 5),
// which is the AudioSpecificConfig.
func esdsProfile(d []byte) string {
	i := 4 // version and flags
	descriptor := func(tag byte) int {
		if i >= len(d) || d[i] != tag {
			return -1
		}
		i++
		n := 0
		for k := 0; k < 4 && i < len(d); k++ {
			n = n<<7 | int(d[i]&0x7F)
			more := d[i]&0x80 != 0
			i++
			if !more {
				break
			}
		}
		return n
	}
	if descriptor(3) < 0 || i+3 > len(d) {
		return ""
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
	if descriptor(4) < 0 || i+13 > len(d) || d[i] != 0x40 {
		return ""
	}
	i += 13
	n := descriptor(5)
	if n < 1 || i+n > len(d) {
		return ""
	}
	return aacProfile(d[i : i+n])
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
