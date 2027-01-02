// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/rclone/rclone/fs/operations"
)

// A counted folder size is kept: a look at the list does not ask the
// cloud again until something in the folder changes through the program.
func TestFolderSizeIsKept(t *testing.T) {
	d := testDrive(t, map[string][]byte{"A/x": []byte("12345"), "B/y": []byte("123")})
	ctx := context.Background()
	if c, err := d.FolderSize(ctx, "A"); err != nil || c.Bytes != 5 || c.Files != 1 {
		t.Fatalf("A: %+v %v", c, err)
	}
	// Written past the program (as WebDAV or another computer would): the
	// kept size stays until the program changes something in A.
	if _, err := operations.Rcat(ctx, d.Fs(), "A/w", nopCloser{bytes.NewReader([]byte("99"))}, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if c, _ := d.FolderSize(ctx, "A"); c.Bytes != 5 {
		t.Fatalf("A counted again: %+v", c)
	}
	d.forgetSizes("A/v")
	if c, _ := d.FolderSize(ctx, "A"); c.Bytes != 7 {
		t.Fatalf("A after a change: %+v", c)
	}
	d.forgetSizes("B/y")
	if c, _ := d.FolderSize(ctx, "A"); c.Bytes != 7 {
		t.Fatalf("A after a change in B: %+v", c)
	}
}

type nopCloser struct{ *bytes.Reader }

func (nopCloser) Close() error { return nil }
