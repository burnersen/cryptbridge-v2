// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package tray puts the program into the notification area (Windows) or
// the tray of the desktop (Linux, StatusNotifierItem over D-Bus: KDE,
// GNOME with the AppIndicator extension as on Ubuntu, Xfce, Cinnamon).
// Without a tray the program works as before; only the icon is missing.
//
// Run must be called from main: on Windows the tray window and its
// message loop belong to the main thread.
package tray

import (
	"os"
	"sync"

	"fyne.io/systray"
)

// Menu is what the tray offers. Texts come from the caller.
type Menu struct {
	Tooltip   string
	Open      string // also what a click on the icon does
	Lock      string // "": no such entry
	Autostart string // a check mark: start with the computer; "": none
	Quit      string
	OpenIn    string   // a submenu with the browsers of this computer
	Browsers  []Choice // empty: no submenu

	OnOpenIn func(id string)

	OnOpen       func()
	OnLock       func()
	OnQuit       func()
	AutostartOn  func() bool
	SetAutostart func(on bool) bool // returns the state after the change

	Extra []Action // more entries, after Open
}

// Action is an entry of the menu that does something.
type Action struct {
	Text string
	On   func()
}

// Choice is an entry of a submenu.
type Choice struct{ ID, Text string }

var (
	mu       sync.Mutex
	autoItem *systray.MenuItem
)

// Available reports whether a tray can be shown here at all. On Linux it
// needs a desktop session with D-Bus; on a server or over SSH there is
// none, and the tray is skipped.
func Available() bool { return desktopSession() }

// Run shows the tray and calls work on another goroutine. It returns when
// work has returned (the tray is removed then).
func Run(m Menu, work func()) {
	systray.Run(func() {
		systray.SetIcon(icon)
		markRunning()
		systray.SetTooltip(m.Tooltip)
		systray.SetTitle(m.Tooltip)
		open := systray.AddMenuItem(m.Open, "")
		if len(m.Browsers) > 0 && m.OnOpenIn != nil {
			in := systray.AddMenuItem(m.OpenIn, "")
			for _, b := range m.Browsers {
				item := in.AddSubMenuItem(b.Text, "")
				go func(id string) {
					for range item.ClickedCh {
						m.OnOpenIn(id)
					}
				}(b.ID)
			}
		}
		for _, a := range m.Extra {
			item := systray.AddMenuItem(a.Text, "")
			go func(on func()) {
				for range item.ClickedCh {
					on()
				}
			}(a.On)
		}
		// A nil channel is never ready: entries left out never fire.
		var lockCh, autoCh <-chan struct{}
		if m.Lock != "" {
			lockCh = systray.AddMenuItem(m.Lock, "").ClickedCh
		}
		var auto *systray.MenuItem
		if m.Autostart != "" {
			auto = systray.AddMenuItemCheckbox(m.Autostart, "", m.AutostartOn())
			autoCh = auto.ClickedCh
		}
		systray.AddSeparator()
		quit := systray.AddMenuItem(m.Quit, "")
		mu.Lock()
		autoItem = auto
		mu.Unlock()
		systray.SetOnTapped(m.OnOpen)
		go func() {
			for {
				select {
				case <-open.ClickedCh:
					m.OnOpen()
				case <-lockCh:
					m.OnLock()
				case <-autoCh:
					ShowAutostart(m.SetAutostart(!auto.Checked()))
				case <-quit.ClickedCh:
					m.OnQuit()
				}
			}
		}()
		go func() {
			work()
			systray.Quit()
		}()
	}, nil)
}

// ShowAutostart sets the check mark, for example after the page changed it.
func ShowAutostart(on bool) {
	mu.Lock()
	item := autoItem
	mu.Unlock()
	if item == nil {
		return
	}
	if on {
		item.Check()
	} else {
		item.Uncheck()
	}
}

func env(name string) string { return os.Getenv(name) }
