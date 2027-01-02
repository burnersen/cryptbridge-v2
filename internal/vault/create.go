// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package vault

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/rclone/rclone/backend/crypt"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/operations"
)

// Errors of Create. The caller turns them into words for the user.
var (
	// ErrNotEmpty: the folder holds something. A new vault never goes into
	// a folder with content, whatever it is: it could be a vault with other
	// keys, and writing into it would split it.
	ErrNotEmpty = errors.New("the folder is not empty")
	// ErrTopLevel: the top of a drive or of a remote is no place for a vault.
	ErrTopLevel = errors.New("the top level of a drive cannot hold a vault")
	// ErrNoPassword: rclone would accept an empty password, but such a
	// vault is not encrypted in any useful way.
	ErrNoPassword = errors.New("the password must not be empty")
	// ErrNotConfirmed: the vault was written but does not open with its
	// keys afterwards. Nothing else is touched; the user is told.
	ErrNotConfirmed = errors.New("the new vault did not open with its keys")
)

// Create makes a new vault in loc. It writes only if the folder does not
// exist or is completely empty, checked right before writing, and then
// writes one file: the check file. Afterwards it opens the vault with the
// keys again and reads the check file back; only then the vault counts as
// created.
func Create(ctx context.Context, loc Location, c Crypt, k Keys) error {
	if err := loc.Validate(); err != nil {
		return err
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if k.Password == "" {
		return ErrNoPassword
	}
	if isTopLevel(loc) {
		return ErrTopLevel
	}
	base, err := fs.NewFs(ctx, loc.base())
	if err != nil {
		return fmt.Errorf("open the folder: %w", err)
	}
	// Every entry counts here, also desktop.ini and friends: "empty" means
	// empty, so there is no case where something is written next to files.
	list, err := base.List(ctx, "")
	if err != nil && !errors.Is(err, fs.ErrorDirNotFound) {
		return fmt.Errorf("list the folder: %w", err)
	}
	if len(list) > 0 {
		return ErrNotEmpty
	}
	if err := base.Mkdir(ctx, ""); err != nil {
		return fmt.Errorf("create the folder: %w", err)
	}

	f, err := openCrypt(ctx, "ccnew", loc, c, k)
	if err != nil {
		return err
	}
	in := io.NopCloser(strings.NewReader(checkFileContent))
	if _, err := operations.Rcat(ctx, f, CheckFileName, in, time.Now(), nil); err != nil {
		return fmt.Errorf("write the check file: %w", err)
	}

	v, err := Verify(ctx, loc, c, k)
	if err != nil {
		return fmt.Errorf("check the new vault: %w", err)
	}
	if v.Verdict != VerdictMatch || !v.HasCheckFile {
		return ErrNotConfirmed
	}
	if err := readCheckFile(ctx, f); err != nil {
		return fmt.Errorf("%w: %w", ErrNotConfirmed, err)
	}
	return nil
}

// readCheckFile reads the check file through the keys and compares it.
func readCheckFile(ctx context.Context, f fs.Fs) error {
	obj, err := f.NewObject(ctx, CheckFileName)
	if err != nil {
		return err
	}
	in, err := obj.Open(ctx)
	if err != nil {
		return err
	}
	defer in.Close() // read only: a failed close loses nothing
	got, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	if string(got) != checkFileContent {
		return errors.New("the check file reads back differently")
	}
	return nil
}

// RenewCheckFile puts the check file of today in the place of old, the one
// of a version before 1.0.0. The old one goes last, and only once the new
// one is in the vault and reads back right: whatever goes wrong before, the
// vault has the one it had.
func RenewCheckFile(ctx context.Context, f fs.Fs, old fs.Object) error {
	if err := readCheckFile(ctx, f); err != nil { // else another computer was quicker
		in := io.NopCloser(strings.NewReader(checkFileContent))
		if _, err := operations.Rcat(ctx, f, CheckFileName, in, time.Now(), nil); err != nil {
			return fmt.Errorf("write the check file: %w", err)
		}
		if err := readCheckFile(ctx, f); err != nil {
			return fmt.Errorf("read the new check file: %w", err)
		}
	}
	if err := old.Remove(ctx); err != nil && !errors.Is(err, fs.ErrorObjectNotFound) {
		return fmt.Errorf("remove the old check file: %w", err)
	}
	return nil
}

// WriteCheckFile adds the check file to an existing vault that has none,
// so the keys can be proven quickly next time. Only call it after Verify
// said VerdictMatch.
func WriteCheckFile(ctx context.Context, loc Location, c Crypt, k Keys) error {
	f, err := openCrypt(ctx, "cccheck", loc, c, k)
	if err != nil {
		return err
	}
	in := io.NopCloser(strings.NewReader(checkFileContent))
	if _, err := operations.Rcat(ctx, f, CheckFileName, in, time.Now(), nil); err != nil {
		return fmt.Errorf("write the check file: %w", err)
	}
	return nil
}

// isTopLevel: "/", "C:\", "\\server\share" or the root of a remote.
func isTopLevel(loc Location) bool {
	p := loc.CleanPath()
	if !loc.IsLocal() {
		return p == ""
	}
	if p == "/" || (len(p) <= 3 && len(p) >= 2 && p[1] == ':') {
		return true
	}
	if strings.HasPrefix(p, `\\`) {
		parts := strings.FieldsFunc(p[2:], func(r rune) bool { return r == '\\' || r == '/' })
		return len(parts) <= 2
	}
	return false
}

// openCrypt opens the vault as an rclone file system under name. The name
// only labels rclone's log lines.
func openCrypt(ctx context.Context, name string, loc Location, c Crypt, k Keys) (fs.Fs, error) {
	m, err := mapper(loc.base(), c, k)
	if err != nil {
		return nil, err
	}
	f, err := crypt.NewFs(ctx, name, "", m)
	if err != nil && !errors.Is(err, fs.ErrorIsFile) {
		return nil, fmt.Errorf("open the vault: %w", err)
	}
	return f, nil
}

// Open opens the vault for reading and writing through rclone. Check the
// keys with Verify first: Open accepts any keys.
func Open(ctx context.Context, name string, loc Location, c Crypt, k Keys) (fs.Fs, error) {
	if err := loc.Validate(); err != nil {
		return nil, err
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return openCrypt(ctx, name, loc, c, k)
}
