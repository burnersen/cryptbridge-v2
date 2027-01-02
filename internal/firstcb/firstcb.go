// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package firstcb reads the settings of the first CryptBridge's Windows
// program (%APPDATA%\CryptBridge\settings.dat) and turns its cloud accounts
// and vaults into an rclone configuration, which the program imports like
// any other (app.ImportRclone: the keys of every vault are checked).
//
// The file is the header "CryptBridge-Settings-3", then JSON protected by
// Windows for the user who wrote it (DPAPI). With the first CryptBridge's
// app password on, the sign-ins and vault keys are sealed once more
// (Argon2id, AES-256-GCM). The file is only read, never changed.
package firstcb

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rclone/rclone/fs/config/obscure"
	"golang.org/x/crypto/argon2"
)

var (
	// ErrNotThere: this computer has no settings of the first CryptBridge.
	ErrNotThere = errors.New("no settings of the first CryptBridge")
	// ErrOldFormat: written by a CryptBridge before 0.7 (one pCloud account).
	ErrOldFormat = errors.New("settings of an older CryptBridge")
	// ErrUnknown: no settings file, or one of a newer format.
	ErrUnknown = errors.New("unknown settings format")
	// ErrOtherUser: Windows does not open the file for this user.
	ErrOtherUser = errors.New("the settings belong to another Windows account")
	// ErrWrongPassword: the app password does not open the sealed part.
	ErrWrongPassword = errors.New("wrong app password")
)

var (
	header     = []byte("CryptBridge-Settings-3\n")
	oldHeaders = [][]byte{[]byte("CryptBridge-Settings-1\n"), []byte("CryptBridge-Settings-2\n")}
)

// maxFile: the settings are a few kilobytes; more is no settings file.
const maxFile = 8 << 20

// Path is where the first CryptBridge keeps its settings; "" when this
// computer has no such place (not Windows).
func Path() string {
	roaming := os.Getenv("APPDATA")
	if roaming == "" {
		return ""
	}
	return filepath.Join(roaming, "CryptBridge", "settings.dat")
}

type vaultConfig struct {
	Path                    string `json:"path"`
	FilenameEncryption      string `json:"filenameEncryption"`
	DirectoryNameEncryption bool   `json:"directoryNameEncryption"`
	FilenameEncoding        string `json:"filenameEncoding"`
	Suffix                  string `json:"suffix"`
	Password                string `json:"password"` // as typed, not obscured
	Password2               string `json:"password2"`
}

type ownApp struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

type account struct {
	ID      string            `json:"id"`
	Service string            `json:"service"` // rclone's backend name
	Name    string            `json:"name"`
	App     ownApp            `json:"app"`
	Remote  map[string]string `json:"remote"` // as rclone stored it
}

type oldVault struct {
	ID      string      `json:"id"`
	Name    string      `json:"name"`
	Kind    string      `json:"kind"` // cloud or local
	Account string      `json:"account"`
	Config  vaultConfig `json:"config"`
}

type sealed struct {
	Params struct {
		Time      uint32 `json:"time"`
		MemoryKiB uint32 `json:"memoryKiB"`
		Threads   uint8  `json:"threads"`
	} `json:"params"`
	Salt  []byte `json:"salt"`
	Nonce []byte `json:"nonce"`
	Data  []byte `json:"data"`
}

type secrets struct {
	Accounts map[string]struct {
		App    ownApp            `json:"app"`
		Remote map[string]string `json:"remote"`
	} `json:"accounts"`
	VaultKeys map[string]vaultConfig `json:"vaultKeys"`
}

// File is a settings file that was read.
type File struct {
	Accounts []account  `json:"accounts"`
	Vaults   []oldVault `json:"vaults"`
	AppLock  bool       `json:"appLock"`
	Sealed   *sealed    `json:"sealed"`
}

// Locked: the secrets need the app password of the first CryptBridge.
func (f *File) Locked() bool { return f.AppLock }

// Count is how many cloud accounts and vaults the file lists.
func (f *File) Count() (accounts, vaults int) { return len(f.Accounts), len(f.Vaults) }

// Read opens the settings file at path.
func Read(path string) (*File, error) {
	if path == "" {
		return nil, ErrNotThere
	}
	st, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotThere
	}
	if err != nil {
		return nil, err
	}
	if st.Size() > maxFile {
		return nil, ErrUnknown
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	for _, old := range oldHeaders {
		if bytes.HasPrefix(data, old) {
			return nil, ErrOldFormat
		}
	}
	if !bytes.HasPrefix(data, header) {
		return nil, ErrUnknown
	}
	plain, err := Unprotect(data[len(header):])
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrOtherUser, err)
	}
	defer clear(plain)
	var f File
	if err := json.Unmarshal(plain, &f); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnknown, err)
	}
	return &f, nil
}

