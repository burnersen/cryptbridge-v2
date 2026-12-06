// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"context"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"sync"

	"github.com/burnersen/cryptbridge-v2/internal/autostart"
	"github.com/burnersen/cryptbridge-v2/internal/tray"
)

// autostartCtl switches the start with the computer; the page and the tray
// use it. nil where the program file cannot be found (then not offered).
var autostartCtl *autostartControl

type autostartControl struct {
	entry   autostart.Entry
	mu      sync.Mutex
	changed func(on bool)
}

func (a *autostartControl) Enabled() (bool, error) { return a.entry.Enabled() }

func (a *autostartControl) Set(on bool) error {
	if err := a.entry.Set(on); err != nil {
		return err
	}
	a.mu.Lock()
	changed := a.changed
	a.mu.Unlock()
	if changed != nil {
		changed(on)
	}
	return nil
}

// runDesktop is run with what a desktop program has around it: the entry
// for the start with the computer, and the tray icon while the page runs.
// Without a tray (a server, -no-tray, -version) it is run as it is.
func runDesktop(args []string, stdout, stderr io.Writer) int {
	if entry, err := autostart.Current(appName); err == nil {
		autostartCtl = &autostartControl{entry: entry}
		// A moved program file gets its entry back; failing here only means
		// the old entry stays, which the settings then show.
		_ = entry.Refresh() // ignore: see above, the settings show the old entry
	}
	if !wantsTray(args) || !tray.Available() {
		return run(args, stdout, stderr)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var (
		mu  sync.Mutex
		cur running
	)
	now := func() running { mu.Lock(); defer mu.Unlock(); return cur }
	quiet := slog.New(slog.DiscardHandler)
	de := tray.German()
	text := func(en, german string) string {
		if de {
			return german
		}
		return en
	}
	menu := tray.Menu{
		Tooltip:   appName,
		Open:      text("Open "+appName, appName+" öffnen"),
		Lock:      text("Lock now", "Jetzt sperren"),
		Autostart: text("Start with the computer", "Mit dem Computer starten"),
		Quit:      text("End "+appName, appName+" beenden"),
		OnOpen: func() {
			if r := now(); r.URL != "" {
				openBrowser(r.URL, quiet)
			}
		},
		OnLock: func() {
			if r := now(); r.Lock != nil {
				r.Lock()
			}
		},
		OnQuit: cancel,
		AutostartOn: func() bool {
			if autostartCtl == nil {
				return false
			}
			on, _ := autostartCtl.Enabled() // unreadable counts as off
			return on
		},
		SetAutostart: func(on bool) bool {
			if autostartCtl == nil || autostartCtl.Set(on) != nil {
				return !on
			}
			return on
		},
	}
	if autostartCtl != nil {
		autostartCtl.mu.Lock()
		autostartCtl.changed = tray.ShowAutostart
		autostartCtl.mu.Unlock()
	}
	code := exitOK
	tray.Run(menu, func() {
		code = runWith(ctx, args, stdout, stderr, func(r running) {
			mu.Lock()
			cur = r
			mu.Unlock()
		})
	})
	return code
}

// wantsTray: not for a call that only prints something or asks for none.
func wantsTray(args []string) bool {
	for _, a := range args {
		switch strings.TrimLeft(a, "-") {
		case "version", "h", "help", "no-tray":
			return false
		}
	}
	return true
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;]*m")

// plainText is console output for a message window: no colours, no empty
// lines around it.
func plainText(s string) string {
	return strings.TrimSpace(ansi.ReplaceAllString(s, ""))
}
