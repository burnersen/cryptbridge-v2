// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package vault opens rclone crypt vaults, wherever their folder is: on a
// disk of this computer, in a folder a cloud app keeps in sync or mounts
// (pCloud Drive, MEGA, a network drive), or directly in a cloud through an
// rclone remote. It checks keys before anything is written and creates a
// new vault only in a folder that is empty.
//
// Why the checks matter (from CryptBridge, measured with rclone 1.75.1):
// rclone crypt never says "wrong password". With a wrong key a vault simply
// looks empty. Anything copied into such an "empty" vault is encrypted with
// the wrong key, and the vault is split into two halves that never see each
// other again.
//
// The settings, the check file and its content are the same as CryptBridge's,
// so every vault opens in both programs.
package vault

import (
	"fmt"
	"strings"

	"github.com/rclone/rclone/fs/config/configmap"
	"github.com/rclone/rclone/fs/config/obscure"
)

// Values of rclone's crypt options.
const (
	EncryptionStandard  = "standard"
	EncryptionObfuscate = "obfuscate"
	EncryptionOff       = "off"

	EncodingBase32    = "base32"
	EncodingBase64    = "base64"
	EncodingBase32768 = "base32768"

	DefaultSuffix = ".bin"

	// suffixNone is rclone's word for "no file ending" with plain names.
	suffixNone = "none"
)

// Crypt is how a vault encrypts. Every field must be identical on every
// computer that opens the vault: password and salt alone are not enough.
type Crypt struct {
	FilenameEncryption      string `json:"filenameEncryption"`      // standard, obfuscate or off
	DirectoryNameEncryption bool   `json:"directoryNameEncryption"` // encrypt folder names too
	FilenameEncoding        string `json:"filenameEncoding"`        // base32, base64 or base32768
	Suffix                  string `json:"suffix"`                  // file ending, used only with "off"
}

// DefaultCrypt is what rclone and CryptBridge use when nothing is chosen.
func DefaultCrypt() Crypt {
	return Crypt{
		FilenameEncryption:      EncryptionStandard,
		DirectoryNameEncryption: true,
		FilenameEncoding:        EncodingBase32,
		Suffix:                  DefaultSuffix,
	}
}

// Keys are the two secrets of a vault. The salt is rclone's "password2"
// and may be empty; rclone then uses a fixed one.
type Keys struct {
	Password string `json:"password"`
	Salt     string `json:"salt"`
}

// Validate rejects settings rclone would misread or that cannot work.
func (c Crypt) Validate() error {
	switch c.FilenameEncryption {
	case EncryptionStandard, EncryptionObfuscate, EncryptionOff:
	default:
		return fmt.Errorf("unknown file name encryption %q", c.FilenameEncryption)
	}
	switch c.FilenameEncoding {
	case EncodingBase32, EncodingBase64, EncodingBase32768:
	default:
		return fmt.Errorf("unknown file name encoding %q", c.FilenameEncoding)
	}
	if c.FilenameEncryption == EncryptionOff && c.Suffix == "" {
		return fmt.Errorf("a file ending is required when file names are not encrypted")
	}
	return nil
}

// encryptsFolderNames reports whether rclone changes folder names: with file
// name encryption off it leaves them plain, whatever the folder setting says.
func (c Crypt) encryptsFolderNames() bool {
	return c.DirectoryNameEncryption && c.FilenameEncryption != EncryptionOff
}

// mapper turns settings and keys into rclone crypt options on top of the
// folder base (a path rclone understands, see Location.base).
func mapper(base string, c Crypt, k Keys) (configmap.Simple, error) {
	pw, err := obscure.Obscure(k.Password)
	if err != nil {
		return nil, fmt.Errorf("prepare the password: %w", err)
	}
	m := configmap.Simple{
		"type":                      "crypt",
		"remote":                    base,
		"password":                  pw,
		"filename_encryption":       c.FilenameEncryption,
		"directory_name_encryption": fmt.Sprint(c.DirectoryNameEncryption),
		"filename_encoding":         c.FilenameEncoding,
		"suffix":                    c.Suffix,
	}
	if k.Salt != "" {
		salt, err := obscure.Obscure(k.Salt)
		if err != nil {
			return nil, fmt.Errorf("prepare the salt: %w", err)
		}
		m["password2"] = salt
	}
	return m, nil
}

// Location is where the folder of a vault is.
type Location struct {
	// Remote is the name of an rclone remote (see package rcloneconf), or
	// empty for a folder on this computer.
	Remote string `json:"remote"`
	// Path is the folder: an absolute path on this computer, or a path in
	// the remote ("Vault", "Backup/Films").
	Path string `json:"path"`
}

// IsLocal reports whether the folder is on this computer (also a folder a
// cloud app provides, such as P:\ of pCloud Drive).
func (l Location) IsLocal() bool { return l.Remote == "" }

// CleanPath is Path without trailing slashes; in a remote also without
// leading ones, so "/Vault/" and "Vault" mean the same folder.
func (l Location) CleanPath() string {
	if l.IsLocal() {
		p := strings.TrimSpace(l.Path)
		for len(p) > 1 && (strings.HasSuffix(p, "/") || strings.HasSuffix(p, `\`)) && !strings.HasSuffix(p, `:\`) {
			p = p[:len(p)-1]
		}
		return p
	}
	return strings.Trim(strings.ReplaceAll(strings.TrimSpace(l.Path), `\`, "/"), "/")
}

// base is the folder as rclone reads it. A local folder goes through
// rclone's local backend by name (":local:"), so a path with a colon is
// never mistaken for a remote.
func (l Location) base() string {
	if l.IsLocal() {
		return ":local:" + l.CleanPath()
	}
	return l.Remote + ":" + l.CleanPath()
}

// String is the location for the page and the log: the path, or
// "remote:path". It never contains keys.
func (l Location) String() string {
	if l.IsLocal() {
		return l.CleanPath()
	}
	return l.Remote + ":" + l.CleanPath()
}

// Validate checks that the location names a folder.
func (l Location) Validate() error {
	p := l.CleanPath()
	if l.IsLocal() {
		if !isAbs(p) {
			return fmt.Errorf("a folder on this computer needs a full path, not %q", p)
		}
		return nil
	}
	if strings.ContainsAny(l.Remote, `:/\`) || strings.TrimSpace(l.Remote) != l.Remote {
		return fmt.Errorf("invalid remote name %q", l.Remote)
	}
	return nil
}

// isAbs accepts absolute paths of Windows and Linux on every system, so a
// test on Linux checks Windows paths too.
func isAbs(p string) bool {
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) {
		return true
	}
	return len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') &&
		((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z'))
}
