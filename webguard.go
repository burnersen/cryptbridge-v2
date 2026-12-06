// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package main

// Building block "local web page" (kit 08-security.md S6). Files:
// webguard.go, webguard_test.go.
//
// The local web server answers only the browser tab the program opened
// itself. Two checks on every request:
//
//   - Host header: 127.0.0.1:<port> or localhost:<port>. A foreign web page
//     can make its own name point at 127.0.0.1 (DNS rebinding); its requests
//     then still carry the foreign name and are refused.
//   - Key: 32 random bytes, new on every start. The browser gets it once in
//     the address the program opens (?t=...); the guard turns it into a
//     cookie and sends the browser on to the bare address, so the key does
//     not stay in the address bar. Page, API and events then carry the
//     cookie by themselves. The cookie name holds the port: cookies do not
//     tell ports apart, and two running copies must not overwrite each
//     other's key.
//
// Changing requests also need POST with Content-Type application/json, so a
// foreign page cannot send a plain form (S6). The server listens on
// 127.0.0.1 only (guardListenAddr), never on all networks.
//
// Adapted from DupFinder (webguard.go).

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"mime"
	"net/http"
)

const guardKeyBytes = 32

type webGuard struct {
	port   int
	key    string
	cookie string
}

// newWebGuard makes the guard for a server on port; name goes into the
// cookie name (letters and digits only).
func newWebGuard(name string, port int) (*webGuard, error) {
	b := make([]byte, guardKeyBytes)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("make the key for the web page: %w", err)
	}
	return &webGuard{port: port, key: hex.EncodeToString(b), cookie: fmt.Sprintf("%s_%d", name, port)}, nil
}

// guardListenAddr is where the server listens: the loopback address only.
func guardListenAddr(port int) string { return fmt.Sprintf("127.0.0.1:%d", port) }

// url is the address to open in the browser. It carries the key: show it
// on the screen, never write it to the log.
func (g *webGuard) url() string {
	return fmt.Sprintf("http://%s/?t=%s", guardListenAddr(g.port), g.key)
}

func (g *webGuard) hostOK(host string) bool {
	return host == guardListenAddr(g.port) || host == fmt.Sprintf("localhost:%d", g.port)
}

func (g *webGuard) keyOK(k string) bool {
	return subtle.ConstantTimeCompare([]byte(k), []byte(g.key)) == 1
}

// wrap puts the checks in front of every handler. Wrap the whole mux, not
// single routes, so a new route can never be forgotten.
func (g *webGuard) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.hostOK(r.Host) {
			http.Error(w, "Forbidden: unknown host name.", http.StatusForbidden)
			return
		}
		if k := r.URL.Query().Get("t"); k != "" && g.keyOK(k) {
			http.SetCookie(w, &http.Cookie{
				Name: g.cookie, Value: g.key, Path: "/",
				HttpOnly: true, SameSite: http.SameSiteStrictMode,
			})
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
		http.Error(w, "Forbidden: open the page with the link the program shows.", http.StatusForbidden)
	})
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
