// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package folderid

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDeviceOfTakesTheLongestMountPoint(t *testing.T) {
	info := filepath.Join(t.TempDir(), "mountinfo")
	os.WriteFile(info, []byte(`22 1 8:1 / / rw - ext4 /dev/sda1 rw
40 22 8:17 / /media/me/MY\040STICK rw,nosuid - vfat /dev/sdb1 rw
41 22 0:50 / /media/me/MY rw - tmpfs tmpfs rw
`), 0o600)
	for path, want := range map[string]string{
		"/home/me/Vault":             "/dev/sda1",
		"/media/me/MY STICK/Vault":   "/dev/sdb1",
		"/media/me/MY STICK":         "/dev/sdb1",
		"/media/me/MY STICKER/Vault": "/dev/sda1",
		"/media/me/MY/inside":        "tmpfs",
	} {
		if got := deviceOf(path, info); got != want {
			t.Errorf("deviceOf(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestUUIDOf(t *testing.T) {
	dir := t.TempDir()
	dev := filepath.Join(dir, "sdb1")
	os.WriteFile(dev, nil, 0o600)
	links := filepath.Join(dir, "by-uuid")
	os.Mkdir(links, 0o700)
	os.Symlink(dev, filepath.Join(links, "1234-ABCD"))
	if got := uuidOf("/dev/x", links); got != "" {
		t.Errorf("an unknown device: %q", got)
	}
	if got := uuidOf("tmpfs", links); got != "" {
		t.Errorf("no device: %q", got)
	}
	if got := linkTo(dev, links); got != "1234-ABCD" {
		t.Errorf("uuid: %q", got)
	}
}
