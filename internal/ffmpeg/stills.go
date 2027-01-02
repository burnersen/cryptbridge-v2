// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

// Stills: many pictures of one film, each with the second it really stands
// at, for the overview of a film (package sheet). One short FFmpeg run per
// picture, as Frame: a run that reads the film from start to end would load
// all of it from the cloud.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"regexp"
	"strconv"
	"time"
)

// Still is one picture of a film.
type Still struct {
	At   float64 // where it really stands: a key frame lies before the second asked for
	JPEG []byte
}

// Stills is a film opened for its pictures. Safe for several at once.
type Stills struct {
	exe  string
	src  string
	stop func()
}

// OpenStills opens the film; Close it when every picture is there.
func (t *Tool) OpenStills(open Opener, modTime time.Time) (*Stills, error) {
	exe, ok := t.Path()
	if !ok {
		return nil, ErrNotInstalled
	}
	src, stop, err := serve(open, modTime)
	if err != nil {
		return nil, err
	}
	return &Stills{exe: exe, src: src, stop: stop}, nil
}

// Close ends the reading of the film.
func (s *Stills) Close() { s.stop() }

// StillAsk is which picture, and how.
type StillAsk struct {
	At    float64 // second
	Width int     // of the picture, as it is shown (not square pixels, turned films)
	Exact bool    // the picture of this very second; else the key frame before it, which costs a tenth
	HDR   bool    // bring the bright colours of HDR10 and HLG down to a normal screen
}

// toneMap brings PQ and HLG to the colours of a normal screen; without it
// such a picture is grey and pale.
const toneMap = "zscale=t=linear:npl=203,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=mobius:desat=0,zscale=t=bt709:m=bt709:r=pc,"

func stillArgs(src string, a StillAsk) []string {
	args := []string{"-hide_banner", "-nostats", "-loglevel", "info", "-threads", "2"}
	if !a.Exact {
		args = append(args, "-noaccurate_seek")
	}
	args = append(args, "-copyts", "-start_at_zero")
	if a.At > 0 {
		args = append(args, "-ss", strconv.FormatFloat(a.At, 'f', 3, 64))
	}
	// Small requests to the local address: with 1 MB each (Frame) nearly
	// every picture reached into a second piece of the cloud, 69 MB instead
	// of 36 for the 20 pictures of a film of 540 MB.
	args = append(args, "-request_size", "131072", "-i", src, "-map", "0:v:0", "-frames:v", "1", "-an", "-sn", "-dn", "-fps_mode", "passthrough")
	tone := ""
	if a.HDR {
		tone = toneMap
	}
	// First the pixels square, then the size: a DVD is 720 wide and shown wider.
	return append(args,
		"-vf", "showinfo=checksum=0,scale='trunc(iw*sar/2)*2':ih:flags=bilinear,setsar=1,scale="+strconv.Itoa(a.Width)+":-2:flags=bicubic,"+tone+"format=yuvj420p",
		"-q:v", "3", "-f", "image2pipe", "-c:v", "mjpeg", "pipe:1")
}

// shownAt finds the time of the picture in the line of showinfo.
var shownAt = regexp.MustCompile(`\[Parsed_showinfo[^\n]*? n: *0 [^\n]*?pts_time:(-?[0-9.]+)`)

// At gives one picture. Without its colours brought down when FFmpeg
// cannot do that for this film.
func (s *Stills) At(ctx context.Context, a StillAsk) (Still, error) {
	still, err := s.at(ctx, a)
	var failed *Failed
	if a.HDR && ctx.Err() == nil && (errors.As(err, &failed) || errors.Is(err, ErrNoFrame)) {
		a.HDR = false
		still, err = s.at(ctx, a)
	}
	return still, err
}

func (s *Stills) at(ctx context.Context, a StillAsk) (Still, error) {
	var out bytes.Buffer
	said := &tail{max: 256 << 10}
	if err := runChild(ctx, childOptions{Stdout: &out, Stderr: said, Silence: silence, Idle: true}, s.exe, stillArgs(s.src, a)...); err != nil {
		return Still{}, &Failed{Err: err, Output: said.String()}
	}
	if out.Len() < 100 {
		return Still{}, ErrNoFrame
	}
	still := Still{At: a.At, JPEG: out.Bytes()}
	if m := shownAt.FindStringSubmatch(said.String()); m != nil {
		if at, err := strconv.ParseFloat(m[1], 64); err == nil {
			still.At = max(at, 0)
		}
	}
	return still, nil
}

// WebP makes a WebP of a picture (PNG, JPEG): half the size of a JPEG, and
// Go has nothing of its own that writes one.
func (t *Tool) WebP(ctx context.Context, picture []byte, quality int) ([]byte, error) {
	exe, ok := t.Path()
	if !ok {
		return nil, ErrNotInstalled
	}
	src, stop, err := serve(func() (io.ReadSeekCloser, error) {
		return struct {
			*bytes.Reader
			io.Closer
		}{bytes.NewReader(picture), io.NopCloser(nil)}, nil
	}, time.Time{})
	if err != nil {
		return nil, err
	}
	defer stop()
	var out bytes.Buffer
	errs := &tail{max: 4 << 10}
	args := []string{"-hide_banner", "-nostats", "-loglevel", "error", "-f", "image2pipe", "-i", src, "-frames:v", "1",
		"-c:v", "libwebp", "-quality", strconv.Itoa(quality), "-compression_level", "6", "-f", "webp", "pipe:1"}
	if err := runChild(ctx, childOptions{Stdout: &out, Stderr: errs, Silence: silence, Idle: true}, exe, args...); err != nil {
		return nil, &Failed{Err: err, Output: errs.String()}
	}
	if out.Len() < 100 {
		return nil, ErrNoFrame
	}
	return out.Bytes(), nil
}
