// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

// CODEMAP.md is the map an assistant reads instead of the whole
// repository. A map that misses a part, or names a file that is gone,
// sends the reader to the wrong place, so these checks keep it current.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func readCodeMap(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("CODEMAP.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestCodeMapNamesEveryPart: every package, every root file, every file
// of internal/server and every script of the page has its line.
func TestCodeMapNamesEveryPart(t *testing.T) {
	m := readCodeMap(t)
	named := func(name string) bool { return strings.Contains(m, "`"+name+"`") || strings.Contains(m, name) }
	dirs, err := os.ReadDir("internal")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dirs {
		if d.IsDir() && !strings.Contains(m, "`"+d.Name()+"`") {
			t.Errorf("CODEMAP.md does not name the package internal/%s", d.Name())
		}
	}
	for _, pattern := range []string{"*.go", "internal/server/*.go", "internal/web/assets/*.js"} {
		files, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			base := filepath.Base(f)
			if strings.HasSuffix(base, "_test.go") {
				continue
			}
			// console_windows.go is named as console_*.go.
			if i := strings.LastIndex(base, "_"); i > 0 && strings.HasSuffix(base, ".go") && named(base[:i]+"_*.go") {
				continue
			}
			if !named(base) {
				t.Errorf("CODEMAP.md does not name %s", f)
			}
		}
	}
}

// TestCodeMapPathsExist: every path with a folder in it that the map
// names is there.
func TestCodeMapPathsExist(t *testing.T) {
	m := readCodeMap(t)
	for _, match := range regexp.MustCompile("`([^`\\s]+)`").FindAllStringSubmatch(m, -1) {
		p := match[1]
		if !strings.Contains(p, "/") || strings.HasPrefix(p, "/") || strings.Contains(p, "?") {
			continue // an address of the page, a flag or a plain name
		}
		p = strings.TrimSuffix(p, "/")
		found, err := filepath.Glob(filepath.FromSlash(p))
		if err != nil || len(found) == 0 {
			t.Errorf("CODEMAP.md names %s, which is not there", match[1])
		}
	}
}
