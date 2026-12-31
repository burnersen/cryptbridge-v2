// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package disks

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func find(own func(string) bool) []Place {
	var out []Place
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) && filepath.VolumeName(home) != "" && home[1] == ':' {
		out = append(out, Place{Kind: Home, Root: rootOf(home), Path: filepath.Clean(home)})
	}
	mask, err := windows.GetLogicalDrives() // asks no disk, so it never waits
	if err != nil {
		return out
	}
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		name := string(rune('A'+i)) + ":"
		root := name + `\`
		if own(root) {
			continue
		}
		p, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		kind := Fixed
		switch windows.GetDriveType(p) {
		case windows.DRIVE_NO_ROOT_DIR, windows.DRIVE_UNKNOWN:
			continue
		case windows.DRIVE_REMOVABLE, windows.DRIVE_CDROM:
			kind = Removable
		case windows.DRIVE_REMOTE:
			kind = Network
		}
		out = append(out, Place{Kind: kind, Root: root, Path: root, Name: name})
	}
	return out
}

// Exists reports whether root is a drive of this computer now.
func Exists(root string) bool {
	mask, err := windows.GetLogicalDrives()
	return err == nil && len(root) == 3 && root[0] >= 'A' && root[0] <= 'Z' && mask&(1<<(root[0]-'A')) != 0
}

func label(p Place) string {
	if p.Kind == Home {
		return ""
	}
	root, err := windows.UTF16PtrFromString(p.Root)
	if err != nil {
		return ""
	}
	var name [windows.MAX_PATH + 1]uint16
	if err := windows.GetVolumeInformation(root, &name[0], uint32(len(name)), nil, nil, nil, nil, 0); err != nil {
		return ""
	}
	return windows.UTF16ToString(name[:])
}

// Space tells the room of the disk the folder path lies on.
func Space(path string) (total, free int64, err error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return -1, -1, err
	}
	var mine, all, left uint64
	if err := windows.GetDiskFreeSpaceEx(p, &mine, &all, &left); err != nil {
		return -1, -1, err
	}
	return int64(all), int64(mine), nil
}
