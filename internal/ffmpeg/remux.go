// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/burnersen/CryptCentral/internal/probe"
)

// The rules of the first CryptBridge and vault-player (kit 12, FFmpeg): the
// picture is copied as it is; a sound browsers play in an MP4 is copied,
// any other becomes AAC (since 0.29 every sound becomes AAC, see Sound); text subtitles become mov_text, picture subtitles
// stay out; H.265 gets the tag hvc1 (Safari plays it only with it); the
// index goes to the front (+faststart), so playing starts at once.

// browserAudio: sound that browsers play in an MP4.
var browserAudio = map[string]bool{"aac": true, "mp3": true, "opus": true, "flac": true}

// textSubtitles: subtitles an MP4 can keep as text.
var textSubtitles = map[string]bool{"subrip": true, "ass": true, "ssa": true, "webvtt": true, "mov_text": true, "text": true}

// The formats a film can be packed into without encoding its picture.
const (
	FormatMP4 = "mp4" // plays everywhere; every sound becomes AAC, picture subtitles stay out
	FormatMKV = "mkv" // keeps every sound track and all subtitles as they are (mkv.go)
)

// NameAs is the name of the film made of name in format: the same name with
// the ending of the format.
func NameAs(name, format string) string {
	return strings.TrimSuffix(name, path.Ext(name)) + "." + format
}

// The sound of an MP4 (0.29, asked by the user: an MP4 that every player
// plays): every sound track becomes AAC, 5.1 or stereo or both, as the
// user chose. A track that is AAC in the wanted form already is copied.
const (
	SoundSurround = "surround" // AAC 5.1 when the film has more than two channels, else stereo
	SoundStereo   = "stereo"   // AAC stereo
	SoundBoth     = "both"     // every stereo track first (Apple asks so), then the 5.1 tracks
)

// KnownSound reports whether s is one of the choices ("" counts as both).
func KnownSound(s string) bool {
	return s == "" || s == SoundSurround || s == SoundStereo || s == SoundBoth
}

// remuxArgs are FFmpeg's arguments that turn src into an MP4 at dst. A
// film whose tracks are unknown (an AVI, for example) keeps its first
// picture and every sound, the sound as AAC.
func remuxArgs(info probe.Info, src, dst, sound string) []string {
	if sound == "" {
		sound = SoundBoth
	}
	args := []string{"-hide_banner", "-nostats", "-progress", "pipe:1", "-y", "-i", src, "-map", "0:v:0"}
	if !info.Known {
		args = append(args, "-map", "0:a?", "-c:v", "copy", "-c:a", "aac", "-b:a", "192k")
		if sound == SoundStereo {
			args = append(args, "-ac", "2")
		}
		return append(args, "-max_muxing_queue_size", "4096", "-movflags", "+faststart", "-f", "mp4", dst)
	}
	var audio, subs []probe.Stream
	var video *probe.Stream
	for i, s := range info.Streams {
		switch s.Type {
		case "video":
			if video == nil {
				video = &info.Streams[i]
			}
		case "audio":
			audio = append(audio, s)
		case "subtitle":
			if !s.Chapters { // FFmpeg does not count the names of chapters as subtitles
				subs = append(subs, s)
			}
		}
	}
	o := 0 // the sound tracks of the MP4
	// One default sound track: the first made in the language of the
	// film's default one (or of its first). Two default tracks left Apple's
	// player without any sound.
	def := 0
	for i, s := range audio {
		if s.Default {
			def = i
			break
		}
	}
	// hasStereo: the film has a stereo track in the language of track i
	// already (an MP4 converted before): no second one is made.
	hasStereo := func(i int) bool {
		for j, x := range audio {
			if j != i && x.Lang != "" && x.Lang == audio[i].Lang && x.Channels > 0 && x.Channels <= 2 {
				return true
			}
		}
		return false
	}
	marked := false
	emit := func(i int, stereo bool) {
		s := audio[i]
		n := strconv.Itoa(o)
		many := s.Channels > 2
		args = append(args, "-map", "0:a:"+strconv.Itoa(i))
		switch {
		case stereo && s.Codec == "aac" && !many, !stereo && s.Codec == "aac" && s.Channels == 6:
			args = append(args, "-c:a:"+n, "copy")
		case stereo:
			args = append(args, "-filter:a:"+n, alignSound, "-c:a:"+n, "aac", "-ac:a:"+n, "2", "-b:a:"+n, "192k")
		default:
			args = append(args, "-filter:a:"+n, alignSound, "-c:a:"+n, "aac", "-ac:a:"+n, "6", "-b:a:"+n, "384k")
		}
		if stereo && many && sound == SoundBoth {
			args = append(args, "-metadata:s:a:"+n, "title=Stereo")
		}
		args = appendLang(args, "a:"+n, s.Lang)
		v := "0"
		if !marked && s.Lang == audio[def].Lang {
			v, marked = "default", true
		}
		args = append(args, "-disposition:a:"+n, v)
		o++
	}
	// Stereo first: the first sound is what Apple's player and every simple
	// player take; 5.1 follows for players that let one choose.
	for i, s := range audio {
		if s.Channels <= 2 || (sound != SoundSurround && !hasStereo(i)) {
			emit(i, true)
		}
	}
	for i, s := range audio {
		if s.Channels > 2 && sound != SoundStereo {
			emit(i, false)
		}
	}
	k := 0
	for i, s := range subs {
		if !textSubtitles[s.Codec] {
			continue
		}
		args = append(args, "-map", "0:s:"+strconv.Itoa(i), "-c:s:"+strconv.Itoa(k), "mov_text")
		args = appendLang(args, "s:"+strconv.Itoa(k), s.Lang)
		// No subtitle shows by itself: Safari switched a default one on
		// next to the player's own.
		args = append(args, "-disposition:s:"+strconv.Itoa(k), "0")
		k++
	}
	args = append(args, "-c:v", "copy")
	if video != nil && video.Codec == "hevc" {
		args = append(args, "-tag:v", "hvc1")
	}
	return append(args, "-max_muxing_queue_size", "4096", "-movflags", "+faststart", "-f", "mp4", dst)
}

