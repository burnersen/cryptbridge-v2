// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package atomicfile writes files so they hold either the old or the new
// content, never half of it. Same procedure as writeFileAtomic in files.go
// of the main package (kit 03, F10), for the packages below internal/.
package atomicfile

import (
	"fmt"
	"os"
	"path/filepath"
)

// Write puts data into path: first into a ".part" file in the same folder,
// flushed to disk, then renamed. If anything fails, the part file is
// removed and path is untouched.
func Write(path string, data []byte, perm os.FileMode) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create folder %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.part")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	part := f.Name()
	defer func() {
		if err != nil {
			f.Close()       // may already be closed; the error is not news
			os.Remove(part) // clean up, path itself was never touched
		}
	}()
	if _, err = f.Write(data); err != nil {
		return fmt.Errorf("write %s: %w", part, err)
	}
	if err = f.Sync(); err != nil {
		return fmt.Errorf("flush %s: %w", part, err)
	}
	if err = f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", part, err)
	}
	if err = os.Chmod(part, perm); err != nil {
		return fmt.Errorf("set permissions on %s: %w", part, err)
	}
	if err = os.Rename(part, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
