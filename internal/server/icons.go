// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// The icons of the page at the addresses browsers ask without being told
// (0.32.1, the user's wish: a bookmark of the server showed a grey box).
// Bookmarks, tab lists and the home screen fetch /favicon.ico and
// /apple-touch-icon.png on their own, often without cookies, so the icons
// are served to everyone, also before a sign-in and without the key.

import (
	"net/http"

	"github.com/burnersen/CryptCentral/internal/web"
)

// iconFiles maps the addresses to the files in the assets.
var iconFiles = map[string]string{
	"/favicon.ico":                      "favicon.ico",
	"/apple-touch-icon.png":             "icon-180.png",
	"/apple-touch-icon-precomposed.png": "icon-180.png",
	"/assets/favicon.ico":               "favicon.ico",
	"/assets/icon-180.png":              "icon-180.png",
	"/assets/icon-192.png":              "icon-192.png",
	"/assets/icon-512.png":              "icon-512.png",
	"/assets/icon-maskable-512.png":     "icon-maskable-512.png",
}

// iconLinks go into pages the program writes itself (the door).
const iconLinks = `<link rel="icon" href="/favicon.ico" sizes="any"><link rel="apple-touch-icon" href="/apple-touch-icon.png">`

// publicIcon reports whether r only asks for an icon.
func publicIcon(r *http.Request) bool {
	_, ok := iconFiles[r.URL.Path]
	return ok && (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.URL.RawQuery == ""
}

func iconRoutes(mux *http.ServeMux) {
	for _, p := range []string{"/favicon.ico", "/apple-touch-icon.png", "/apple-touch-icon-precomposed.png"} {
		mux.HandleFunc("GET "+p, serveIcon)
	}
}

func serveIcon(w http.ResponseWriter, r *http.Request) {
	data, ctype, ok := web.Asset(iconFiles[r.URL.Path])
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(data) // ignore: the connection may be gone
}
