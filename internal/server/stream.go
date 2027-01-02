// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"crypto/rand"
	"encoding/hex"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/burnersen/CryptCentral/internal/drive"
)

// Stream addresses. A <video> element fetches its file again and again
// while it plays and jumps, also when the page locked itself meanwhile.
// So the page gets an address per file with a token of its own, made
// while it was unlocked and valid for streamTokenLife. The guard (key
// cookie) still checks every request.
//
// A link that leaves the page (the home screen app of an iPhone hands a
// download to Safari, or the user copies it) is a key of its own: one
// file or one ZIP, valid for linkLife, opened without the key cookie (any
// browser, a video player), always a download (kit 12, iOS
// downloads). A file somebody watches through its link stays open to it
// (use, 0.41): a player asks anew at every jump, also after half an hour.
// The page never hands out its long stream addresses for it.

const (
	// streamTokenLife covers a long film paused for a while.
	streamTokenLife = 12 * time.Hour
	// linkLife is long enough to switch to Safari, short enough that a
	// link someone saw is worth little.
	linkLife = 30 * time.Minute
	// linkUsedLife: a link in use stays valid this long after its last
	// request ended (a pause, a meal), but never longer than linkMost.
	linkUsedLife    = 2 * time.Hour
	linkMost        = 24 * time.Hour
	maxStreamTokens = 5000
)

type streamTarget struct {
	vault, path string
	zip         []string // a ZIP file of these paths instead of one file
	link        bool     // a link that leaves the page: always a download
	expires     time.Time
	made        time.Time
	open        int // requests of a link running now: it does not expire meanwhile
}

type streams struct {
	mu     sync.Mutex
	tokens map[string]streamTarget
	now    func() time.Time
}

func newStreams() *streams {
	return &streams{tokens: map[string]streamTarget{}, now: time.Now}
}

// url makes the address for a file. The file name at the end is only for
// the browser (download name, type guess).
func (s *streams) url(vault, p string) (string, error) {
	return s.add(streamTarget{vault: vault, path: p}, path.Base(p))
}

// linkURL makes a link for one file that leaves the page.
func (s *streams) linkURL(vault, p string) (string, error) {
	return s.add(streamTarget{vault: vault, path: p, link: true}, path.Base(p))
}

// zipURL makes the address for a ZIP file of paths; link as in linkURL.
func (s *streams) zipURL(vault string, paths []string, name string, link bool) (string, error) {
	return s.add(streamTarget{vault: vault, zip: append([]string(nil), paths...), link: link}, name)
}

func (s *streams) add(st streamTarget, name string) (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if len(s.tokens) >= maxStreamTokens {
		for t, st := range s.tokens {
			if st.over(now) {
				delete(s.tokens, t)
			}
		}
	}
	life := streamTokenLife
	if st.link {
		life = linkLife
	}
	st.made, st.expires = now, now.Add(life)
	s.tokens[token] = st
	return "/stream/" + token + "/" + escapeName(name), nil
}

func (s *streams) lookup(token string) (streamTarget, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.tokens[token]
	if !ok || st.over(s.now()) {
		delete(s.tokens, token)
		return streamTarget{}, false
	}
	return st, true
}

// over: the address is no longer valid.
func (st streamTarget) over(now time.Time) bool {
	return (now.After(st.expires) && st.open == 0) || (st.link && now.After(st.made.Add(linkMost)))
}

// use keeps the link of a file valid while a request of it runs and for
// linkUsedLife after it. Call done when the request ended.
func (s *streams) use(token string) (done func()) {
	add := func(n int) {
		s.mu.Lock()
		defer s.mu.Unlock()
		st, ok := s.tokens[token]
		if !ok || !st.link || st.zip != nil {
			return
		}
		st.open += n
		if until := s.now().Add(linkUsedLife); until.After(st.expires) {
			st.expires = until
		}
		s.tokens[token] = st
	}
	add(1)
	return func() { add(-1) }
}

