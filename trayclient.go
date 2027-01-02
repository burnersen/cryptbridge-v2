// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"time"

	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/tray"
)

// The tray icon of a server's desktop (cryptcentral tray): the program
// runs as a service outside the desktop, so the icon is a second process
// that only shows what the service tells through the control door. The
// setup starts it with the desktop of the program's user (XDG autostart).

// terminals are tried in this order to show the menu from the icon; the
// arguments before the command that the terminal then runs.
var terminals = [][]string{
	{"x-terminal-emulator", "-e"}, // Debian's choice of the desktop
	{"xfce4-terminal", "-x"},
	{"gnome-terminal", "--"},
	{"konsole", "-e"},
	{"xterm", "-e"},
}

func (c *cli) trayIcon() error {
	if !tray.Available() {
		return userError(nil, c.t("No tray here.", "Hier gibt es keinen Tray."),
			c.t("The icon needs a desktop with a tray (Xfce, KDE, GNOME with the AppIndicator extension).",
				"Das Symbol braucht einen Desktop mit Tray (Xfce, KDE, GNOME mit der AppIndicator-Erweiterung)."))
	}
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	quiet := slog.New(slog.DiscardHandler)
	status := func() (url, mountDir string) {
		sctx, scancel := context.WithTimeout(ctx, menuProbe)
		defer scancel()
		st, err := c.client.Status(sctx)
		if err != nil {
			return "", ""
		}
		return st.URL, st.MountDir
	}
	self, _ := os.Executable() // empty: the menu entry finds nothing to run, nothing else breaks
	menu := tray.Menu{
		Tooltip: appName,
		Open:    c.t("Open "+appName, appName+" öffnen"),
		Quit:    c.t("Hide until the next sign-in", "Bis zur nächsten Anmeldung ausblenden"),
		OnOpen: func() {
			if url, _ := status(); url != "" {
				openBrowser(url, "", quiet)
			}
		},
		OnQuit: cancel,
		Extra: []tray.Action{
			{Text: c.t("Menu in a terminal", "Menü im Terminal"), On: func() { startDetached(terminalCommand(self, "menu")) }},
			{Text: c.t("Folder of the vaults", "Ordner der Tresore"), On: func() {
				if _, dir := status(); dir != "" {
					startDetached([]string{"xdg-open", dir})
				}
			}},
		},
	}
	tray.Run(menu, func() {
		c.showTrayState(ctx)
	})
	return nil
}

// showTrayState colours the icon until ctx ends.
func (c *cli) showTrayState(ctx context.Context) {
	t := time.NewTicker(stateEvery)
	defer t.Stop()
	for {
		sctx, cancel := context.WithTimeout(ctx, menuProbe)
		st, err := c.client.Status(sctx)
		cancel()
		switch {
		case err != nil:
			tray.SetState(string(app.StateProblem), appName+": "+c.t("the service does not answer", "der Dienst antwortet nicht"))
		case !st.Unlocked:
			tray.SetState(string(app.StateProblem), appName+": "+c.t("locked, unlock it on the page", "gesperrt, auf der Seite entsperren"))
		default:
			text := stateText(app.Status{State: st.State, Uploads: st.Uploads, Drives: st.Drives}, c.t)
			if line := c.trafficLine(st); line != c.t("nothing on its way", "nichts unterwegs") {
				text += "\n" + line
			}
			tray.SetState(string(st.State), appName+": "+text)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// terminalCommand runs args of this program in the first terminal found.
func terminalCommand(self string, args ...string) []string {
	if self == "" {
		return nil
	}
	for _, t := range terminals {
		if path, err := exec.LookPath(t[0]); err == nil {
			return append(append([]string{path}, t[1:]...), append([]string{self}, args...)...)
		}
	}
	return nil
}

// startDetached starts a program and does not wait for it (it is reaped
// in the background).
func startDetached(args []string) {
	if len(args) == 0 {
		return
	}
	cmd := exec.Command(args[0], args[1:]...)
	if err := cmd.Start(); err != nil {
		return
	}
	go func() { _ = cmd.Wait() }() // ignore: only reaping the process
}
