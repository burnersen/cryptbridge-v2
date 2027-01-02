// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package tray

import (
	_ "embed"
	"strings"

	"github.com/godbus/dbus/v5"
)

//go:embed icon.png
var icon []byte

// desktopSession: a graphical session whose desktop shows tray icons,
// that is a StatusNotifierWatcher on the D-Bus session bus. The check
// comes first because the tray library crashes on its end when it could
// not reach D-Bus; and without a watcher an icon would never be seen.
func desktopSession() bool {
	if env("DISPLAY") == "" && env("WAYLAND_DISPLAY") == "" {
		return false
	}
	if env("DBUS_SESSION_BUS_ADDRESS") == "" && env("XDG_RUNTIME_DIR") == "" {
		return false
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer conn.Close() // only for this question; the tray opens its own
	var has bool
	err = conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&has)
	return err == nil && has
}

// German reports whether the desktop speaks German (LC_ALL, LC_MESSAGES,
// LANG, in that order, as gettext reads them).
func German() bool {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := env(k); v != "" {
			return strings.HasPrefix(v, "de")
		}
	}
	return false
}
