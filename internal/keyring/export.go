// Export files: vaults with their cloud connections, taken from one
// keyring into another on another computer (0.30). The file is sealed
// with a password of its own, chosen when it is made, in the same way as
// the keyring (Argon2id, AES-256-GCM): without that password it is of no
// use to anyone who finds it.

package keyring

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/burnersen/CryptCentral/internal/oldname"
	"github.com/burnersen/CryptCentral/internal/rcloneconf"
)

// ExportFormat names the file, so another file is not taken for one. Files
// made before 1.0.0 say oldname.Export and open as well.
const ExportFormat = "cryptcentral-export"

const exportVersion = 1

// Errors of an export file the caller turns into words.
var (
	ErrNotExport       = errors.New("this is no export file of CryptCentral")
	ErrNewerExport     = errors.New("the export file was made by a newer version")
	ErrWrongExportPass = errors.New("wrong password of the export file")
)

// Export is what an export file holds: vaults (without what belongs to
// one computer: drive, connect on start, folder identity, counted size),
// the cloud connections they need, their own apps and names.
type Export struct {
	Made    time.Time                 `json:"made"`
	From    string                    `json:"from"` // version of the program that made it
	Vaults  []Vault                   `json:"vaults"`
	Remotes rcloneconf.Sections       `json:"remotes"`
	Apps    map[string]rcloneconf.App `json:"apps,omitempty"`
	Labels  map[string]string         `json:"labels,omitempty"`
}

type exportFile struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	KDF     string `json:"kdf"`
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memoryKiB"`
	Threads uint8  `json:"threads"`
	Salt    []byte `json:"salt"`
	Nonce   []byte `json:"nonce"`
	Data    []byte `json:"data"`
}

// Portable is v without what only counts on the computer it was used on.
func (v Vault) Portable() Vault {
	v.Mount = ""
	v.AutoConnect = false
	v.Folder = nil
	v.Size = nil
	if v.Custom != nil {
		c := *v.Custom
		v.Custom = &c
	}
	return v
}

// MakeExport collects the vaults with the given ids and every cloud
// connection they need (also a connection a connection points to, as an
// alias does). Unknown ids are left out.
func (d Data) MakeExport(ids []string, from string, now time.Time) Export {
	e := Export{Made: now.UTC(), From: from, Remotes: rcloneconf.Sections{}}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var queue []string
	for _, v := range d.Vaults {
		if !want[v.ID] || v.Plain { // a folder of this computer alone
			continue
		}
		e.Vaults = append(e.Vaults, v.Portable())
		if v.Location.Remote != "" {
			queue = append(queue, v.Location.Remote)
		}
	}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if _, done := e.Remotes[name]; done {
			continue
		}
		kv, ok := d.Remotes[name]
		if !ok {
			continue
		}
		section := make(map[string]string, len(kv))
		for k, val := range kv {
			section[k] = val
		}
		e.Remotes[name] = section
		if inner, _ := rcloneconf.SplitRemotePath(kv["remote"]); inner != "" {
			queue = append(queue, inner)
		}
		if app, ok := d.Apps[name]; ok {
			if e.Apps == nil {
				e.Apps = map[string]rcloneconf.App{}
			}
			e.Apps[name] = app
		}
		if label, ok := d.Labels[name]; ok {
			if e.Labels == nil {
				e.Labels = map[string]string{}
			}
			e.Labels[name] = label
		}
	}
	return e
}

// SealExport writes e into an export file sealed with password.
func SealExport(e Export, password string) ([]byte, error) {
	if len([]rune(password)) < MinPasswordLength {
		return nil, ErrShortPassword
	}
	plain, err := json.Marshal(e)
	if err != nil {
		return nil, fmt.Errorf("prepare the export: %w", err)
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("make a salt: %w", err)
	}
	key := derive(password, salt, kdfTime, kdfMemory, kdfThreads)
	nonce, sealed, err := seal(key, plain, []byte(ExportFormat))
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(exportFile{
		Format: ExportFormat, Version: exportVersion, KDF: "argon2id",
		Time: kdfTime, Memory: kdfMemory, Threads: kdfThreads,
		Salt: salt, Nonce: nonce, Data: sealed,
	}, "", "  ")
}

// OpenExport reads an export file with its password.
func OpenExport(raw []byte, password string) (Export, error) {
	var f exportFile
	if err := json.Unmarshal(raw, &f); err != nil || (f.Format != ExportFormat && f.Format != oldname.Export) {
		return Export{}, ErrNotExport
	}
	if f.Version > exportVersion || f.KDF != "argon2id" {
		return Export{}, ErrNewerExport
	}
	// The parameters come from the file: refuse values no export of this
	// program has, so a made-up file cannot ask for gigabytes of memory.
	if f.Time < 1 || f.Time > 10 || f.Memory < 8*1024 || f.Memory > 1024*1024 || f.Threads < 1 || len(f.Salt) < 8 {
		return Export{}, ErrNotExport
	}
	key := derive(password, f.Salt, f.Time, f.Memory, f.Threads)
	plain, err := open(key, f.Nonce, f.Data, []byte(f.Format))
	if err != nil {
		return Export{}, ErrWrongExportPass
	}
	var e Export
	if err := json.Unmarshal(plain, &e); err != nil {
		return Export{}, fmt.Errorf("the export file is damaged: %w", err)
	}
	if e.Remotes == nil {
		e.Remotes = rcloneconf.Sections{}
	}
	return e, nil
}
