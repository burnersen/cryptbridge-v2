// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config"

	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/rcloneconf"
	"github.com/burnersen/CryptCentral/internal/tuning"
	"github.com/burnersen/CryptCentral/internal/userr"
	"github.com/burnersen/CryptCentral/internal/vault"
)

// Remotes lists the cloud connections (never their tokens or secrets).
func (a *App) Remotes() ([]RemoteInfo, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return nil, err
	}
	all := remoteInfos(a.confNow(), k.Data())
	out := all[:0]
	for _, r := range all {
		if !a.asking(r.Name) { // half made, waits for the user's answer
			out = append(out, r)
		}
	}
	return out, nil
}

// remoteKnown checks that a location in a remote names a known one.
func (a *App) remoteKnown(loc vault.Location) error {
	if loc.IsLocal() {
		return nil
	}
	a.mu.Lock()
	conf := a.conf
	a.mu.Unlock()
	if conf == nil || !conf.HasSection(loc.Remote) {
		return userr.New(http.StatusBadRequest, "This cloud connection does not exist.", "Add it under Cloud connections first.")
	}
	return nil
}

// ImportResult says what an import of an rclone configuration did.
type ImportResult struct {
	Clouds  []string    `json:"clouds"`  // connections added
	Vaults  []VaultInfo `json:"vaults"`  // vaults added
	Skipped []Skipped   `json:"skipped"` // what was not taken, and why
}

// Skipped is a remote that was not imported. Reason is an English source
// text the page translates.
type Skipped struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ImportRclone takes the remotes of an rclone.conf: cloud connections are
// added, crypt remotes become vaults after their keys were checked. With
// onlyExisting, a vault whose folder is empty or missing is refused (the
// takeover of a vault that holds files: an empty folder means it moved).
func (a *App) ImportRclone(ctx context.Context, text string, onlyExisting bool) (ImportResult, error) {
	res := ImportResult{Clouds: []string{}, Vaults: []VaultInfo{}, Skipped: []Skipped{}}
	k, err := a.keyringOrErr()
	if err != nil {
		return res, err
	}
	sections, err := rcloneconf.Parse(text)
	if err == rcloneconf.ErrEncryptedConfig {
		return res, userr.New(http.StatusBadRequest, "This rclone configuration is encrypted.",
			"Show it unencrypted with \"rclone config show\" and paste that, or remove the configuration password with \"rclone config\".")
	}
	if err != nil {
		return res, userr.Wrap(err, http.StatusBadRequest, "This is not an rclone configuration.", "Paste the content of rclone.conf, starting with a [name] line.")
	}
	clouds, cryptRemotes, err := rcloneconf.SplitCrypt(sections)
	if err != nil {
		return res, userr.Wrap(err, http.StatusBadRequest, "A vault in this configuration cannot be read.", "Check that the file is complete. The log names the remote.")
	}

	a.mu.Lock()
	conf := a.conf
	a.mu.Unlock()
	renamed := map[string]string{}
	imported := map[string]rcloneconf.App{}
	rcloneconf.ApplyFixed(clouds)
	for _, name := range sortedNames(clouds) {
		target := name
		if existing, ok := conf.Snapshot()[name]; ok {
			if equalSection(existing, clouds[name]) {
				continue // the same connection is there already
			}
			target = freeName(conf, name)
			renamed[name] = target
		}
		for key, value := range clouds[name] {
			conf.SetValue(target, key, value)
		}
		res.Clouds = append(res.Clouds, target)
		// An own app the connection signs in with is kept as its app, so
		// the next sign-in goes through it again.
		kv := clouds[name]
		if app, err := rcloneconf.NewApp(rcloneconf.ServiceOf(kv["type"]), kv["client_id"], kv["client_secret"]); err == nil && app.IsSet() {
			imported[target] = app
		}
	}
	if len(imported) > 0 {
		err := k.Update(func(d *keyring.Data) error {
			if d.Apps == nil {
				d.Apps = map[string]rcloneconf.App{}
			}
			for name, app := range imported {
				d.Apps[name] = app
			}
			return nil
		})
		if err != nil {
			return res, userr.Wrap(err, http.StatusInternalServerError, "The keyring could not be saved.", "The log has the details.")
		}
	}
	if len(res.Clouds) > 0 {
		if err := conf.Save(); err != nil {
			return res, userr.Wrap(err, http.StatusInternalServerError, "The keyring could not be saved.", "The log has the details.")
		}
	}

	for _, cr := range cryptRemotes {
		remote, p := rcloneconf.SplitRemotePath(cr.Remote)
		if to, ok := renamed[remote]; ok {
			remote = to
		}
		loc := vault.Location{Remote: remote, Path: p}
		if remote != "" && !conf.HasSection(remote) {
			res.Skipped = append(res.Skipped, Skipped{cr.Name, "Its cloud connection is not in the configuration."})
			continue
		}
		if remote != "" && conf.Snapshot()[remote]["type"] == "crypt" {
			res.Skipped = append(res.Skipped, Skipped{cr.Name, "A vault inside a vault is not supported."})
			continue
		}
		s := VaultSpec{Name: cr.Name, Location: loc, Profile: tuning.Films,
			Crypt: vault.Crypt{FilenameEncryption: cr.FilenameEncryption, DirectoryNameEncryption: cr.DirectoryNameEncryption,
				FilenameEncoding: cr.FilenameEncoding, Suffix: cr.Suffix},
			Keys: vault.Keys{Password: cr.Password, Salt: cr.Salt}}
		if err := s.check(); err != nil {
			res.Skipped = append(res.Skipped, Skipped{cr.Name, "Its settings are not valid."})
			continue
		}
		vctx, cancel := context.WithTimeout(ctx, time.Minute)
		v, err := vault.Verify(vctx, s.Location, s.Crypt, s.Keys)
		cancel()
		if err != nil {
			a.log.Warn("import: vault not reachable", "remote", cr.Name, "err", err)
			res.Skipped = append(res.Skipped, Skipped{cr.Name, "Its folder could not be reached. Import again when the connection works."})
			continue
		}
		if v.Verdict == vault.VerdictMismatch || v.Verdict == vault.VerdictNotVault {
			res.Skipped = append(res.Skipped, Skipped{cr.Name, "Its keys do not fit the folder."})
			continue
		}
		if onlyExisting && v.Verdict == vault.VerdictEmpty {
			res.Skipped = append(res.Skipped, Skipped{cr.Name, "Its folder is empty or missing. Was it moved or renamed in the cloud?"})
			continue
		}
		added, err := a.saveNewVault(k, s)
		if err != nil {
			res.Skipped = append(res.Skipped, Skipped{cr.Name, "It is in the list already."})
			continue
		}
		res.Vaults = append(res.Vaults, added)
	}
	a.log.Info("rclone configuration imported", "clouds", len(res.Clouds), "vaults", len(res.Vaults), "skipped", len(res.Skipped))
	return res, nil
}

