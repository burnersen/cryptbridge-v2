// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ytdlp

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/rclone/rclone/lib/diskusage"

	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// A live stream has no end to wait for. It is recorded until it ends, until
// the user ends it (Page.Finish), or until one of the limits here; what was
// recorded becomes a finished file in every case, also when the stream
// breaks off. yt-dlp leaves the recording to FFmpeg and says nothing
// meanwhile, so the size of the folder is what shows that it works.

const (
	liveMax  = 12 * time.Hour // nobody records longer on purpose
	liveRoom = 2 << 30        // stays free on the disk of the work folder
	keepTime = time.Hour      // the longest joining may take
	minKeep  = 32 << 10       // less is not a second of video
)

// recording watches the run of a live stream.
type recording struct {
	out    string // the folder yt-dlp writes into
	title  string
	finish <-chan struct{}
	fn     Progress
	stop   func() // ends the run
	ended  bool   // by us, not by the stream
	noRoom bool   // the disk was too full to begin
	quit   chan struct{}
	gone   chan struct{}
}

func (r *recording) start() {
	select { // an "end it" from before is not for this one
	case <-r.finish:
	default:
	}
	r.quit, r.gone = make(chan struct{}), make(chan struct{})
	go r.watch()
}

// wait ends the watching; after it, ended is safe to read.
func (r *recording) wait() {
	close(r.quit)
	<-r.gone
}

func (r *recording) watch() {
	defer close(r.gone)
	t := time.NewTicker(time.Second)
	defer t.Stop()
	speed, since := &meter{}, time.Now()
	for first := true; ; first = false {
		select {
		case <-r.quit:
			return
		case <-r.finish:
			r.ended = true
		case <-t.C:
			n := folderSize(r.out)
			r.fn(Report{Share: -1, Left: -1, Title: r.title, Speed: speed.speed(time.Now(), float64(n)), Live: time.Since(since), Bytes: n})
			// Joining needs the room once more.
			full := free(r.out) < n+liveRoom
			r.noRoom = full && first
			r.ended = full || time.Since(since) > liveMax
		}
		if r.ended {
			r.stop()
			<-r.quit
			return
		}
	}
}

// free is the room on the disk of dir; not known: a full disk is said when it comes.
var free = func(dir string) int64 {
	du, err := diskusage.New(dir)
	if err != nil {
		return math.MaxInt64
	}
	return int64(du.Available)
}

// folderSize is the size of all files in dir.
func folderSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error { // ignore: a file may go in between
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// formatSuffix is what yt-dlp puts before the ending when picture and sound
// come apart: "Film.f137.mp4.part".
var formatSuffix = regexp.MustCompile(`\.f[\w-]+$`)

// keepRecorded makes a finished file of the parts of a live stream in out
// and gives its path. FFmpeg copies picture and sound without changing them.
func (p Page) keepRecorded(ctx context.Context, out string) (string, error) {
	type part struct {
		path string
		size int64
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		return "", err
	}
	groups := map[string][]part{} // by the name the finished file gets
	best, most := "", int64(0)
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".part")
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() < minKeep || !MediaName(name) {
			continue // ignore the error: gone in between
		}
		key := formatSuffix.ReplaceAllString(strings.TrimSuffix(name, filepath.Ext(name)), "")
		groups[key] = append(groups[key], part{filepath.Join(out, e.Name()), info.Size()})
		if info.Size() > most {
			best, most = key, info.Size()
		}
	}
	if best == "" || p.FFmpeg == "" {
		return "", userr.New(http.StatusUnprocessableEntity, "Nothing of the live stream was recorded.", "It may be over already, or it had not started yet.")
	}
	parts := groups[best]
	slices.SortFunc(parts, func(a, b part) int { return int(b.size - a.size) }) // the picture first
	ctx, cancel := context.WithTimeout(ctx, keepTime)
	defer cancel()
	var failed error
	for _, ext := range []string{".mp4", ".mkv"} { // MKV holds what MP4 cannot
		args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-y", "-copyts"}
		for _, one := range parts {
			args = append(args, "-i", one.path)
		}
		for i := range parts {
			args = append(args, "-map", fmt.Sprintf("%d:v?", i), "-map", fmt.Sprintf("%d:a?", i))
		}
		args = append(args, "-c", "copy", "-avoid_negative_ts", "make_zero")
		if ext == ".mp4" {
			args = append(args, "-movflags", "+faststart")
		}
		file := filepath.Join(out, best+ext)
		said := &lastLines{}
		err := ffmpeg.RunTool(ctx, nil, said, 0, nil, out, nil, p.FFmpeg, append(args, file)...)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		// An error at the end is what a part looks like that was cut off in
		// the middle; what came before is in the file.
		if info, serr := os.Stat(file); serr == nil && info.Size() >= minKeep {
			for _, one := range parts {
				_ = os.Remove(one.path) // ignore: only room; the work folder goes at the end
			}
			return file, nil
		}
		failed = errors.Join(failed, err, errors.New(said.said()))
	}
	return "", userr.Wrap(failed, http.StatusUnprocessableEntity, "The recording of the live stream could not be finished.", "The log file has the details.")
}
