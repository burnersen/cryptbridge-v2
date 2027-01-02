// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package vault

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/rclone/rclone/backend/crypt"
	"github.com/rclone/rclone/fs"

	"github.com/burnersen/CryptCentral/internal/oldname"
)

const (
	// CheckFileName is the plain name of the small file every vault of
	// CryptBridge and of this program carries. With standard name
	// encryption its encrypted name can only be produced with the right
	// keys, so finding it proves them. With other name encryption its
	// content proves them. The first CryptBridge and versions before 1.0.0
	// called it oldname.CheckFile: that counts as well, and RenewCheckFile
	// puts the new one in its place.
	CheckFileName = ".cryptcentral-vault"

	checkFileContent = "This file lets CryptCentral verify the keys of this vault.\r\n" +
		"Deleting it does no harm to your files, but please keep it.\r\n"

	// maxNamesToCheck limits how many existing names are decrypted when a
	// vault has no check file. A single wrong key passes one name by chance
	// with a probability of about 1 in 256; eight names make that negligible.
	maxNamesToCheck = 8

	// An encrypted file starts with a 32-byte header (marker and nonce), and
	// every block of content carries a 16-byte authenticator. A file of just
	// the header is empty and opens with any keys, so only larger files can
	// prove them.
	cryptHeaderSize    = 32
	cryptBlockOverhead = 16

	// maxContentCheckSize limits which files are read to prove keys, because
	// such a file is read completely. The encrypted check file has 168 bytes.
	maxContentCheckSize = 1 << 20
)

// Verdict is the outcome of a key check.
type Verdict string

const (
	VerdictEmpty        Verdict = "empty"        // nothing in the folder yet: a new vault can go here
	VerdictMatch        Verdict = "match"        // the keys open the existing vault
	VerdictMismatch     Verdict = "mismatch"     // the keys do NOT fit: writing would split the vault
	VerdictNotVault     Verdict = "notvault"     // the folder holds ordinary files, not a vault
	VerdictUnverifiable Verdict = "unverifiable" // nothing in the folder can prove the keys
)

// Verification reports what Verify found.
type Verification struct {
	Verdict        Verdict `json:"verdict"`
	HasCheckFile   bool    `json:"hasCheckFile"`
	NamesChecked   int     `json:"namesChecked"`
	NamesOpened    int     `json:"namesOpened"`
	ContentChecked bool    `json:"contentChecked"` // a file was read to test the keys
}

// ignoredNames are files and folders that systems and cloud apps put into
// any folder. They are never encrypted, so they would make the right keys
// look wrong. Compared in lower case.
var ignoredNames = map[string]bool{
	"desktop.ini":               true,
	"thumbs.db":                 true,
	".ds_store":                 true,
	"$recycle.bin":              true,
	"system volume information": true,
	".trash":                    true,
	".trash-1000":               true,
	"lost+found":                true,
}

// rawEntry is one entry of the folder as it is stored.
type rawEntry struct {
	name  string
	size  int64
	isDir bool
}

// listRaw lists the stored (encrypted) names directly in the folder. A
// folder that does not exist is reported as empty with found false.
func listRaw(ctx context.Context, base fs.Fs) (entries []rawEntry, found bool, err error) {
	list, err := base.List(ctx, "")
	if errors.Is(err, fs.ErrorDirNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("list the folder: %w", err)
	}
	for _, e := range list {
		r := rawEntry{name: e.Remote(), size: e.Size()}
		_, r.isDir = e.(fs.Directory)
		if ignoredNames[strings.ToLower(r.name)] {
			continue
		}
		entries = append(entries, r)
	}
	return entries, true, nil
}

// Verify checks whether the keys open the vault in loc. Nothing is written.
func Verify(ctx context.Context, loc Location, c Crypt, k Keys) (Verification, error) {
	var result Verification
	if err := c.Validate(); err != nil {
		return result, err
	}
	base, err := fs.NewFs(ctx, loc.base())
	if err != nil {
		return result, fmt.Errorf("open the folder: %w", err)
	}
	entries, _, err := listRaw(ctx, base)
	if err != nil {
		return result, err
	}
	if len(entries) == 0 {
		result.Verdict = VerdictEmpty
		return result, nil
	}
	m, err := mapper(loc.base(), c, k)
	if err != nil {
		return result, err
	}
	cipher, err := crypt.NewCipher(m)
	if err != nil {
		return result, fmt.Errorf("prepare the keys: %w", err)
	}

	checkName, oldCheckName := cipher.EncryptFileName(CheckFileName), cipher.EncryptFileName(oldname.CheckFile)
	for _, e := range entries {
		if !e.isDir && (e.name == checkName || e.name == oldCheckName) {
			result.HasCheckFile = true
		}
	}

	if c.FilenameEncryption != EncryptionStandard {
		// Obfuscated and plain names come out of any keys, the name of the
		// check file too (CryptBridge measured about one wrong password in
		// 25 with obfuscate). Only the content proves the keys.
		return verifyByContent(ctx, base, c, cipher, entries, result)
	}
	if result.HasCheckFile {
		result.Verdict = VerdictMatch
		return result, nil
	}
	result.NamesChecked, result.NamesOpened = decodeNames(c, cipher, entries)
	switch {
	case result.NamesChecked == 0:
		result.Verdict = VerdictUnverifiable
	case result.NamesOpened == result.NamesChecked:
		result.Verdict = VerdictMatch
	case result.NamesOpened == 0 && !mostlyEncrypted(entries, c):
		result.Verdict = VerdictNotVault
	default:
		result.Verdict = VerdictMismatch
	}
	return result, nil
}

