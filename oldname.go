// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

// The first start after the program got its name of today (1.0.0): what it
// kept under the old one moves along (package oldname), with the start with
// the computer, the entry of the Explorer, the start menu of a Linux desktop
// and the name of the program file. On a server linux/setup.sh does all of
// it as root, and the program leaves it alone.

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/burnersen/CryptCentral/internal/autostart"
	"github.com/burnersen/CryptCentral/internal/oldname"
	"github.com/burnersen/CryptCentral/internal/openwith"
)

// The server setup before 1.0.0: its answers, and the folder where the
// program asks it for an update.
var (
	oldSetupSettings = "/etc/" + oldname.ID + "/settings"
	oldSetupRequests = "/var/lib/" + oldname.ID + "/requests"
)

// takeOverOldName runs before anything of the program is opened. paths are
// the ones to go on with: those of today, or the old ones when the move has
// to wait. notes go into the log once there is one. again is the program
// file under its new name, when it was renamed: the start goes on from there.
func takeOverOldName(paths appPaths) (_ appPaths, notes []string, again string, err error) {
	old, err := pathsNamed(oldname.Name, oldname.ID)
	if err != nil {
		return paths, nil, "", nil //nolint:nilerr // the same error stopped defaultPaths already
	}
	if oldServerOf(oldSetupSettings) {
		if _, err := os.Stat(old.DataDir); err == nil {
			if os.Getenv("CREDENTIALS_DIRECTORY") != "" { // it is the service
				time.AfterFunc(10*time.Minute, func() { askForTheMove(old.DataDir) })
			}
			return old, []string{"the setup of this server has not been moved yet (sudo cryptcentral setup): the old folders are used"}, "", nil
		}
		return paths, nil, "", nil
	}
	if !oldData(old, paths) {
		return paths, nil, "", nil
	}
	switch whoRuns(old) {
	case "cc_":
		return old, nil, "", nil // this version, after a move that had to wait: the start opens its page
	case oldname.Cookie:
		return paths, nil, "", userError(nil, "The version before is still running: "+oldname.Name+".",
			"End it (the icon next to the clock > End), then start "+appName+" again. It takes over your vaults and settings by itself.")
	}
	moved, err := oldname.Move(places(old), places(paths))
	notes = moved.Notes
	if err != nil {
		// Nothing is lost: everything is where it was, and works there.
		notes = append(notes, "the folders of before 1.0.0 could not be moved, they are used as they are: "+err.Error())
		paths = old
	} else if moved.Moved {
		notes = append(notes, "settings and data moved from "+oldname.Name+" to "+appName)
	}
	if !moved.Found {
		return paths, notes, "", nil
	}
	exe := ownFile(slog.New(slog.DiscardHandler))
	if exe == "" {
		return paths, notes, "", nil
	}
	// "Bring back the version before" would start a version that does not
	// know where its data is now, nor read what this one writes.
	if err := os.Remove(exe + ".bak"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		notes = append(notes, "the version before could not be removed: "+err.Error())
	}
	if !moved.Moved {
		return paths, notes, "", nil
	}
	if again = renameProgram(exe); again != "" {
		if err := moveShortcuts(exe, again); err != nil {
			notes = append(notes, "a shortcut still points to "+exe+": make a new one. "+err.Error())
		}
		exe = again
	}
	return paths, append(notes, moveEntries(exe)...), again, nil
}

func logMoved(logger *slog.Logger, notes []string) {
	for _, note := range notes {
		logger.Info("the new name", "note", note)
	}
}

func places(p appPaths) oldname.Places {
	return oldname.Places{Config: p.ConfigFile, Log: p.LogFile, Data: p.DataDir, Mounts: p.MountDir}
}

// oldData: is there anything of before to move? Without it nothing else of
// this file runs.
func oldData(old, now appPaths) bool {
	if old.DataDir == now.DataDir {
		_, err := os.Stat(old.ConfigFile)
		_, newErr := os.Stat(now.ConfigFile)
		return err == nil && newErr != nil
	}
	_, err := os.Stat(old.DataDir)
	_, cfgErr := os.Stat(old.ConfigFile)
	return err == nil || cfgErr == nil
}

