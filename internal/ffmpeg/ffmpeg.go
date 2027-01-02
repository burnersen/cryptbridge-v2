// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package ffmpeg is the FFmpeg of the program: downloaded on the first
// use, pinned in runtime.json by size and SHA-256 (kit 08 S4), first from
// the own mirror, then from the original; and what the program does with
// it: a film into an MP4 that browsers play, without touching the picture
// (remux.go).
//
// FFmpeg reads the film from the vault through a local address of its own
// (serve.go), so it can jump in a film that sits in a cloud, and writes the
// MP4 into a work folder; the caller puts it into the vault.
package ffmpeg

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"context"
	_ "embed" // runtime.json
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/ulikunitz/xz"
)

//go:embed runtime.json
var runtimeJSON []byte

// Build is one download of FFmpeg, as runtime.json has it.
type Build struct {
	File    string   `json:"file"`
	Size    int64    `json:"size"`
	SHA256  string   `json:"sha256"`
	Version string   `json:"version"`
	Build   string   `json:"build"`  // where the build comes from
	Source  string   `json:"source"` // its source code (GPL)
	URLs    []string `json:"urls"`   // the own mirror first
}

// Pinned is the content of runtime.json.
type Pinned struct {
	Version string           `json:"version"`
	License string           `json:"license"`
	Builds  map[string]Build `json:"builds"`
}

// Runtime returns what runtime.json pins. It is part of the program, so a
// broken file is a broken build (TestRuntimeJSON).
func Runtime() Pinned {
	var f struct {
		FFmpeg Pinned `json:"ffmpeg"`
	}
	if err := json.Unmarshal(runtimeJSON, &f); err != nil {
		panic("runtime.json: " + err.Error())
	}
	return f.FFmpeg
}

// Platform is the key of this computer in runtime.json. Windows on ARM64
// runs the x64 build through Windows' emulation.
func Platform() string { return platformOf(runtime.GOOS, runtime.GOARCH) }

func platformOf(goos, goarch string) string {
	if goos == "windows" {
		return "windows"
	}
	return goos + "-" + goarch
}

// ErrNoBuild: there is no FFmpeg for this computer.
var ErrNoBuild = errors.New("there is no FFmpeg for this computer")

// Tool is the FFmpeg in dir (a folder of its own in the data folder).
type Tool struct {
	dir   string
	build Build
	ok    bool
	exe   string // "ffmpeg" or "ffmpeg.exe"
	fixed string // tests: an FFmpeg that is there already
	mu    sync.Mutex
}

// New gives the FFmpeg kept in dir.
func New(dir string) *Tool {
	b, ok := Runtime().Builds[Platform()]
	return &Tool{dir: dir, build: b, ok: ok, exe: exeName()}
}

func exeName() string {
	if runtime.GOOS == "windows" {
		return "ffmpeg.exe"
	}
	return "ffmpeg"
}

// probeName is ffprobe beside the FFmpeg of exe: "ffprobe" or "ffprobe.exe".
func probeName(exe string) string {
	return "ffprobe" + filepath.Ext(exe)
}

// Fixed is an FFmpeg that is there already, at exe (tests); its ffprobe is
// the one in the same folder, if there is one.
func Fixed(exe string) *Tool { return &Tool{fixed: exe, ok: true, exe: filepath.Base(exe)} }

// Info is what the page shows about FFmpeg.
type Info struct {
	Available bool   `json:"available"` // there is a build for this computer
	Installed bool   `json:"installed"`
	Probe     bool   `json:"probe"` // ffprobe is there too (converting needs it)
	Version   string `json:"version"`
	Size      int64  `json:"size"` // of the download
}

// Info says whether FFmpeg is there and how big the download is.
func (t *Tool) Info() Info {
	_, installed := t.Path()
	_, probe := t.ProbePath()
	return Info{Available: t.ok, Installed: installed, Probe: probe, Version: t.build.Version, Size: t.build.Size}
}

// home is the folder of this version: a new version goes into a new one.
func (t *Tool) home() string {
	return filepath.Join(t.dir, safeName(t.build.Version+"-"+Platform()))
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, s)
}

// marker is written last: a folder without it is an unfinished install.
// probeMarker does the same for ffprobe, which came with 0.35: an install of
// an earlier version has none, and FFmpeg still counts as there.
const (
	marker      = "installed.txt"
	probeMarker = "probe.txt"
)

