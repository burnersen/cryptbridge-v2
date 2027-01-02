// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package keyring keeps the keys of all vaults and the cloud connections in
// one file, encrypted with the master password.
//
// The master password is never stored. Argon2id turns it into a key
// (64 MiB, 3 passes: about half a second on a normal PC, slow enough that
// guessing a password costs real time per try), AES-256-GCM encrypts the
// data with it. GCM also authenticates: a wrong password or a changed file
// fails to open, it never yields wrong data.
//
// Forgetting the master password loses what the keyring holds, not the
// vaults: they open again with their own password and salt (the emergency
// sheet of each vault).
package keyring

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/burnersen/CryptCentral/internal/access"
	"github.com/burnersen/CryptCentral/internal/atomicfile"
	"github.com/burnersen/CryptCentral/internal/folderid"
	"github.com/burnersen/CryptCentral/internal/oldname"
	"github.com/burnersen/CryptCentral/internal/rcloneconf"
	"github.com/burnersen/CryptCentral/internal/tuning"
	"github.com/burnersen/CryptCentral/internal/vault"
)

// Argon2id parameters, after the second recommendation of RFC 9106
// (section 4: 64 MiB, 3 passes) with 4 lanes.
const (
	kdfTime    = 3
	kdfMemory  = 64 * 1024 // KiB
	kdfThreads = 4
	keyLen     = 32
	saltLen    = 16

	// MinPasswordLength: shorter master passwords are refused. The keyring
	// file may end up in a backup or a synced folder, where it can be
	// attacked without the brake of the program.
	MinPasswordLength = 8

	fileVersion = 1
)

// Errors the caller turns into words.
var (
	ErrExists        = errors.New("a keyring exists already")
	ErrMissing       = errors.New("there is no keyring yet")
	ErrWrongPassword = errors.New("wrong master password")
	ErrShortPassword = errors.New("the master password is too short")
)

// Vault is one vault the program knows, with its keys.
type Vault struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Location vault.Location `json:"location"`
	Crypt    vault.Crypt    `json:"crypt"`
	Keys     vault.Keys     `json:"keys"`
	// Plain marks an ordinary folder of this computer without encryption
	// (0.42): no keys, never a drive, not exported.
	Plain   bool           `json:"plain,omitempty"`
	Profile string         `json:"profile"`          // tuning profile
	Custom  *tuning.Values `json:"custom,omitempty"` // own values for the profile "custom"
	Added   time.Time      `json:"added"`
	// Mount is where the vault was last connected as a drive: a drive
	// letter ("Z:") on Windows, a folder on Linux. Empty: never.
	Mount string `json:"mount,omitempty"`
	// AutoConnect connects the drive when the keyring is opened.
	AutoConnect bool `json:"autoConnect,omitempty"`
	// Folder identifies the folder a local vault was last opened in, so a
	// copy at the same path is told apart (package folderid).
	Folder *folderid.ID `json:"folder,omitempty"`
	// Size is the last count of its files, made on request.
	Size *VaultSize `json:"size,omitempty"`
}

// VaultSize is a count of the files of a vault (its trash left out).
type VaultSize struct {
	Bytes int64     `json:"bytes"`
	Files int64     `json:"files"`
	At    time.Time `json:"at"`
}

// Data is everything the keyring protects.
type Data struct {
	Vaults  []Vault             `json:"vaults"`
	Remotes rcloneconf.Sections `json:"remotes"`
	// Apps are the own apps (client ID and secret) of cloud connections,
	// by the name of the connection. The connection itself holds the app
	// its current sign-in was made with; a saved app takes effect with the
	// next sign-in.
	Apps map[string]rcloneconf.App `json:"apps,omitempty"`
	// Labels are the names of their own the user gave cloud connections,
	// by the name of the connection ("pCloud of the family").
	Labels map[string]string `json:"labels,omitempty"`
	// Accounts of people who use the page from other devices.
	Accounts []access.Account `json:"accounts,omitempty"`
	// OwnerStep is the second step of the owner, asked for when signing in
	// from another device (0.55), never on this computer itself.
	OwnerStep access.SecondStep `json:"ownerStep,omitzero"`
	// OwnerPasskeys sign the owner in on other devices.
	OwnerPasskeys []access.Passkey `json:"ownerPasskeys,omitempty"`
	// Logins are the cookies of video portals, by site (example.org), for
	// videos that load only when logged in. Like passwords.
	Logins map[string]Login `json:"logins,omitempty"`
}

