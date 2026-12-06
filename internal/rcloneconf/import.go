// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package rcloneconf

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/fs/config/obscure"
	"github.com/rclone/rclone/fs/rc"
)

// CryptRemote is a crypt remote found in an imported rclone.conf: it
// becomes a vault of the program. Its keys are revealed here, because the
// program keeps them in its own encrypted keyring like every other vault.
type CryptRemote struct {
	Name                    string
	Remote                  string // the remote and folder below it, "pcloud:Vault" or a local path
	Password                string
	Salt                    string
	FilenameEncryption      string
	DirectoryNameEncryption bool
	FilenameEncoding        string
	Suffix                  string
}

// SplitCrypt separates the crypt remotes (future vaults) from the cloud
// connections. Defaults are rclone's, for keys the file leaves out.
func SplitCrypt(sections Sections) (clouds Sections, vaults []CryptRemote, err error) {
	clouds = Sections{}
	for name, kv := range sections {
		if kv["type"] != "crypt" {
			clouds[name] = kv
			continue
		}
		v := CryptRemote{
			Name:                    name,
			Remote:                  kv["remote"],
			FilenameEncryption:      valueOr(kv, "filename_encryption", "standard"),
			DirectoryNameEncryption: valueOr(kv, "directory_name_encryption", "true") == "true",
			FilenameEncoding:        valueOr(kv, "filename_encoding", "base32"),
			Suffix:                  valueOr(kv, "suffix", ".bin"),
		}
		if v.Password, err = obscure.Reveal(kv["password"]); err != nil || v.Password == "" {
			return nil, nil, fmt.Errorf("remote %q: its password cannot be read", name)
		}
		if kv["password2"] != "" {
			if v.Salt, err = obscure.Reveal(kv["password2"]); err != nil {
				return nil, nil, fmt.Errorf("remote %q: its salt cannot be read", name)
			}
		}
		vaults = append(vaults, v)
	}
	sort.Slice(vaults, func(i, j int) bool { return vaults[i].Name < vaults[j].Name })
	return clouds, vaults, nil
}

func valueOr(kv map[string]string, key, def string) string {
	if v, ok := kv[key]; ok && v != "" {
		return v
	}
	return def
}

// SplitRemotePath turns "pcloud:Films/Vault" into ("pcloud", "Films/Vault");
// a plain path has no remote.
func SplitRemotePath(s string) (remote, path string) {
	// "C:\x" is a Windows path, not a remote called C.
	if len(s) >= 2 && s[1] == ':' && (len(s) == 2 || s[2] == '\\' || s[2] == '/') {
		return "", s
	}
	if i := strings.Index(s, ":"); i > 0 && !strings.ContainsAny(s[:i], `/\`) {
		return s[:i], s[i+1:]
	}
	return "", s
}

// Backend is a cloud type rclone can talk to, with the questions it asks.
type Backend struct {
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Options     []Option `json:"options"`
	OAuth       bool     `json:"oauth"` // the login happens in the browser
}

// Option is one question of a backend.
type Option struct {
	Name     string   `json:"name"`
	Help     string   `json:"help"`
	Required bool     `json:"required"`
	Secret   bool     `json:"secret"`
	Default  string   `json:"default"`
	Examples []string `json:"examples,omitempty"`
}

// Backends lists the cloud types built into this program, with their
// basic options (not the advanced ones), for the form on the page.
func Backends() []Backend {
	var out []Backend
	for _, ri := range fs.Registry {
		if ri.Hide || ri.Name == "crypt" || ri.Name == "local" || isWrapper(ri.Name) {
			continue
		}
		b := Backend{Type: ri.Name, Description: ri.Description}
		for _, o := range ri.Options {
			if o.Advanced || o.Hide&fs.OptionHideConfigurator != 0 {
				continue
			}
			if o.Name == "token" || o.Name == "client_id" || o.Name == "client_secret" {
				b.OAuth = b.OAuth || o.Name == "token"
				continue
			}
			opt := Option{Name: o.Name, Help: firstLine(o.Help), Required: o.Required, Secret: o.IsPassword || o.Sensitive}
			if o.Default != nil {
				opt.Default = fmt.Sprint(o.Default)
			}
			for i, e := range o.Examples {
				if i == 12 {
					break
				}
				opt.Examples = append(opt.Examples, e.Value)
			}
			b.Options = append(b.Options, opt)
		}
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

// isWrapper: backends that only wrap other remotes make no sense as the
// home of a vault.
func isWrapper(name string) bool {
	switch name {
	case "alias", "chunker", "combine", "compress", "hasher", "union", "cache", "memory", "tardigrade":
		return true
	}
	return false
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

// Create adds a remote to rclone's configuration with rclone's own
// procedure. For a cloud with a login in the browser (pCloud, Google Drive,
// OneDrive, Dropbox ...), rclone opens the browser and waits for the
// answer on 127.0.0.1:53682; the context ends the wait. Passwords are given
// in plain text and obscured by rclone.
func Create(ctx context.Context, name, typ string, params map[string]string) error {
	p := rc.Params{}
	for k, v := range params {
		if v != "" {
			p[k] = v
		}
	}
	out, err := config.CreateRemote(ctx, name, typ, p, config.UpdateRemoteOpt{
		Obscure:        true,
		NonInteractive: true,
		NoOutput:       true,
	})
	if err == nil && out != nil && out.State != "" {
		// rclone wants an answer the form did not give.
		question := out.Error
		if out.Option != nil {
			question = out.Option.Name
		}
		err = fmt.Errorf("rclone needs more information: %s", question)
	}
	if err != nil {
		config.DeleteRemote(name)
		return err
	}
	return nil
}
