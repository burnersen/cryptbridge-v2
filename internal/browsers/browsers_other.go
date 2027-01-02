// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package browsers

import (
	"os/exec"
	"runtime"
)

// known are the commands of common browsers on Linux; the ID is the
// command, which stays the same.
var known = []struct{ cmd, name string }{
	{"firefox", "Firefox"}, {"firefox-esr", "Firefox"},
	{"brave-browser", "Brave"}, {"brave", "Brave"},
	{"google-chrome", "Google Chrome"}, {"google-chrome-stable", "Google Chrome"},
	{"chromium", "Chromium"}, {"chromium-browser", "Chromium"},
	{"microsoft-edge", "Microsoft Edge"}, {"microsoft-edge-stable", "Microsoft Edge"},
	{"vivaldi", "Vivaldi"}, {"vivaldi-stable", "Vivaldi"},
	{"opera", "Opera"}, {"librewolf", "LibreWolf"}, {"epiphany", "GNOME Web"},
}

func found() []Browser {
	if runtime.GOOS != "linux" {
		return nil
	}
	var out []Browser
	for _, k := range known {
		if p, err := exec.LookPath(k.cmd); err == nil {
			out = append(out, Browser{ID: k.cmd, Name: k.name, exe: p})
		}
	}
	return out
}

func hide(*exec.Cmd) {}

// openDefault uses xdg-open on Linux, open on macOS. Without a desktop it
// fails: the address is on screen then.
func openDefault(url string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	cmd := exec.Command(name, url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // reap; the browser lives on its own
	return nil
}
