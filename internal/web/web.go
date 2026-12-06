// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

// Package web holds the page (HTML, CSS, JavaScript, icons) inside the
// program: nothing is loaded from elsewhere (kit 13, G7), and the page
// always fits the program it comes with.
package web

import (
	"embed"
	"path"
)

//go:embed assets
var files embed.FS

var types = map[string]string{
	".html":        "text/html; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".png":         "image/png",
	".svg":         "image/svg+xml",
	".json":        "application/json",
	".webmanifest": "application/manifest+json",
}

// Page is index.html.
func Page() string {
	b, err := files.ReadFile("assets/index.html")
	if err != nil {
		panic("index.html is missing from the program: " + err.Error()) // a broken build, caught by the tests
	}
	return string(b)
}

// Asset returns a file of the page by its name (no folders: the name
// comes from the address and is only looked up, never joined to a path).
func Asset(name string) ([]byte, string, bool) {
	if name == "index.html" || name == "" || name != path.Base(name) {
		return nil, "", false
	}
	b, err := files.ReadFile("assets/" + name)
	if err != nil {
		return nil, "", false
	}
	t, ok := types[path.Ext(name)]
	if !ok {
		return nil, "", false
	}
	return b, t, true
}
