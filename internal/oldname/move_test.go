// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package oldname

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// two are the old and the new places below dir, as on Linux and Windows.
func two(dir string) (old, now Places) {
	at := func(name, id string) Places {
		p := Places{Config: filepath.Join(dir, "config", name, name+".ini"), Data: filepath.Join(dir, "state", name),
			Log: filepath.Join(dir, "state", name, "logs", id+".log")}
		if runtime.GOOS != "windows" { // drives are letters there
			p.Mounts = filepath.Join(dir, name)
		}
		return p
	}
	return at(Name, ID), at("CryptCentral", "cryptcentral")
}

func write(t *testing.T, files ...string) {
	t.Helper()
	for _, f := range files {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("of "+filepath.Base(f)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// tree lists the files below dir, without the copies of backup.
func tree(t *testing.T, dir string) string {
	t.Helper()
	var list []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.Contains(p, BackupDir) {
			rel, _ := filepath.Rel(dir, p)
			list = append(list, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(list)
	return strings.Join(list, "\n")
}

func someData(t *testing.T, old Places) {
	t.Helper()
	write(t, old.Config, old.Config+".bak", old.Log, old.Log+".1", filepath.Join(old.Data, Keyring),
		filepath.Join(old.Data, "library.bin"), filepath.Join(old.Data, "cache", "vfs", "film"))
	if old.Mounts == "" {
		return
	}
	if err := os.MkdirAll(filepath.Join(old.Mounts, "Films"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestMove(t *testing.T) {
	dir := t.TempDir()
	old, now := two(dir)
	if o, err := Move(old, now); err != nil || o.Found {
		t.Fatalf("nothing there: %+v %v", o, err)
	}
	someData(t, old)
	o, err := Move(old, now)
	if err != nil || !o.Found || !o.Moved || len(o.Notes) != 0 {
		t.Fatalf("%+v %v", o, err)
	}
	want := `CryptBridge-v2
config/CryptCentral/CryptCentral.ini
config/CryptCentral/CryptCentral.ini.bak
state/CryptCentral/cache/vfs/film
state/CryptCentral/keyring.json
state/CryptCentral/library.bin
state/CryptCentral/logs/cryptcentral.log
state/CryptCentral/logs/cryptcentral.log.1`
	if old.Mounts == "" {
		_, want, _ = strings.Cut(want, "\n") // without the link for other programs
	} else if _, err := os.Stat(filepath.Join(old.Mounts, "Films")); err != nil {
		t.Fatal("the old folder of the drives leads nowhere")
	}
	if got := tree(t, dir); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	for _, f := range []string{Keyring, "library.bin", filepath.Base(old.Config)} {
		if _, err := os.Stat(filepath.Join(now.Data, BackupDir, f)); err != nil {
			t.Errorf("not kept as it was: %v", err)
		}
	}
	if o, err := Move(old, now); err != nil || o.Found {
		t.Fatalf("again: %+v %v", o, err)
	}
}

// Whatever step fails, everything is back in its old place after it.
func TestMoveTakesBackWhatItDid(t *testing.T) {
	works := rename
	t.Cleanup(func() { rename = works })
	for fail := 1; ; fail++ {
		rename = works
		dir := t.TempDir()
		old, now := two(dir)
		someData(t, old)
		write(t, filepath.Join(now.Data, "logs", "x.log")) // of a start that came to nothing
		before := tree(t, dir)
		n := 0
		rename = func(from, to string) error {
			if n++; n == fail {
				return errors.New("in use")
			}
			return works(from, to)
		}
		o, err := Move(old, now)
		if err == nil {
			if fail < 6 || !o.Moved {
				t.Fatalf("only %d steps: %+v", fail-1, o)
			}
			return
		}
		if o.Moved || !o.Found || tree(t, dir) != before {
			t.Fatalf("step %d: %+v %v\n%s", fail, o, err, tree(t, dir))
		}
	}
}

// Two keyrings: nobody but the user can say which one counts.
func TestMoveLeavesTwoKeyringsAlone(t *testing.T) {
	dir := t.TempDir()
	old, now := two(dir)
	someData(t, old)
	write(t, filepath.Join(now.Data, Keyring))
	before := tree(t, dir)
	o, err := Move(old, now)
	if err != nil || o.Moved || len(o.Notes) != 1 || tree(t, dir) != before {
		t.Fatalf("%+v %v", o, err)
	}
}

// A portable copy has everything in one folder; only names in it change.
func TestMoveInOneFolder(t *testing.T) {
	dir := t.TempDir()
	at := func(name, id string) Places {
		return Places{Config: filepath.Join(dir, name+".ini"), Log: filepath.Join(dir, "logs", id+".log"), Data: filepath.Join(dir, "data"), Mounts: filepath.Join(dir, "drives")}
	}
	old, now := at(Name, ID), at("CryptCentral", "cryptcentral")
	write(t, old.Config, old.Log, filepath.Join(old.Data, Keyring), filepath.Join(dir, "portable.txt"))
	o, err := Move(old, now)
	if err != nil || !o.Moved {
		t.Fatalf("%+v %v", o, err)
	}
	if got, want := tree(t, dir), "CryptCentral.ini\ndata/keyring.json\nlogs/cryptcentral.log\nportable.txt"; got != want {
		t.Fatalf("got\n%s", got)
	}
	if o, err := Move(old, now); err != nil || o.Found {
		t.Fatalf("again: %+v %v", o, err)
	}
}

func TestFile(t *testing.T) {
	for in, want := range map[string]string{
		"cryptbridge-v2.exe": "cryptcentral.exe", "CryptBridge-v2-arm64.exe": "cryptcentral-arm64.exe",
		"cryptbridge-v2 (1).exe": "cryptcentral (1).exe", "cryptbridge-v2": "cryptcentral", "vaults.exe": "", "cryptbridge.exe": "",
	} {
		if got := File(in, "cryptcentral"); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}
