// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package mount

import (
	"errors"
	"fmt"
	"strings"

	"github.com/rclone/rclone/cmd/mountlib"
	"golang.org/x/sys/windows"
)

// method is rclone's WinFsp mount; mount_cmount_windows.go registers it
// when the build has the tag cmount.
const method = "cmount"

// Check tells whether drives work here.
func Check() Support {
	if _, fn := mountlib.ResolveMountMethod(method); fn == nil {
		return Support{Missing: MissingBuild, Letters: true}
	}
	if _, ok := WinFspInstalled(); !ok {
		return Support{Missing: MissingWinFsp, CanInstall: true, Letters: true}
	}
	return Support{OK: true, Letters: true}
}

// preparePoint checks that the drive letter is free.
func preparePoint(point string) (string, bool, error) {
	letter, err := NormaliseLetter(point)
	if err != nil {
		return "", false, err
	}
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return "", false, fmt.Errorf("list drive letters: %w", err)
	}
	if mask&(1<<(letter[0]-'A')) != 0 {
		return "", false, fmt.Errorf("%s: %w", letter, ErrLetterInUse)
	}
	return letter + ":", false, nil
}

func removePoint(string, bool) {}

// forceUnmount: WinFsp has no lazy unmount; rclone's unmount is all.
func forceUnmount(string) error { return errors.New("no forced unmount on Windows") }

// volumePrefix: Explorer shows a drive as "NAME (\CryptCentral) (Z:)", as
// in the old CryptBridge.
const volumePrefix = `\\CryptCentral\`

// setOptions: a network drive, as in the old CryptBridge: Windows then
// does not treat it as a local disk (no recycle bin, no thumbnails cache
// of its own).
func setOptions(opt *mountlib.Options, name string) {
	opt.NetworkMode = true
	opt.SetVolumeName(volumePrefix + name)
}

// FreeLetters lists the drive letters D to Z that nothing uses.
func FreeLetters() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var free []string
	for c := byte('D'); c <= 'Z'; c++ {
		if mask&(1<<(c-'A')) == 0 {
			free = append(free, string(c))
		}
	}
	return free
}

// NormaliseLetter turns "z", "Z:" or "Z:\" into "Z". A to C are left out:
// floppy drives and the system drive.
func NormaliseLetter(letter string) (string, error) {
	c := strings.ToUpper(strings.TrimRight(strings.TrimSpace(letter), `:\`))
	if len(c) != 1 || c[0] < 'D' || c[0] > 'Z' {
		return "", ErrBadLetter
	}
	return c, nil
}
