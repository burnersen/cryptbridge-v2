// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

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
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Options     []Option `json:"options"`
	OAuth       bool     `json:"oauth"` // the login happens in the browser
	// App tells whether an own app is offered (services.go). For
	// "optional" and "required" the page shows the guide and the fields of
	// the own app; client_id and client_secret are then not among the
	// options. For "generic" they are ordinary options.
	App         AppRule `json:"app"`
	RedirectURL string  `json:"redirectUrl,omitempty"`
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
		svc := ServiceOf(ri.Name)
		b := Backend{Type: ri.Name, Title: svc.Title, Description: ri.Description, App: svc.App, RedirectURL: svc.RedirectURL}
		for _, o := range ri.Options {
			if o.Name == "token" {
				b.OAuth = true // an advanced option: checked before those are skipped
			}
			if o.Advanced || o.Hide&fs.OptionHideConfigurator != 0 || o.Name == "token" {
				continue
			}
			if _, fixed := svc.fixed[o.Name]; fixed {
				continue
			}
			isClient := o.Name == "client_id" || o.Name == "client_secret"
			if isClient && svc.App != AppGeneric {
				continue // the own app has its own fields, or none is offered
			}
			opt := Option{Name: o.Name, Help: firstLine(o.Help), Required: o.Required,
				Secret: o.IsPassword || (o.Sensitive && o.Name != "client_id")}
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
		if b.Options == nil {
			b.Options = []Option{}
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
// in plain text and obscured by rclone. Follow-up questions rclone asks
// after the login are answered from the table of services; the fixed
// settings of the service are always set. A question only the user can
// answer (which of several OneDrive drives) comes back as an *AskError:
// the remote stays half made until Continue or Abandon. On any other error
// the remote is gone.
func Create(ctx context.Context, name, typ string, params map[string]string) error {
	return create(ctx, name, typ, params, true)
}

// Recreate is Create with the values of an existing remote, whose
// passwords are obscured already: they are taken as they are. A question
// the existing remote has answered already (its drive) gets that answer.
func Recreate(ctx context.Context, name, typ string, params map[string]string) error {
	return create(ctx, name, typ, params, false)
}

// Question is a follow-up question of rclone the program leaves to the
// user, such as which of several OneDrive drives to use.
type Question struct {
	Name    string   `json:"name"` // rclone's name, e.g. "config_driveid"
	Help    string   `json:"help"`
	Choices []Choice `json:"choices"`
	state   string
	typ     string
}

// Choice is one possible answer to a Question.
type Choice struct {
	Value string `json:"value"`
	Help  string `json:"help"`
}

// AskError says that rclone waits for the user's answer to Question.
type AskError struct{ Question Question }

func (e *AskError) Error() string { return "rclone asks the user: " + e.Question.Name }

// Continue goes on with a half made remote after the user answered q.
// Further questions come back as an *AskError again; on any other error
// the remote is gone.
func Continue(ctx context.Context, name string, q Question, reply string) error {
	ok := false
	for _, c := range q.Choices {
		ok = ok || c.Value == reply
	}
	if !ok {
		Abandon(name)
		return fmt.Errorf("the answer to %s is not one of the choices", q.Name)
	}
	opt := config.UpdateRemoteOpt{NonInteractive: true, NoOutput: true, Continue: true, State: q.state, Result: reply}
	out, err := config.CreateRemote(ctx, name, q.typ, rc.Params{}, opt)
	return walk(ctx, name, q.typ, nil, out, err)
}

// Abandon removes a half made remote.
func Abandon(name string) { config.DeleteRemote(name) }

func create(ctx context.Context, name, typ string, params map[string]string, plain bool) error {
	svc := ServiceOf(typ)
	p := rc.Params{}
	for k, v := range params {
		if v != "" {
			p[k] = v
		}
	}
	for k, v := range svc.fixed {
		p[k] = v
	}
	opt := config.UpdateRemoteOpt{Obscure: plain, NonInteractive: true, NoOutput: true}
	out, err := config.CreateRemote(ctx, name, typ, p, opt)
	return walk(ctx, name, typ, params, out, err)
}

// walk answers rclone's questions until the remote is made, rclone fails
// or a question needs the user. given are the values the remote was made
// with: a question the service keeps an answer of (the drive of OneDrive)
// takes it when it is among the choices.
func walk(ctx context.Context, name, typ string, given map[string]string, out *fs.ConfigOut, err error) error {
	svc := ServiceOf(typ)
	for step := 0; err == nil && out != nil && out.State != ""; step++ {
		question, examples := out.Error, []string(nil)
		var choices []Choice
		if out.Option != nil {
			question = out.Option.Name
			for _, e := range out.Option.Examples {
				examples = append(examples, e.Value)
				choices = append(choices, Choice{Value: e.Value, Help: e.Help})
			}
		}
		reply, ok := svc.Answer(question, examples)
		if !ok {
			reply, ok = svc.kept(question, examples, given)
		}
		if !ok && svc.asks[question] && len(choices) > 0 && step < 10 {
			help := ""
			if out.Option != nil {
				help = firstLine(out.Option.Help)
			}
			return &AskError{Question{Name: question, Help: help, Choices: choices, state: out.State, typ: typ}}
		}
		if !ok || step == 10 {
			// rclone wants an answer the form did not give.
			err = fmt.Errorf("rclone needs more information: %s", question)
			break
		}
		next := config.UpdateRemoteOpt{NonInteractive: true, NoOutput: true, Continue: true, State: out.State, Result: reply}
		out, err = config.CreateRemote(ctx, name, typ, rc.Params{}, next)
	}
	if err != nil {
		config.DeleteRemote(name)
		return err
	}
	return nil
}

// HasOAuth reports whether the backend signs in in the browser.
func HasOAuth(typ string) bool {
	ri, err := fs.Find(typ)
	if err != nil {
		return false
	}
	for _, o := range ri.Options {
		if o.Name == "token" {
			return true
		}
	}
	return false
}
