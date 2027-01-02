// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/operations"

	"github.com/burnersen/CryptCentral/internal/oldname"
)

// putOldCheckFile makes the vault as a version before 1.0.0 left it.
func putOldCheckFile(t *testing.T, f fs.Fs) {
	t.Helper()
	ctx := context.Background()
	text := []byte("This file lets CryptBridge verify the keys of this vault.\r\n")
	if _, err := operations.Rcat(ctx, f, oldname.CheckFile, io.NopCloser(bytes.NewReader(text)), time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	o, err := f.NewObject(ctx, checkFile)
	if err == nil {
		err = o.Remove(ctx)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func has(f fs.Fs, name string) bool {
	_, err := f.NewObject(context.Background(), name)
	return err == nil
}

// The check file of before is hidden and protected like the one of today,
// and becomes it when the vault opens; nothing else in the vault changes.
func TestOldCheckFileIsRenewed(t *testing.T) {
	d := testDrive(t, map[string][]byte{"Films/a.mp4": []byte("a"), "b.txt": []byte("b")})
	putOldCheckFile(t, d.Fs())
	if names := listNames(t, d, ""); names != "Films b.txt" {
		t.Fatalf("top holds %q", names)
	}
	if _, err := d.VFS().Stat(oldname.CheckFile); err == nil {
		t.Fatal("seen on the drive")
	}
	if !d.protected(oldname.CheckFile) {
		t.Fatal("not protected")
	}
	gone, err := d.DropTrashes(context.Background())
	if err != nil || join(gone) != oldname.CheckFile {
		t.Fatalf("%v %v", gone, err)
	}
	if !has(d.Fs(), checkFile) || has(d.Fs(), oldname.CheckFile) {
		t.Fatal("not renewed")
	}
	if names := listNames(t, d, ""); names != "Films b.txt" {
		t.Fatalf("top holds %q", names)
	}
	if gone, err := d.DropTrashes(context.Background()); err != nil || len(gone) != 0 {
		t.Fatalf("again: %v %v", gone, err)
	}
}

// writeless is a vault that takes no new files.
type writeless struct{ fs.Fs }

func (writeless) Put(context.Context, io.Reader, fs.ObjectInfo, ...fs.OpenOption) (fs.Object, error) {
	return nil, fs.ErrorPermissionDenied
}
func (w writeless) Features() *fs.Features { return &fs.Features{} }

// Where the new one cannot be written the old one stays.
func TestOldCheckFileStaysWhenNothingCanBeWritten(t *testing.T) {
	d := testDrive(t, nil)
	putOldCheckFile(t, d.Fs())
	whole := d.f
	d.f = writeless{whole}
	_, err := d.DropTrashes(context.Background())
	d.f = whole
	if err == nil || !has(d.Fs(), oldname.CheckFile) || has(d.Fs(), checkFile) {
		t.Fatalf("err %v", err)
	}
}
