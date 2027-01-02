// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/walk"
)

// WriteZip writes the files and folders paths into w as one ZIP file, as
// it reads them: nothing waits on the disk. Files are stored as they are,
// not packed: films and pictures are packed already, and so the download
// starts at once and runs as fast as the vault reads.
func (d *Drive) WriteZip(ctx context.Context, w io.Writer, paths []string) error {
	f := d.Fs()
	zw := zip.NewWriter(w)
	for _, raw := range paths {
		p, err := Clean(raw)
		if err != nil {
			return err
		}
		if d.Internal(p) {
			return d.refused()
		}
		link, obj, err := d.linkAt(ctx, p)
		isDir := obj == nil
		if !link {
			obj, isDir, err = stat(ctx, f, p)
		}
		if err != nil {
			return err
		}
		if !isDir {
			if err := zipFile(ctx, zw, obj, path.Base(p)); err != nil {
				return err
			}
			continue
		}
		top := path.Base(p)
		if p == "" {
			top = ""
		}
		err = walk.ListR(ctx, f, p, true, -1, walk.ListAll, func(entries fs.DirEntries) error {
			for _, e := range entries {
				rel := strings.TrimPrefix(strings.TrimPrefix(e.Remote(), p), "/")
				if p == "" && d.Internal(rel) {
					continue
				}
				name := path.Join(top, rel)
				switch x := e.(type) {
				case fs.Directory:
					if _, err := zw.CreateHeader(&zip.FileHeader{Name: name + "/", Modified: x.ModTime(ctx)}); err != nil {
						return err
					}
				case fs.Object:
					if err := zipFile(ctx, zw, x, name); err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return zw.Close()
}

func zipFile(ctx context.Context, zw *zip.Writer, obj fs.Object, name string) error {
	w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: obj.ModTime(ctx)})
	if err != nil {
		return err
	}
	r, err := obj.Open(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", obj.Remote(), err)
	}
	defer r.Close() // read only
	if _, err := io.Copy(w, r); err != nil {
		return fmt.Errorf("%s: %w", obj.Remote(), err)
	}
	return nil
}
