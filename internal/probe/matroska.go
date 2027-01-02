// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package probe

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"
	"time"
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

	// For "More details".
	idSeekHead      = 0x114D9B74
	idSeek          = 0x4DBB
	idSeekID        = 0x53AB
	idSeekPosition  = 0x53AC
	idTitle         = 0x7BA9
	idMuxingApp     = 0x4D80
	idWritingApp    = 0x5741
	idDateUTC       = 0x4461
	idChapters      = 0x1043A770
	idEdition       = 0x45B9
	idChapterAtom   = 0xB6
	idTags          = 0x1254C367
	idTag           = 0x7373
	idTargets       = 0x63C0
	idTagTrackUID   = 0x63C5
	idSimpleTag     = 0x67C8
	idTagName       = 0x45A3
	idTagString     = 0x4487
	idTrackUID      = 0x73C5
	idFlagDefault   = 0x88
	idFlagForced    = 0x55AA
	idCodecPrivate  = 0x63A2
	idBlockAddMap   = 0x41E4
	idBlockAddType  = 0x41E7
	idBlockAddExtra = 0x41ED
	idDisplayWidth  = 0x54B0
	idDisplayHeight = 0x54BA
	idDisplayUnit   = 0x54B2
	idColour        = 0x55B0
	idBitsPerChan   = 0x55B2
	idChromaHorz    = 0x55B3
	idChromaVert    = 0x55B4
	idRange         = 0x55B9
	idTransfer      = 0x55BA
	idPrimaries     = 0x55BB
	idMaxCLL        = 0x55BC
	idMaxFALL       = 0x55BD
	idBitDepth      = 0x6264

	maxExtra = 1 << 20 // the largest Chapters or Tags read: they are small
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
	uids := map[uint64]int{} // TrackUID: its place in info.Streams
	seeks := map[uint32]int64{}
	read := map[uint32]bool{}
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
			mkvInfo(body, info)
		case idTracks:
			body, err := body(rd, e)
			if err != nil {
				return err
			}
			for _, t := range children(body) {
				if t.id == idTrackEntry && len(info.Streams) < maxTracks {
					if s, ok := mkvTrack(body, t); ok {
						if uid := mkvTrackUID(body, t); uid != 0 {
							uids[uid] = len(info.Streams)
						}
						info.Streams = append(info.Streams, s)
					}
				}
			}
		case idSeekHead:
			if body, err := body(rd, e); err == nil {
				mkvSeeks(body, seeks)
			}
		case idChapters, idTags:
			read[e.id] = mkvExtra(rd, e, info, uids)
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
	// Chapters and tags behind the film: where the SeekHead says.
	for _, id := range []uint32{idChapters, idTags} {
		if pos, ok := seeks[id]; ok && !read[id] && pos >= 0 && seg.start+pos < seg.end {
			if e, err := next(rd, seg.start+pos, seg.end); err == nil && e.id == id {
				mkvExtra(rd, e, info, uids)
			}
		}
	}
	for i := range info.Streams {
		s := &info.Streams[i]
		if s.Type == "video" && s.FPS == 0 && s.Frames > 0 && info.Duration > 0 {
			s.FPS = fps(float64(s.Frames) / info.Duration)
		}
	}
	return nil
}

// mkvInfo reads the title, the programs and the date of Segment/Info.
func mkvInfo(b []byte, info *Info) {
	var writing, muxing string
	for _, c := range children(b) {
		switch c.id {
		case idTitle:
			info.Title = stringOf(b, c)
		case idWritingApp:
			writing = stringOf(b, c)
		case idMuxingApp:
			muxing = stringOf(b, c)
		case idDateUTC:
			if c.end-c.start == 8 {
				ns := int64(binary.BigEndian.Uint64(b[c.start:c.end]))
				info.Created = stamp(time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(ns)))
			}
		}
	}
	info.App = writing
	if info.App == "" {
		info.App = muxing
	}
}

// mkvSeeks reads the SeekHead: where the top elements are, from the start
// of the segment.
func mkvSeeks(b []byte, seeks map[uint32]int64) {
	for _, s := range children(b) {
		if s.id != idSeek {
			continue
		}
		var id uint32
		pos := int64(-1)
		for _, c := range children(b, s) {
			switch c.id {
			case idSeekID:
				id = uint32(uintOf(b, c))
			case idSeekPosition:
				pos = int64(uintOf(b, c))
			}
		}
		if _, seen := seeks[id]; id != 0 && pos >= 0 && !seen {
			seeks[id] = pos
		}
	}
}

// mkvExtra reads Chapters (how many in the first edition) or Tags (the
// statistics mkvmerge writes per track: BPS, NUMBER_OF_FRAMES).
func mkvExtra(rd *reader, e element, info *Info, uids map[uint64]int) bool {
	if e.end-e.start > maxExtra {
		return false
	}
	b, err := body(rd, e)
	if err != nil {
		return false
	}
	if e.id == idChapters {
		for _, ed := range children(b) {
			if ed.id != idEdition {
				continue
			}
			n := 0
			for _, c := range children(b, ed) {
				if c.id == idChapterAtom {
					n++
				}
			}
			if n > 0 {
				info.Chapters = n
				break
			}
		}
		return true
	}
	for _, tag := range children(b) {
		if tag.id != idTag {
			continue
		}
		var uid uint64
		for _, c := range children(b, tag) {
			if c.id == idTargets {
				for _, t := range children(b, c) {
					if t.id == idTagTrackUID {
						uid = uintOf(b, t)
					}
				}
			}
		}
		i, ok := uids[uid]
		for _, c := range children(b, tag) {
			if c.id != idSimpleTag {
				continue
			}
			var name, value string
			for _, t := range children(b, c) {
				switch t.id {
				case idTagName:
					name = stringOf(b, t)
				case idTagString:
					value = stringOf(b, t)
				}
			}
			n, _ := strconv.ParseInt(value, 10, 64) // a value that is no number stays 0
			switch {
			case ok && name == "BPS" && n > 0:
				info.Streams[i].Bitrate = n
			case ok && name == "NUMBER_OF_FRAMES" && n > 0 && info.Streams[i].Type == "video":
				info.Streams[i].Frames = n
			case uid == 0 && name == "ENCODER" && info.App == "":
				info.App = value
			}
		}
	}
	return true
}