// Login is the cookies of one site: lines of a cookies.txt.
type Login struct {
	Cookies string `json:"cookies"`
	Saved   int64  `json:"saved"` // Unix seconds
	// Agent is the User-Agent of the browser they come from ("": not known).
	Agent string `json:"agent,omitempty"`
}

// Clone returns a deep copy, so callers never change the keyring by
// accident.
func (d Data) Clone() Data {
	out := Data{Remotes: d.Remotes.Clone(), OwnerStep: d.OwnerStep.Clone(), OwnerPasskeys: access.ClonePasskeys(d.OwnerPasskeys)}
	if d.Apps != nil {
		out.Apps = make(map[string]rcloneconf.App, len(d.Apps))
		for k, v := range d.Apps {
			out.Apps[k] = v
		}
	}
	if d.Labels != nil {
		out.Labels = make(map[string]string, len(d.Labels))
		for k, v := range d.Labels {
			out.Labels[k] = v
		}
	}
	if d.Logins != nil {
		out.Logins = make(map[string]Login, len(d.Logins))
		for k, v := range d.Logins {
			out.Logins[k] = v
		}
	}
	for _, a := range d.Accounts {
		out.Accounts = append(out.Accounts, a.Clone())
	}
	for _, v := range d.Vaults {
		if v.Custom != nil {
			c := *v.Custom
			v.Custom = &c
		}
		out.Vaults = append(out.Vaults, v)
	}
	return out
}

// file is the keyring on disk. Everything but the KDF parameters is
// encrypted.
type file struct {
	Version int    `json:"version"`
	KDF     string `json:"kdf"`
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memoryKiB"`
	Threads uint8  `json:"threads"`
	Salt    []byte `json:"salt"`
	Nonce   []byte `json:"nonce"`
	Data    []byte `json:"data"`
}

// Keyring is an opened keyring.
type Keyring struct {
	mu   sync.Mutex
	path string
	key  []byte
	salt []byte
	data Data
}

// Exists reports whether a keyring file is at path.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Create makes a new, empty keyring. It never overwrites one.
func Create(path, password string) (*Keyring, error) {
	if len([]rune(password)) < MinPasswordLength {
		return nil, ErrShortPassword
	}
	if Exists(path) {
		return nil, ErrExists
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("make a salt: %w", err)
	}
	k := &Keyring{path: path, salt: salt, key: derive(password, salt, kdfTime, kdfMemory, kdfThreads)}
	k.data.Remotes = rcloneconf.Sections{}
	if err := k.write(); err != nil {
		return nil, err
	}
	return k, nil
}

// Open reads the keyring with the master password.
func Open(path, password string) (*Keyring, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrMissing
	}
	if err != nil {
		return nil, fmt.Errorf("read the keyring: %w", err)
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("the keyring file is damaged: %w", err)
	}
	if f.Version != fileVersion || f.KDF != "argon2id" {
		return nil, fmt.Errorf("the keyring has an unknown format (version %d, %s): it was made by a newer version", f.Version, f.KDF)
	}
	key := derive(password, f.Salt, f.Time, f.Memory, f.Threads)
	plain, err := open(key, f.Nonce, f.Data, []byte("keyring"))
	if err != nil {
		return nil, ErrWrongPassword
	}
	k := &Keyring{path: path, key: key, salt: f.Salt}
	if err := json.Unmarshal(plain, &k.data); err != nil {
		return nil, fmt.Errorf("the keyring content is damaged: %w", err)
	}
	if k.data.Remotes == nil {
		k.data.Remotes = rcloneconf.Sections{}
	}
	return k, nil
}

func derive(password string, salt []byte, t, m uint32, p uint8) []byte {
	return argon2.IDKey([]byte(password), salt, t, m, p, keyLen)
}

// Data returns a copy of what the keyring holds.
func (k *Keyring) Data() Data {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.data.Clone()
}

// Update changes the data and writes the keyring. If change or writing
// fails, the keyring keeps its old content, in memory and on disk.
func (k *Keyring) Update(change func(*Data) error) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	next := k.data.Clone()
	if err := change(&next); err != nil {
		return err
	}
	old := k.data
	k.data = next
	if err := k.write(); err != nil {
		k.data = old
		return err
	}
	return nil
}

// ChangePassword encrypts the keyring with a new master password.
func (k *Keyring) ChangePassword(password string) error {
	if len([]rune(password)) < MinPasswordLength {
		return ErrShortPassword
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return fmt.Errorf("make a salt: %w", err)
	}
	oldKey, oldSalt := k.key, k.salt
	k.key, k.salt = derive(password, salt, kdfTime, kdfMemory, kdfThreads), salt
	if err := k.write(); err != nil {
		k.key, k.salt = oldKey, oldSalt
		return err
	}
	return nil
}