// sized says whether file has the size written in the marker file.
func sized(file, markerFile string) bool {
	b, err := os.ReadFile(markerFile)
	if err != nil {
		return false
	}
	fi, err := os.Stat(file)
	return err == nil && strconv.FormatInt(fi.Size(), 10) == strings.TrimSpace(string(b))
}

// Path returns the program file, if FFmpeg is installed whole.
func (t *Tool) Path() (string, bool) {
	if t.fixed != "" {
		return t.fixed, true
	}
	if !t.ok {
		return "", false
	}
	exe := filepath.Join(t.home(), t.exe)
	if !sized(exe, filepath.Join(t.home(), marker)) {
		return "", false
	}
	return exe, true
}

// ProbePath returns ffprobe, if it is installed whole beside FFmpeg.
func (t *Tool) ProbePath() (string, bool) {
	if t.fixed != "" {
		p := filepath.Join(filepath.Dir(t.fixed), probeName(t.fixed))
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p, true
		}
		return "", false
	}
	if _, ok := t.Path(); !ok {
		return "", false
	}
	p := filepath.Join(t.home(), probeName(t.exe))
	if !sized(p, filepath.Join(t.home(), probeMarker)) {
		return "", false
	}
	return p, true
}

// writeMarker writes the size of file into markerFile.
func writeMarker(file, markerFile string) error {
	fi, err := os.Stat(file)
	if err != nil {
		return err
	}
	return os.WriteFile(markerFile, []byte(strconv.FormatInt(fi.Size(), 10)+"\n"), 0o600)
}

// Install downloads and unpacks FFmpeg unless it is there, and returns
// the program file. progress gets the bytes loaded so far and in all.
// Nothing half done stays: the archive goes, and the folder counts only
// with its marker.
func (t *Tool) Install(ctx context.Context, progress func(done, total int64)) (string, error) {
	if !t.ok {
		return "", ErrNoBuild
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if exe, ok := t.Path(); ok {
		return exe, nil
	}
	if err := os.MkdirAll(t.dir, 0o700); err != nil {
		return "", err
	}
	archive, err := download(ctx, t.dir, t.build, progress)
	if err != nil {
		return "", err
	}
	defer os.Remove(archive) // ignore the error: the next install overwrites it

	home := t.home()
	fresh := home + ".new"
	_ = os.RemoveAll(fresh) // ignore: a leftover of a broken try; MkdirAll says if it is in the way
	if err := os.MkdirAll(fresh, 0o700); err != nil {
		return "", err
	}
	defer os.RemoveAll(fresh) // ignore the error: gone after the rename anyway
	if err := t.unpack(archive, fresh, t.exe, probeName(t.exe)); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(fresh, t.exe)); err != nil {
		return "", fmt.Errorf("unpack %s: %s is missing in it", t.build.File, t.exe)
	}
	// ffprobe first: the marker of FFmpeg makes the install count.
	if probe := filepath.Join(fresh, probeName(t.exe)); fileThere(probe) {
		if err := writeMarker(probe, filepath.Join(fresh, probeMarker)); err != nil {
			return "", err
		}
	}
	if err := writeMarker(filepath.Join(fresh, t.exe), filepath.Join(fresh, marker)); err != nil {
		return "", err
	}
	_ = os.RemoveAll(home) // ignore: an unfinished install of this version; Rename says if it is in the way
	if err := os.Rename(fresh, home); err != nil {
		return "", err
	}
	t.dropOld(home)
	return filepath.Join(home, t.exe), nil
}

