// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"net/http"
	"path"
	"strings"

	"github.com/burnersen/CryptCentral/internal/web"
)

// Cookies the page sets itself (theme and language), read here so the
// first paint has the right colours and language (kit 13, G3).
const (
	themeCookie = "cc_theme"
	langCookie  = "cc_lang"
)

var themes = map[string]bool{"light": true, "dark": true, "black": true}

// servePage answers "/" with index.html, theme and language filled in.
func (s *Server) servePage(w http.ResponseWriter, r *http.Request) {
	theme := ""
	if c, err := r.Cookie(themeCookie); err == nil && themes[c.Value] {
		theme = c.Value
	}
	lang := "en"
	if c, err := r.Cookie(langCookie); err == nil && (c.Value == "de" || c.Value == "en") {
		lang = c.Value
	} else if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "de") {
		lang = "de"
	}
	page := web.Page()
	attrs := `lang="` + lang + `"`
	if theme != "" {
		attrs += ` data-theme="` + theme + `"`
	}
	page = strings.Replace(page, `lang="en"`, attrs, 1)
	page = strings.ReplaceAll(page, "{{version}}", s.opt.Version)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(page)) // ignore: the connection may be gone
}

// serveAsset answers the files of the page from the program itself.
func (s *Server) serveAsset(w http.ResponseWriter, r *http.Request) {
	name := path.Base(r.URL.Path)
	data, ctype, ok := web.Asset(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ctype)
	if name == "sw.js" {
		// The service worker may control the whole page, and must be
		// fetched fresh so a new version of the program takes over.
		w.Header().Set("Service-Worker-Allowed", "/")
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "no-cache") // a new version of the program brings new files
	}
	_, _ = w.Write(data) // ignore: the connection may be gone
}
