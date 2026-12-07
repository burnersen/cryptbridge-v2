// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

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

// Fixed is an FFmpeg that is there already, at exe (tests).
func Fixed(exe string) *Tool { return &Tool{fixed: exe, ok: true, exe: filepath.Base(exe)} }

// Info is what the page shows about FFmpeg.
type Info struct {
	Available bool   `json:"available"` // there is a build for this computer
	Installed bool   `json:"installed"`
	Version   string `json:"version"`
	Size      int64  `json:"size"` // of the download
}

// Info says whether FFmpeg is there and how big the download is.
func (t *Tool) Info() Info {
	_, installed := t.Path()
	return Info{Available: t.ok, Installed: installed, Version: t.build.Version, Size: t.build.Size}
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
const marker = "installed.txt"

// Path returns the program file, if FFmpeg is installed whole.
func (t *Tool) Path() (string, bool) {
	if t.fixed != "" {
		return t.fixed, true
	}
	if !t.ok {
		return "", false
	}
	home := t.home()
	b, err := os.ReadFile(filepath.Join(home, marker))
	if err != nil {
		return "", false
	}
	exe := filepath.Join(home, t.exe)
	fi, err := os.Stat(exe)
	if err != nil || strconv.FormatInt(fi.Size(), 10) != strings.TrimSpace(string(b)) {
		return "", false
	}
	return exe, true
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
	if strings.HasSuffix(t.build.File, ".zip") {
		err = unzip(archive, fresh, t.exe)
	} else {
		err = untarXZ(archive, fresh, t.exe)
	}
	if err != nil {
		return "", fmt.Errorf("unpack %s: %w", t.build.File, err)
	}
	fi, err := os.Stat(filepath.Join(fresh, t.exe))
	if err != nil {
		return "", fmt.Errorf("unpack %s: %s is missing in it", t.build.File, t.exe)
	}
	if err := os.WriteFile(filepath.Join(fresh, marker), []byte(strconv.FormatInt(fi.Size(), 10)+"\n"), 0o600); err != nil {
		return "", err
	}
	_ = os.RemoveAll(home) // ignore: an unfinished install of this version; Rename says if it is in the way
	if err := os.Rename(fresh, home); err != nil {
		return "", err
	}
	t.dropOld(home)
	return filepath.Join(home, t.exe), nil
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

// wanted says which files of the archive are kept: the program and the
// license, from the folder bin and the top folder of the archive.
func wanted(name, exe string) (string, bool) {
	name = strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(name, `\`, "/")), "/")
	parts := strings.Split(name, "/")
	switch {
	case len(parts) == 3 && parts[1] == "bin" && parts[2] == exe:
		return exe, true
	case len(parts) == 2 && (parts[1] == "LICENSE" || parts[1] == "LICENSE.txt"):
		return "LICENSE.txt", true
	}
	return "", false
}

// maxUnpacked keeps a damaged archive from filling the disk.
const maxUnpacked = 1 << 30

func unzip(archive, dir, exe string) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer r.Close() // read only
	for _, f := range r.File {
		name, ok := wanted(f.Name, exe)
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

func untarXZ(archive, dir, exe string) error {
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
		name, ok := wanted(h.Name, exe)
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
