// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ytdlp

import (
	"archive/zip"
	"context"
	_ "embed" // deno.json
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/burnersen/CryptCentral/internal/ffmpeg"
)

// YouTube hides the addresses of its videos behind JavaScript. yt-dlp
// brings the scripts that solve this, but not the program that runs them;
// without one YouTube offers few formats or none. Deno is the one yt-dlp
// recommends: it runs these scripts without access to files and network.
// It is pinned as FFmpeg is (deno.json: size and SHA-256, first the own
// mirror), because it need not be the newest.

//go:embed deno.json
var denoJSON []byte

// denoPinned returns what deno.json pins. It is part of the program, so a
// broken file is a broken build (TestDenoJSON).
func denoPinned() ffmpeg.Pinned {
	var f struct {
		Deno ffmpeg.Pinned `json:"deno"`
	}
	if err := json.Unmarshal(denoJSON, &f); err != nil {
		panic("deno.json: " + err.Error())
	}
	return f.Deno
}

// Deno is the JavaScript runtime for yt-dlp, in a folder of its own.
type Deno struct {
	dir   string
	build ffmpeg.Build
	ok    bool // there is a build for this computer
	mu    sync.Mutex
}

// NewDeno is the Deno kept in dir.
func NewDeno(dir string) *Deno {
	b, ok := denoPinned().Builds[runtime.GOOS+"-"+runtime.GOARCH]
	return &Deno{dir: dir, build: b, ok: ok}
}

// NoDeno is a computer without one (tests).
func NoDeno() *Deno { return &Deno{} }

func (d *Deno) exe() string {
	name := "deno"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(d.home(), name)
}

func (d *Deno) home() string   { return filepath.Join(d.dir, d.build.Version) }
func (d *Deno) marker() string { return filepath.Join(d.home(), "installed.txt") }

// Path returns the program file, if this version is installed whole: the
// marker, written last, has its size.
func (d *Deno) Path() (string, bool) {
	if !d.ok {
		return "", false
	}
	b, err := os.ReadFile(d.marker())
	if err != nil {
		return "", false
	}
	fi, err := os.Stat(d.exe())
	return d.exe(), err == nil && strconv.FormatInt(fi.Size(), 10) == strings.TrimSpace(string(b))
}

// needsJS says whether u is a site yt-dlp needs a JavaScript runtime for.
func needsJS(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	for _, site := range []string{"youtube.com", "youtu.be", "youtube-nocookie.com"} {
		if host == site || strings.HasSuffix(host, "."+site) {
			return true
		}
	}
	return false
}

// For gives the Deno for the video at u: the installed one, or, for a site
// that needs it, a freshly downloaded one. "" without an error: this site
// goes without, or there is none for this computer.
func (d *Deno) For(ctx context.Context, u *url.URL, progress func(done, total int64)) (string, error) {
	if exe, ok := d.Path(); ok {
		return exe, nil
	}
	if !d.ok || !needsJS(u) {
		return "", nil
	}
	return d.install(ctx, progress)
}

func (d *Deno) install(ctx context.Context, progress func(done, total int64)) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if exe, ok := d.Path(); ok { // another job was quicker
		return exe, nil
	}
	if err := os.MkdirAll(d.dir, 0o700); err != nil {
		return "", err
	}
	archive, err := ffmpeg.Download(ctx, d.dir, d.build, progress)
	if err != nil {
		return "", err
	}
	defer os.Remove(archive)   // ignore the error: the next install overwrites it
	_ = os.RemoveAll(d.home()) // ignore: an unfinished install; MkdirAll and the write say if it is in the way
	if err := os.MkdirAll(d.home(), 0o700); err != nil {
		return "", err
	}
	size, err := unzipOne(archive, filepath.Base(d.exe()), d.exe())
	if err != nil {
		return "", fmt.Errorf("unpack %s: %w", d.build.File, err)
	}
	if err := os.WriteFile(d.marker(), []byte(strconv.FormatInt(size, 10)+"\n"), 0o600); err != nil {
		return "", err
	}
	d.dropOld()
	return d.exe(), nil
}

// dropOld removes the versions before this one.
func (d *Deno) dropOld() {
	entries, err := os.ReadDir(d.dir)
	if err != nil {
		return // tried again with the next version
	}
	for _, e := range entries {
		if e.IsDir() && e.Name() != d.build.Version {
			_ = os.RemoveAll(filepath.Join(d.dir, e.Name())) // ignore: tried again with the next version
		}
	}
}

// denoMax keeps a damaged archive from filling the disk.
const denoMax = 1 << 30

// unzipOne writes the file name of the archive to target and gives its size.
func unzipOne(archive, name, target string) (int64, error) {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return 0, err
	}
	defer r.Close() // read only
	for _, f := range r.File {
		if f.Name != name {
			continue
		}
		in, err := f.Open()
		if err != nil {
			return 0, err
		}
		defer in.Close() // read only
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o700)
		if err != nil {
			return 0, err
		}
		n, err := io.Copy(out, io.LimitReader(in, denoMax+1))
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err == nil && n > denoMax {
			err = errors.New("the file is larger than expected")
		}
		return n, err
	}
	return 0, errors.New(name + " is missing in it")
}
