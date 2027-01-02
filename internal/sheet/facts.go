// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package sheet

// The lines above the pictures. The names of codecs and languages are those
// of the page (playcheck.js), in the few words a picture has room for.

import (
	"fmt"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/burnersen/CryptCentral/internal/probe"
)

// Film is what is known about the film.
type Film struct {
	Path     string // in the vault
	Size     int64
	Modified time.Time
	Info     probe.Info
}

// Line is one line of facts: what belongs together, apart from each other
// by a dot. Head is the word before it ("Picture", "Sound").
type Line struct {
	Head  string   `json:"head,omitempty"`
	Items []string `json:"items"`
}

var words = map[string]map[string]string{
	"de": {"Picture": "Bild", "Sound": "Ton", "Subtitles": "Untertitel", "Folder": "Ordner", "chapters": "Kapitel", "chapter": "Kapitel", "bit": "Bit", "more": "weitere"},
}

func (s Settings) word(w string) string {
	if t, ok := words[s.Lang][w]; ok {
		return t
	}
	return w
}

// number writes x with at most places digits behind the comma.
func (s Settings) number(x float64, places int) string {
	p := math.Pow10(places)
	out := strconv.FormatFloat(math.Round(x*p)/p, 'f', -1, 64)
	if s.Lang == "de" {
		out = strings.Replace(out, ".", ",", 1)
	}
	return out
}

func (s Settings) bytes(n int64) string {
	x, unit := float64(n), "B"
	for _, u := range []string{"KB", "MB", "GB", "TB"} {
		if x < 1000 {
			break
		}
		x, unit = x/1000, u
	}
	if x < 10 {
		return s.number(x, 1) + " " + unit
	}
	return s.number(x, 0) + " " + unit
}

func (s Settings) rate(bits float64) string {
	if bits >= 1e6 {
		return s.number(bits/1e6, 1) + " Mbit/s"
	}
	return s.number(bits/1e3, 0) + " kbit/s"
}

// Clock is a time in the film: 0:07, 12:34, 1:02:03. long: with hours in
// any case, so all times of one overview look the same.
func Clock(sec float64, long bool) string {
	t := int(math.Max(sec, 0) + 0.001) // the second that has begun, as a player shows it
	if long {
		return fmt.Sprintf("%d:%02d:%02d", t/3600, t/60%60, t%60)
	}
	return fmt.Sprintf("%d:%02d", t/60, t%60)
}

var containers = map[string]string{"matroska": "MKV", "webm": "WebM", "mp4": "MP4", "mov": "MOV"}

var codecs = map[string]string{
	"h264": "H.264", "hevc": "H.265", "av1": "AV1", "vp9": "VP9", "vp8": "VP8", "vvc": "H.266", "mpeg4": "MPEG-4", "mpeg2video": "MPEG-2", "mpeg1video": "MPEG-1",
	"msmpeg4v3": "DivX 3", "wmv3": "WMV 9", "wmv2": "WMV 8", "vc1": "VC-1", "prores": "ProRes", "mjpeg": "Motion JPEG", "h263": "H.263", "theora": "Theora", "flv1": "Sorenson",
	"aac": "AAC", "ac3": "Dolby Digital", "eac3": "Dolby Digital Plus", "truehd": "Dolby TrueHD", "dts": "DTS", "mp3": "MP3", "mp2": "MP2", "opus": "Opus", "vorbis": "Vorbis", "flac": "FLAC", "alac": "ALAC",
}

func codecName(c string) string {
	if n, ok := codecs[c]; ok {
		return n
	}
	if strings.HasPrefix(c, "pcm_") {
		return "PCM"
	}
	return strings.ToUpper(c)
}

// languages by their codes (ISO 639-2, both forms, and 639-1): English, German.
var languages = func() map[string][2]string {
	out := map[string][2]string{}
	for _, l := range [][3]string{
		{"ger deu de", "German", "Deutsch"}, {"eng en", "English", "Englisch"}, {"fre fra fr", "French", "Französisch"}, {"spa es", "Spanish", "Spanisch"},
		{"ita it", "Italian", "Italienisch"}, {"por pt", "Portuguese", "Portugiesisch"}, {"dut nld nl", "Dutch", "Niederländisch"}, {"jpn ja", "Japanese", "Japanisch"},
		{"rus ru", "Russian", "Russisch"}, {"pol pl", "Polish", "Polnisch"}, {"tur tr", "Turkish", "Türkisch"}, {"cze ces cs", "Czech", "Tschechisch"},
		{"slo slk sk", "Slovak", "Slowakisch"}, {"hun hu", "Hungarian", "Ungarisch"}, {"rum ron ro", "Romanian", "Rumänisch"}, {"gre ell el", "Greek", "Griechisch"},
		{"swe sv", "Swedish", "Schwedisch"}, {"dan da", "Danish", "Dänisch"}, {"nor nob no nb", "Norwegian", "Norwegisch"}, {"fin fi", "Finnish", "Finnisch"},
		{"ukr uk", "Ukrainian", "Ukrainisch"}, {"hrv hr", "Croatian", "Kroatisch"}, {"srp sr", "Serbian", "Serbisch"}, {"bul bg", "Bulgarian", "Bulgarisch"},
		{"chi zho zh", "Chinese", "Chinesisch"}, {"kor ko", "Korean", "Koreanisch"}, {"ara ar", "Arabic", "Arabisch"}, {"heb he", "Hebrew", "Hebräisch"},
		{"hin hi", "Hindi", "Hindi"}, {"tha th", "Thai", "Thailändisch"}, {"vie vi", "Vietnamese", "Vietnamesisch"}, {"ind id", "Indonesian", "Indonesisch"},
	} {
		for _, code := range strings.Fields(l[0]) {
			out[code] = [2]string{l[1], l[2]}
		}
	}
	return out
}()

