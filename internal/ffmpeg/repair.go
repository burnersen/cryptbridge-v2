// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/burnersen/CryptCentral/internal/repair"
)

// Films that stutter, run away from their sound or show nothing on some
// devices (0.44.4 for the order of the pictures, 0.46 for the rest). How a
// fault is proved and put right without encoding is the package repair;
// this file runs FFmpeg and ffprobe for it and hands it films of a vault.

// runner runs exe for the package repair; idle: at the lowest priority (what
// nobody waits for in front of the page).
func runner(exe string, idle bool) repair.Runner {
	return func(ctx context.Context, args []string, line func(stderr bool, l string)) error {
		out, errs := &lines{to: func(l string) { line(false, l) }}, &lines{to: func(l string) { line(true, l) }}
		err := runChild(ctx, childOptions{Stdout: out, Stderr: errs, Silence: silence, Idle: idle}, exe, args...)
		out.end()
		errs.end()
		return err
	}
}

// lines hands what a program writes on line by line. runChild has one
// writer per stream and has ended before end is called.
type lines struct {
	to   func(string)
	rest []byte
}

// longest: what is longer is no line of FFmpeg's.
const longest = 1 << 20

func (w *lines) Write(b []byte) (int, error) {
	w.rest = append(w.rest, b...)
	for {
		i := bytes.IndexByte(w.rest, '\n')
		if i < 0 {
			break
		}
		w.to(strings.TrimSpace(string(w.rest[:i])))
		w.rest = w.rest[i+1:]
	}
	if len(w.rest) > longest {
		w.rest = nil
	}
	return len(b), nil
}

func (w *lines) end() {
	if len(w.rest) > 0 {
		w.to(strings.TrimSpace(string(w.rest)))
		w.rest = nil
	}
}

// repairTools are the two programs; not ok: FFmpeg or ffprobe is missing.
func (t *Tool) repairTools(idle bool) (repair.Tools, bool) {
	exe, ok := t.Path()
	probe, okProbe := t.ProbePath()
	if !ok || !okProbe {
		return repair.Tools{}, false
	}
	return repair.Tools{FFmpeg: runner(exe, idle), FFprobe: runner(probe, idle)}, true
}

// inPieces lets the program ask for a film of a vault by the megabyte
// (frame.go): of the seconds looked at, nothing much behind them is read.
func inPieces(run repair.Runner) repair.Runner {
	return func(ctx context.Context, args []string, line func(stderr bool, l string)) error {
		return run(ctx, append([]string{"-request_size", "1048576"}, args...), line)
	}
}

// Film is a film of a vault for Look.
type Film struct {
	Name    string
	Open    Opener
	ModTime time.Time
	Data    io.ReaderAt // the film itself, for the place of its index (nil: not looked at)
	Size    int64
	// Pictures: also look at the pictures themselves (doubled, missing).
	Pictures bool
}

// Look says what is wrong with a film of a vault. It reads a few seconds at
// three places.
func (t *Tool) Look(ctx context.Context, f Film) (repair.Report, error) {
	tools, ok := t.repairTools(false)
	if !ok {
		return repair.Report{}, ErrNotInstalled
	}
	src, stop, err := serve(f.Open, f.ModTime)
	if err != nil {
		return repair.Report{}, err
	}
	defer stop()
	tools = repair.Tools{FFmpeg: inPieces(tools.FFmpeg), FFprobe: inPieces(tools.FFprobe)}
	return repair.Look(ctx, tools, repair.Film{Src: src, Name: f.Name, Data: f.Data, Size: f.Size, Pictures: f.Pictures})
}

// Repair writes a copy of a film of a vault without these faults at dst;
// r is what Look found. With an error there is no good copy.
func (t *Tool) Repair(ctx context.Context, f Film, r repair.Report, faults []repair.Fault, dst string, progress func(float64)) error {
	tools, ok := t.repairTools(true)
	if !ok {
		return ErrNotInstalled
	}
	src, stop, err := serve(f.Open, f.ModTime)
	if err != nil {
		return err
	}
	defer stop()
	return repair.Repair(ctx, tools, r, faults, src, dst, progress)
}

