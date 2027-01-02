// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package folderid

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func of(path string) (ID, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return ID{}, err
	}
	if !fi.IsDir() {
		return ID{}, fmt.Errorf("%s is a file, not a folder", path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return ID{}, err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	dev := deviceOf(abs, "/proc/self/mountinfo")
	uuid := uuidOf(dev, "/dev/disk/by-uuid")
	return ID{Volume: uuid, Comparable: uuid != ""}, nil
}

// deviceOf returns the device that holds path: the source of the mount
// with the longest mount point above path, from mountinfo.
func deviceOf(path, mountinfo string) string {
	f, err := os.Open(mountinfo)
	if err != nil {
		return ""
	}
	defer f.Close() // read only
	best, dev := "", ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		// 36 35 98:0 /mnt1 /mnt2 rw,noatime master:1 - ext3 /dev/root rw
		left, right, ok := strings.Cut(sc.Text(), " - ")
		if !ok {
			continue
		}
		l, r := strings.Fields(left), strings.Fields(right)
		if len(l) < 5 || len(r) < 2 {
			continue
		}
		point := unescape(l[4])
		if !under(path, point) || len(point) < len(best) {
			continue
		}
		best, dev = point, r[1]
	}
	return dev
}

func under(path, point string) bool {
	return point == "/" || path == point || strings.HasPrefix(path, point+"/")
}

// unescape undoes the octal escapes of mountinfo (a space is \040).
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			var c byte
			if _, err := fmt.Sscanf(s[i+1:i+4], "%03o", &c); err == nil {
				b.WriteByte(c)
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// uuidOf finds the file system UUID of a device in the folder of links
// that udev keeps.
func uuidOf(dev, byUUID string) string {
	if !strings.HasPrefix(dev, "/dev/") {
		return "" // tmpfs, a FUSE drive, a network share
	}
	return linkTo(dev, byUUID)
}

// linkTo returns the name of the link in dir that points to target.
func linkTo(target, dir string) string {
	want, err := filepath.EvalSymlinks(target)
	if err != nil {
		want = target
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		t, err := filepath.EvalSymlinks(filepath.Join(dir, e.Name()))
		if err == nil && t == want {
			return e.Name()
		}
	}
	return ""
}
