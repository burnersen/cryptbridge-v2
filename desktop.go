// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/autostart"
	"github.com/burnersen/CryptCentral/internal/browsers"
	"github.com/burnersen/CryptCentral/internal/openwith"
	"github.com/burnersen/CryptCentral/internal/tray"
)

// autostartCtl switches the start with the computer; the page and the tray
// use it. nil where the program file cannot be found (then not offered).
var autostartCtl *autostartControl

// openWith is the entry in the menu of the Explorer (package openwith).
var openWith openwith.Entry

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

// openWithText is what the menu of the Explorer says.
func openWithText() string {
	if tray.German() {
		return "Mit " + appName + " öffnen"
	}
	return "Open with " + appName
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
		openWith = openwith.Entry{Key: appName, Exe: entry.Exe, Text: openWithText()}
		_ = openWith.Refresh() // ignore: as above
	}
	if !wantsTray(args) || !tray.Available() {
		return run(args, stdout, stderr)
	}
	// A start in a terminal while the program runs opens the menu there:
	// no second icon for it.
	if p, err := defaultPaths(); err == nil && menuWanted(args, p) {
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
		OpenIn:    text("Open in", "Öffnen in"),
		Browsers:  browserChoices(),
		OnOpen: func() {
			if r := now(); r.Page != nil {
				openBrowser(r.Page(), r.Browser(), quiet)
			}
		},
		OnOpenIn: func(id string) {
			if r := now(); r.Page != nil {
				openBrowser(r.Page(), id, quiet)
			}
		},
		OnLock: func() {
			if r := now(); r.Lock != nil {
				r.Lock()
			}
		},
		// End: at once when nothing waits for its upload; else the page
		// opens and asks (end now, once the uploads are done, or stay).
		OnQuit: func() {
			r := now()
			if r.Quit == nil {
				cancel()
				return
			}
			if r.Quit() {
				openBrowser(r.Page(), r.Browser(), quiet)
			}
		},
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
	go showState(ctx, now, text)
	tray.Run(menu, func() {
		code = runWith(ctx, args, stdout, stderr, func(r running) {
			mu.Lock()
			cur = r
			mu.Unlock()
		})
	})
	return code
}

// browserChoices are the browsers of this computer for the tray's "Open
// in", when there is more than one to choose from.
func browserChoices() []tray.Choice {
	list := browsers.List()
	if len(list) < 2 {
		return nil
	}
	out := make([]tray.Choice, 0, len(list))
	for _, b := range list {
		out = append(out, tray.Choice{ID: b.ID, Text: b.Name})
	}
	return out
}

// wantsTray: not for a call that only prints something or asks for none,
// and not for a command (the command "tray" makes its own icon).
func wantsTray(args []string) bool {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return false
		}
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

// stateEvery is how often the tray icon looks at the vaults.
const stateEvery = 2 * time.Second

// showState shows the state of the vaults in the colour and the tooltip of
// the tray icon, as long as the program runs.
func showState(ctx context.Context, now func() running, text func(en, german string) string) {
	t := time.NewTicker(stateEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		r := now()
		if r.Status == nil {
			continue
		}
		st := r.Status()
		tray.SetState(string(st.State), appName+": "+stateText(st, text))
	}
}

// stateText is the state in a few words, for the tooltip.
func stateText(st app.Status, text func(en, german string) string) string {
	n := st.Uploads.Pending()
	switch {
	case st.Uploads.CacheFull:
		return text("the disk of the cache is full", "die Platte des Caches ist voll")
	case st.Uploads.Failed > 0:
		return text(count(st.Uploads.Failed, "1 file could not be uploaded, trying again", "%d files could not be uploaded, trying again"),
			count(st.Uploads.Failed, "1 Datei konnte nicht hochgeladen werden, neuer Versuch läuft", "%d Dateien konnten nicht hochgeladen werden, neuer Versuch läuft"))
	case st.State == app.StateProblem:
		return text("a drive did not connect", "ein Laufwerk hat sich nicht verbunden")
	case n > 0:
		return text(count(n, "1 file on its way into a vault, keep the computer on", "%d files on their way into the vaults, keep the computer on"),
			count(n, "1 Datei auf dem Weg in einen Tresor, Computer anlassen", "%d Dateien auf dem Weg in die Tresore, Computer anlassen"))
	case st.Drives > 0:
		return text(count(st.Drives, "1 drive connected", "%d drives connected"), count(st.Drives, "1 Laufwerk verbunden", "%d Laufwerke verbunden"))
	}
	return text("ready", "bereit")
}

// count picks the text for one or for n (with %d).
func count(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}
