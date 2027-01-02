// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// The local web page (kit 08-security.md S6), from the building block
// "webguard" of the kit, changed in two points so the page can be
// installed as an app (PWA):
//
//   - The port is fixed (setting "port"), because an installed app is
//     bound to its address. A new port on every start would make a new
//     app every time.
//   - The key survives restarts: it lives in a file of the program (0600)
//     and in a cookie that stays for 400 days (the longest Chrome keeps
//     one). The installed app opens the bare address; with a key that
//     changed on every start it would be refused after each restart.
//
// A third point: the page opens in any browser, not only the one the
// program opened with the key. Without the key the browser gets the door,
// a small form for the master password (door.go); the right one gives the
// browser the key. Only this page may send that form (Origin), and wrong
// tries are slowed down as on the lock screen.
//
// A copied link (Copy link, stream.go) opens without the key, as it does
// on a server: its address is a key of its own, for one file and 30
// minutes. So VLC or another browser can open it (0.39).
//
// What stays: the Host header must be 127.0.0.1:<port> or localhost:<port>
// (against DNS rebinding), the key is 32 random bytes and is checked on
// every request, changing requests need POST with JSON, the server listens
// on 127.0.0.1 only. Behind the key the master password protects the
// vaults (session.go).

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"strings"

	"github.com/burnersen/CryptCentral/internal/atomicfile"
)

const (
	guardKeyBytes = 32
	// cookieDays: Chrome caps cookie lifetimes at 400 days.
	cookieDays = 400
)

type guard struct {
	port   int
	key    string
	cookie string
}

// loadGuard reads the key from keyFile, or makes one and saves it.
func loadGuard(keyFile string, port int) (*guard, error) {
	raw, err := os.ReadFile(keyFile)
	key := strings.TrimSpace(string(raw))
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(key) != 2*guardKeyBytes) {
		b := make([]byte, guardKeyBytes)
		if _, err := rand.Read(b); err != nil {
			return nil, fmt.Errorf("make the key for the web page: %w", err)
		}
		key = hex.EncodeToString(b)
		if err := atomicfile.Write(keyFile, []byte(key), 0o600); err != nil {
			return nil, fmt.Errorf("save the key for the web page: %w", err)
		}
	} else if err != nil {
		return nil, fmt.Errorf("read the key for the web page: %w", err)
	}
	return &guard{port: port, key: key, cookie: fmt.Sprintf("cc_%d", port)}, nil
}

// ListenAddr is where the server listens: the loopback address only.
func ListenAddr(port int) string { return fmt.Sprintf("127.0.0.1:%d", port) }

// URL is the address to open in the browser. It carries the key: show it
// on the screen, never write it to the log.
func (g *guard) URL() string {
	return fmt.Sprintf("http://%s/?t=%s", ListenAddr(g.port), g.key)
}

func (g *guard) hostOK(host string) bool {
	return host == ListenAddr(g.port) || host == fmt.Sprintf("localhost:%d", g.port)
}

func (g *guard) keyOK(k string) bool {
	return subtle.ConstantTimeCompare([]byte(k), []byte(g.key)) == 1
}

// setCookie gives the browser the key, for 400 days.
func (g *guard) setCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: g.cookie, Value: g.key, Path: "/", MaxAge: cookieDays * 24 * 3600,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}

// wrap puts the checks in front of every handler. Wrap the whole mux, not
// single routes, so a new route can never be forgotten. Without the key
// the browser gets the door (door.go): POST /door with the master password.
// isLink says whether a request opens a copied link that is still valid.
func (g *guard) wrap(next http.Handler, door http.HandlerFunc, isLink func(*http.Request) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.hostOK(r.Host) {
			http.Error(w, "Forbidden: unknown host name.", http.StatusForbidden)
			return
		}
		// The icons are no secret: a bookmark or a tab asks for them
		// without the key (icons.go). A copied link carries its own.
		if publicIcon(r) || isLink(r) {
			next.ServeHTTP(w, r)
			return
		}
		if k := r.URL.Query().Get("t"); k != "" && g.keyOK(k) {
			g.setCookie(w)
			if r.Method == http.MethodGet && r.URL.Path == "/" {
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if c, err := r.Cookie(g.cookie); err == nil && g.keyOK(c.Value) {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/door" && r.Method == http.MethodPost {
			door(w, r)
			return
		}
		door(w, nil)
	})
}

// sameOrigin reports whether a form was sent by this page itself, not by
// another site in the same browser (which may send a form to 127.0.0.1).
func (g *guard) sameOrigin(r *http.Request) bool {
	if o := r.Header.Get("Origin"); o != "" && o != "null" {
		return strings.HasPrefix(o, "http://") && g.hostOK(strings.TrimPrefix(o, "http://"))
	}
	// Browsers send Origin with every form they post, "null" under a
	// strict referrer policy; then the request must at least say that it
	// came from this page.
	return r.Header.Get("Sec-Fetch-Site") == "same-origin"
}

// requireJSON lets changing requests through only as POST with JSON.
func requireJSON(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed.", http.StatusMethodNotAllowed)
			return
		}
		if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
			http.Error(w, "Send JSON.", http.StatusUnsupportedMediaType)
			return
		}
		next(w, r)
	}
}