// alignSound pads or cuts an encoded sound track to begin with the
// picture: a sound that begins later in the film (a delay, common in MKV
// files) would otherwise rely on the MP4's edit list, which not every
// player honours.
const alignSound = "aresample=async=1:first_pts=0"

// appendLang sets the language of an output track in the form MP4 keeps
// (ISO 639-2, three letters). FFmpeg reads the BCP 47 language of newer
// Matroska files ("de"), which an MP4 cannot hold: without this the track
// would end up "und", without a language.
func appendLang(args []string, track, lang string) []string {
	if l := iso639(lang); l != "" {
		args = append(args, "-metadata:s:"+track, "language="+l)
	}
	return args
}

var twoLetters = map[string]string{
	"de": "ger", "en": "eng", "fr": "fre", "es": "spa", "it": "ita", "nl": "dut", "pt": "por", "pl": "pol",
	"ru": "rus", "tr": "tur", "ja": "jpn", "ko": "kor", "zh": "chi", "sv": "swe", "da": "dan", "no": "nor",
	"nb": "nob", "fi": "fin", "cs": "cze", "hu": "hun", "el": "gre", "ar": "ara", "he": "heb", "hi": "hin",
	"uk": "ukr", "ro": "rum", "hr": "hrv", "sr": "srp", "bg": "bul", "sk": "slo", "sl": "slv", "th": "tha",
	"vi": "vie", "id": "ind", "fa": "per", "ca": "cat", "is": "ice", "et": "est", "lv": "lav", "lt": "lit",
}

// iso639 turns "de", "de-DE" or "ger" into "ger"; "" for none or "und".
func iso639(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if i := strings.IndexAny(lang, "-_"); i > 0 {
		lang = lang[:i]
	}
	if len(lang) == 2 {
		return twoLetters[lang]
	}
	if len(lang) == 3 && lang != "und" && lang != "zxx" && lang != "mis" && lang != "mul" {
		return lang
	}
	return ""
}

// ErrNotInstalled: FFmpeg has not been downloaded yet.
var ErrNotInstalled = errors.New("FFmpeg is not installed")

