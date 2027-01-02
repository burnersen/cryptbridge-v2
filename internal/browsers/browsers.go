// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package browsers finds the web browsers of this computer and opens the
// page in one of them. The default browser is not always the one that
// plays a film best (Firefox, Brave, Chrome and Edge know different
// formats), so the user chooses which one the program opens.
package browsers

import (
	"os/exec"
	"sort"
	"strings"
)

// Browser is a browser of this computer. ID stays the same between
// starts: it is what the settings keep.
type Browser struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	exe  string
}

// Default is the ID of the system's default browser.
const Default = ""

// List returns the browsers found here, sorted by name, each name once.
func List() []Browser {
	return tidy(found())
}

func tidy(list []Browser) []Browser {
	seen := map[string]bool{}
	var out []Browser
	for _, b := range list {
		key := strings.ToLower(b.Name)
		if b.ID == "" || b.exe == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// Known reports whether id is a browser found here (or the default).
func Known(id string) bool {
	if id == Default {
		return true
	}
	_, ok := find(id)
	return ok
}

func find(id string) (Browser, bool) {
	for _, b := range List() {
		if b.ID == id {
			return b, true
		}
	}
	return Browser{}, false
}

// Open opens url in the browser id. The default browser opens it when id
// is empty or no longer installed.
func Open(url, id string) error {
	if b, ok := find(id); ok && id != Default {
		cmd := exec.Command(b.exe, url)
		hide(cmd)
		if err := cmd.Start(); err == nil {
			go cmd.Wait() // reap; the browser lives on its own
			return nil
		}
		// Fall back to the default browser below.
	}
	return openDefault(url)
}

// exeOf takes the program out of a command line as Windows keeps it for
// a browser: `"C:\Program Files\Mozilla Firefox\firefox.exe" -osint -url "%1"`
// or, rarely, without quotes.
func exeOf(command string) string {
	c := strings.TrimSpace(command)
	if strings.HasPrefix(c, `"`) {
		if end := strings.Index(c[1:], `"`); end >= 0 {
			return c[1 : end+1]
		}
		return ""
	}
	if i := strings.Index(strings.ToLower(c), ".exe"); i >= 0 {
		return c[:i+4]
	}
	if i := strings.IndexByte(c, ' '); i >= 0 {
		return c[:i]
	}
	return c
}
