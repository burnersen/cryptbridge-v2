// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"crypto/rand"
	"encoding/hex"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/burnersen/vault-player-go/internal/drive"
)

// Stream addresses. A <video> element fetches its file again and again
// while it plays and jumps, also when the page locked itself meanwhile.
// So the page gets an address per file with a token of its own, made
// while it was unlocked and valid for streamTokenLife. The guard (key
// cookie) still checks every request.

const (
	// streamTokenLife covers a long film paused for a while.
	streamTokenLife = 12 * time.Hour
	maxStreamTokens = 5000
)

type streamTarget struct {
	vault, path string
	expires     time.Time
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
			if now.After(st.expires) {
				delete(s.tokens, t)
			}
		}
	}
	s.tokens[token] = streamTarget{vault: vault, path: p, expires: now.Add(streamTokenLife)}
	return "/stream/" + token + "/" + escapeName(path.Base(p)), nil
}

func (s *streams) lookup(token string) (streamTarget, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.tokens[token]
	if !ok || s.now().After(st.expires) {
		delete(s.tokens, token)
		return streamTarget{}, false
	}
	return st, true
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
	if r.URL.Query().Get("dl") == "1" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	// A page of its own must never come from a file of a vault. Chrome
	// refuses to show a PDF in a sandbox; its viewer isolates PDFs itself.
	if kind != "pdf" {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; media-src 'self'; sandbox")
	} else {
		// The viewer shows a PDF in a frame of the page.
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	}
	http.ServeContent(w, r, "", info.ModTime(), f)
}
