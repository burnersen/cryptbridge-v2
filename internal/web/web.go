// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package web holds the page (HTML, CSS, JavaScript, icons) inside the
// program: nothing is loaded from elsewhere (kit 13, G7), and the page
// always fits the program it comes with.
package web

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
)

//go:embed assets
var files embed.FS

var types = map[string]string{
	".html":        "text/html; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".png":         "image/png",
	".ico":         "image/x-icon",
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

// German is the German table of i18n.js (source text → German), for texts
// the program shows outside the page (the menu in the terminal). A line
// that cannot be read is an error; TestEveryTextIsTranslated catches it
// before a release.
func German() (map[string]string, error) {
	raw, err := files.ReadFile("assets/i18n.js")
	if err != nil {
		return nil, err
	}
	_, rest, ok1 := strings.Cut(string(raw), "/* german begin */")
	body, _, ok2 := strings.Cut(rest, "/* german end */")
	if !ok1 || !ok2 {
		return nil, errors.New("i18n.js lacks the german markers")
	}
	out := map[string]string{}
	for i, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || line == "const DE = {" || line == "};" {
			continue
		}
		var kv map[string]string
		if err := json.Unmarshal([]byte("{"+strings.TrimSuffix(line, ",")+"}"), &kv); err != nil {
			return nil, fmt.Errorf("i18n.js german line %d is not \"key\": \"value\": %s", i, line)
		}
		for k, v := range kv {
			if _, dup := out[k]; dup {
				return nil, fmt.Errorf("i18n.js: %q twice", k)
			}
			out[k] = v
		}
	}
	return out, nil
}