// verifyByContent checks the keys of a vault whose names prove nothing by
// reading one of its files. The names must still follow the vault's
// naming: the content proves password and salt, but not the name settings,
// and wrong name settings would mix two kinds of names in one vault.
func verifyByContent(ctx context.Context, base fs.Fs, c Crypt, cipher *crypt.Cipher, entries []rawEntry, result Verification) (Verification, error) {
	result.NamesChecked, result.NamesOpened = decodeNames(c, cipher, entries)
	if result.NamesOpened < result.NamesChecked {
		result.Verdict = VerdictMismatch
		if result.NamesOpened == 0 {
			result.Verdict = VerdictNotVault
		}
		return result, nil
	}
	sample, found := contentSample(entries)
	if !found {
		result.Verdict = VerdictUnverifiable
		return result, nil
	}
	verdict, err := opensContent(ctx, base, cipher, sample.name)
	if err != nil {
		return result, err
	}
	result.ContentChecked = true
	result.Verdict = verdict
	return result, nil
}

// decodeNames decrypts up to maxNamesToCheck names and counts how many
// opened. Plain folder names prove nothing and are skipped.
func decodeNames(c Crypt, cipher *crypt.Cipher, entries []rawEntry) (checked, opened int) {
	for _, e := range entries {
		if checked == maxNamesToCheck {
			break
		}
		if e.isDir && !c.encryptsFolderNames() {
			continue
		}
		checked++
		var err error
		if e.isDir {
			_, err = cipher.DecryptDirName(e.name)
		} else {
			_, err = cipher.DecryptFileName(e.name)
		}
		if err == nil {
			opened++
		}
	}
	return checked, opened
}

// contentSample picks the smallest file that can prove keys: larger than
// an empty encrypted file, and small enough to be read quickly.
func contentSample(entries []rawEntry) (rawEntry, bool) {
	var sample rawEntry
	found := false
	for _, e := range entries {
		if e.isDir || e.size <= cryptHeaderSize+cryptBlockOverhead || e.size > maxContentCheckSize {
			continue
		}
		if !found || e.size < sample.size {
			sample, found = e, true
		}
	}
	return sample, found
}

// opensContent reads the stored file name and decrypts it with the keys.
// Content is authenticated, so wrong keys fail on its first block; a file
// without rclone's marker is no vault file at all. Other failures, such as
// a lost connection, are returned as errors.
func opensContent(ctx context.Context, base fs.Fs, cipher *crypt.Cipher, name string) (Verdict, error) {
	obj, err := base.NewObject(ctx, name)
	if err != nil {
		return "", fmt.Errorf("find a file to check the keys: %w", err)
	}
	in, err := obj.Open(ctx)
	if err != nil {
		return "", fmt.Errorf("read a file to check the keys: %w", err)
	}
	defer in.Close() // read only: a failed close loses nothing
	raw, err := io.ReadAll(io.LimitReader(in, maxContentCheckSize+1))
	if err != nil {
		return "", fmt.Errorf("read a file to check the keys: %w", err)
	}
	plain, err := cipher.DecryptData(io.NopCloser(bytes.NewReader(raw)))
	if errors.Is(err, crypt.ErrorEncryptedBadMagic) || errors.Is(err, crypt.ErrorEncryptedFileTooShort) {
		return VerdictNotVault, nil
	}
	if err != nil {
		return "", fmt.Errorf("check the keys: %w", err)
	}
	_, err = io.Copy(io.Discard, plain)
	if errors.Is(err, crypt.ErrorEncryptedBadBlock) {
		return VerdictMismatch, nil
	}
	if err != nil {
		return "", fmt.Errorf("check the keys: %w", err)
	}
	return VerdictMatch, nil
}
