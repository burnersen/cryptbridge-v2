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
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// URLMax is the longest address that is loaded.
const URLMax = 4000

// idle: this long without data ends a download.
const idle = 2 * time.Minute

// AllowLocal lets addresses of the own network through. Tests only: they
// load from 127.0.0.1.
var AllowLocal atomic.Bool

var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// public says whether ip is on the internet, not in the own network.
func public(ip net.IP) bool {
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() ||
		ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() || cgnat.Contains(ip))
}

func errLocal() error {
	return userr.New(http.StatusForbidden, "Addresses in the own network are not loaded.", "Only addresses on the internet can be loaded.")
}

// ParseURL reads an address: http or https, with a host. Whether the host
// is on the internet is for PublicURL.
func ParseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if raw == "" || len(raw) > URLMax || strings.ContainsAny(raw, "\r\n\t ") || err != nil ||
		(u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil, userr.New(http.StatusBadRequest, "This is not an address that can be loaded.", "Paste an address that starts with https:// or http://.")
	}
	return u, nil
}

// PublicURL checks an address before anything is loaded from it: http or
// https, and a host on the internet. An address in the own network would
// reach services of this computer or of the home network.
func PublicURL(ctx context.Context, raw string) (*url.URL, error) {
	u, err := ParseURL(raw)
	if err != nil {
		return nil, err
	}
	if AllowLocal.Load() {
		return u, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, u.Hostname())
	if err != nil || len(ips) == 0 {
		if os.Getenv("HTTPS_PROXY") != "" || os.Getenv("https_proxy") != "" {
			return u, nil // behind a proxy this computer may not resolve names itself; the proxy reaches only the internet
		}
		return nil, userr.Wrap(fmt.Errorf("%w: %v", errWay, err), http.StatusUnprocessableEntity, "The site of this address is not known.", "Check the address.")
	}
	for _, ip := range ips {
		if !public(ip.IP) {
			return nil, errLocal()
		}
	}
	return u, nil
}

// proxyIPs are the addresses (with port) of the proxies the environment names: a
// proxy of the own network is the one place there a connection may go.
func proxyIPs() map[string]bool {
	out := map[string]bool{}
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		u, err := url.Parse(os.Getenv(name))
		if err != nil || u.Hostname() == "" {
			continue
		}
		port := u.Port()
		if port == "" {
			port = map[string]string{"https": "443"}[u.Scheme]
			if port == "" {
				port = "80"
			}
		}
		if ip := net.ParseIP(u.Hostname()); ip != nil {
			out[net.JoinHostPort(ip.String(), port)] = true
			continue
		}
		ips, _ := net.LookupIP(u.Hostname()) // ignore: a proxy that is not found is not allowed
		for _, ip := range ips {
			out[net.JoinHostPort(ip.String(), port)] = true
		}
	}
	return out
}

// client loads video files: every connection and every redirect is
// checked again, so a redirect or a second answer of the name service
// cannot lead into the own network.
func client() *http.Client {
	dialer := &net.Dialer{Timeout: 30 * time.Second}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	proxies := proxyIPs()
	dialer.Control = func(_, address string, _ syscall.RawConn) error {
		host, port, err := net.SplitHostPort(address)
		ip := net.ParseIP(host)
		if err != nil || ip == nil {
			return errLocal()
		}
		if AllowLocal.Load() || public(ip) || proxies[net.JoinHostPort(ip.String(), port)] {
			return nil
		}
		return errLocal()
	}
	tr.DialContext = dialer.DialContext
	tr.ResponseHeaderTimeout = idle
	return &http.Client{Transport: tr, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		_, err := PublicURL(req.Context(), req.URL.String())
		return err
	}}
}

// Report is how far a download is.
type Report struct {
	Share float64 // 0 to 1; -1 when the size is not known
	Speed float64 // bytes a second over the last seconds; 0: not known yet
	Left  float64 // seconds; -1: not known
	Title string  // of the video, when the site names it
	// Missing counts the parts the site does not have; the video is loaded
	// without them.
	Missing int
	// Seconds is how long the video is and Lines how high its picture, as far
	// as the site says so (0: not known).
	Seconds float64
	Lines   int
	// Total is the size of the whole video in bytes, as far as the site says
	// it (0: not known); often an estimate. Pieces: picture and sound come
	// apart and are put together into a second file.
	Total  int64
	Pieces bool
	// Live is how long a live stream is being recorded (0: it is none) and
	// Bytes how much of it there is.
	Live  time.Duration
	Bytes int64
}

// Progress gets the state of a download again and again.
type Progress func(Report)

// speedOver is the time the shown speed is measured over.
const speedOver = 5 * time.Second

// meter measures the speed from the bytes loaded so far.
type meter struct {
	at    []time.Time
	bytes []float64
}

