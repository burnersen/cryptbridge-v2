// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/rclone/rclone/fs/accounting"
)

// A file the cloud holds is read straight from it, past the VFS, and
// counts in the stats group of the job.
func TestOpenOnceReadsFromTheCloud(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789"), 30000)
	d := testDrive(t, map[string][]byte{"Films/f.mkv": data})
	ctx := accounting.WithStatsGroup(context.Background(), "test-open-once")
	r, fi, err := d.OpenOnce(ctx, "Films/f.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.(*counted); !ok {
		t.Fatalf("read through %T, want straight from the cloud", r)
	}
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) || fi.Size() != int64(len(data)) {
		t.Fatalf("read %d bytes of %d, size %d", len(got), len(data), fi.Size())
	}
	if n := accounting.StatsGroup(ctx, "test-open-once").GetBytes(); n != int64(len(data)) {
		t.Fatalf("counted %d bytes", n)
	}
}

// A file whose upload still waits is only in the VFS: it is read there.
func TestOpenOnceWhileTheUploadWaits(t *testing.T) {
	d := waitingDrive(t)
	r, _, err := d.OpenOnce(context.Background(), "Films/late.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, ok := r.(*counted); ok {
		t.Fatal("read from the cloud, which does not have it yet")
	}
	got, err := io.ReadAll(r)
	if err != nil || string(got) != "not uploaded yet" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestOpenOnceRefusesFolders(t *testing.T) {
	d := testDrive(t, map[string][]byte{"Films/f.mkv": []byte("x")})
	for _, p := range []string{"Films", "", "../x", "Films/none.mkv"} {
		if r, _, err := d.OpenOnce(context.Background(), p); err == nil {
			r.Close()
			t.Fatalf("%q opened", p)
		}
	}
}