// Failed is FFmpeg's own error, with the end of what it said.
type Failed struct {
	Err    error
	Output string
}

func (f *Failed) Error() string {
	if f.Output == "" {
		return f.Err.Error()
	}
	return f.Err.Error() + ": " + f.Output
}

func (f *Failed) Unwrap() error { return f.Err }

// silence: FFmpeg reports its progress twice a second; this long without
// a word means it hangs (a cloud that does not answer, for example).
const silence = 5 * time.Minute

// Remux packs the film that open reads into format at dst (kept only when
// FFmpeg finished it). sound is only for an MP4: an MKV keeps the sound as it
// is. progress gets the share done, 0 to 1.
func (t *Tool) Remux(ctx context.Context, open Opener, modTime time.Time, info probe.Info, format, sound, dst string, progress func(float64)) error {
	exe, ok := t.Path()
	if !ok {
		return ErrNotInstalled
	}
	src, stop, err := serve(open, modTime)
	if err != nil {
		return err
	}
	defer stop()
	out := &tail{max: 4 << 10}
	prog := &progressWriter{duration: info.Duration, fn: progress, err: out}
	var args []string
	if format == FormatMKV {
		args = mkvArgs(t.withStreams(ctx, info, src), src, dst)
	} else {
		args = remuxArgs(info, src, dst, sound)
	}
	if t.lost(ctx, src) {
		args = withOrder(args)
	}
	err = runChild(ctx, childOptions{Stdout: prog, Stderr: out, Silence: silence, Stop: ffmpegStop, Idle: true}, exe, args...)
	if err == nil {
		if fi, serr := os.Stat(dst); serr != nil || fi.Size() == 0 {
			err = errors.New("ffmpeg wrote no file")
		}
	}
	if err != nil {
		_ = os.Remove(dst) // ignore: nothing half done stays; the work folder goes too
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &Failed{Err: err, Output: out.String()}
	}
	return nil
}

// progressWriter reads FFmpeg's -progress lines (key=value) and its
// "Duration:" when the header gave none.
type progressWriter struct {
	duration float64
	fn       func(float64)
	err      *tail
	line     []byte
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.line = append(p.line, b...)
	for {
		i := bytes.IndexByte(p.line, '\n')
		if i < 0 {
			break
		}
		p.read(strings.TrimSpace(string(p.line[:i])))
		p.line = p.line[i+1:]
	}
	if len(p.line) > 4096 {
		p.line = p.line[:0]
	}
	return len(b), nil
}

func (p *progressWriter) read(line string) {
	key, value, ok := strings.Cut(line, "=")
	if !ok || p.fn == nil {
		return
	}
	dur := p.duration
	if dur <= 0 && p.err != nil {
		dur = p.err.duration()
	}
	switch key {
	case "out_time_us", "out_time_ms": // both are microseconds
		us, err := strconv.ParseInt(value, 10, 64)
		if err != nil || dur <= 0 || us < 0 {
			return
		}
		p.fn(min(float64(us)/1e6/dur, 1))
	case "progress":
		if value == "end" {
			p.fn(1)
		}
	}
}

// tail keeps the end of what FFmpeg says, for the log, and the duration
// it names.
type tail struct {
	mu  sync.Mutex
	max int
	buf []byte
	dur float64
}

var durationLine = regexp.MustCompile(`Duration: (\d+):(\d\d):(\d\d(?:\.\d+)?)`)

// durationIn is the length FFmpeg says of its input, 0 when it does not.
func durationIn(out []byte) float64 {
	m := durationLine.FindSubmatch(out)
	if m == nil {
		return 0
	}
	h, _ := strconv.Atoi(string(m[1]))           // ignore: the pattern has digits only
	mi, _ := strconv.Atoi(string(m[2]))          // ignore: same
	s, _ := strconv.ParseFloat(string(m[3]), 64) // ignore: same
	return float64(h*3600+mi*60) + s
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if t.dur == 0 {
		t.dur = durationIn(t.buf)
	}
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(b), nil
}

func (t *tail) duration() float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.dur
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(strings.ReplaceAll(string(t.buf), "\r", ""))
}
