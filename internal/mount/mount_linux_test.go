// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package mount

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/rclone/rclone/backend/local"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscommon"
)

// testVFS is a VFS on a plain folder, with the cache for writes a drive
// needs.
func testVFS(t *testing.T) (*vfs.VFS, string) {
	t.Helper()
	if err := config.SetCacheDir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "film.mp4"), []byte("frames"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := fs.NewFs(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	opt := vfscommon.Opt
	opt.CacheMode = vfscommon.CacheModeWrites
	opt.WriteBack = fs.Duration(100 * time.Millisecond)
	v := vfs.New(context.Background(), f, &opt)
	t.Cleanup(v.Shutdown)
	return v, src
}

func needFuse(t *testing.T) {
	t.Helper()
	if !Check().OK {
		t.Skip("fusermount is missing")
	}
	if f, err := os.OpenFile("/dev/fuse", os.O_RDWR, 0); err != nil {
		t.Skip("no FUSE here:", err)
	} else {
		f.Close()
	}
}

func TestMountSharesTheVFS(t *testing.T) {
	needFuse(t)
	v, src := testVFS(t)
	point := filepath.Join(t.TempDir(), "drives", "Films")
	m, err := Mount(v, point, "Films")
	if err != nil {
		t.Fatal(err)
	}
	// Other programs use the drive. The test process itself must not: it
	// serves the drive, and Go's poller can wait on its own answer.
	data, err := exec.Command("cat", filepath.Join(point, "film.mp4")).Output()
	if err != nil || string(data) != "frames" {
		t.Fatalf("read through the drive: %q, %v", data, err)
	}
	if err := exec.Command("sh", "-c", `printf hi > "$1"`, "sh", filepath.Join(point, "new.txt")).Run(); err != nil {
		t.Fatal(err)
	}
	if err := m.Unmount(); err != nil {
		t.Fatal(err)
	}
	if m.Err() != nil {
		t.Fatalf("Err after Unmount: %v", m.Err())
	}
	if _, err := os.Stat(point); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the folder made for the drive must go with it: %v", err)
	}
	// The page goes on with the same VFS.
	if _, err := v.Stat("film.mp4"); err != nil {
		t.Fatalf("the VFS must outlive the drive: %v", err)
	}
	// The upload goes on after the drive is gone.
	var data2 []byte
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if data2, err = os.ReadFile(filepath.Join(src, "new.txt")); err == nil {
			break
		}
	}
	if string(data2) != "hi" {
		t.Fatalf("written through the drive: %q, %v", data2, err)
	}
}

func TestMountRefusesFullFolder(t *testing.T) {
	needFuse(t)
	v, _ := testVFS(t)
	point := t.TempDir()
	if err := os.WriteFile(filepath.Join(point, "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Mount(v, point, "x"); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("want ErrNotEmpty, got %v", err)
	}
	if _, err := Mount(v, "relative/path", "x"); !errors.Is(err, ErrNotAbsolute) {
		t.Fatalf("want ErrNotAbsolute, got %v", err)
	}
	if _, err := os.Stat(point + "/x"); err != nil {
		t.Fatal("a refused folder must stay as it was")
	}
}

func TestDriveRemovedOutside(t *testing.T) {
	needFuse(t)
	v, _ := testVFS(t)
	point := filepath.Join(t.TempDir(), "d")
	m, err := Mount(v, point, "d")
	if err != nil {
		t.Fatal(err)
	}
	if err := forceUnmount(point); err != nil {
		t.Fatal(err)
	}
	select {
	case <-m.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("Done must close when the drive is removed outside")
	}
	if m.Err() == nil {
		t.Fatal("Err must say that the drive ended outside the program")
	}
	if _, err := v.Stat("film.mp4"); err != nil {
		t.Fatalf("the VFS must outlive the drive: %v", err)
	}
}