func (s Settings) language(code string) string {
	code, _, _ = strings.Cut(strings.ToLower(code), "-") // de-DE
	if code == "" || code == "und" || code == "mis" || code == "zxx" {
		return ""
	}
	if n, ok := languages[code]; ok {
		if s.Lang == "de" {
			return n[1]
		}
		return n[0]
	}
	return code
}

func channels(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "Mono"
	case 2:
		return "Stereo"
	case 6:
		return "5.1"
	case 7:
		return "6.1"
	case 8:
		return "7.1"
	}
	return strconv.Itoa(n) + " ch"
}

// joined puts words together, without the empty ones.
func joined(sep string, list ...string) string {
	return strings.Join(slices.DeleteFunc(list, func(x string) bool { return x == "" }), sep)
}

// tracksShown: more tracks than these are only counted.
const tracksShown = 3

// Lines are the facts the settings ask for, without the name.
func (s Settings) Lines(f Film) []Line {
	on := func(fact string) bool { return slices.Contains(s.Show, fact) }
	var out []Line
	add := func(head string, items ...string) {
		items = slices.DeleteFunc(items, func(x string) bool { return x == "" })
		if len(items) > 0 {
			out = append(out, Line{Head: head, Items: items})
		}
	}
	when := func(fact string, text func() string) string {
		if !on(fact) {
			return ""
		}
		return text()
	}
	in := f.Info

	add("",
		when("length", func() string {
			if in.Duration <= 0 {
				return ""
			}
			return Clock(in.Duration, in.Duration >= 3600)
		}),
		when("size", func() string { return s.bytes(f.Size) }),
		when("bitrate", func() string {
			if in.Duration <= 0 {
				return ""
			}
			return s.rate(float64(f.Size) * 8 / in.Duration)
		}),
		when("container", func() string {
			if n, ok := containers[in.Container]; ok {
				return n
			}
			return strings.ToUpper(in.Container)
		}),
		when("date", func() string {
			if s.Lang == "de" {
				return f.Modified.Local().Format("02.01.2006")
			}
			return f.Modified.Local().Format("2006-01-02")
		}),
		when("chapters", func() string {
			switch in.Chapters {
			case 0:
				return ""
			case 1:
				return "1 " + s.word("chapter")
			}
			return strconv.Itoa(in.Chapters) + " " + s.word("chapters")
		}))

	var sound, subs []probe.Stream
	pictures := 0
	for _, t := range in.Streams {
		switch t.Type {
		case "video":
			if pictures++; pictures > 1 {
				continue // a cover, a second angle
			}
			add(s.word("Picture"),
				when("codec", func() string {
					level := ""
					if t.Level != "" {
						level = "L" + strings.TrimSuffix(t.Level, " High tier")
					}
					return joined(" ", codecName(t.Codec), t.Profile, level)
				}),
				when("resolution", func() string {
					if t.Width == 0 || t.Height == 0 {
						return ""
					}
					return strconv.Itoa(t.Width) + "×" + strconv.Itoa(t.Height)
				}),
				when("fps", func() string {
					if t.FPS <= 0 {
						return ""
					}
					return s.number(t.FPS, 3) + " fps"
				}),
				when("colour", func() string {
					depth := ""
					if t.BitDepth > 0 {
						depth = strconv.Itoa(t.BitDepth) + " " + s.word("bit")
					}
					return joined(" ", depth, t.Chroma, t.HDR)
				}))
		case "audio":
			sound = append(sound, t)
		case "subtitle":
			if !t.Chapters {
				subs = append(subs, t)
			}
		}
	}
	if on("sound") {
		var items []string
		for _, t := range sound {
			atmos := ""
			if t.Atmos {
				atmos = "Atmos"
			}
			items = append(items, joined(" ", s.language(t.Lang), codecName(t.Codec), atmos, channels(t.Channels)))
		}
		add(s.word("Sound"), s.short(items)...)
	}
	if on("subtitles") {
		var items []string
		for _, t := range subs {
			l := s.language(t.Lang)
			if l == "" {
				l = codecName(t.Codec)
			}
			if !slices.Contains(items, l) { // forced and full ones of a language
				items = append(items, l)
			}
		}
		if len(items) > 0 {
			add(s.word("Subtitles"), strings.Join(s.short(items), ", "))
		}
	}
	if on("folder") {
		if dir := path.Dir(f.Path); dir != "." && dir != "/" {
			add(s.word("Folder"), dir)
		}
	}
	return out
}

func (s Settings) short(items []string) []string {
	limit := tracksShown
	if len(items) <= limit+1 {
		return items
	}
	return append(slices.Clone(items[:limit]), "+"+strconv.Itoa(len(items)-limit)+" "+s.word("more"))
}