// isLink reports whether r opens a copied link that is still valid. Only
// links count, never the stream addresses of the page.
func (s *streams) isLink(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/stream/")
	if !ok {
		return false
	}
	token, _, _ := strings.Cut(rest, "/")
	st, ok := s.lookup(token)
	return ok && st.link
}

// linkAnswer is the answer with a link that leaves the page. Copied on the
// page of this computer (127.0.0.1) it would open nowhere else: while the
// access from other devices is on, it gets their address; else "here"
// tells the page that the link is good on this computer only.
func (s *Server) linkAnswer(r *http.Request, url string) map[string]any {
	out := map[string]any{"url": url, "minutes": int(linkLife / time.Minute)}
	if !s.guard.hostOK(r.Host) {
		return out // asked from another device: its address is the right one
	}
	if base := s.linkBase(); base != "" {
		out["url"] = base + url
	} else {
		out["here"] = true
	}
	return out
}

// linkBase is where other devices reach this program ("http://IP:PORT"),
// "" when they cannot. With several network cards (a virtual one of WSL,
// for example) the one that leads out counts.
func (s *Server) linkBase() string {
	s.mu.Lock()
	live, rm := s.liveRemote, s.remote
	s.mu.Unlock()
	if live == "" || rm == nil {
		return ""
	}
	links := remoteLinks(live, rm.opt, interfaceAddrs)
	if len(links) == 0 {
		return ""
	}
	best := links[0]
	if ip := outwardIP(); ip != "" && len(rm.opt.Hosts) == 0 {
		for _, l := range links {
			if strings.HasPrefix(l, "http://"+ip+":") {
				best = l
			}
		}
	}
	return strings.TrimSuffix(best, "/")
}

// outwardIP is this computer's address on the card that leads out, "" when
// there is none. Nothing is sent: a UDP "connection" only picks the route.
var outwardIP = func() string {
	c, err := net.Dial("udp4", "192.0.2.1:9") // an address for documentation (RFC 5737)
	if err != nil {
		return ""
	}
	defer c.Close() // ignore the error: nothing was sent
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return a.IP.String()
	}
	return ""
}

func escapeName(n string) string {
	r := strings.NewReplacer("%", "%25", "/", "%2F", "?", "%3F", "#", "%23", " ", "%20")
	return r.Replace(n)
}

// inline are the content types the browser may show itself. Everything
// else is offered as a download, so no file of a vault can run script in
// the page (an HTML or SVG file, for example).
var inline = map[string]bool{
	"video": true, "audio": true, "image": true, "subtitle": true, "pdf": true,
}

