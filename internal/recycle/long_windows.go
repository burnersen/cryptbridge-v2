// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package recycle

// The recycle bin for long paths (1.0.2, a film of the user in a folder that
// repeats its long name: 346 characters). The shell stops at 260 and can not
// put such a file into the bin, the Explorer neither. So the program does
// what the shell does, which is little: in $Recycle.Bin\SID of the disk the
// file gets the name $R and six characters, and beside it lies $I with the
// same characters, which says what it was called, how large it is and when
// it was deleted. The Explorer shows it and brings it back like any other.

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

var procUpdateBinIcon = shell32.NewProc("SHUpdateRecycleBinIcon")

// volumeOf is the top of the disk dir lies on, with a backslash at the end;
// a disk can also be mounted at a folder (C:\Disk3\).
func volumeOf(dir string) (string, error) {
	p, err := windows.UTF16PtrFromString(extended(dir))
	if err != nil {
		return "", err
	}
	buf := make([]uint16, 32768)
	if err := windows.GetVolumePathName(p, &buf[0], uint32(len(buf))); err != nil {
		return "", err
	}
	return strings.TrimPrefix(windows.UTF16ToString(buf), `\\?\`), nil
}

// extended is path in the form that may be longer than 260 characters.
func extended(path string) string {
	if strings.HasPrefix(path, `\\`) {
		return path
	}
	return `\\?\` + path
}

// longInside reports whether something in the folder path is too long for
// the shell. It would ask in a window of its own whether to delete for good,
// whatever the flags say, and wait for the answer.
func longInside(path string) bool {
	found := false
	_ = filepath.WalkDir(path, func(p string, _ fs.DirEntry, err error) error { // what cannot be read, the shell will say
		if err != nil {
			return fs.SkipDir
		}
		if utf16Len(p) >= maxPath {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

// moveLong puts path into the recycle bin of its disk without the shell.
// Only renaming, so it is there or still in its place, never in between.
func moveLong(path string) error {
	volume, err := volumeOf(filepath.Dir(path))
	if err != nil {
		return err
	}
	bin, err := ownBin(volume)
	if err != nil {
		return errors.Join(ErrNoTrash, err)
	}
	size, err := sizeOf(path)
	if err != nil {
		return err
	}
	for try := 0; ; try++ {
		name := randomName() + filepath.Ext(path)
		info, kept := filepath.Join(bin, "$I"+name), filepath.Join(bin, "$R"+name)
		if _, err := os.Lstat(kept); err == nil && try < 10 {
			continue
		}
		err := writeNew(info, note(path, size, time.Now()))
		if errors.Is(err, fs.ErrExist) && try < 10 {
			continue
		}
		if err != nil {
			return err
		}
		if err := os.Rename(path, kept); err != nil {
			_ = os.Remove(info) // without its file it says nothing
			if errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) {
				return errors.Join(ErrNoTrash, err)
			}
			return err
		}
		procUpdateBinIcon.Call()
		return nil
	}
}

// ownBin is the folder of this user in the recycle bin of the disk. Windows
// makes it with the first thing deleted there; before that it is made here.
func ownBin(volume string) (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	top := filepath.Join(volume, "$Recycle.Bin")
	bin := filepath.Join(top, user.User.Sid.String())
	if st, err := os.Lstat(bin); err == nil && st.IsDir() {
		return bin, nil
	}
	for _, dir := range []string{top, bin} {
		err := os.Mkdir(dir, 0o700)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		hide(dir)
	}
	ini := filepath.Join(bin, "desktop.ini") // makes the folder a recycle bin for the Explorer
	if err := writeNew(ini, []byte("[.ShellClassInfo]\r\nCLSID={645FF040-5081-101B-9F08-00AA002F954E}\r\nLocalizedResourceName=@%SystemRoot%\\system32\\shell32.dll,-8964\r\n")); err != nil {
		return "", err
	}
	hide(ini)
	return bin, nil
}

// hide gives path the marks the shell gives its own; without them it only
// looks untidy.
func hide(path string) {
	if p, err := windows.UTF16PtrFromString(extended(path)); err == nil {
		_ = windows.SetFileAttributes(p, windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_ATTRIBUTE_SYSTEM) // only the look
	}
}

// note is the content of $I, in the form Windows 10 and 11 write: version 2,
// size, time of deleting, length of the path with its zero, the path.
func note(path string, size int64, at time.Time) []byte {
	name, err := windows.UTF16FromString(path)
	if err != nil { // a zero inside: no such path exists
		name = []uint16{0}
	}
	ft := windows.NsecToFiletime(at.UnixNano())
	var b bytes.Buffer
	for _, v := range []any{int64(2), size, ft.LowDateTime, ft.HighDateTime, uint32(len(name)), name} {
		_ = binary.Write(&b, binary.LittleEndian, v) // a Buffer takes everything
	}
	return b.Bytes()
}

// sizeOf is the size of a file, or of all files in a folder.
func sizeOf(path string) (int64, error) {
	var sum int64
	err := filepath.WalkDir(path, func(_ string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		st, err := e.Info()
		if err == nil {
			sum += st.Size()
		}
		return err
	})
	return sum, err
}

func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(path) // half a note is none
	}
	return err
}

func randomName() string {
	const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ012345"
	b := make([]byte, 6)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	for i := range b {
		b[i] = letters[b[i]%32]
	}
	return string(b)
}