func mkvTrackUID(b []byte, t element) uint64 {
	for _, c := range children(b, t) {
		if c.id == idTrackUID {
			return uintOf(b, c)
		}
	}
	return 0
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
	var private []byte
	lang := "eng"    // Matroska's default language
	s.Default = true // Matroska's default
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
			var dw, dh, unit uint64
			for _, v := range children(b, c) {
				switch v.id {
				case idPixelWidth:
					s.Width = int(uintOf(b, v))
				case idPixelHeight:
					s.Height = int(uintOf(b, v))
				case idDisplayWidth:
					dw = uintOf(b, v)
				case idDisplayHeight:
					dh = uintOf(b, v)
				case idDisplayUnit:
					unit = uintOf(b, v)
				case idColour:
					mkvColour(b, v, &s)
				}
			}
			if (unit == 0 || unit == 3) && dw > 0 && dh > 0 && s.Width > 0 && s.Height > 0 && dw < 1<<20 && dh < 1<<20 {
				shown := float64(dw) / float64(dh)
				if math.Abs(shown/(float64(s.Width)/float64(s.Height))-1) > 0.01 {
					s.DisplayWidth, s.DisplayHeight = int(math.Round(float64(s.Height)*shown)), s.Height
				}
			}
		case idAudio:
			for _, a := range children(b, c) {
				switch a.id {
				case idSampling:
					s.SampleRate = int(floatOf(b, a))
				case idChannels:
					s.Channels = int(uintOf(b, a))
				case idBitDepth:
					s.BitDepth = int(uintOf(b, a))
				}
			}
		case idFlagDefault:
			s.Default = uintOf(b, c) != 0
		case idFlagForced:
			s.Forced = uintOf(b, c) != 0
		case idCodecPrivate:
			private = b[c.start:c.end]
		case idBlockAddMap:
			var typ uint64
			var extra []byte
			for _, m := range children(b, c) {
				switch m.id {
				case idBlockAddType:
					typ = uintOf(b, m)
				case idBlockAddExtra:
					extra = b[m.start:m.end]
				}
			}
			if typ == 0x64766343 || typ == 0x64767643 || typ == 0x64767743 { // dvcC, dvvC, dvwC
				doviConfig(extra, &s)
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
	if s.Type == "audio" && s.Codec != "pcm" && s.Codec != "flac" && s.Codec != "alac" && s.Codec != "truehd" {
		s.BitDepth = 0 // what a muxer writes there for lossy sound means nothing
	}
	switch s.Codec {
	case "h264":
		avcConfig(private, &s)
	case "hevc":
		hevcConfig(private, &s)
	case "av1":
		av1Config(private, &s)
	case "vp9":
		mkvVP9(private, &s)
	case "aac":
		s.Profile = aacProfile(private)
		switch {
		case s.Profile != "":
		case strings.HasSuffix(codec, "/SBR"):
			s.Profile = "HE-AAC"
		case strings.HasSuffix(codec, "/LC"):
			s.Profile = "LC"
		case strings.HasSuffix(codec, "/MAIN"):
			s.Profile = "Main"
		}
	}
	return s, true
}

// mkvColour reads Video/Colour: bit depth, chroma, range, colours, light.
func mkvColour(b []byte, e element, s *Stream) {
	var primaries, transfer int
	horz, vert := -1, -1
	for _, c := range children(b, e) {
		v := uintOf(b, c)
		if v > 1<<16 {
			continue
		}
		switch c.id {
		case idBitsPerChan:
			if s.BitDepth == 0 && v > 0 {
				s.BitDepth = int(v)
			}
		case idChromaHorz:
			horz = int(v)
		case idChromaVert:
			vert = int(v)
		case idRange:
			s.FullRange = v == 2
		case idTransfer:
			transfer = int(v)
		case idPrimaries:
			primaries = int(v)
		case idMaxCLL:
			s.MaxCLL = int(v)
		case idMaxFALL:
			s.MaxFALL = int(v)
		}
	}
	if s.Chroma == "" && horz >= 0 && vert >= 0 {
		s.Chroma = map[[2]int]string{{1, 1}: "4:2:0", {1, 0}: "4:2:2", {0, 0}: "4:4:4"}[[2]int{horz, vert}]
	}
	colours(primaries, transfer, s)
}

// mkvVP9 reads the CodecPrivate of VP9 in WebM: IDs with a length and a
// value: 1 profile, 2 level, 3 bit depth, 4 chroma.
func mkvVP9(b []byte, s *Stream) {
	for i := 0; i+2 < len(b); {
		id, n := b[i], int(b[i+1])
		if n != 1 || i+3 > len(b) {
			return
		}
		v := b[i+2]
		switch id {
		case 1:
			s.Profile = strconv.Itoa(int(v))
		case 2:
			if v > 0 {
				s.Level = trimLevel(float64(v) / 10)
			}
		case 3:
			s.BitDepth = int(v)
		case 4:
			s.Chroma = map[byte]string{0: "4:2:0", 1: "4:2:0", 2: "4:2:2", 3: "4:4:4"}[v]
		}
		i += 3
	}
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