// Mend looks at a film in a work folder and puts right what is proved: every
// fault, or only those of which. begin is called before the first repair.
// The repaired copy takes the place of file only when it is whole; with an
// error file is as it was. report is what the film is like then (pictures:
// repair.Film.Pictures).
func (t *Tool) Mend(ctx context.Context, file string, which []repair.Fault, pictures bool, begin func()) (mended []repair.Fault, report repair.Report, err error) {
	if !repair.Known(file) {
		return nil, report, nil
	}
	tools, ok := t.repairTools(true)
	if !ok { // an FFmpeg of 0.34 or earlier has no ffprobe: the order can be told without it
		if which == nil || slices.Contains(which, repair.Order) {
			mended, err = t.mendOrder(ctx, file, begin)
		}
		return mended, report, err
	}
	look := func() (repair.Report, error) {
		return repair.Look(ctx, tools, repair.Film{Src: file, Name: file, Pictures: pictures})
	}
	if report, err = look(); err != nil {
		return nil, report, err
	}
	faults := report.Proved()
	if which != nil {
		faults = slices.DeleteFunc(faults, func(f repair.Fault) bool { return !slices.Contains(which, f) })
	}
	if len(faults) == 0 {
		return nil, report, nil
	}
	begin()
	ext := filepath.Ext(file)
	work := strings.TrimSuffix(file, ext) + ".mended" + strings.ToLower(ext)
	defer os.Remove(work) // ignore the error: it took the place of file, or goes with the work folder
	if err := repair.Repair(ctx, tools, report, faults, file, work, nil); err != nil {
		return nil, report, err
	}
	if err := os.Rename(work, file); err != nil {
		return nil, report, err
	}
	if pictures {
		// Doubled pictures can be told only once the times are right.
		if report, err = look(); err != nil {
			return faults, repair.Report{}, err
		}
	}
	return faults, report, nil
}

// mendOrder is Mend for the order of the pictures alone.
func (t *Tool) mendOrder(ctx context.Context, file string, begin func()) ([]repair.Fault, error) {
	if !repair.MayLoseOrder(file) || !t.lost(ctx, file) {
		return nil, nil
	}
	begin()
	before, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	ext := filepath.Ext(file)
	work := strings.TrimSuffix(file, ext) + ".mended" + strings.ToLower(ext)
	defer os.Remove(work) // ignore the error: it took the place of file, or goes with the work folder
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-nostats", "-progress", "pipe:1", "-y", "-i", file,
		"-map", "0:v", "-map", "0:a?", "-map", "0:s?", "-c", "copy"}
	if strings.EqualFold(ext, ".mp4") || strings.EqualFold(ext, ".m4v") || strings.EqualFold(ext, ".mov") {
		args = append(args, "-movflags", "+faststart")
	}
	if err := t.run(ctx, withOrder(append(args, work)), 0, nil); err != nil {
		return nil, err
	}
	after, err := os.Stat(work)
	if err != nil {
		return nil, err
	}
	// The same pictures and the same sound: about the same size.
	if after.Size() < before.Size()/10*9 {
		return nil, errors.New("the repaired film is not whole")
	}
	if t.lost(ctx, work) {
		return nil, errors.New("the pictures are still in the wrong order")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return []repair.Fault{repair.Order}, os.Rename(work, file)
}

// lost says whether the order of the pictures of src (a file or an address
// of serve) got lost. A film that cannot be looked at counts as sound.
func (t *Tool) lost(ctx context.Context, src string) bool {
	exe, ok := t.Path()
	return ok && repair.OrderLost(ctx, runner(exe, false), src)
}

// OrderLost is lost for a film of a vault: the player asks it, which has no
// time for more.
func (t *Tool) OrderLost(ctx context.Context, open Opener, modTime time.Time) (bool, error) {
	src, stop, err := serve(open, modTime)
	if err != nil {
		return false, err
	}
	defer stop()
	return t.lost(ctx, src), nil
}

// withOrder gives FFmpeg's arguments the filter that puts the pictures back
// in order; the last argument is the file that is written.
func withOrder(args []string) []string {
	return slices.Insert(slices.Clone(args), len(args)-1, "-bsf:v:0", repair.OrderFilter)
}
