// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/disks"
)

// A real disk without a letter, mounted at a folder (the user keeps his
// so, 01.01.2027: a search in C: found nothing on C:\Disk3). Its disk is a
// file in the folder of the test; only an administrator can attach one.
func TestMountedDisk(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	own, err := filepath.EvalSymlinks(t.TempDir()) // the long name: detaching asks for it
	if err != nil {
		t.Fatal(err)
	}
	file, at := filepath.Join(own, "disk.vhd"), filepath.Join(dir, "Disk3")
	if err := os.Mkdir(at, 0o700); err != nil {
		t.Fatal(err)
	}
	part := func(lines ...string) (string, error) {
		script := filepath.Join(t.TempDir(), "script.txt")
		if err := os.WriteFile(script, []byte(strings.Join(lines, "\r\n")+"\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("diskpart", "/s", script).CombinedOutput()
		return string(out), err
	}
	pick := `select vdisk file="` + file + `"`
	t.Cleanup(func() {
		// Right after it was made, Windows may still hold the disk for a moment.
		var out []byte
		for range 20 {
			out, _ = exec.Command("powershell", "-NoProfile", "-Command", "Dismount-DiskImage -ImagePath '"+file+"'").CombinedOutput() // ignore: the file says it
			if err := os.Remove(file); err == nil || os.IsNotExist(err) {
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
		t.Errorf("the disk of the test stays: %s", out)
	})
	if out, err := part(`create vdisk file="`+file+`" maximum=64 type=expandable`, pick, "attach vdisk",
		"create partition primary", "format fs=ntfs quick", `assign mount="`+at+`"`); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("diskpart: %v %s", err, out)
		}
		t.Skipf("no disk can be attached here: %v", err)
	}
	p, ok := disks.Mounted(at)
	if !ok || p.Root == "" || p.Name != "" || p.Slow || p.Unplugs || p.Serial == "" {
		t.Fatalf("%v %+v", ok, p)
	}
	if c, ok := disks.Mounted(`C:\`); !ok || c.Name != "C:" {
		t.Fatalf("%v %+v", ok, c)
	}
	if _, ok := disks.Mounted(dir); ok {
		t.Fatal("an ordinary folder")
	}
	write(t, dir, "own film.txt", "Disk3/Deep/disk film.txt")
	d := diskOf(t, dir, &Guard{})
	find := func(want ...string) {
		t.Helper()
		var got []string
		for range 200 {
			res, err := d.Search(t.Context(), "", "film", SearchHow{Deep: true})
			if err != nil {
				t.Fatal(err)
			}
			got = nil
			for _, e := range res.Hits {
				got = append(got, e.Path)
			}
			slices.Sort(got)
			if slices.Equal(got, want) {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("found %q, want %q", got, want)
	}
	find("Disk3/Deep/disk film.txt", "own film.txt") // without an index

	d.KeepDiskIndex(NewDiskIndex(t.Context(), d, DiskIndexOptions{Watch: true}))
	indexReady(t, d)
	find("Disk3/Deep/disk film.txt", "own film.txt")
	sizesAre(t, d, map[string]int64{"Disk3": 24, "Disk3/Deep": 24}) // its text is its name
	// Changed by another program: the disk reports it by itself.
	write(t, dir, "Disk3/Deep/new film.txt")
	find("Disk3/Deep/disk film.txt", "Disk3/Deep/new film.txt", "own film.txt")
	if err := os.Rename(filepath.Join(at, "Deep"), filepath.Join(at, "Other")); err != nil {
		t.Fatal(err)
	}
	find("Disk3/Other/disk film.txt", "Disk3/Other/new film.txt", "own film.txt")
	d.KeepDiskIndex(nil)

	// The disk has a trash of its own, for long paths (1.0.2) as for short ones.
	long := strings.Repeat("A long name ", 11) + "film.txt"
	deep := "Disk3/" + strings.Repeat("A long name ", 11) + "folder/" + long
	write(t, dir, deep)
	if err := d.Delete(t.Context(), []string{deep, "Disk3/Other/new film.txt"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{deep, "Disk3/Other/new film.txt"} {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(p))); !os.IsNotExist(err) {
			t.Errorf("still there: %s %v", p, err)
		}
	}
	if kept, err := filepath.Glob(filepath.Join(at, "$Recycle.Bin", "S-*", "$R*.txt")); err != nil || len(kept) != 2 {
		t.Errorf("in the trash of the disk: %q %v", kept, err)
	}
}
