// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/burnersen/CryptCentral/internal/oldname"
)

// appPaths says where the program keeps its files. Every path the program
// writes to comes from here, nowhere else.
type appPaths struct {
	ConfigFile string // settings the user may edit (INI)
	LogFile    string
	DataDir    string // anything else the program keeps for itself
	// MountDir: on Linux, a vault shown as a drive gets a folder below it
	// unless the user chooses another (Windows uses drive letters).
	MountDir string
}

// homeEnv moves everything below one folder. Tests set it; users may set it
// too, to keep the program's files on another drive.
const homeEnv = "CRYPTCENTRAL_HOME"

// portableMarker: an empty file of this name next to the exe keeps all
// files next to the exe (USB stick, no traces on the PC).
const portableMarker = "portable.txt"

func defaultPaths() (appPaths, error) { return pathsNamed(appName, appID) }

// pathsNamed are the places under the name of today, or the one of before
// 1.0.0 to move them (oldname.go).
func pathsNamed(appName, appID string) (appPaths, error) {
	for _, env := range []string{homeEnv, oldname.Env} {
		if dir := os.Getenv(env); dir != "" {
			return pathsBelow(dir, appName, appID), nil
		}
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		if _, err := os.Stat(filepath.Join(dir, portableMarker)); err == nil {
			return pathsBelow(dir, appName, appID), nil
		}
	}

	config, err := os.UserConfigDir() // Windows: %APPDATA%, Linux: ~/.config
	if err != nil {
		return appPaths{}, userError(err, "Cannot find the folder for settings",
			"Set "+homeEnv+" to a folder the program may write to.")
	}
	if runtime.GOOS == "windows" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			local = config
		}
		return appPaths{
			ConfigFile: filepath.Join(config, appName, appName+".ini"),
			LogFile:    filepath.Join(local, appName, "logs", appID+".log"),
			DataDir:    filepath.Join(local, appName),
		}, nil
	}
	state, err := xdgStateHome()
	if err != nil {
		return appPaths{}, err
	}
	p := appPaths{
		ConfigFile: filepath.Join(config, appID, appID+".ini"),
		LogFile:    filepath.Join(state, appID, appID+".log"),
		DataDir:    filepath.Join(state, appID),
	}
	// Drives go where people look for them: ~/CryptCentral/NAME.
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		p.MountDir = filepath.Join(home, appName)
	}
	return p, nil
}

func pathsBelow(dir, appName, appID string) appPaths {
	p := appPaths{
		ConfigFile: filepath.Join(dir, appName+".ini"),
		LogFile:    filepath.Join(dir, "logs", appID+".log"),
		DataDir:    filepath.Join(dir, "data"),
	}
	if runtime.GOOS != "windows" {
		p.MountDir = filepath.Join(dir, "drives")
	}
	return p
}

// xdgStateHome is where Linux programs keep logs and state
// ($XDG_STATE_HOME, by default ~/.local/state).
func xdgStateHome() (string, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); strings.HasPrefix(dir, "/") {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", userError(err, "Cannot find your home folder",
			"Set "+homeEnv+" to a folder the program may write to.")
	}
	if home == "" {
		return "", errors.New("empty home folder")
	}
	return filepath.Join(home, ".local", "state"), nil
}
