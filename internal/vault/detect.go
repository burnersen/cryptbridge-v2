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
	"os"
	"path"
	"sort"
	"strings"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/walk"
)

// fileMagic is how every file encrypted by rclone crypt begins.
var fileMagic = []byte("RCLONE\x00\x00")

const (
	// encryptedShare is the share of entries in a folder that must look
	// encrypted before the folder counts as a vault. A little tolerance
	// allows for stray files such as desktop.ini (CryptBridge's value).
	encryptedShare = 0.9

	// maxBlocks covers names up to rclone's limit of 255 characters.
	maxBlocks = 16

	// DetectDepth is how many folder levels below the chosen folder Detect
	// looks. Three levels find "Cloud/Backups/Vault" in a drive, without
	// walking through a whole disk.
	DetectDepth = 3

	// detectMaxEntries stops Detect in a huge folder tree; what it found
	// until then is still shown.
	detectMaxEntries = 20000
)

// Candidate is a folder that looks like a vault.
type Candidate struct {
	Path      string `json:"path"`      // below the chosen folder, "" for the folder itself
	Entries   int    `json:"entries"`   // entries directly inside
	Confirmed bool   `json:"confirmed"` // a file inside starts with rclone's marker
}

var errEnough = errors.New("enough entries")

// Detect looks for folders that look like vaults in loc and below it, up
// to DetectDepth levels. It only lists names and reads 8 bytes of one file
// per candidate; it never reads whole files and never writes.
func Detect(ctx context.Context, loc Location) ([]Candidate, error) {
	base, err := fs.NewFs(ctx, loc.base())
	if err != nil {
		return nil, fmt.Errorf("open the folder: %w", err)
	}
	children := map[string][]rawEntry{}
	count := 0
	err = walk.ListR(ctx, base, "", true, DetectDepth+1, walk.ListAll, func(entries fs.DirEntries) error {
		for _, e := range entries {
			parent := path.Dir(e.Remote())
			if parent == "." {
				parent = ""
			}
			r := rawEntry{name: path.Base(e.Remote()), size: e.Size()}
			_, r.isDir = e.(fs.Directory)
			if !ignoredNames[strings.ToLower(r.name)] {
				children[parent] = append(children[parent], r)
			}
			count++
		}
		if count > detectMaxEntries {
			return errEnough
		}
		return nil
	})
	if err != nil && !errors.Is(err, errEnough) && !errors.Is(err, fs.ErrorDirNotFound) {
		return nil, fmt.Errorf("look through the folder: %w", err)
	}

	looksLikeVault := map[string]bool{}
	for dir, entries := range children {
		looksLikeVault[dir] = mostlyEncrypted(entries, DefaultCrypt())
	}
	var found []Candidate
	for dir, isVault := range looksLikeVault {
		// Only the top folder of a vault counts: below it, encrypted folder
		// names make every subfolder look like a vault of its own.
		if !isVault || (dir != "" && looksLikeVault[parentOf(dir)]) {
			continue
		}
		c := Candidate{Path: dir, Entries: len(children[dir])}
		c.Confirmed = hasMagic(ctx, base, dir, children[dir])
		found = append(found, c)
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Path < found[j].Path })
	return found, nil
}

// FolderLooksEncrypted reports whether the names in the folder dir of this
// computer are those of a vault. It looks at this one folder only.
func FolderLooksEncrypted(dir string) bool {
	list, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	var entries []rawEntry
	for _, e := range list {
		if !ignoredNames[strings.ToLower(e.Name())] {
			entries = append(entries, rawEntry{name: e.Name(), isDir: e.IsDir()})
		}
	}
	return mostlyEncrypted(entries, DefaultCrypt())
}

// hasMagic reads the first bytes of the first file in a folder.
func hasMagic(ctx context.Context, base fs.Fs, dir string, entries []rawEntry) bool {
	for _, e := range entries {
		if e.isDir || e.size < int64(len(fileMagic)) {
			continue
		}
		obj, err := base.NewObject(ctx, path.Join(dir, e.name))
		if err != nil {
			return false
		}
		in, err := obj.Open(ctx, &fs.RangeOption{Start: 0, End: int64(len(fileMagic)) - 1})
		if err != nil {
			return false
		}
		head := make([]byte, len(fileMagic))
		_, err = io.ReadFull(in, head)
		in.Close() // read only: a failed close loses nothing
		return err == nil && bytes.Equal(head, fileMagic)
	}
	return false
}

func parentOf(dir string) string {
	parent := path.Dir(dir)
	if parent == "." || parent == "/" {
		return ""
	}
	return parent
}

// mostlyEncrypted reports whether nearly all entries carry names of the
// shape rclone gives encrypted names. Only standard name encryption has a
// shape; with obfuscate or off every folder could be a vault.
func mostlyEncrypted(entries []rawEntry, c Crypt) bool {
	if len(entries) == 0 || c.FilenameEncryption != EncryptionStandard {
		return len(entries) > 0
	}
	encrypted := 0
	for _, e := range entries {
		if LooksEncrypted(e.name) {
			encrypted++
		}
	}
	return float64(encrypted) >= encryptedShare*float64(len(entries))
}

// LooksEncrypted reports whether a name has the shape of an rclone crypt
// name in standard mode (base32 or base64 encoding). Encrypted names are
// whole AES blocks of 16 bytes, so only certain lengths are possible.
func LooksEncrypted(name string) bool {
	switch {
	case isBase32Name(name):
		return validLength(len(name), 5)
	case isBase64Name(name):
		return validLength(len(name), 6)
	}
	return false
}

// validLength checks that n characters of bitsPerChar bits each encode a
// whole number of 16-byte blocks (without padding).
func validLength(n, bitsPerChar int) bool {
	for blocks := 1; blocks <= maxBlocks; blocks++ {
		bits := blocks * 16 * 8
		if n == (bits+bitsPerChar-1)/bitsPerChar {
			return true
		}
	}
	return false
}

// isBase32Name: rclone writes base32hex in lower case, letters a to v.
func isBase32Name(name string) bool {
	return name != "" && strings.Trim(name, "0123456789abcdefghijklmnopqrstuv") == ""
}

// isBase64Name: URL-safe base64 without padding.
func isBase64Name(name string) bool {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	return name != "" && strings.Trim(name, alphabet) == ""
}
