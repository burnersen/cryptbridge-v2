// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package ytdlp

import (
	"bytes"
	"context"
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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/ffmpeg"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

// URLMax is the longest address that is loaded.
const URLMax = 4000

// idle: this long without data ends a download.
const idle = 2 * time.Minute

// AllowLocal lets addresses of the own network through. Tests only: they
// load from 127.0.0.1.
var AllowLocal = false

var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// public says whether ip is on the internet, not in the own network.
func public(ip net.IP) bool {
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() ||
		ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() || cgnat.Contains(ip))
}

func errLocal() error {
	return userr.New(http.StatusForbidden, "Addresses in the own network are not loaded.", "Only addresses on the internet can be loaded.")
}

// PublicURL checks an address before anything is loaded from it: http or
// https, and a host on the internet. An address in the own network would
// reach services of this computer or of the home network.
func PublicURL(ctx context.Context, raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if raw == "" || len(raw) > URLMax || strings.ContainsAny(raw, "\r\n\t ") || err != nil ||
		(u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil, userr.New(http.StatusBadRequest, "This is not an address that can be loaded.", "Paste an address that starts with https:// or http://.")
	}
	if AllowLocal {
		return u, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, u.Hostname())
	if err != nil || len(ips) == 0 {
		if os.Getenv("HTTPS_PROXY") != "" || os.Getenv("https_proxy") != "" {
			return u, nil // behind a proxy this computer may not resolve names itself; the proxy reaches only the internet
		}
		return nil, userr.New(http.StatusUnprocessableEntity, "The site of this address is not known.", "Check the address.")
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
		if AllowLocal || public(ip) || proxies[net.JoinHostPort(ip.String(), port)] {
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

// Progress gets the share loaded so far, 0 to 1; -1 when the size is not known.
type Progress func(share float64)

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

// Direct loads the video file at u into dir and gives its path. It gives
// "" when the address is not a video file itself (a web page, a list of
// parts, or a site that refuses plain requests): then it is one for
// yt-dlp. cookies is the text of a cookies.txt, or "".
func Direct(ctx context.Context, u *url.URL, cookies, dir string, progress Progress) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stalled atomic.Bool // the idle timer ended it, not the user
	stall := time.AfterFunc(idle, func() { stalled.Store(true); cancel() })
	defer stall.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (CryptBridge-v2)")
	req.Header.Set("Accept", "*/*")
	if c := cookiesFor(cookies, u, time.Now()); c != "" {
		req.Header.Set("Cookie", c)
	}
	resp, err := client().Do(req)
	if err != nil {
		var ue *userr.Error
		switch {
		case ctx.Err() != nil && !stalled.Load():
			return "", ctx.Err()
		case errors.As(err, &ue):
			return "", ue
		}
		return "", userr.Wrap(err, http.StatusBadGateway, "The site did not answer.", "Check the address and try again.")
	}
	defer resp.Body.Close() // read only
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusNotAcceptable:
		return "", nil // some portals refuse plain requests; yt-dlp knows them
	default:
		return "", userr.New(http.StatusUnprocessableEntity, "The site answered with an error ({code}).", "Check the address in your browser.").With("code", strconv.Itoa(resp.StatusCode))
	}
	name := nameOf(resp)
	if !mediaType(resp.Header.Get("Content-Type"), name) {
		return "", nil
	}
	if name == "" {
		name = "video"
	}
	target := filepath.Join(dir, filepath.Base(name))
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	total, done := resp.ContentLength, int64(0)
	buf := make([]byte, 256<<10)
	for err == nil {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			stall.Reset(idle)
			done += int64(n)
			if _, err = f.Write(buf[:n]); err != nil {
				break
			}
			if total > 0 {
				progress(float64(done) / float64(total))
			} else {
				progress(-1)
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			err = rerr
		}
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && total > 0 && done < total {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		_ = os.Remove(target) // ignore: nothing half done stays
		if ctx.Err() != nil && !stalled.Load() {
			return "", ctx.Err()
		}
		return "", userr.Wrap(err, http.StatusBadGateway, "The download broke off.", "Try again. Nothing was left behind.")
	}
	return target, nil
}

// portalArgs are yt-dlp's arguments: one video, best as MP4 with H.264
// (plays on the iPhone and the Apple TV), no settings of the user, no
// cache, a file with a part missing is never written as done.
func portalArgs(u, out, cookies, ffmpegDir string) []string {
	args := []string{"--ignore-config", "--no-playlist", "--no-cache-dir", "--newline", "--no-mtime", "--no-colors",
		"--progress-template", "download:CBP %(progress.downloaded_bytes)s %(progress.total_bytes)s %(progress.total_bytes_estimate)s",
		"-S", "vcodec:h264,res,acodec:m4a", "--merge-output-format", "mp4",
		"--retry-sleep", "fragment:exp=1:20", "--abort-on-unavailable-fragments",
		"--windows-filenames", "--trim-filenames", "150", "-o", filepath.Join(out, "%(title)s.%(ext)s")}
	if ffmpegDir != "" {
		args = append(args, "--ffmpeg-location", ffmpegDir)
	}
	if cookies != "" {
		args = append(args, "--cookies", cookies)
	}
	return append(args, "--", u)
}

// portalProgress reads yt-dlp's progress lines. A video comes in parts
// (the picture, then the sound): each new part starts at 0 again.
type portalProgress struct {
	fn   Progress
	line []byte
	part int
	last float64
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
	if len(p.line) > 8192 {
		p.line = p.line[:0]
	}
	return len(b), nil
}

func (p *portalProgress) read(line string) {
	f := strings.Fields(line)
	if len(f) < 2 || f[0] != "CBP" {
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
	}
	p.last = got
	if total <= 0 {
		p.fn(-1)
		return
	}
	p.fn(min((float64(p.part)+min(got/total, 1))/float64(p.part+1), 0.99))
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

// Portal loads the video of a page of a video portal with yt-dlp into
// dir and gives its path. exe is the checked yt-dlp (Ready), cookiesFile
// a cookies.txt or "", ffmpegExe the FFmpeg that joins picture and sound.
func Portal(ctx context.Context, exe, u, cookiesFile, ffmpegExe, dir string, progress Progress) (string, error) {
	out := filepath.Join(dir, "dl")
	if err := os.MkdirAll(out, 0o700); err != nil {
		return "", err
	}
	ffmpegDir := ""
	if ffmpegExe != "" {
		ffmpegDir = filepath.Dir(ffmpegExe)
	}
	said := &lastLines{}
	err := ffmpeg.RunTool(ctx, &portalProgress{fn: progress}, said, 10*time.Minute, dir, exe, portalArgs(u, out, cookiesFile, ffmpegDir)...)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		if s := said.said(); s != "" {
			return "", explain(s)
		}
		return "", explain(err.Error())
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		return "", err
	}
	best, size := "", int64(-1)
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if e.IsDir() || ext == ".part" || ext == ".ytdl" || ext == ".temp" {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.Size() > size {
			best, size = filepath.Join(out, e.Name()), fi.Size()
		}
	}
	if best == "" {
		return "", explain("Unsupported URL: " + fmt.Sprint(u))
	}
	return best, nil
}