// serveStream answers GET /stream/<token>/<name> with the file, with
// ranges, so the player can jump.
func (s *Server) serveStream(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/stream/")
	token, _, _ := strings.Cut(rest, "/")
	st, ok := s.streams.lookup(token)
	if !ok {
		http.Error(w, "This address has expired. Open the file again.", http.StatusNotFound)
		return
	}
	d, err := s.app.Drive(st.vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if st.zip != nil {
		s.serveZip(w, r, d, st, rest)
		return
	}
	if r.Method == http.MethodGet {
		defer s.streams.use(token)()
	}
	if kind := drive.KindOf(path.Base(st.path)); (kind == "video" || kind == "audio") && !st.link {
		defer s.yield.Begin()() // a conversion gives way (shrink.go)
	}
	if s.serveLive(w, r, st.vault, d, st.path) {
		return
	}
	f, info, err := d.OpenFile(st.path)
	if err != nil {
		s.log.Warn("stream open", "err", err)
		http.Error(w, "The file could not be opened.", http.StatusNotFound)
		return
	}
	defer f.Close() // read only: a failed close loses nothing
	name := path.Base(st.path)
	kind := drive.KindOf(name)
	ct := drive.MimeOf(name)
	if strings.HasSuffix(strings.ToLower(name), ".svg") || !inline[kind] {
		w.Header().Set("Content-Disposition", "attachment")
		ct = "application/octet-stream"
	}
	if st.link || r.URL.Query().Get("dl") == "1" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	w.Header().Set("Content-Type", ct)
	if st.link {
		// Safari keeps nothing of a vault in its cache.
		w.Header().Set("Cache-Control", "no-store")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=3600")
	}
	// A page of its own must never come from a file of a vault. Chrome
	// refuses to show a PDF in a sandbox; its viewer isolates PDFs itself.
	if kind != "pdf" || st.link {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; media-src 'self'; sandbox")
	} else {
		// The viewer shows a PDF in a frame of the page.
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	}
	if (kind == "video" || kind == "audio") && !st.link {
		// Read on ahead of the player once this request ends (prefetch.go).
		var turn int64
		tf := &trackedFile{File: f, begin: func(pos int64) { turn = s.prefetch.begin(st.vault, st.path, pos) }}
		tw := &timedWriter{ResponseWriter: w}
		began := time.Now()
		http.ServeContent(tw, r, "", info.ModTime(), tf)
		s.logPiece(r, tf, tw, began)
		if asksInPieces(r) && turn > 0 {
			s.prefetch.after(d, turn, st.vault, st.path, tf.pos, info.Size(), info.ModTime())
		}
		return
	}
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// logPiece writes where the time of a slow piece of a film went, for the
// problem report and for anyone who reads the log of a server.
func (s *Server) logPiece(r *http.Request, tf *trackedFile, tw *timedWriter, began time.Time) {
	if took := time.Since(began); took > 5*time.Second && float64(tw.bytes)/took.Seconds() < 700<<10 {
		// Slower than a 5 Mbit/s film needs: where the time went.
		s.log.Info("stream piece slow", "bytes", tw.bytes, "took", took.Round(time.Millisecond),
			"cloud", tf.readTime.Round(time.Millisecond), "network", tw.writeTime.Round(time.Millisecond), "player", playerOf(r))
	}
	if tf.firstWait > time.Second {
		// A player that waits for the cloud.
		s.log.Info("stream waited for the cloud", "wait", tf.firstWait.Round(time.Millisecond), "range", r.Header.Get("Range"), "player", playerOf(r))
	}
}

// asksInPieces: every player but the browsers that read a film through one
// long request.
func asksInPieces(r *http.Request) bool {
	switch playerOf(r) {
	case "chrome", "edge", "firefox":
		return false
	}
	return true
}

// playerOf names the kind of browser or player app, for the log (never
// more).
func playerOf(r *http.Request) string {
	ua := r.UserAgent()
	switch {
	case strings.Contains(ua, "Infuse"):
		return "infuse"
	case strings.Contains(ua, "Firefox/"):
		return "firefox"
	case strings.Contains(ua, "Edg/"):
		return "edge"
	case strings.Contains(ua, "Chrome/"):
		return "chrome"
	case strings.Contains(ua, "AppleCoreMedia") || strings.Contains(ua, "Safari/") || strings.Contains(ua, "iPhone"):
		return "safari"
	}
	return "other"
}

// serveZip sends a ZIP file of folders and files as it is made. Its size
// is not known before, so the browser shows no time left, and a broken
// download has to start again.
func (s *Server) serveZip(w http.ResponseWriter, r *http.Request, d *drive.Drive, st streamTarget, rest string) {
	_, name, _ := strings.Cut(rest, "/")
	if name == "" {
		name = "CryptCentral.zip"
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "no-store")
	// A big folder takes long: no deadline for writing it.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{}) // ignore: the server sets none anyway
	if r.Method == http.MethodHead {
		return
	}
	if err := d.WriteZip(r.Context(), w, st.zip); err != nil {
		// The answer has begun: the browser sees a broken download.
		s.log.Warn("zip download broke off", "err", err)
	}
}