// speed notes the bytes loaded until now and gives the bytes a second.
func (m *meter) speed(now time.Time, bytes float64) float64 {
	if n := len(m.at); n == 0 || now.Sub(m.at[n-1]) >= speedOver/20 {
		m.at, m.bytes = append(m.at, now), append(m.bytes, bytes)
	}
	for len(m.at) > 2 && now.Sub(m.at[1]) >= speedOver {
		m.at, m.bytes = m.at[1:], m.bytes[1:]
	}
	took := now.Sub(m.at[0]).Seconds()
	if took < 1 {
		return 0
	}
	return max((bytes-m.bytes[0])/took, 0)
}

// report puts share, speed and the time left together.
func (m *meter) report(share, bytes float64) Report {
	r := Report{Share: share, Speed: m.speed(time.Now(), bytes), Left: -1}
	if r.Speed > 0 && share > 0 {
		r.Left = bytes * (1 - share) / share / r.Speed
	}
	return r
}

// mediaType says whether a Content-Type is a film or a song itself (and
// not a page, a list of parts or anything else, which is for yt-dlp).
func mediaType(contentType, name string) bool {
	t, _, _ := mime.ParseMediaType(contentType) // ignore: an unreadable type is no media type
	switch {
	case strings.HasPrefix(t, "video/"), strings.HasPrefix(t, "audio/"):
		return !strings.Contains(t, "mpegurl") && !strings.Contains(t, "dash")
	case t == "application/octet-stream", t == "binary/octet-stream", t == "application/mp4", t == "application/x-matroska", t == "":
		return mediaExt[strings.ToLower(path.Ext(name))]
	}
	return false
}

// mediaExt: endings of films and songs.
var mediaExt = map[string]bool{".mp4": true, ".m4v": true, ".mkv": true, ".webm": true, ".mov": true, ".avi": true, ".wmv": true,
	".flv": true, ".mpg": true, ".mpeg": true, ".ts": true, ".m2ts": true, ".ogv": true, ".3gp": true,
	".mp3": true, ".m4a": true, ".aac": true, ".flac": true, ".ogg": true, ".opus": true, ".wav": true}

// MediaName says whether name ends like a film or a song.
func MediaName(name string) bool { return mediaExt[strings.ToLower(path.Ext(name))] }