func sortedNames(s rcloneconf.Sections) []string {
	out := make([]string, 0, len(s))
	for n := range s {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func equalSection(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func freeName(conf *rcloneconf.Store, name string) string {
	for i := 2; ; i++ {
		n := fmt.Sprintf("%s-%d", name, i)
		if !conf.HasSection(n) {
			return n
		}
	}
}

// CreateRemote adds a cloud connection with rclone's own procedure. For a
// cloud with a login in the browser, rclone opens the browser; the call
// waits until the login is done or 5 minutes passed. app is the user's own
// app for the services that offer one (both codes empty: rclone's shared
// app, where the service allows it). A question only the user can answer
// comes back as Asked; Answer goes on.
func (a *App) CreateRemote(ctx context.Context, name, typ string, params map[string]string, app rcloneconf.App) (*Asked, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, `:/\ `) {
		return nil, userr.New(http.StatusBadRequest, "Choose a name without spaces, colons and slashes.", "For example pcloud or my-nas.")
	}
	a.mu.Lock()
	conf := a.conf
	a.mu.Unlock()
	if conf.HasSection(name) {
		return nil, userr.New(http.StatusConflict, "A connection of this name exists already.", "Choose another name.")
	}
	if _, err := fs.Find(typ); err != nil || typ == "crypt" || typ == "local" {
		return nil, userr.New(http.StatusBadRequest, "Unknown kind of cloud.", "Choose one of the list.")
	}
	svc := rcloneconf.ServiceOf(typ)
	if svc.App != rcloneconf.AppGeneric {
		if app, err = checkApp(svc, app.ClientID, app.ClientSecret); err != nil {
			return nil, err
		}
		clean := map[string]string{}
		for key, v := range params {
			if key != "client_id" && key != "client_secret" {
				clean[key] = v
			}
		}
		if app.IsSet() {
			clean["client_id"], clean["client_secret"] = app.ClientID, app.ClientSecret
		}
		params = clean
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if typ == "mega" {
		// The program signs in itself and keeps only the session.
		session, err := megaSession(ctx, params)
		if err != nil {
			return nil, err
		}
		err = rcloneconf.Recreate(ctx, name, typ, session)
	} else {
		err = rcloneconf.Create(ctx, name, typ, params)
	}
	fail := func(err error) error {
		a.log.Warn("create remote", "type", typ, "err", err)
		return userr.Wrap(err, http.StatusBadGateway, "The connection could not be made.", "Check the values and, for a login in the browser, finish it within 5 minutes. The log has the details.")
	}
	finish := func(ctx context.Context) error {
		// The connection must work before it is kept.
		f, err := fs.NewFs(ctx, name+":")
		if err == nil {
			_, err = f.List(ctx, "")
		}
		if err != nil {
			config.DeleteRemote(name)
			a.log.Warn("test remote", "type", typ, "err", err)
			return userr.Wrap(err, http.StatusBadGateway, "The connection was made but does not answer.", "Check the values. The log has the details.")
		}
		if svc.App != rcloneconf.AppGeneric && app.IsSet() {
			err := k.Update(func(d *keyring.Data) error {
				if d.Apps == nil {
					d.Apps = map[string]rcloneconf.App{}
				}
				d.Apps[name] = app
				return nil
			})
			if err != nil {
				return userr.Wrap(err, http.StatusInternalServerError, "The keyring could not be saved.", "The log has the details.")
			}
		}
		a.log.Info("remote created", "name", name, "type", typ, "ownApp", app.IsSet())
		return nil
	}
	return a.afterRclone(ctx, name, err, finish, fail)
}

// RemoveRemote deletes a cloud connection that no vault uses.
func (a *App) RemoveRemote(name string) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	for _, v := range k.Data().Vaults {
		if v.Location.Remote == name {
			return userr.New(http.StatusConflict, "A vault uses this connection.", "Remove the vault {name} from the list first.").With("name", v.Name)
		}
	}
	config.DeleteRemote(name)
	return k.Update(func(d *keyring.Data) error {
		delete(d.Remotes, name)
		delete(d.Apps, name)
		delete(d.Labels, name)
		return nil
	})
}

// Folder is a folder offered in the folder picker of the page.
type Folder struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Browse lists the subfolders of a folder for the folder picker. An empty
// local path lists the starting points: drives on Windows, the home folder
// and the usual places of mounts on Linux.
func (a *App) Browse(ctx context.Context, loc vault.Location) ([]Folder, error) {
	if _, err := a.keyringOrErr(); err != nil {
		return nil, err
	}
	if loc.IsLocal() && strings.TrimSpace(loc.Path) == "" {
		return localRoots(), nil
	}
	if err := a.remoteKnown(loc); err != nil {
		return nil, err
	}
	if loc.IsLocal() {
		return browseLocal(loc.CleanPath())
	}
	f, err := fs.NewFs(ctx, loc.Remote+":"+loc.CleanPath())
	if err != nil {
		return nil, rcloneErr(err, loc.String())
	}
	entries, err := f.List(ctx, "")
	if err != nil {
		return nil, rcloneErr(err, loc.String())
	}
	out := []Folder{}
	for _, e := range entries {
		if _, ok := e.(fs.Directory); ok {
			out = append(out, Folder{Name: e.Remote(), Path: strings.TrimPrefix(loc.CleanPath()+"/"+e.Remote(), "/")})
		}
	}
	sortFolders(out)
	return out, nil
}

func browseLocal(dir string) ([]Folder, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, userr.Wrap(err, http.StatusNotFound, "The folder could not be read.", "Check that the drive or the cloud app is running: {where}").With("where", dir)
	}
	out := []Folder{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "$") {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, e.Name())) // follows links and mount points
		if err != nil || !info.IsDir() {
			continue
		}
		out = append(out, Folder{Name: e.Name(), Path: filepath.Join(dir, e.Name())})
	}
	sortFolders(out)
	return out, nil
}

func localRoots() []Folder {
	var out []Folder
	if runtime.GOOS == "windows" {
		for c := 'A'; c <= 'Z'; c++ {
			root := string(c) + `:\`
			if _, err := os.Stat(root); err == nil {
				out = append(out, Folder{Name: root, Path: root})
			}
		}
		if home, err := os.UserHomeDir(); err == nil {
			out = append(out, Folder{Name: home, Path: home})
		}
		return out
	}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, Folder{Name: home, Path: home})
	}
	for _, p := range []string{"/media", "/mnt", "/run/media", "/"} {
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			out = append(out, Folder{Name: p, Path: p})
		}
	}
	return out
}

func sortFolders(f []Folder) {
	sort.Slice(f, func(i, j int) bool { return strings.ToLower(f[i].Name) < strings.ToLower(f[j].Name) })
}
