// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ytdlp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A look at an address before anything is loaded: which videos are there,
// how long and how large they are. Of a list only what the list itself
// says, so a list of hundreds takes seconds.

// ListMax is how many videos of a list are shown and loaded at once.
const ListMax = 500

// lookMax is the most yt-dlp may say about one address.
const lookMax = 64 << 20

// lookTime ends a look at a site that does not answer.
const lookTime = 90 * time.Second

// Video is one video a look found.
type Video struct {
	URL    string  `json:"url"`
	Item   int     `json:"item,omitempty"` // which one at URL (Page.Item), when it has no address of its own
	Title  string  `json:"title"`
	Length float64 `json:"length,omitempty"` // seconds
	Size   int64   `json:"size,omitempty"`   // bytes, of the chosen quality; often an estimate
	Height int     `json:"height,omitempty"` // lines of the picture
	Live   bool    `json:"live,omitempty"`   // a live stream: it is recorded
	File   bool    `json:"file,omitempty"`   // the address is the video file itself, and it answered
	// Qualities are the ones to choose from, the best first, when the site
	// names them. Of the videos of a list they are not known.
	Qualities []Quality `json:"qualities,omitempty"`
}

// Quality is one resolution of a video.
type Quality struct {
	Lines int   `json:"lines"`          // Page.Quality for it
	Size  int64 `json:"size,omitempty"` // bytes with sound, often an estimate; 0: not known
}

// Found is what a look found.
type Found struct {
	List   bool    `json:"list"`             // several videos: a playlist, or a page with several
	Title  string  `json:"title"`            // of the list
	Count  int     `json:"count"`            // how many the list has; Videos holds ListMax at most
	InList bool    `json:"inList,omitempty"` // the address names a list as well (YouTube: watch?v=…&list=…)
	Videos []Video `json:"videos"`
}

// LookDirect looks at the address of a video file; nil when it is one for
// yt-dlp.
func LookDirect(ctx context.Context, u *url.URL, cookies, agent string) (*Found, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := openDirect(ctx, u, cookies, agent)
	if err != nil || resp == nil {
		return nil, err
	}
	_ = resp.Body.Close() // ignore: only the header counts
	name := nameOf(resp)
	if name == "" {
		name = u.Hostname()
	}
	return &Found{Count: 1, Videos: []Video{{URL: u.String(), Title: name, Size: max(resp.ContentLength, 0), File: true}}}, nil
}

// channel is the start page of a YouTube channel.
var channel = regexp.MustCompile(`^/(@[^/]+|channel/[^/]+|c/[^/]+|user/[^/]+)/?$`)

// entry is what yt-dlp says of a video or a list, as far as it is used.
type entry struct {
	Type    string  `json:"_type"`
	URL     string  `json:"url"`
	Title   string  `json:"title"`
	ID      string  `json:"id"`
	Length  float64 `json:"duration"`
	Size    float64 `json:"filesize"`
	Approx  float64 `json:"filesize_approx"`
	Height  float64 `json:"height"`
	Live    string  `json:"live_status"`
	Count   int     `json:"playlist_count"`
	Formats []struct {
		Size   float64 `json:"filesize"`
		Approx float64 `json:"filesize_approx"`
	} `json:"requested_formats"`
	All     []format `json:"formats"`
	Entries []*entry `json:"entries"`
}

// format is one file or stream a site has of a video.
type format struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Rate   float64 `json:"tbr"` // kbit/s
	Size   float64 `json:"filesize"`
	Approx float64 `json:"filesize_approx"`
	Video  string  `json:"vcodec"` // "none": sound only; "": the site does not say
	Audio  string  `json:"acodec"`
	DRM    any     `json:"has_drm"`
}

func (f *format) bytes(length float64) float64 {
	if s := max(f.Size, f.Approx); s > 0 {
		return s
	}
	return f.Rate * 1000 / 8 * length
}

// lines is the resolution as yt-dlp's "res" counts it: the shorter side, so
// a video filmed upright is 1080 as well.
func (f *format) lines() int {
	if f.Width > 0 && f.Height > 0 {
		return int(min(f.Width, f.Height))
	}
	return int(f.Height)
}