// nameOf is the file name an answer gives: of Content-Disposition, else
// the end of the address.
func nameOf(resp *http.Response) string {
	if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil && params["filename"] != "" {
		return path.Base(strings.ReplaceAll(params["filename"], `\`, "/"))
	}
	name := path.Base(resp.Request.URL.Path)
	if un, err := url.PathUnescape(name); err == nil {
		name = un
	}
	if name == "." || name == "/" {
		return ""
	}
	return name
}

func directRequest(ctx context.Context, u *url.URL, cookies, agent string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	if agent == "" {
		agent = "Mozilla/5.0 (CryptCentral)"
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept", "*/*")
	if c := cookiesFor(cookies, u, time.Now()); c != "" {
		req.Header.Set("Cookie", c)
	}
	return req, nil
}

// goOnAfter: a file whose connection broke off goes on at its place after
// these pauses, if the server can do that; with new data they begin anew.
var goOnAfter = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second}

// sameFile is the mark by which the file of an answer is known again later;
// "" when the server names none, or cannot give a file from the middle on.
func sameFile(first *http.Response) string {
	same := first.Header.Get("ETag")
	if same == "" || strings.HasPrefix(same, "W/") {
		same = first.Header.Get("Last-Modified")
	}
	if first.ContentLength <= 0 || first.Header.Get("Accept-Ranges") != "bytes" {
		return ""
	}
	return same
}

// goOn asks for the rest of the file first gave, from the byte done on. nil:
// the server cannot do that, or the file is another one by now.
func goOn(ctx context.Context, first *http.Response, cookies, agent string, done int64) (*http.Response, error) {
	same := sameFile(first)
	if same == "" {
		return nil, nil
	}
	req, err := directRequest(ctx, first.Request.URL, cookies, agent)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-", done))
	req.Header.Set("If-Range", same)
	resp, err := client().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusPartialContent ||
		resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", done, first.ContentLength-1, first.ContentLength) {
		_ = resp.Body.Close() // ignore: not used
		return nil, nil
	}
	return resp, nil
}

// openDirect asks for u and gives the answer when it is a video file
// itself; nil when it is not (a web page, a list of parts, or a site that
// refuses plain requests): then it is one for yt-dlp. cookies is the text
// of a cookies.txt, or ""; agent is as Page.Agent.
func openDirect(ctx context.Context, u *url.URL, cookies, agent string) (*http.Response, error) {
	req, err := directRequest(ctx, u, cookies, agent)
	if err != nil {
		return nil, err
	}
	resp, err := client().Do(req)
	if err != nil {
		var ue *userr.Error
		if errors.As(err, &ue) {
			return nil, ue
		}
		return nil, userr.Wrap(fmt.Errorf("%w: %w", errWay, err), http.StatusBadGateway, "The site did not answer.", "Check the address and try again.")
	}
	switch resp.StatusCode {
	case http.StatusOK:
		if mediaType(resp.Header.Get("Content-Type"), nameOf(resp)) {
			return resp, nil
		}
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusNotAcceptable:
		// some portals refuse plain requests; yt-dlp knows them
	default:
		err = userr.New(http.StatusUnprocessableEntity, "The site answered with an error ({code}).", "Check the address in your browser.").With("code", strconv.Itoa(resp.StatusCode))
	}
	_ = resp.Body.Close() // ignore: read only
	return nil, err
}

// directNote is the name of the note beside a half loaded file.
const directNote = "file.json"

// halfFile is that note: what is needed to go on at the same place after a
// pause, a break or a restart of the program.
type halfFile struct {
	Name string `json:"name"`
	Same string `json:"same"` // sameFile
	Size int64  `json:"size"`
}

// openHalf opens the file of an earlier try in dir at its end, when it is
// the same file as now; else dir is emptied and the file begins anew.
func openHalf(dir string, now halfFile) (f *os.File, done int64, err error) {
	target, note := filepath.Join(dir, now.Name), filepath.Join(dir, directNote)
	var before halfFile
	data, err := os.ReadFile(note)
	if err == nil && json.Unmarshal(data, &before) == nil && before == now && now.Same != "" {
		if fi, err := os.Stat(target); err == nil && fi.Mode().IsRegular() && fi.Size() <= now.Size {
			f, err := os.OpenFile(target, os.O_WRONLY|os.O_APPEND, 0o600)
			return f, fi.Size(), err
		}
	}
	if err := errors.Join(os.RemoveAll(dir), os.MkdirAll(dir, 0o700)); err != nil {
		return nil, 0, err
	}
	if now.Same != "" {
		if data, err = json.Marshal(now); err == nil {
			err = os.WriteFile(note, data, 0o600)
		}
		if err != nil {
			return nil, 0, err
		}
	}
	f, err = os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	return f, 0, err
}

// Direct loads the video file at u into dir and gives its path; "" when
// the address is one for yt-dlp (openDirect). dir is for this file alone:
// what an earlier try left there is gone on with, if the server can do that.
func Direct(ctx context.Context, u *url.URL, cookies, agent, dir string, progress Progress) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stalled atomic.Bool // the idle timer ended it, not the user
	stall := time.AfterFunc(idle, func() { stalled.Store(true); cancel() })
	defer stall.Stop()
	resp, err := openDirect(ctx, u, cookies, agent)
	if err != nil && ctx.Err() != nil && !stalled.Load() {
		return "", ctx.Err()
	}
	if err != nil || resp == nil {
		return "", err
	}
	first := resp
	defer func() { _ = resp.Body.Close() }() // ignore: read only
	name := nameOf(resp)
	if name == "" {
		name = "video"
	}
	total, same := resp.ContentLength, sameFile(resp)
	if name = filepath.Base(name); name == directNote {
		name = "video"
	}
	target := filepath.Join(dir, name)
	f, done, err := openHalf(dir, halfFile{Name: name, Same: same, Size: total})
	if err != nil {
		return "", err
	}
	if done > 0 && done < total {
		next, err := goOn(ctx, first, cookies, agent, done)
		if err == nil && next != nil {
			_ = resp.Body.Close() // ignore: the rest comes from next
			resp = next
		} else { // from the beginning, with the answer that is there
			done = 0
			if err := f.Truncate(0); err != nil {
				_ = f.Close() // ignore: that error counts
				return "", err
			}
		}
	}
	speed := &meter{}
	buf := make([]byte, 256<<10)
	broken := 0    // breaks since the last new data
	other := false // the server cannot go on, or has another file by now
	for err == nil && (total <= 0 || done < total) {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			stall.Reset(idle)
			done += int64(n)
			broken = 0
			if _, err = f.Write(buf[:n]); err != nil {
				break
			}
			r := speed.report(-1, float64(done))
			if total > 0 {
				r = speed.report(float64(done)/float64(total), float64(done))
			}
			r.Total = max(total, 0)
			progress(r)
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		// It broke off: go on at that place, else the error counts.
		for rerr != nil {
			if err = rerr; broken >= len(goOnAfter) {
				break
			}
			select {
			case <-ctx.Done():
				broken = len(goOnAfter)
				continue
			case <-time.After(goOnAfter[broken]):
				broken++
			}
			var next *http.Response
			if next, rerr = goOn(ctx, first, cookies, agent, done); next != nil {
				_ = resp.Body.Close() // ignore: it broke off
				resp, err = next, nil
				stall.Reset(idle)
			} else if rerr == nil {
				other = true
				break
			}
		}
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && total > 0 && done < total {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		if same == "" || other {
			_ = errors.Join(os.Remove(target), os.Remove(filepath.Join(dir, directNote))) // ignore: nothing half done stays
		}
		if ctx.Err() != nil && !stalled.Load() {
			return "", ctx.Err()
		}
		var pe *os.PathError
		if !errors.As(err, &pe) { // else the disk of this computer
			err = fmt.Errorf("%w: %w", errWay, err)
		}
		return "", userr.Wrap(err, http.StatusBadGateway, "The download broke off.", "Try again. Nothing was left behind.")
	}
	_ = os.Remove(filepath.Join(dir, directNote)) // ignore: it may not be there
	return target, nil
}

// The quality the user chooses.
const (
	// Everywhere: H.264 with AAC first, which every device plays (the
	// iPhone and the Apple TV too). On YouTube that ends at 1080p.
	Everywhere = "everywhere"
	// Best: the highest resolution up to 4K, in whatever codec the site has
	// it (AV1, VP9); newer devices play it.
	Best = "best"
	// Sound: only the sound, as M4A (most sites have it like that, so it
	// stays as it is) or as MP3 for old devices.
	Sound    = "sound"
	SoundMP3 = "mp3"
)

// IsSound says whether q stands for the sound alone.
func IsSound(q string) bool { return q == Sound || q == SoundMP3 }

// ValidQuality says whether q can be a Page.Quality.
func ValidQuality(q string) bool {
	n, err := strconv.Atoi(q)
	return q == "" || sorts[q] != "" || IsSound(q) || err == nil && n > 0 && n < 10000 && strconv.Itoa(n) == q
}

// sortBy is yt-dlp's order of the formats for a quality.
func sortBy(q string) string {
	switch {
	case sorts[q] != "":
		return sorts[q]
	case q != "" && ValidQuality(q): // the largest up to there, in the codec most devices play
		return "res:" + q + ",vcodec:h264,acodec:m4a"
	}
	return sorts[Everywhere]
}

// sorts are yt-dlp's orders of the formats by quality.
var sorts = map[string]string{
	Everywhere: "vcodec:h264,res,acodec:m4a",
	Best:       "res:2160,fps,acodec:m4a",
}

// soundFormats: the sound alone where the site has it, else a video with a
// small picture that is thrown away.
var soundFormats = map[string]string{
	Sound:    "ba[ext=m4a]/ba/b[height<=720]/b",
	SoundMP3: "ba/b[height<=720]/b",
}

// SubsAll are all subtitles of a video that people made.
const SubsAll = "all"

// subLangs are the names sites give a language, as patterns for yt-dlp
// ("de", "de-DE", "de_AT", "ger"; "de-orig" is YouTube's own transcript).
var subLangs = map[string]string{
	"de": "de,de[-_][A-Z][A-Z],de-orig,ger,deu",
	"en": "en,en[-_][A-Z][A-Z],en-orig,eng",
}

// ValidSubs says whether s can be Page.Subs: "", SubsAll, or languages of
// subLangs with a comma.
func ValidSubs(s string) bool {
	if s == "" || s == SubsAll {
		return true
	}
	for _, l := range strings.Split(s, ",") {
		if subLangs[l] == "" {
			return false
		}
	}
	return true
}

// subsMax: so many subtitles of one video are taken at most.
const subsMax = 40

// subsTime ends the look for subtitles; the video is there by then.
const subsTime = 3 * time.Minute

// loadSubs loads the subtitles of file as SRT files beside it. This is a run
// of its own after the video: within the same one, yt-dlp gives the video up
// when a subtitle cannot be had, and YouTube refuses them often.
func (p Page) loadSubs(ctx context.Context, dir, file string) {
	if p.Subs == "" || !ValidSubs(p.Subs) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, subsTime)
	defer cancel()
	base := filepath.Base(file)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	item, _, _ := strings.Cut(stem, "-") // see loadArgs
	if n, err := strconv.Atoi(item); err != nil || n < 1 {
		item = strconv.Itoa(max(p.Item, 1))
	}
	args := p.args(append(append(p.ways.args(false, p.Agent), p.subArgs()...), "--skip-download", "--ignore-errors", "--no-playlist", "--playlist-items", item,
		"-o", filepath.Join(filepath.Dir(file), strings.ReplaceAll(stem, "%", "%%")+".%(ext)s"))...)
	if err := p.run(ctx, io.Discard, subsTime, nil, dir, args); err != nil && p.Another != nil {
		p.Another("subtitles", err)
	}
}

func (p Page) subArgs() []string {
	langs := "all,-live_chat"
	if p.Subs != SubsAll {
		var all []string
		for _, l := range strings.Split(p.Subs, ",") {
			all = append(all, subLangs[l])
		}
		langs = strings.Join(all, ",")
	}
	a := []string{"--write-subs", "--sub-langs", langs, "--sub-format", "srt/vtt/best"}
	if p.AutoSubs && p.Subs != SubsAll { // of all languages that would be a hundred translations
		a = append(a, "--write-auto-subs")
	}
	if p.FFmpeg != "" {
		a = append(a, "--convert-subs", "srt")
	}
	return a
}

// atOnce: so many parts of a video that comes in parts are loaded at a time.
const atOnce = "4"

// Login is one way to be logged in at a site.
type Login struct {
	Cookies string // a cookies.txt, or ""
	Browser string // a browser yt-dlp reads itself (FirefoxLogin), or ""
	Agent   string // the User-Agent the cookies belong to, or ""
}

// Page is a page of a video portal and what yt-dlp gets for it.
type Page struct {
	URL      string
	Item     int     // which video of the page or list, from 1; 0: the one there
	Quality  string  // Everywhere (also ""), Best, Sound, SoundMP3, or the most lines of the picture ("1080")
	Exe      string  // the checked yt-dlp (Tool.Ready)
	Deno     string  // the JavaScript runtime (Deno.For), or ""
	FFmpeg   string  // the FFmpeg that joins picture and sound, or ""
	Login            // the first one that is tried
	More     []Login // the ones after it, each when the site still asks for a login
	Subs     string  // subtitles beside the video (ValidSubs)
	AutoSubs bool    // also those the site wrote down or translated by itself
	Plugins  string  // the folder of VideoCatcher's part of yt-dlp (Plugin.Ready), or ""

	// Another, when not nil, is told of every further way that is tried
	// after a failure, and why (for the log).
	Another func(way string, err error)
	// Finish ends the recording of a live stream and keeps it; may be nil.
	Finish <-chan struct{}

	ways ways
}

// args are the arguments for every call: no settings of the user, no
// cache, the choice of the format.
func (p Page) args(more ...string) []string {
	// yt-dlp.exe writes in the code page of Windows unless it is told: titles
	// with umlauts would arrive garbled, other letters not at all.
	args := append([]string{"--ignore-config", "--encoding", "utf-8", "--no-cache-dir", "--no-colors", "-S", sortBy(p.Quality)}, more...)
	if p.Plugins != "" {
		args = append(args, "--plugin-dirs", p.Plugins)
	}
	if p.Deno != "" {
		args = append(args, "--js-runtimes", "deno:"+p.Deno)
	}
	if p.FFmpeg != "" {
		args = append(args, "--ffmpeg-location", filepath.Dir(p.FFmpeg))
	}
	if p.Cookies != "" {
		args = append(args, "--cookies", p.Cookies)
	}
	if p.Browser != "" {
		args = append(args, "--cookies-from-browser", p.Browser)
	}
	return append(args, "--", p.URL)
}

// loadArgs load one video as an MP4, or only its sound. The files are named
// by the video's place on the page and its format, not by the title (that
// one comes with CBN): a run that goes on after a pause finds its parts
// again, and never mixes those of two qualities. Parts missing on the server are left
// out only when the run before stopped at one (ways), and are counted;
// --no-quiet, because --print alone hides what partsWatch reads. Several
// videos on a page without a choice (Item 0): the first ones are loaded and
// the largest is taken (Portal).
func (p Page) loadArgs(out string) []string {
	items := "1:10"
	if p.Item > 0 {
		items = strconv.Itoa(p.Item)
	}
	a := p.ways.args(true, p.Agent)
	if f := soundFormats[p.Quality]; f != "" {
		format := "m4a"
		if p.Quality == SoundMP3 {
			format = "mp3"
		}
		a = append(a, "-f", f, "-x", "--audio-format", format, "--audio-quality", "0", "--embed-metadata")
	} else {
		a = append(a, "--merge-output-format", "mp4")
	}
	return p.args(append(a, "--no-playlist", "--playlist-items", items, "--newline", "--no-mtime", "--progress", "--no-quiet",
		"--print", "before_dl:CBL %(live_status)s",
		"--print", "before_dl:CBF %(duration)s %(height)s %(filesize,filesize_approx)s",
		"--print", "before_dl:CBN %(filename)j %(title)S",
		"--print", "before_dl:CBI %(requested_formats.:.{format_id,filesize,filesize_approx})j %(title)s",
		"--progress-template", "download:CBP %(progress.downloaded_bytes)s %(progress.total_bytes)s %(progress.total_bytes_estimate)s",
		"--concurrent-fragments", atOnce,
		"--retry-sleep", "fragment:exp=1:20",
		"--windows-filenames", "-o", filepath.Join(out, "%(playlist_index|0)s-%(format_id).60B.%(ext)s"))...)
}

// portalProgress reads yt-dlp's lines. A video comes in parts (the
// picture, then the sound): CBI names them with their sizes, as far as the
// site tells them, and the title; CBP is how far the part now is, and each
// new part starts at 0 again. CBL before it says whether it is live.
type portalProgress struct {
	fn      Progress
	line    []byte
	title   string
	sizes   []float64 // of the parts; 0: not known
	part    int
	last    float64 // bytes of the part now
	whole   float64 // bytes of the parts before
	share   float64
	speed   meter
	parts   partsWatch
	stop    func()            // ends the run (partsWatch); may be nil
	live    *recording        // begins when the video is a live stream; may be nil
	isNow   bool              // the video that comes now is one
	seconds float64           // how long the video is that comes now (CBF)
	lines   int               // how high its picture is
	total   float64           // its size, 0: not known
	names   map[string]string // the titles by the files they are loaded into (CBN)
}

func (p *portalProgress) Write(b []byte) (int, error) {
	p.line = append(p.line, b...)
	for {
		i := bytes.IndexByte(p.line, '\n')
		if i < 0 {
			break
		}
		p.read(strings.TrimSpace(string(p.line[:i])))
		p.line = p.line[i+1:]
	}
	if len(p.line) > 64<<10 {
		p.line = p.line[:0]
	}
	return len(b), nil
}

func (p *portalProgress) read(line string) {
	if rest, ok := strings.CutPrefix(line, "CBI "); ok {
		p.begin(rest)
		return
	}
	if rest, ok := strings.CutPrefix(line, "CBL "); ok {
		p.isNow = rest == "is_live"
		return
	}
	if rest, ok := strings.CutPrefix(line, "CBF "); ok {
		f := append(strings.Fields(rest), "", "", "")
		p.seconds, _ = strconv.ParseFloat(f[0], 64) // ignore the errors: "NA" is not known
		p.lines, _ = strconv.Atoi(f[1])
		p.total, _ = strconv.ParseFloat(f[2], 64)
		return
	}
	if rest, ok := strings.CutPrefix(line, "CBN "); ok {
		var file string
		if dec := json.NewDecoder(strings.NewReader(rest)); dec.Decode(&file) == nil {
			file = filepath.Base(file)
			p.names[strings.TrimSuffix(file, filepath.Ext(file))] = strings.TrimSpace(rest[dec.InputOffset():])
		}
		return
	}
	f := strings.Fields(line)
	if len(f) < 2 || f[0] != "CBP" {
		if p.parts.line(line) && p.stop != nil {
			p.stop()
		}
		return
	}
	got, err := strconv.ParseFloat(f[1], 64)
	if err != nil {
		return
	}
	var total float64
	for _, s := range f[2:] {
		if v, err := strconv.ParseFloat(s, 64); err == nil && v > 0 {
			total = v
			break
		}
	}
	if got < p.last {
		p.part++
		p.whole += p.last
	}
	p.last = got
	share := p.shareOf(got, total)
	if share >= 0 {
		// An estimate goes up and down, the bar only on.
		p.share = min(max(p.share, share), 0.99)
		share = p.share
	}
	r := p.speed.report(share, p.whole+got)
	r.Title, r.Missing, r.Total, r.Pieces = p.title, p.parts.all(), int64(p.total), len(p.sizes) > 1
	p.fn(r)
}

// begin reads what CBI says of the video that comes now: the list of its
// parts ("NA" or empty: one part) and the title.
func (p *portalProgress) begin(said string) {
	*p = portalProgress{fn: p.fn, line: p.line, stop: p.stop, live: p.live, isNow: p.isNow, seconds: p.seconds, lines: p.lines,
		total: p.total, names: p.names, parts: partsWatch{skipping: p.parts.skipping}}
	var parts []struct {
		Size   float64 `json:"filesize"`
		Approx float64 `json:"filesize_approx"`
	}
	dec := json.NewDecoder(strings.NewReader(said))
	if strings.HasPrefix(said, "[") && dec.Decode(&parts) == nil {
		said = said[dec.InputOffset():]
	} else {
		said = strings.TrimPrefix(said, "NA")
	}
	for _, part := range parts {
		p.sizes = append(p.sizes, max(part.Size, part.Approx))
	}
	if p.title = strings.TrimSpace(said); p.title == "NA" {
		p.title = ""
	}
	p.fn(Report{Share: -1, Left: -1, Title: p.title, Seconds: p.seconds, Lines: p.lines, Total: int64(p.total), Pieces: len(p.sizes) > 1})
	if p.isNow && p.live != nil && p.live.quit == nil {
		p.live.title = p.title
		p.live.start()
	}
}

// shareOf is the share of the whole video when got of total bytes of the
// part now are there: by the sizes when the site told all, else every part
// counts the same.
func (p *portalProgress) shareOf(got, total float64) float64 {
	var all, before float64
	known := p.part < len(p.sizes)
	for i, size := range p.sizes {
		known = known && size > 0
		all += size
		if i < p.part {
			before += size
		}
	}
	if known {
		return (before + min(got, p.sizes[p.part])) / all
	}
	if total <= 0 {
		return -1
	}
	return (float64(p.part) + min(got/total, 1)) / float64(max(len(p.sizes), p.part+1))
}

// lastLines keeps the ERROR lines of yt-dlp, and its last lines.
type lastLines struct {
	mu  sync.Mutex
	buf []byte
}

func (l *lastLines) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf = append(l.buf, b...)
	if len(l.buf) > 16<<10 {
		l.buf = l.buf[len(l.buf)-(16<<10):]
	}
	return len(b), nil
}

func (l *lastLines) said() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(l.buf), "\r", "")), "\n")
	var errs []string
	for _, line := range lines {
		if strings.Contains(line, "ERROR") {
			errs = append(errs, strings.TrimSpace(line))
		}
	}
	if len(errs) > 0 {
		return strings.Join(errs, " ")
	}
	if len(lines) > 4 {
		lines = lines[len(lines)-4:]
	}
	return strings.Join(lines, " ")
}

// run starts yt-dlp for p; what it says when it fails becomes the error.
// alive: see ffmpeg.RunTool.
func (p Page) run(ctx context.Context, stdout io.Writer, silence time.Duration, alive func() bool, dir string, args []string) error {
	said := &lastLines{}
	env, done := unpackPlace(p.Exe)
	defer done()
	err := ffmpeg.RunTool(ctx, stdout, said, silence, alive, dir, env, p.Exe, args...)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		if s := said.said(); s != "" {
			return explain(s)
		}
		return explain(err.Error())
	}
	return nil
}

// load is one run of yt-dlp that loads into out. It gives the file when it
// was finished here (a live stream), else "": it is in out. gone: the run
// ended because a part of the video is not on the server. names gets the
// titles by the files.
func (p Page) load(ctx context.Context, dir, out string, names map[string]string, progress Progress) (file string, gone bool, err error) {
	ctx2, stop := context.WithCancel(ctx)
	defer stop()
	var mu sync.Mutex // a live stream is reported by its watcher
	said := &portalProgress{stop: stop, names: names, parts: partsWatch{skipping: p.ways.skipGaps}, fn: func(r Report) {
		mu.Lock()
		defer mu.Unlock()
		progress(r)
	}}
	said.live = &recording{out: out, finish: p.Finish, fn: said.fn, stop: stop}
	size := int64(0)
	grows := func() bool {
		before := size
		size = folderSize(out)
		return size > before
	}
	err = p.run(ctx2, said, 10*time.Minute, grows, dir, p.loadArgs(out))
	live := said.live.quit != nil
	if live {
		said.live.wait()
	}
	switch {
	case ctx.Err() != nil:
		return "", false, ctx.Err()
	case said.parts.gone, said.parts.tooMany:
		return "", said.parts.gone, explain("ERROR: parts of the video are missing on the server")
	case live && said.live.noRoom:
		return "", false, explain("ERROR: no space left on device")
	case live && (err != nil || said.live.ended):
		file, kerr := p.keepRecorded(ctx, out)
		if kerr != nil && !said.live.ended {
			return "", false, err // it never began; what yt-dlp said counts
		}
		return file, false, kerr
	}
	// Were all other parts there already, no line about the progress came
	// after the one that names the missing part.
	if n := said.parts.all(); err == nil && n > 0 {
		said.fn(Report{Share: 0.99, Left: -1, Title: said.title, Missing: n})
	}
	return "", false, err
}

const (
	checkEnough = 512 << 10              // so much of a video there, and it loads
	checkPause  = 300 * time.Millisecond // how often a check looks
)

// worthKeeping: with so much loaded, a break of the connection is no reason
// to look for another way.
const worthKeeping = 1 << 20

var errEnough = errors.New("enough of the video is there")

// Check finds out whether the video of p loads: it begins to load it like
// Portal, by the same ways, into dir, and stops as soon as the first part of
// it is there. A video that is complete before that is given (file).
func Check(ctx context.Context, p Page, dir string) (file string, err error) {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go func() {
		t := time.NewTicker(checkPause)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if folderSize(filepath.Join(dir, "dl")) >= checkEnough {
					stop(errEnough)
				}
			}
		}
	}()
	file, err = Portal(ctx, p, dir, func(Report) {})
	if err != nil && errors.Is(context.Cause(ctx), errEnough) {
		return "", nil
	}
	return file, err
}

// Portal loads the video of p with yt-dlp into dir and gives its path.
// After a failure it tries what else may help (ways). A live stream is
// recorded (live.go). A run that was ended (a pause, the end of the
// program) or lost the connection goes on where it was when dir is the same.
// The file is called like the video; its subtitles lie beside it (SubsOf).
func Portal(ctx context.Context, p Page, dir string, progress Progress) (string, error) {
	out := filepath.Join(dir, "dl")
	note := filepath.Join(dir, "ways.json")
	p.takeUp(note)
	names := map[string]string{}
	goesOn := dropFragments(out)
	for {
		if err := os.MkdirAll(out, 0o700); err != nil {
			return "", err
		}
		file, gone, err := p.load(ctx, dir, out, names, progress)
		if err == nil && file == "" {
			file, err = largest(out, p.URL)
			if err != nil {
				return "", err
			}
		}
		if err == nil {
			p.loadSubs(ctx, dir, file)
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return called(file, names)
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if goesOn && strings.Contains(err.Error(), "HTTP Error 416") { // what was there is whole, or of another file
			goesOn = false
			if err := os.RemoveAll(out); err != nil {
				return "", err
			}
			continue
		}
		if OnTheWay(err) && p.Plugins != "" && folderSize(out) > worthKeeping {
			return "", err // the next try goes on with what is there
		}
		if err := p.next(err, gone); err != nil {
			return "", err
		}
		// Every further way begins anew: what it loads may be another file.
		// (To go on in the same way after a break is right only with
		// videocatcher_resume.py of the plugins: with several parts at a time
		// yt-dlp alone notes the wrong place in its .ytdl file.)
		if err := os.RemoveAll(out); err != nil {
			return "", err
		}
		p.keepWays(note)
	}
}

// fragment is a part of a stream that is not in the file yet.
var fragment = regexp.MustCompile(`\.part-Frag\d+(\.part)?$`)

// dropFragments makes out, the folder of a run that was ended, ready to go
// on, and says whether there is something in it. The few parts that were on
// their way are loaded again: of one that had just become whole yt-dlp asks
// for the rest, is refused (416) ten times, and gives the video up.
func dropFragments(out string) bool {
	entries, _ := os.ReadDir(out) // ignore: then there is nothing
	for _, e := range entries {
		if fragment.MatchString(e.Name()) {
			_ = os.Remove(filepath.Join(out, e.Name())) // ignore: then yt-dlp says what is wrong
		}
	}
	return len(entries) > 0
}

// largest is the largest finished file in out: a page can hold several videos.
func largest(out, address string) (string, error) {
	entries, err := os.ReadDir(out)
	if err != nil {
		return "", err
	}
	best, size, half := "", int64(-1), true
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		stem := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if e.IsDir() || ext == ".part" || ext == ".ytdl" || ext == ".temp" || strings.HasSuffix(stem, ".temp") || subExt[ext] {
			continue
		}
		// Picture or sound alone only when there is nothing else.
		one := formatSuffix.MatchString(stem)
		if fi, err := e.Info(); err == nil && (half && !one || half == one && fi.Size() > size) {
			best, size, half = filepath.Join(out, e.Name()), fi.Size(), one
		}
	}
	if best == "" {
		return "", explain("Unsupported URL: " + address)
	}
	return best, nil
}

// subExt: endings of subtitle files.
var subExt = map[string]bool{".srt": true, ".vtt": true, ".ass": true, ".ssa": true, ".ttml": true, ".srv3": true, ".json3": true, ".lrc": true}

// nameBytes is the most a title may take of a file name: the ending and the
// language of a subtitle need room too, and a vault takes 150 (drive.ValidName).
const nameBytes = 130

// called gives the finished file, and the subtitles beside it, the name of
// the video. names are the titles by the files they were loaded into.
func called(file string, names map[string]string) (string, error) {
	dir, base := filepath.Split(file)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	title := names[stem]
	if title == "" {
		return file, nil
	}
	for len(title) > nameBytes {
		_, n := utf8.DecodeLastRuneInString(title)
		title = title[:len(title)-n]
	}
	title = strings.TrimRight(title, " .") // Windows takes no name that ends so
	if title == "" || title == stem {
		return file, nil
	}
	for _, sub := range SubsOf(file) {
		name := filepath.Base(sub)
		if err := os.Rename(sub, filepath.Join(dir, title+strings.TrimPrefix(name, stem))); err != nil {
			return "", err
		}
	}
	to := filepath.Join(dir, title+ext)
	return to, os.Rename(file, to)
}

// SubsOf are the subtitles that lie beside file: "Film.de.srt" of "Film.mp4".
func SubsOf(file string) []string {
	dir, base := filepath.Split(file)
	stem := strings.TrimSuffix(base, filepath.Ext(base)) + "."
	entries, _ := os.ReadDir(dir) // ignore: then there are none
	var subs []string
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), stem) && (ext == ".srt" || ext == ".vtt") &&
			len(e.Name()) > len(stem)+len(ext) && len(subs) < subsMax {
			subs = append(subs, filepath.Join(dir, e.Name()))
		}
	}
	return subs
}

// Leftover makes a finished file of a live stream whose recording in dir was
// ended with the program: such a stream is on only once. "" when there is
// nothing of it.
func Leftover(ctx context.Context, p Page, dir string) (string, error) {
	file, err := p.keepRecorded(ctx, filepath.Join(dir, "dl"))
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return file, err
}
