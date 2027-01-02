// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package mount

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	_ "github.com/rclone/rclone/cmd/mount" // registers the mount method "mount"
	"github.com/rclone/rclone/cmd/mountlib"
)

// method is rclone's FUSE mount (bazil.org/fuse), without cgo. It uses
// fusermount3 from the package fuse3.
const method = "mount"

// Check tells whether drives work here.
func Check() Support {
	if fusermount() == "" {
		return Support{Missing: MissingFuse}
	}
	return Support{OK: true}
}

func fusermount() string {
	for _, name := range []string{"fusermount3", "fusermount"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
		for _, dir := range []string{"/usr/bin", "/bin"} {
			p := filepath.Join(dir, name)
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

// preparePoint makes the folder for the drive, or checks that the one there
// is empty. A drive left behind by a crash ("transport endpoint is not
// connected") is detached first.
func preparePoint(point string) (string, bool, error) {
	point = filepath.Clean(point)
	if !filepath.IsAbs(point) || point == "/" {
		return "", false, fmt.Errorf("%s: %w", point, ErrNotAbsolute)
	}
	_, err := os.Stat(point)
	if errors.Is(err, syscall.ENOTCONN) {
		_ = forceUnmount(point) // ignore: the next check says whether it helped
		_, err = os.Stat(point)
	}
	created := errors.Is(err, os.ErrNotExist)
	if err := os.MkdirAll(point, 0o700); err != nil {
		return "", false, err
	}
	if err := mountlib.CheckMountEmpty(point); err != nil {
		return "", false, fmt.Errorf("%s: %w", point, ErrNotEmpty)
	}
	return point, created, nil
}

// removePoint removes the folder of a drive if preparePoint made it; only
// while it is empty.
func removePoint(point string, created bool) {
	if created {
		_ = os.Remove(point) // ignore: a folder that is not empty stays
	}
}

// forceUnmount detaches a FUSE drive lazily.
func forceUnmount(point string) error {
	fm := fusermount()
	if fm == "" {
		return errors.New("fusermount is missing")
	}
	return exec.Command(fm, "-u", "-z", point).Run()
}

// setOptions: the file manager shows the vault's name.
func setOptions(opt *mountlib.Options, name string) { opt.SetVolumeName(name) }

// Letters: Linux has no drive letters.
func FreeLetters() []string { return nil }