// InstallProbe makes sure ffprobe is there beside FFmpeg (converting with
// CloudForge's core needs it) and returns it. FFmpeg installed by 0.34 or
// earlier has none: then the archive is downloaded once more and only
// ffprobe is taken from it; FFmpeg stays as it is meanwhile.
func (t *Tool) InstallProbe(ctx context.Context, progress func(done, total int64)) (string, error) {
	if p, ok := t.ProbePath(); ok {
		return p, nil
	}
	if t.fixed != "" {
		return "", fmt.Errorf("there is no %s beside %s", probeName(t.fixed), t.fixed)
	}
	if _, ok := t.Path(); !ok {
		if _, err := t.Install(ctx, progress); err != nil {
			return "", err
		}
		if p, ok := t.ProbePath(); ok {
			return p, nil
		}
		return "", fmt.Errorf("unpack %s: %s is missing in it", t.build.File, probeName(t.exe))
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if p, ok := t.ProbePath(); ok { // another call was quicker
		return p, nil
	}
	archive, err := download(ctx, t.dir, t.build, progress)
	if err != nil {
		return "", err
	}
	defer os.Remove(archive) // ignore the error: the next install overwrites it
	home := t.home()
	fresh := filepath.Join(home, "probe.new")
	_ = os.RemoveAll(fresh) // ignore: a leftover of a broken try; MkdirAll says if it is in the way
	if err := os.MkdirAll(fresh, 0o700); err != nil {
		return "", err
	}
	defer os.RemoveAll(fresh) // ignore the error: only what was not moved
	if err := t.unpack(archive, fresh, probeName(t.exe)); err != nil {
		return "", err
	}
	probe := filepath.Join(home, probeName(t.exe))
	if !fileThere(filepath.Join(fresh, probeName(t.exe))) {
		return "", fmt.Errorf("unpack %s: %s is missing in it", t.build.File, probeName(t.exe))
	}
	if err := os.Rename(filepath.Join(fresh, probeName(t.exe)), probe); err != nil {
		return "", err
	}
	if err := writeMarker(probe, filepath.Join(home, probeMarker)); err != nil {
		return "", err
	}
	return probe, nil
}

// unpack takes the programs exes and the license out of archive into dir.
func (t *Tool) unpack(archive, dir string, exes ...string) error {
	var err error
	if strings.HasSuffix(t.build.File, ".zip") {
		err = unzip(archive, dir, exes...)
	} else {
		err = untarXZ(archive, dir, exes...)
	}
	if err != nil {
		return fmt.Errorf("unpack %s: %w", t.build.File, err)
	}
	return nil
}

func fileThere(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// OlderInstalled says whether an earlier version is installed whole while
// this one is not: an update of the program moved the pin (0.38.1: 9.0.2 to
// 9.1). The user said yes to FFmpeg once, so the server fetches the new one
// by itself (0.38.3, the user's server: no preview picture of a new film
// came until FFmpeg was installed again by hand).
func (t *Tool) OlderInstalled() bool {
	if t.fixed != "" || !t.ok {
		return false
	}
	if _, ok := t.Path(); ok {
		return false
	}
	entries, err := os.ReadDir(t.dir)
	if err != nil {
		return false
	}
	home := t.home()
	for _, e := range entries {
		dir := filepath.Join(t.dir, e.Name())
		if e.IsDir() && dir != home && sized(filepath.Join(dir, t.exe), filepath.Join(dir, marker)) {
			return true
		}
	}
	return false
}

// dropOld removes other versions and leftovers in the folder of FFmpeg.
func (t *Tool) dropOld(keep string) {
	entries, err := os.ReadDir(t.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if p := filepath.Join(t.dir, e.Name()); p != keep {
			_ = os.RemoveAll(p) // ignore: tried again after the next install
		}
	}
}

// wanted says which files of the archive are kept: the programs exes and
// the license, from the folder bin and the top folder of the archive.
func wanted(name string, exes ...string) (string, bool) {
	name = strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(name, `\`, "/")), "/")
	parts := strings.Split(name, "/")
	switch {
	case len(parts) == 3 && parts[1] == "bin" && slices.Contains(exes, parts[2]):
		return parts[2], true
	case len(parts) == 2 && (parts[1] == "LICENSE" || parts[1] == "LICENSE.txt"):
		return "LICENSE.txt", true
	}
	return "", false
}

// maxUnpacked keeps a damaged archive from filling the disk.
const maxUnpacked = 1 << 30

func unzip(archive, dir string, exes ...string) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer r.Close() // read only
	for _, f := range r.File {
		name, ok := wanted(f.Name, exes...)
		if !ok || f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = writeOut(filepath.Join(dir, name), rc)
		_ = rc.Close() // ignore: read only
		if err != nil {
			return err
		}
	}
	return nil
}

func untarXZ(archive, dir string, exes ...string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close() // read only
	x, err := xz.NewReader(bufio.NewReaderSize(f, 1<<20))
	if err != nil {
		return err
	}
	tr := tar.NewReader(x)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name, ok := wanted(h.Name, exes...)
		if !ok || h.Typeflag != tar.TypeReg {
			continue
		}
		if err := writeOut(filepath.Join(dir, name), tr); err != nil {
			return err
		}
	}
}

func writeOut(target string, r io.Reader) error {
	out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(r, maxUnpacked+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxUnpacked {
		err = errors.New("a file in the archive is too large")
	}
	return err
}
