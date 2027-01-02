// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package vault

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/rclone/rclone/backend/local"
	"github.com/rclone/rclone/fs/operations"

	"github.com/burnersen/CryptCentral/internal/oldname"
)

var testKeys = Keys{Password: "correct horse battery staple", Salt: "a second password"}

func local(dir string) Location { return Location{Path: dir} }

// newVault creates a vault with the given settings and puts one film in it.
func newVault(t *testing.T, c Crypt, k Keys) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Vault")
	ctx := context.Background()
	if err := Create(ctx, local(dir), c, k); err != nil {
		t.Fatalf("Create: %v", err)
	}
	f, err := Open(ctx, "test", local(dir), c, k)
	if err != nil {
		t.Fatal(err)
	}
	in := io.NopCloser(strings.NewReader(strings.Repeat("film ", 1000)))
	if _, err := operations.Rcat(ctx, f, "Films/Holiday.mp4", in, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCreateThenVerifyMatches(t *testing.T) {
	for _, c := range []Crypt{
		DefaultCrypt(),
		{FilenameEncryption: EncryptionStandard, DirectoryNameEncryption: false, FilenameEncoding: EncodingBase64, Suffix: DefaultSuffix},
		{FilenameEncryption: EncryptionStandard, DirectoryNameEncryption: true, FilenameEncoding: EncodingBase32768, Suffix: DefaultSuffix},
		{FilenameEncryption: EncryptionObfuscate, DirectoryNameEncryption: true, FilenameEncoding: EncodingBase32, Suffix: DefaultSuffix},
		{FilenameEncryption: EncryptionOff, DirectoryNameEncryption: false, FilenameEncoding: EncodingBase32, Suffix: DefaultSuffix},
	} {
		t.Run(c.FilenameEncryption+"-"+c.FilenameEncoding, func(t *testing.T) {
			dir := newVault(t, c, testKeys)
			v, err := Verify(context.Background(), local(dir), c, testKeys)
			if err != nil {
				t.Fatal(err)
			}
			if v.Verdict != VerdictMatch || !v.HasCheckFile {
				t.Fatalf("right keys: got %+v, want match with check file", v)
			}
		})
	}
}

func TestWrongKeysAreNeverAMatch(t *testing.T) {
	for _, c := range []Crypt{
		DefaultCrypt(),
		{FilenameEncryption: EncryptionObfuscate, DirectoryNameEncryption: true, FilenameEncoding: EncodingBase32, Suffix: DefaultSuffix},
		{FilenameEncryption: EncryptionOff, FilenameEncoding: EncodingBase32, Suffix: DefaultSuffix},
	} {
		dir := newVault(t, c, testKeys)
		for _, wrong := range []Keys{
			{Password: testKeys.Password + "x", Salt: testKeys.Salt},
			{Password: testKeys.Password, Salt: "another salt"},
			{Password: testKeys.Password},
		} {
			v, err := Verify(context.Background(), local(dir), c, wrong)
			if err != nil {
				t.Fatal(err)
			}
			if v.Verdict != VerdictMismatch {
				t.Errorf("%s, wrong keys %q/%q: got %s, want mismatch", c.FilenameEncryption, wrong.Password, wrong.Salt, v.Verdict)
			}
		}
	}
}

// Promise: a vault is never created in a folder that holds anything.
func TestCreateNeverWritesIntoAFolderWithContent(t *testing.T) {
	ctx := context.Background()
	t.Run("other files", func(t *testing.T) {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "letter.txt"), []byte("hello"), 0o600)
		if err := Create(ctx, local(dir), DefaultCrypt(), testKeys); !errors.Is(err, ErrNotEmpty) {
			t.Fatalf("got %v, want ErrNotEmpty", err)
		}
		assertOnly(t, dir, "letter.txt")
	})
	t.Run("only desktop.ini", func(t *testing.T) {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "desktop.ini"), []byte("[x]"), 0o600)
		if err := Create(ctx, local(dir), DefaultCrypt(), testKeys); !errors.Is(err, ErrNotEmpty) {
			t.Fatalf("got %v, want ErrNotEmpty", err)
		}
		assertOnly(t, dir, "desktop.ini")
	})
	t.Run("an existing vault, same keys", func(t *testing.T) {
		dir := newVault(t, DefaultCrypt(), testKeys)
		before := names(t, dir)
		if err := Create(ctx, local(dir), DefaultCrypt(), testKeys); !errors.Is(err, ErrNotEmpty) {
			t.Fatalf("got %v, want ErrNotEmpty", err)
		}
		assertOnly(t, dir, before...)
	})
	t.Run("an existing vault, other keys", func(t *testing.T) {
		dir := newVault(t, DefaultCrypt(), testKeys)
		before := names(t, dir)
		if err := Create(ctx, local(dir), DefaultCrypt(), Keys{Password: "other"}); !errors.Is(err, ErrNotEmpty) {
			t.Fatalf("got %v, want ErrNotEmpty", err)
		}
		assertOnly(t, dir, before...)
	})
	t.Run("an empty folder in it", func(t *testing.T) {
		dir := t.TempDir()
		os.Mkdir(filepath.Join(dir, "sub"), 0o700)
		if err := Create(ctx, local(dir), DefaultCrypt(), testKeys); !errors.Is(err, ErrNotEmpty) {
			t.Fatalf("got %v, want ErrNotEmpty", err)
		}
	})
}

