// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package oldname

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Places are the files and folders of the program under one name.
type Places struct {
	Config string // the settings file
	Log    string
	Data   string // the folder with the keyring
	Mounts string // Linux: the folder of the drives; "" none
}

// Keyring is the file the program cannot do without: where it is, is the
// data of the user.
const Keyring = "keyring.json"

// BackupDir is the folder in the data folder with a copy of the small files
// as they were: a version before 1.0.0 does not read what this one writes.
const BackupDir = "before-1.0.0"

const backupMax = 32 << 20 // larger files (indexes, films on their way) can be made again

// Outcome is what Move did.
type Outcome struct {
	Found bool     // there was something of before
	Moved bool     // and it is in its new place now
	Notes []string // for the log: no names of vaults or files in them
}

// Move brings everything from the old places to the new ones, by renaming
// only, so nothing is copied and nothing can be half there. If one step
// fails, those before are taken back and the error says so: the program goes
// on with the old places then and tries again at its next start.
func Move(old, now Places) (Outcome, error) {
	var o Outcome
	switch {
	case old.Data == "", old == now:
		return o, nil
	case old.Data == now.Data: // one folder for all (a stick): the settings file carries the name
		if !exists(old.Config) || exists(now.Config) {
			return o, nil
		}
	case !exists(old.Config) && !exists(old.Data):
		return o, nil
	}
	o.Found = true
	hasOld, hasNew := exists(filepath.Join(old.Data, Keyring)), exists(filepath.Join(now.Data, Keyring))
	if old.Data != now.Data && hasNew {
		o.Notes = append(o.Notes, "the folders of before 1.0.0 are there, but so is a keyring in the new ones: both are left as they are")
		return o, nil
	}
	if err := backup(old); err != nil {
		return o, fmt.Errorf("copy the small files first: %w", err)
	}

	var done []step
	back := func(err error) error {
		for i := len(done) - 1; i >= 0; i-- {
			if e := rename(done[i].to, done[i].from); e != nil {
				err = errors.Join(err, fmt.Errorf("take a step back: %w", e))
			}
		}
		return err
	}
	for _, s := range steps(old, now) {
		if !exists(s.from) {
			continue
		}
		if exists(s.to) {
			if !s.dir || !hasOld {
				continue // the new one counts
			}
			// A folder of the new name without a keyring, from a start that
			// came to nothing: out of the way, not away.
			aside := step{from: s.to, to: s.to + ".aside-" + time.Now().Format("20060102-150405")}
			if err := rename(aside.from, aside.to); err != nil {
				return o, back(err)
			}
			done = append(done, aside)
			o.Notes = append(o.Notes, "a folder without a keyring stood in the way, now: "+filepath.Base(aside.to))
		}
		if err := os.MkdirAll(filepath.Dir(s.to), 0o755); err != nil {
			return o, back(err)
		}
		if err := rename(s.from, s.to); err != nil {
			return o, back(err)
		}
		done = append(done, s)
	}
	o.Moved = true
	moveMounts(old, now, &o)
	return o, nil
}

type step struct {
	from, to string
	dir      bool
}

// steps are the folders, then the files in them that carry the name.
func steps(old, now Places) []step {
	var list []step
	add := func(s step) {
		if s.from == s.to {
			return
		}
		for _, l := range list {
			if l.from == s.from {
				return // settings and data in one folder
			}
		}
		list = append(list, s)
	}
	add(step{from: old.Data, to: now.Data, dir: true})
	add(step{from: filepath.Dir(old.Config), to: filepath.Dir(now.Config), dir: true})
	in := func(newFile, oldFile string) string {
		return filepath.Join(filepath.Dir(newFile), filepath.Base(oldFile))
	}
	for _, end := range []string{"", ".bak"} {
		add(step{from: in(now.Config, old.Config) + end, to: now.Config + end})
	}
	for _, end := range []string{"", ".1", ".2", ".3"} {
		add(step{from: in(now.Log, old.Log) + end, to: now.Log + end})
	}
	return list
}

// moveMounts moves the folder of the drives. A link stays at the old place,
// for programs that save into a vault there. Nothing depends on it, so a
// failure is only noted.
func moveMounts(old, now Places, o *Outcome) {
	if old.Mounts == "" || old.Mounts == now.Mounts || !exists(old.Mounts) || exists(now.Mounts) {
		return
	}
	if st, err := os.Lstat(old.Mounts); err != nil || !st.IsDir() {
		return
	}
	if err := os.Rename(old.Mounts, now.Mounts); err != nil {
		o.Notes = append(o.Notes, "the folder of the drives stays where it was: "+cause(err))
		return
	}
	if err := os.Symlink(filepath.Base(now.Mounts), old.Mounts); err != nil {
		o.Notes = append(o.Notes, "no link at the old folder of the drives: "+cause(err))
	}
}

// backup copies the settings and the small files of the data folder.
func backup(old Places) error {
	to := filepath.Join(old.Data, BackupDir)
	if exists(filepath.Join(to, Keyring)) || !exists(old.Data) {
		return nil // kept by a try before: that one is the older, whole one
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	list, err := os.ReadDir(old.Data)
	if err != nil {
		return err
	}
	files := []string{old.Config}
	for _, e := range list {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && info.Size() <= backupMax {
			files = append(files, filepath.Join(old.Data, e.Name()))
		}
	}
	for _, f := range files {
		if err := copyFile(f, filepath.Join(to, filepath.Base(f))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close() // read only
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// rename waits a little on Windows, where a virus scanner or the Explorer
// may hold a folder for a moment. A variable, so a test can let it fail.
var rename = func(from, to string) error {
	err := os.Rename(from, to)
	for i := 0; err != nil && runtime.GOOS == "windows" && i < 20; i++ {
		time.Sleep(250 * time.Millisecond)
		err = os.Rename(from, to)
	}
	return err
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// cause is an error without the path in it.
func cause(err error) string {
	var l *os.LinkError
	if errors.As(err, &l) {
		return l.Err.Error()
	}
	return err.Error()
}

// File is the name of today for a file named after the program, such as
// cryptbridge-v2.exe or "cryptbridge-v2 (1).exe"; "" for any other.
func File(name, id string) string {
	if len(name) < len(ID) || !strings.EqualFold(name[:len(ID)], ID) {
		return ""
	}
	return id + name[len(ID):]
}
