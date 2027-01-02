// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package disks

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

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

// Drives says which letters there are, without asking a disk: when it is the
// same as before, no drive came or went.
func Drives() string {
	mask, err := windows.GetLogicalDrives()
	return fmt.Sprint(mask, err)
}

// Networks is for Linux: here every network drive is a disk of its own.
func Networks() []string { return nil }

// Exists reports whether root is a drive of this computer now.
func Exists(root string) bool {
	mask, err := windows.GetLogicalDrives()
	return err == nil && len(root) == 3 && root[0] >= 'A' && root[0] <= 'Z' && mask&(1<<(root[0]-'A')) != 0
}

// Mounted says which volume is mounted at the folder full (a disk can be given
// a folder in the place of a letter, or beside it). Root is the name of the
// volume, Name its letter if it has one too.
func Mounted(full string) (Place, bool) {
	at, err := windows.UTF16PtrFromString(strings.TrimSuffix(full, `\`) + `\`)
	if err != nil {
		return Place{}, false
	}
	var volume [64]uint16
	if err := windows.GetVolumeNameForVolumeMountPoint(at, &volume[0], uint32(len(volume))); err != nil {
		return Place{}, false // a junction, a link, an ordinary folder
	}
	p := Place{Kind: Fixed, Root: windows.UTF16ToString(volume[:]), Path: full}
	switch windows.GetDriveType(&volume[0]) {
	case windows.DRIVE_REMOVABLE, windows.DRIVE_CDROM:
		p.Kind, p.Unplugs = Removable, true
	case windows.DRIVE_REMOTE:
		p.Kind, p.Slow = Network, true
	}
	describe(&p)
	var names [4096]uint16 // one after the other, each with a zero
	var n uint32
	if windows.GetVolumePathNamesForVolumeName(&volume[0], &names[0], uint32(len(names)), &n) == nil {
		for rest := names[:min(int(n), len(names))]; len(rest) > 0 && rest[0] != 0; {
			name := windows.UTF16ToString(rest)
			if len(name) == 3 && name[1] == ':' {
				p.Name = name[:2]
			}
			rest = rest[min(len(windows.StringToUTF16(name)), len(rest)):]
		}
	}
	return p, true
}

// describe adds what the volume says about itself.
func describe(p *Place) {
	root, err := windows.UTF16PtrFromString(p.Root)
	if err != nil {
		return
	}
	var name, system [windows.MAX_PATH + 1]uint16
	var serial uint32
	if err := windows.GetVolumeInformation(root, &name[0], uint32(len(name)), &serial, nil, nil, &system[0], uint32(len(system))); err != nil {
		return
	}
	if p.Kind != Home {
		p.Label = windows.UTF16ToString(name[:])
	}
	p.Serial = fmt.Sprintf("%08x", serial)
	// The drives of clouds and of other programs have systems of their own.
	if !slices.Contains([]string{"NTFS", "REFS", "FAT", "FAT32", "EXFAT"}, strings.ToUpper(windows.UTF16ToString(system[:]))) {
		p.Slow = true
	}
	p.Unplugs = p.Unplugs || onUSB(p.Root)
}

// onUSB reports whether the drive is plugged in: an external hard disk says
// it is a fixed one. No right is needed to ask.
func onUSB(root string) bool {
	device := strings.TrimSuffix(root, `\`)
	if !strings.HasPrefix(device, `\\`) { // a letter, not the name of a volume
		device = `\\.\` + device
	}
	name, err := windows.UTF16PtrFromString(device)
	if err != nil {
		return false
	}
	h, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	const queryProperty = 0x2d1400 // IOCTL_STORAGE_QUERY_PROPERTY
	var question [3]uint32         // StorageDeviceProperty, PropertyStandardQuery
	var answer [256]uint32         // STORAGE_DEVICE_DESCRIPTOR: BusType is its eighth number
	var n uint32
	if err := windows.DeviceIoControl(h, queryProperty, (*byte)(unsafe.Pointer(&question)), uint32(unsafe.Sizeof(question)),
		(*byte)(unsafe.Pointer(&answer)), uint32(unsafe.Sizeof(answer)), &n, nil); err != nil || n < 32 {
		return false
	}
	switch answer[7] {
	case 4, 7, 12, 13: // FireWire, USB, SD, MMC
		return true
	}
	return false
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