// askForTheMove asks the setup of a server for an update, as the button of the
// page does, when its full setup of before 1.0.0 was run again: that one puts
// this version in and knows nothing of the move, its update does. Later,
// because that setup still works on; once, or a move that fails would try it
// again with every start.
func askForTheMove(dataDir string) {
	asked := filepath.Join(dataDir, "move-asked")
	if _, err := os.Stat(asked); err == nil {
		return
	}
	// ignore: without the folder or the right to write there the server works
	// on under its old name, and the page's own update asks the same.
	if os.WriteFile(asked, nil, 0o600) == nil {
		_ = os.WriteFile(filepath.Join(oldSetupRequests, "update"), nil, 0o600)
	}
}

// oldServerOf: the setup of before 1.0.0 runs the program as this user.
func oldServerOf(settings string) bool {
	raw, err := os.ReadFile(settings)
	if err != nil {
		return false
	}
	u, err := user.Current()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "CB2_USER="); ok {
			return strings.Trim(v, `'"`) == u.Username
		}
	}
	return false
}

var portLine = regexp.MustCompile(`(?m)^\s*port\s*=\s*(\d+)\s*$`)

// whoRuns asks the page of the old folders which program is behind it: it
// answers with the front of the name of its cookies, "" for none.
func whoRuns(old appPaths) string {
	port := 47823
	if raw, err := os.ReadFile(old.ConfigFile); err == nil {
		if m := portLine.FindStringSubmatch(string(raw)); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil {
				port = n
			}
		}
	}
	for _, cookie := range []string{"cc_", oldname.Cookie} {
		if ours(port, filepath.Join(old.DataDir, "page.key"), cookie) {
			return cookie
		}
	}
	return ""
}

// commandPaths are the places for a command, which moves nothing: the old
// ones as long as only they are there.
func commandPaths(paths appPaths) appPaths {
	old, err := pathsNamed(oldname.Name, oldname.ID)
	if err != nil {
		return paths
	}
	if _, err := os.Stat(paths.DataDir); err == nil {
		return paths
	}
	if _, err := os.Stat(old.DataDir); err != nil {
		return paths
	}
	return old
}

// renameProgram gives a program file that carries the old name the one of
// today and returns it, "" when it stays. A running file can be renamed, on
// Windows too.
func renameProgram(exe string) string {
	name := oldname.File(filepath.Base(exe), appID)
	if name == "" {
		return ""
	}
	to := filepath.Join(filepath.Dir(exe), name)
	if _, err := os.Lstat(to); err == nil {
		return "" // it works under any name
	}
	// A virus scanner looks into a program file that is new and holds it for
	// a moment: on Windows it could not be renamed then, and there is no
	// second start that would do it (1.0.4, seen in the live test).
	for try := 0; os.Rename(exe, to) != nil; try++ {
		if runtime.GOOS != "windows" || try == 20 {
			return ""
		}
		time.Sleep(250 * time.Millisecond)
	}
	return to
}

// moveEntries points what starts the program at the name of today.
func moveEntries(exe string) (notes []string) {
	type entry interface {
		Enabled() (bool, error)
		Set(bool) error
	}
	for _, e := range []struct {
		what     string
		old, now entry
	}{
		{"the start with the computer", autostart.Entry{Name: oldname.Name, Exe: exe}, autostart.Entry{Name: appName, Exe: exe}},
		{"the entry of the Explorer", openwith.Entry{Key: oldname.Name}, openwith.Entry{Key: appName, Exe: exe, Text: openWithText()}},
	} {
		on, err := e.old.Enabled()
		if err == nil && on {
			if err = e.now.Set(true); err == nil {
				err = e.old.Set(false)
			}
		}
		if err != nil {
			notes = append(notes, e.what+" could not be moved: "+err.Error())
		}
	}
	if err := moveStartMenu(exe); err != nil {
		notes = append(notes, "the start menu entry could not be moved: "+err.Error())
	}
	return notes
}

// moveStartMenu replaces the entry "install" made on a Linux desktop.
func moveStartMenu(exe string) error {
	p, err := desktopInstallPlaces()
	if err != nil {
		return nil //nolint:nilerr // no home folder, no installation in it
	}
	oldEntry := filepath.Join(filepath.Dir(p.Entry), oldname.ID+".desktop")
	raw, err := os.ReadFile(oldEntry)
	if err != nil || !strings.Contains(string(raw), oldname.DesktopMark) {
		return nil //nolint:nilerr // not installed, or not by the program
	}
	p.Bin = exe
	if err := writeStartMenu(p); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(filepath.Dir(p.Icon), oldname.ID+".png")) // ignore: a picture nobody shows
	return os.Remove(oldEntry)
}
