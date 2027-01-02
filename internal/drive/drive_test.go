// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/rclone/rclone/backend/local"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/fs/operations"
	"github.com/rclone/rclone/vfs/vfscommon"

	"github.com/burnersen/CryptCentral/internal/tuning"
	"github.com/burnersen/CryptCentral/internal/vault"
)

// TestMain gives rclone's cache (files being written) a folder of its own.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "drive-cache-")
	if err == nil {
		err = config.SetCacheDir(dir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(dir) // ignore: a temporary folder
	os.Exit(code)
}

// testVaults gives every test vault a name of its own: rclone keeps
// opened remotes by name.
var testVaults atomic.Int64

func testDrive(t *testing.T, files map[string][]byte) *Drive {
	t.Helper()
	return testDriveWith(t, files, nil)
}

// testDriveWith is testDrive with rclone's VFS options changed by change.
func testDriveWith(t *testing.T, files map[string][]byte, change func(*vfscommon.Options)) *Drive {
	t.Helper()
	ctx := context.Background()
	loc := vault.Location{Path: filepath.Join(t.TempDir(), "V")}
	keys := vault.Keys{Password: "pw", Salt: "salt"}
	if err := vault.Create(ctx, loc, vault.DefaultCrypt(), keys); err != nil {
		t.Fatal(err)
	}
	f, err := vault.Open(ctx, fmt.Sprintf("t%d", testVaults.Add(1)), loc, vault.DefaultCrypt(), keys)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		if _, err := operations.Rcat(ctx, f, name, io.NopCloser(bytes.NewReader(data)), time.Now(), nil); err != nil {
			t.Fatal(err)
		}
	}
	opt := tuning.Of(tuning.Films, nil).VFS(false, false, 1<<30)
	if change != nil {
		change(&opt)
	}
	d, err := Open(ctx, f, opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

func TestListHidesCheckFileAndSortsFoldersFirst(t *testing.T) {
	d := testDrive(t, map[string][]byte{"b.mp4": []byte("x"), "A/c.jpg": []byte("y"), "a.txt": []byte("z")})
	list, err := d.List("")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range list {
		names = append(names, e.Name+":"+e.Kind)
	}
	want := "A:folder a.txt:text b.mp4:video"
	if got := join(names); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestOpenFileSeeks(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789"), 20000)
	d := testDrive(t, map[string][]byte{"Films/f.mp4": data})
	f, info, err := d.OpenFile("Films/f.mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if info.Size() != int64(len(data)) {
		t.Fatalf("size %d", info.Size())
	}
	if _, err := f.Seek(150003, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	io.ReadFull(f, buf)
	if string(buf) != "34567" {
		t.Fatalf("read after seek: %q", buf)
	}
}

func TestPathsCannotLeaveTheVault(t *testing.T) {
	for _, p := range []string{"../x", "a/../../b", `a\b`, "a//b", "./a"} {
		if _, err := Clean(p); !errors.Is(err, ErrBadPath) {
			t.Errorf("Clean(%q) must fail", p)
		}
	}
	if p, err := Clean("/Films/x.mp4/"); err != nil || p != "Films/x.mp4" {
		t.Fatalf("Clean: %q %v", p, err)
	}
}

func TestSearch(t *testing.T) {
	d := testDrive(t, map[string][]byte{
		"Series/Breaking.Bad.S01E01.mkv": []byte("x"),
		"Series/Bad.Breaking.mkv":        []byte("x"),
		"Café Crème.mp4":                 []byte("x"),
	})
	res, err := d.Search(context.Background(), "", "break bad", SearchHow{Deep: true})
	if err != nil || len(res.Hits) != 1 || res.Hits[0].Path != "Series/Breaking.Bad.S01E01.mkv" {
		t.Fatalf("deep search: %+v %v", res, err)
	}
	res, _ = d.Search(context.Background(), "", "break bad", SearchHow{})
	if len(res.Hits) != 0 {
		t.Fatalf("search in the folder only: %+v", res)
	}
	res, _ = d.Search(context.Background(), "", "cafe creme", SearchHow{})
	if len(res.Hits) != 1 {
		t.Fatalf("accents: %+v", res)
	}
}

func join(s []string) string {
	out := ""
	for i, x := range s {
		if i > 0 {
			out += " "
		}
		out += x
	}
	return out
}

// Closing a vault while a file waits for its upload must keep the file in
// the cache: the page promises that it goes on at the next start.
func TestCloseKeepsWhatWaitsForItsUpload(t *testing.T) {
	ctx := context.Background()
	loc := vault.Location{Path: filepath.Join(t.TempDir(), "V")}
	keys := vault.Keys{Password: "pw", Salt: "salt"}
	if err := vault.Create(ctx, loc, vault.DefaultCrypt(), keys); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("t%d", testVaults.Add(1))
	f, err := vault.Open(ctx, name, loc, vault.DefaultCrypt(), keys)
	if err != nil {
		t.Fatal(err)
	}
	opt := tuning.Of(tuning.Films, nil).VFS(true, false, 1<<30) // like a cloud: full cache
	opt.WriteBack = fs.Duration(time.Hour)                      // the upload waits
	d, err := Open(ctx, f, opt)
	if err != nil {
		t.Fatal(err)
	}
	h, err := d.VFS().OpenFile("late.txt", os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	h.Write([]byte("not uploaded yet"))
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	if n := d.Waiting(); n != 1 {
		t.Fatalf("waiting: %d", n)
	}
	d.Close()
	found := false
	filepath.WalkDir(config.GetCacheDir(), func(p string, e os.DirEntry, err error) error {
		if err == nil && e.Name() == "late.txt" && !e.IsDir() {
			found = true
		}
		return nil
	})
	if !found {
		t.Fatal("the file that waited for its upload is gone from the cache")
	}
}