// qualities are the resolutions of all formats, each with the size of what
// sortBy would choose: H.264 first, then the best picture; and the sound.
func qualities(all []format, length float64) []Quality {
	h264 := func(f *format) bool { return strings.HasPrefix(f.Video, "avc") || strings.HasPrefix(f.Video, "h264") }
	best := map[int]*format{}
	var sound *format
	for i := range all {
		f := &all[i]
		if drm, _ := f.DRM.(bool); drm {
			continue
		}
		if f.Video == "none" {
			aac := func(f *format) bool { return strings.HasPrefix(f.Audio, "mp4a") }
			if f.Audio != "none" && f.Audio != "" && (sound == nil || aac(f) && !aac(sound) || aac(f) == aac(sound) && f.bytes(length) > sound.bytes(length)) {
				sound = f
			}
			continue
		}
		n := f.lines()
		if n <= 0 {
			continue
		}
		if b := best[n]; b == nil || h264(f) && !h264(b) || h264(f) == h264(b) && f.bytes(length) > b.bytes(length) {
			best[n] = f
		}
	}
	var out []Quality
	for n, f := range best {
		size := f.bytes(length)
		if size > 0 && f.Audio == "none" && sound != nil {
			size += sound.bytes(length)
		}
		out = append(out, Quality{Lines: n, Size: int64(size)})
	}
	slices.SortFunc(out, func(a, b Quality) int { return b.Lines - a.Lines })
	return out
}

// video is the entry as one of page (the item-th of it, 0: the only one).
func (e *entry) video(page string, item int) Video {
	v := Video{URL: page, Item: item, Title: e.Title, Length: e.Length, Height: int(e.Height), Size: int64(max(e.Size, e.Approx)), Live: e.Live == "is_live"}
	if v.Title == "" {
		v.Title = e.ID
	}
	if e.Type == "url" || e.Type == "url_transparent" { // it has an address of its own
		if u, err := ParseURL(e.URL); err == nil {
			v.URL, v.Item = u.String(), 0
		}
	}
	if len(e.Formats) > 0 {
		v.Size = 0
		for _, f := range e.Formats {
			part := int64(max(f.Size, f.Approx))
			if part <= 0 { // one part without a size: the sum would be wrong
				v.Size = 0
				break
			}
			v.Size += part
		}
	}
	v.Qualities = qualities(e.All, e.Length)
	return v
}

// Look asks yt-dlp what is at the address of p; list: the whole list when
// the address names a video and its list. dir is a work folder.
func Look(ctx context.Context, p Page, dir string, list bool) (*Found, error) {
	u, err := ParseURL(p.URL)
	if err != nil {
		return nil, err
	}
	tube := needsJS(u)
	if tube && channel.MatchString(u.Path) { // else yt-dlp names the tabs of the channel, not its videos
		u.Path = strings.TrimSuffix(u.Path, "/") + "/videos"
		p.URL = u.String()
	}
	which := "--no-playlist"
	if list {
		which = "--yes-playlist"
	}
	out := &limited{max: lookMax}
	ctx, cancel := context.WithTimeoutCause(ctx, lookTime, errLookTime)
	defer cancel()
	for {
		out.Reset()
		err = p.run(ctx, out, lookTime, nil, dir, p.args(append(p.ways.args(false, p.Agent), which, "--dump-single-json", "--flat-playlist", "--playlist-end", fmt.Sprint(ListMax), "--socket-timeout", "20")...))
		if err == nil {
			break
		}
		if errors.Is(context.Cause(ctx), errLookTime) {
			return nil, explain("ERROR: timed out")
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err = p.next(err, false); err != nil {
			return nil, err
		}
	}
	var e entry
	if err := json.Unmarshal(out.Bytes(), &e); err != nil {
		return nil, explain("the answer was not understood: " + err.Error())
	}
	found := found(&e, p.URL)
	found.InList = !found.List && tube && u.Query().Get("list") != ""
	if len(found.Videos) == 0 {
		return nil, explain("Unsupported URL: " + p.URL)
	}
	return found, nil
}

var errLookTime = errors.New("the look took too long")

func found(e *entry, page string) *Found {
	if e.Type != "playlist" && e.Type != "multi_video" {
		return &Found{Count: 1, Videos: []Video{e.video(page, 0)}}
	}
	f := &Found{List: true, Title: e.Title, Count: max(e.Count, len(e.Entries)), Videos: []Video{}}
	for i, one := range e.Entries {
		// null: not there any more; the two titles are YouTube's for the same
		if one == nil || one.Title == "[Private video]" || one.Title == "[Deleted video]" {
			f.Count--
			continue
		}
		f.Videos = append(f.Videos, one.video(page, i+1))
	}
	if len(f.Videos) == 1 && f.Count == 1 { // a page with one video is no list
		f.List = false
	}
	return f
}

// limited collects an answer up to max bytes; more makes it fail.
type limited struct {
	bytes.Buffer
	max int
}

func (l *limited) Write(b []byte) (int, error) {
	if l.Len()+len(b) > l.max {
		return 0, errors.New("the answer is too long")
	}
	return l.Buffer.Write(b)
}
