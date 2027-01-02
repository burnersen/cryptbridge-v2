// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package reveal

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// Asks: the default program opens the file, nobody is asked.
const Asks = false

// Available reports whether there is a desktop.
func Available() bool { return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" }

// Show opens the file manager with the file or folder marked, where it
// knows the common way (FileManager1); else the folder it lies in.
func Show(path string) error {
	if conn, err := dbus.ConnectSessionBus(); err == nil {
		defer conn.Close()
		uri := (&url.URL{Scheme: "file", Path: path}).String()
		call := conn.Object("org.freedesktop.FileManager1", "/org/freedesktop/FileManager1").
			Go("org.freedesktop.FileManager1.ShowItems", 0, make(chan *dbus.Call, 1), []string{uri}, "")
		select {
		case done := <-call.Done:
			if done.Err == nil {
				return nil
			}
		case <-time.After(3 * time.Second): // it starts first, or hangs: the other way
		}
	}
	return open(filepath.Dir(path))
}

// OpenWith opens the file with the program the desktop has for it.
func OpenWith(path string) error {
	if strings.EqualFold(filepath.Ext(path), ".desktop") {
		return ErrNotSafe
	}
	return open(path)
}

func open(path string) error {
	cmd := exec.Command("xdg-open", path) // absolute, so never an option
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // ignore: the program it starts lives on its own
	return nil
}
