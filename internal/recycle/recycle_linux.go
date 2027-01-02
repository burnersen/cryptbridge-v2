// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package recycle

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// can is a trash folder: files/ holds what was deleted, info/ where it was.
type can struct {
	dir string
	top string // paths in info are relative to this folder; "": absolute
}

func has(dir string) bool {
	_, err := canFor(dir)
	return err == nil
}

func device(p string) (uint64, error) {
	var st unix.Stat_t
	if err := unix.Lstat(p, &st); err != nil {
		return 0, err
	}
	return st.Dev, nil
}

// canFor finds the trash for what lies in dir: the one in the home folder
// for its own disk, else the one at the top of the disk dir is on. It makes
// the trash where there is none yet.
func canFor(dir string) (can, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return can{}, err
	}
	dev, err := device(dir + "/.") // of the folder, not of a link to it
	if err != nil {
		return can{}, err
	}
	if data := dataHome(); data != "" {
		if err := os.MkdirAll(data, 0o700); err == nil {
			if d, err := device(data); err == nil && d == dev {
				return can{dir: filepath.Join(data, "Trash")}.ready()
			}
		}
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return can{}, err
	}
	top := dir
	for top != "/" {
		up := filepath.Dir(top)
		if d, err := device(up); err != nil || d != dev {
			break
		}
		top = up
	}
	uid := strconv.Itoa(os.Getuid())
	// A shared .Trash counts only as the administrator is meant to make it:
	// a real folder with the sticky bit.
	if st, err := os.Lstat(filepath.Join(top, ".Trash")); err == nil && st.IsDir() && st.Mode()&fs.ModeSticky != 0 {
		if c, err := (can{dir: filepath.Join(top, ".Trash", uid), top: top}).ready(); err == nil {
			return c, nil
		}
	}
	return can{dir: filepath.Join(top, ".Trash-"+uid), top: top}.ready()
}

func dataHome() string {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return d
	}
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		return filepath.Join(home, ".local", "share")
	}
	return ""
}

// ready makes the folders of the trash and checks that they are ours.
func (c can) ready() (can, error) {
	for _, d := range []string{c.dir, filepath.Join(c.dir, "files"), filepath.Join(c.dir, "info")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return c, errors.Join(ErrNoTrash, err)
		}
		var st unix.Stat_t
		if err := unix.Lstat(d, &st); err != nil {
			return c, errors.Join(ErrNoTrash, err)
		}
		if st.Mode&unix.S_IFMT != unix.S_IFDIR || int(st.Uid) != os.Getuid() || unix.Access(d, unix.W_OK) != nil {
			return c, ErrNoTrash
		}
	}
	return c, nil
}

func move(path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	c, err := canFor(filepath.Dir(path))
	if err != nil {
		return err
	}
	from := path
	if c.top != "" {
		real, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return err
		}
		if from, err = filepath.Rel(c.top, filepath.Join(real, filepath.Base(path))); err != nil {
			return err
		}
	}
	note := "[Trash Info]\nPath=" + (&url.URL{Path: from}).EscapedPath() + "\nDeletionDate=" + time.Now().Format("2006-01-02T15:04:05") + "\n"
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	for i := 1; i < 10000; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s.%d%s", strings.TrimSuffix(base, ext), i, ext)
		}
		info := filepath.Join(c.dir, "info", name+".trashinfo")
		f, err := os.OpenFile(info, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, err = f.WriteString(note)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		to := filepath.Join(c.dir, "files", name)
		if err == nil {
			// Never over something that lies there without a note.
			err = unix.Renameat2(unix.AT_FDCWD, path, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
			if errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) { // a file system without it
				if _, serr := os.Lstat(to); errors.Is(serr, fs.ErrNotExist) {
					err = os.Rename(path, to)
				} else {
					err = unix.EEXIST
				}
			}
		}
		if err == nil {
			return nil
		}
		_ = os.Remove(info) // ignore: the error of the move is what counts
		if errors.Is(err, unix.EEXIST) {
			continue
		}
		if errors.Is(err, unix.EXDEV) {
			return ErrNoTrash // another file system on the same disk (btrfs, bind mounts)
		}
		return err
	}
	return ErrNoTrash
}
