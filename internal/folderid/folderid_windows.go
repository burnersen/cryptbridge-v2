// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package folderid

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func of(path string) (ID, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ID{}, err
	}
	// No access rights are needed to read the ID; backup semantics allow
	// opening a folder.
	h, err := windows.CreateFile(name, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return ID{}, fmt.Errorf("open %s: %w", path, missing(err))
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return ID{}, fmt.Errorf("identify %s: %w", path, err)
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return ID{}, fmt.Errorf("%s is a file, not a folder", path)
	}
	id := ID{
		Volume: fmt.Sprintf("%08X", info.VolumeSerialNumber),
		Index:  uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow),
	}
	id.Comparable = comparable(path) && info.VolumeSerialNumber != 0
	return id, nil
}

// comparable: a USB stick, a card or a disk of this computer, with a file
// system of Windows. Not a network drive, and not the virtual drive of a
// cloud app (pCloud Drive, Google Drive), whose serial number may change.
func comparable(path string) bool {
	root := filepath.VolumeName(path) + `\`
	r, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return false
	}
	switch windows.GetDriveType(r) {
	case windows.DRIVE_REMOVABLE, windows.DRIVE_FIXED:
	default:
		return false
	}
	var label, fsName [windows.MAX_PATH + 1]uint16
	var serial, maxLen, flags uint32
	if err := windows.GetVolumeInformation(r, &label[0], uint32(len(label)), &serial, &maxLen, &flags, &fsName[0], uint32(len(fsName))); err != nil {
		return false
	}
	switch windows.UTF16ToString(fsName[:]) {
	case "NTFS", "ReFS", "exFAT", "FAT32", "FAT":
	default:
		return false
	}
	// Google Drive for desktop shows itself as a FAT32 disk named "Google Drive".
	if windows.UTF16ToString(label[:]) == "Google Drive" {
		return false
	}
	return true
}

// missing makes the ways Windows reports a missing folder or disk match
// fs.ErrNotExist, a drive letter gone with its stick and a card reader
// without a card included.
func missing(err error) error {
	for _, m := range []windows.Errno{
		windows.ERROR_FILE_NOT_FOUND, windows.ERROR_PATH_NOT_FOUND, windows.ERROR_INVALID_DRIVE,
		windows.ERROR_NOT_READY, windows.ERROR_BAD_NETPATH, windows.ERROR_DEV_NOT_EXIST,
	} {
		if errors.Is(err, m) {
			return fmt.Errorf("%w (%v)", fs.ErrNotExist, err)
		}
	}
	return err
}