func TestCreateRefusesTopLevelAndEmptyPassword(t *testing.T) {
	ctx := context.Background()
	for _, p := range []string{"/", `C:\`, `\\server\share`} {
		if err := Create(ctx, local(p), DefaultCrypt(), testKeys); !errors.Is(err, ErrTopLevel) {
			t.Errorf("%s: got %v, want ErrTopLevel", p, err)
		}
	}
	if err := Create(ctx, local(filepath.Join(t.TempDir(), "v")), DefaultCrypt(), Keys{}); !errors.Is(err, ErrNoPassword) {
		t.Errorf("empty password: got %v", err)
	}
	if err := Create(ctx, local("relative/path"), DefaultCrypt(), testKeys); err == nil {
		t.Error("a relative path must be refused")
	}
}

func TestVerifyEmptyMissingAndOrdinaryFolders(t *testing.T) {
	ctx := context.Background()
	v, err := Verify(ctx, local(filepath.Join(t.TempDir(), "missing")), DefaultCrypt(), testKeys)
	if err != nil || v.Verdict != VerdictEmpty {
		t.Fatalf("missing folder: %+v %v", v, err)
	}
	v, err = Verify(ctx, local(t.TempDir()), DefaultCrypt(), testKeys)
	if err != nil || v.Verdict != VerdictEmpty {
		t.Fatalf("empty folder: %+v %v", v, err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "Holiday.mp4"), []byte(strings.Repeat("x", 500)), 0o600)
	os.Mkdir(filepath.Join(dir, "Photos"), 0o700)
	v, err = Verify(ctx, local(dir), DefaultCrypt(), testKeys)
	if err != nil || v.Verdict != VerdictNotVault {
		t.Fatalf("ordinary folder: %+v %v", v, err)
	}
}

// A vault without check file (made by plain rclone) is proven by its names;
// files that Windows puts into folders do not count against the keys.
func TestVaultWithoutCheckFileAndSystemFiles(t *testing.T) {
	ctx := context.Background()
	dir := newVault(t, DefaultCrypt(), testKeys)
	f, _ := Open(ctx, "t", local(dir), DefaultCrypt(), testKeys)
	obj, err := f.NewObject(ctx, CheckFileName)
	if err != nil {
		t.Fatal(err)
	}
	if err := obj.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "desktop.ini"), []byte("[x]"), 0o600)
	v, err := Verify(ctx, local(dir), DefaultCrypt(), testKeys)
	if err != nil || v.Verdict != VerdictMatch || v.HasCheckFile {
		t.Fatalf("got %+v %v, want match by names", v, err)
	}
	v, _ = Verify(ctx, local(dir), DefaultCrypt(), Keys{Password: "wrong"})
	if v.Verdict != VerdictMismatch {
		t.Fatalf("wrong keys: got %s", v.Verdict)
	}
	if err := WriteCheckFile(ctx, local(dir), DefaultCrypt(), testKeys); err != nil {
		t.Fatal(err)
	}
	v, _ = Verify(ctx, local(dir), DefaultCrypt(), testKeys)
	if !v.HasCheckFile {
		t.Fatal("check file not written")
	}
}

// The check file of before 1.0.0 counts as well, until the vault opens.
func TestCheckFileOfBeforeTheRename(t *testing.T) {
	ctx := context.Background()
	dir := newVault(t, DefaultCrypt(), testKeys)
	f, _ := Open(ctx, "t", local(dir), DefaultCrypt(), testKeys)
	now, err := f.NewObject(ctx, CheckFileName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := operations.Rcat(ctx, f, oldname.CheckFile, io.NopCloser(strings.NewReader("old")), time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if err := now.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if v, err := Verify(ctx, local(dir), DefaultCrypt(), testKeys); err != nil || v.Verdict != VerdictMatch || !v.HasCheckFile {
			t.Fatalf("%+v %v", v, err)
		}
		if old, err := f.NewObject(ctx, oldname.CheckFile); err == nil {
			if err := RenewCheckFile(ctx, f, old); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestDetectFindsVaultsBelowAFolder(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	vaultDir := filepath.Join(root, "Cloud", "Backup", "Vault")
	if err := Create(ctx, local(vaultDir), DefaultCrypt(), testKeys); err != nil {
		t.Fatal(err)
	}
	f, _ := Open(ctx, "t", local(vaultDir), DefaultCrypt(), testKeys)
	in := io.NopCloser(strings.NewReader("data data data"))
	operations.Rcat(ctx, f, "a/b/c.txt", in, time.Now(), nil)
	os.MkdirAll(filepath.Join(root, "Photos"), 0o700)
	os.WriteFile(filepath.Join(root, "Photos", "me.jpg"), []byte("jpg"), 0o600)

	found, err := Detect(ctx, local(root))
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].Path != "Cloud/Backup/Vault" || !found[0].Confirmed {
		t.Fatalf("got %+v, want only Cloud/Backup/Vault, confirmed", found)
	}
}

func TestLooksEncrypted(t *testing.T) {
	for name, want := range map[string]bool{
		"0123456789abcdefghijklmnopqrstuv0123456789abcdefghijklmnopqrstuv"[:26]: true,
		"Holiday.mp4": false,
		"abc":         false,
		"":            false,
	} {
		if got := LooksEncrypted(name); got != want {
			t.Errorf("LooksEncrypted(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestLocationPaths(t *testing.T) {
	for _, tc := range []struct {
		loc       Location
		base, str string
	}{
		{Location{Path: `P:\Vault\`}, `:local:P:\Vault`, `P:\Vault`},
		{Location{Path: "/mnt/pcloud/Vault/"}, ":local:/mnt/pcloud/Vault", "/mnt/pcloud/Vault"},
		{Location{Remote: "pcloud", Path: "/Vault/"}, "pcloud:Vault", "pcloud:Vault"},
	} {
		if got := tc.loc.base(); got != tc.base {
			t.Errorf("base(%+v) = %q, want %q", tc.loc, got, tc.base)
		}
		if got := tc.loc.String(); got != tc.str {
			t.Errorf("String(%+v) = %q, want %q", tc.loc, got, tc.str)
		}
	}
	if (Location{Remote: "a:b"}).Validate() == nil {
		t.Error("a remote name with a colon must be refused")
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func assertOnly(t *testing.T, dir string, want ...string) {
	t.Helper()
	got := names(t, dir)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("folder holds %v, want exactly %v", got, want)
	}
}
