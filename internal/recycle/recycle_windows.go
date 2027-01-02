// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package recycle

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32             = windows.NewLazySystemDLL("shell32.dll")
	procFileOperation   = shell32.NewProc("SHFileOperationW")
	procQueryRecycleBin = shell32.NewProc("SHQueryRecycleBinW")
)

// fileOp is SHFILEOPSTRUCTW on 64 bit Windows (the program has no other).
type fileOp struct {
	hwnd     uintptr
	fn       uint32
	from     *uint16
	to       *uint16
	flags    uint16
	aborted  int32
	mappings uintptr
	title    *uint16
}

// binInfo is SHQUERYRBINFO.
type binInfo struct {
	size  uint32
	bytes int64
	items int64
}

const (
	foDelete = 3

	fofSilent         = 0x0004
	fofNoConfirmation = 0x0010
	fofAllowUndo      = 0x0040
	fofNoErrorUI      = 0x0400
	// fofWantNukeWarning: Windows asks before it deletes something for good
	// that does not fit into the recycle bin.
	fofWantNukeWarning = 0x4000

	// maxPath is what SHFileOperation can take.
	maxPath = 259
)

func has(dir string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil || strings.HasPrefix(abs, `\\`) {
		return false
	}
	volume, err := volumeOf(abs)
	if err != nil {
		return false
	}
	root, err := windows.UTF16PtrFromString(volume)
	if err != nil || windows.GetDriveType(root) != windows.DRIVE_FIXED {
		return false
	}
	info := binInfo{}
	info.size = uint32(unsafe.Sizeof(info))
	hr, _, _ := procQueryRecycleBin.Call(uintptr(unsafe.Pointer(root)), uintptr(unsafe.Pointer(&info)))
	return hr == 0
}

func move(path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	// Without a trash the shell would delete for good.
	if !has(filepath.Dir(path)) {
		return ErrNoTrash
	}
	from, err := windows.UTF16FromString(path)
	if err != nil {
		return err
	}
	if len(from) > maxPath || longInside(path) {
		return moveLong(path)
	}
	from = append(from, 0) // a list of paths ends with an empty one

	runtime.LockOSThread() // COM belongs to a thread
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err == nil {
		defer windows.CoUninitialize()
	}
	op := fileOp{fn: foDelete, from: &from[0], flags: fofSilent | fofNoConfirmation | fofAllowUndo | fofNoErrorUI | fofWantNukeWarning}
	code, _, _ := procFileOperation.Call(uintptr(unsafe.Pointer(&op)))
	runtime.KeepAlive(from)
	switch {
	case code == 0x20: // ERROR_SHARING_VIOLATION
		return windows.ERROR_SHARING_VIOLATION
	case code == 0x5 || code == 0x78: // access denied, also the shell's own code
		return os.ErrPermission
	case code != 0:
		return fmt.Errorf("recycle bin: code %#x", code)
	case op.aborted != 0:
		return errors.New("recycle bin: cancelled")
	}
	if _, err := os.Lstat(path); err == nil {
		return errors.New("recycle bin: the file is still there")
	}
	return nil
}