// CheckPassword reports whether password is the master password, for
// actions that ask for it again (showing the keys of a vault).
func (k *Keyring) CheckPassword(password string) bool {
	k.mu.Lock()
	salt, key := k.salt, k.key
	k.mu.Unlock()
	got := derive(password, salt, kdfTime, kdfMemory, kdfThreads)
	return subtle.ConstantTimeCompare(got, key) == 1
}

// write encrypts the data into the file (mu held). The old file stays
// next to it as .bak: a damaged disk or an interrupted sync then still
// leaves the previous state.
func (k *Keyring) write() error {
	plain, err := json.Marshal(k.data)
	if err != nil {
		return fmt.Errorf("prepare the keyring: %w", err)
	}
	nonce, sealed, err := seal(k.key, plain, []byte("keyring"))
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(file{
		Version: fileVersion, KDF: "argon2id", Time: kdfTime, Memory: kdfMemory, Threads: kdfThreads,
		Salt: k.salt, Nonce: nonce, Data: sealed,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("prepare the keyring: %w", err)
	}
	if old, err := os.ReadFile(k.path); err == nil {
		if err := atomicfile.Write(k.path+".bak", old, 0o600); err != nil {
			return fmt.Errorf("keep a copy of the keyring: %w", err)
		}
	}
	if err := atomicfile.Write(k.path, raw, 0o600); err != nil {
		return fmt.Errorf("save the keyring: %w", err)
	}
	return nil
}

// Seal encrypts data for another file of the program (the list of what was
// watched) with a key derived from the keyring's key and label.
func (k *Keyring) Seal(label string, plain []byte) ([]byte, error) {
	nonce, sealed, err := seal(k.subKey(newKey, label), plain, []byte(label))
	if err != nil {
		return nil, err
	}
	return append(nonce, sealed...), nil
}

// Unseal reverses Seal. What a version before 1.0.0 sealed opens too; the
// next Seal keeps it under the new name.
func (k *Keyring) Unseal(label string, data []byte) ([]byte, error) {
	if len(data) < 12 {
		return nil, errors.New("too short")
	}
	plain, err := open(k.subKey(newKey, label), data[:12], data[12:], []byte(label))
	if err != nil { // sealed by a version before 1.0.0?
		if old, oldErr := open(k.subKey(oldname.Key, label), data[:12], data[12:], []byte(label)); oldErr == nil {
			return old, nil
		}
	}
	return plain, err
}

// Mac gives a name for parts that tells nothing about them without the
// keyring (HMAC-SHA256 under the key of label, 32 hex digits): the files
// of the cache of preview pictures are named so, not by the paths of the
// vault.
func (k *Keyring) Mac(label string, parts ...string) string {
	return k.mac(newKey, label, parts)
}

// OldMac is the name Mac gave before 1.0.0, to find what has it still.
func (k *Keyring) OldMac(label string, parts ...string) string {
	return k.mac(oldname.Key, label, parts)
}

func (k *Keyring) mac(name, label string, parts []string) string {
	m := hmac.New(sha256.New, k.subKey(name, label))
	for _, p := range parts {
		m.Write([]byte(p))
		m.Write([]byte{0})
	}
	return hex.EncodeToString(m.Sum(nil)[:16])
}

// newKey is in front of every label. Never change it: everything sealed
// until then could not be read any more.
const newKey = "cryptcentral/"

// subKey separates the keys of different files: a file can never be
// opened as another one. name is newKey, or the one before 1.0.0 to read.
func (k *Keyring) subKey(name, label string) []byte {
	k.mu.Lock()
	defer k.mu.Unlock()
	h := sha256.New()
	h.Write(k.key)
	h.Write([]byte(name + label))
	return h.Sum(nil)
}

// Reset moves the keyring aside (for a forgotten master password). The
// file is renamed, not deleted: should the password come back to mind,
// it can be renamed back.
func Reset(path string, now time.Time) (string, error) {
	if !Exists(path) {
		return "", ErrMissing
	}
	aside := path + ".forgotten-" + now.Format("20060102-150405")
	if err := os.Rename(path, aside); err != nil {
		return "", fmt.Errorf("move the keyring aside: %w", err)
	}
	return aside, nil
}

func seal(key, plain, ad []byte) (nonce, sealed []byte, err error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, fmt.Errorf("make a nonce: %w", err)
	}
	return nonce, gcm.Seal(nil, nonce, plain, ad), nil
}

func open(key, nonce, sealed, ad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("bad nonce")
	}
	return gcm.Open(nil, nonce, sealed, ad)
}