// open puts the sealed secrets back into the lists.
func (f *File) open(password string) error {
	if !f.AppLock {
		return nil
	}
	s := f.Sealed
	if s == nil || len(s.Salt) == 0 || s.Params.Time == 0 || s.Params.MemoryKiB == 0 || s.Params.Threads == 0 || s.Params.MemoryKiB > 1<<20 {
		return fmt.Errorf("%w: the sealed part is damaged", ErrUnknown)
	}
	key := argon2.IDKey([]byte(password), s.Salt, s.Params.Time, s.Params.MemoryKiB, s.Params.Threads, 32)
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	if len(s.Nonce) != gcm.NonceSize() {
		return fmt.Errorf("%w: the sealed part is damaged", ErrUnknown)
	}
	plain, err := gcm.Open(nil, s.Nonce, s.Data, nil)
	if err != nil {
		return ErrWrongPassword
	}
	defer clear(plain)
	var sec secrets
	if err := json.Unmarshal(plain, &sec); err != nil {
		return fmt.Errorf("%w: %v", ErrUnknown, err)
	}
	for i, a := range f.Accounts {
		own := sec.Accounts[a.ID]
		f.Accounts[i].App, f.Accounts[i].Remote = own.App, own.Remote
	}
	for i, v := range f.Vaults {
		f.Vaults[i].Config = sec.VaultKeys[v.ID]
	}
	return nil
}

// Conf is the file as an rclone configuration: a section per cloud account
// that is signed in, and a crypt section per vault that has its keys.
// password is the app password of the first CryptBridge (only when Locked).
func (f *File) Conf(password string) (string, error) {
	if err := f.open(password); err != nil {
		return "", err
	}
	var b strings.Builder
	used := map[string]bool{}
	sections := map[string]string{} // account ID -> section
	for _, a := range f.Accounts {
		if len(a.Remote) == 0 {
			continue // signed out: nothing to take over
		}
		kv := map[string]string{}
		for k, v := range a.Remote {
			kv[k] = v
		}
		if kv["type"] == "" {
			kv["type"] = a.Service
		}
		if kv["client_id"] == "" && a.App.ClientID != "" {
			kv["client_id"], kv["client_secret"] = a.App.ClientID, a.App.ClientSecret
		}
		// A cloud connection gets a plain name (my-pcloud): it stands in
		// front of every path of its vaults.
		name := free(used, strings.ToLower(strings.ReplaceAll(sectionName(a.Name, kv["type"]), " ", "-")))
		sections[a.ID] = name
		writeSection(&b, name, kv)
	}
	for _, v := range f.Vaults {
		c := v.Config
		if c.Password == "" || strings.Trim(c.Path, `/\ `) == "" {
			continue
		}
		remote := c.Path // a folder on this PC
		if v.Kind != "local" {
			section, ok := sections[v.Account]
			if !ok {
				continue // its account is signed out
			}
			remote = section + ":" + strings.Trim(strings.ReplaceAll(c.Path, `\`, "/"), "/ ")
		}
		kv := map[string]string{"type": "crypt", "remote": remote}
		var err error
		if kv["password"], err = obscure.Obscure(c.Password); err != nil {
			return "", err
		}
		if c.Password2 != "" {
			if kv["password2"], err = obscure.Obscure(c.Password2); err != nil {
				return "", err
			}
		}
		if c.FilenameEncryption != "" {
			kv["filename_encryption"] = c.FilenameEncryption
		}
		kv["directory_name_encryption"] = fmt.Sprint(c.DirectoryNameEncryption)
		if c.FilenameEncoding != "" {
			kv["filename_encoding"] = c.FilenameEncoding
		}
		if c.FilenameEncryption == "off" && c.Suffix != "" {
			kv["suffix"] = c.Suffix
		}
		writeSection(&b, free(used, sectionName(v.Name, "vault")), kv)
	}
	return b.String(), nil
}

func writeSection(b *strings.Builder, name string, kv map[string]string) {
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(b, "[%s]\n", name)
	for _, k := range keys {
		// One line per value: a line break would start a new one.
		fmt.Fprintf(b, "%s = %s\n", k, strings.NewReplacer("\r", " ", "\n", " ").Replace(kv[k]))
	}
	b.WriteString("\n")
}

// sectionName makes a name rclone takes for a remote: letters, digits,
// space, and _ - . + @; it must not start with - or a space.
func sectionName(name, fallback string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("_-.+@ ", r), r > 127:
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := strings.TrimLeft(strings.TrimSpace(b.String()), "-")
	if out == "" {
		return fallback
	}
	return out
}

func free(used map[string]bool, name string) string {
	out := name
	for i := 2; used[strings.ToLower(out)]; i++ {
		out = fmt.Sprintf("%s-%d", name, i)
	}
	used[strings.ToLower(out)] = true
	return out
}
