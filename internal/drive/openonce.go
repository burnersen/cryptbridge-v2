// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/accounting"
	"github.com/rclone/rclone/fs/operations"
)

// OpenOnce opens the file p for reading it once from start to end (0.35: a
// conversion fetches a whole film into its work folder). Where the cloud
// holds the same file the VFS shows (size and time), it is read straight
// from the cloud, past the VFS and its cache, which a film of 50 GB would
// otherwise fill; a broken connection is opened again where it broke.
// Where the VFS knows better (an upload of the file still waits), it is
// read through the VFS. The reading counts in the stats group of ctx.
func (d *Drive) OpenOnce(ctx context.Context, p string) (io.ReadCloser, os.FileInfo, error) {
	p, err := Clean(p)
	if err != nil || p == "" {
		return nil, nil, ErrBadPath
	}
	node, err := d.vfs.Stat(p)
	if err != nil {
		return nil, nil, err
	}
	if node.IsDir() {
		return nil, nil, errors.New(p + " is a folder")
	}
	if obj, err := d.Fs().NewObject(ctx, p); err == nil && sameFile(obj, node) {
		in, err := operations.NewReOpen(ctx, obj, fs.GetConfig(ctx).LowLevelRetries)
		if err != nil {
			return nil, nil, err
		}
		tr := accounting.Stats(ctx).NewTransfer(obj, nil)
		return &counted{Account: tr.Account(ctx, in), tr: tr, ctx: ctx}, node, nil
	}
	f, fi, err := d.OpenFile(p)
	if err != nil {
		return nil, nil, err
	}
	return f, fi, nil
}

// sameFile: the object in the cloud is the file the VFS shows.
func sameFile(obj fs.Object, node os.FileInfo) bool {
	if obj.Size() != node.Size() {
		return false
	}
	ctx := context.Background()
	return obj.ModTime(ctx).Equal(node.ModTime()) || obj.ModTime(ctx).Sub(node.ModTime()).Abs() < 2e9
}

// counted ends its transfer in rclone's stats when it is closed.
type counted struct {
	*accounting.Account
	tr  *accounting.Transfer
	ctx context.Context
}

func (c *counted) Close() error {
	err := c.Account.Close()
	c.tr.Done(c.ctx, err)
	return err
}
