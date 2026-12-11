// Export and import of vaults (0.30): chosen vaults with their cloud
// connections (sign-in, own app, own name) and tuning go into a file sealed
// with a password of its own (keyring.SealExport); on another computer the
// file is read with that password, and the vaults chosen there are added
// after their keys were checked, as an imported rclone configuration.
// Accounts, portal logins, drive letters and "connect on start" stay
// behind: they belong to the computer.

package app

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/keyring"
	"github.com/burnersen/cryptbridge-v2/internal/rcloneconf"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
	"github.com/burnersen/cryptbridge-v2/internal/vault"
)

// ExportVaults makes an export file of the vaults with the given ids. The
// master password is asked again, as for the emergency sheet: the file
// holds the keys.
func (a *App) ExportVaults(ids []string, master, password, from string) ([]byte, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return nil, err
	}
	if !k.CheckPassword(master) {
		return nil, errWrongMaster()
	}
	if len([]rune(password)) < keyring.MinPasswordLength {
		return nil, userr.New(http.StatusBadRequest, "The password of the file is too short.", "Use at least 8 characters.")
	}
	e := k.Data().MakeExport(ids, from, a.now())
	if len(e.Vaults) == 0 {
		return nil, userr.New(http.StatusBadRequest, "Choose at least one vault.", "Tick the vaults that should go into the file.")
	}
	raw, err := keyring.SealExport(e, password)
	if err != nil {
		return nil, userr.Wrap(err, http.StatusInternalServerError, "The export file could not be made.", "The log has the details.")
	}
	a.log.Info("vaults exported", "vaults", len(e.Vaults), "clouds", len(e.Remotes))
	return raw, nil
}

// ExportEntry is one vault of an export file, as the page shows it before
// the import.
type ExportEntry struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Where string `json:"where"`
	Cloud string `json:"cloud,omitempty"` // own name or type of its connection
	Local bool   `json:"local"`           // a folder on the computer it came from
	Known bool   `json:"known"`           // the same folder is in the list here already
}

// ExportPreview is what an export file holds.
type ExportPreview struct {
	Made   time.Time     `json:"made"`
	From   string        `json:"from"`
	Vaults []ExportEntry `json:"vaults"`
}

func openExport(raw []byte, password string) (keyring.Export, error) {
	e, err := keyring.OpenExport(raw, password)
	switch {
	case err == nil:
		return e, nil
	case errors.Is(err, keyring.ErrWrongExportPass):
		return e, userr.New(http.StatusUnauthorized, "Wrong password of the file.", "It is the password chosen when the file was made, not the master password.")
	case errors.Is(err, keyring.ErrNewerExport):
		return e, userr.New(http.StatusBadRequest, "The file was made by a newer version.", "Update CryptBridge-v2 on this computer first.")
	case errors.Is(err, keyring.ErrNotExport):
		return e, userr.New(http.StatusBadRequest, "This is no export file of CryptBridge-v2.", "Choose the file made with \"Export vaults\".")
	default:
		return e, userr.Wrap(err, http.StatusBadRequest, "The export file is damaged.", "Make it again on the other computer.")
	}
}

// PeekExport opens an export file and says what it holds.
func (a *App) PeekExport(raw []byte, password string) (ExportPreview, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return ExportPreview{}, err
	}
	e, err := openExport(raw, password)
	if err != nil {
		return ExportPreview{}, err
	}
	have := k.Data()
	p := ExportPreview{Made: e.Made, From: e.From, Vaults: []ExportEntry{}}
	for _, v := range e.Vaults {
		entry := ExportEntry{ID: v.ID, Name: v.Name, Where: v.Location.String(), Local: v.Location.IsLocal()}
		if r := v.Location.Remote; r != "" {
			entry.Cloud = e.Labels[r]
			if entry.Cloud == "" {
				entry.Cloud = rcloneconf.ServiceOf(e.Remotes[r]["type"]).Title
			}
		}
		for _, h := range have.Vaults {
			if sameFolder(h, v, have.Remotes, e.Remotes) {
				entry.Known = true
			}
		}
		p.Vaults = append(p.Vaults, entry)
	}
	return p, nil
}

// sameFolder: a vault here and one of the file are the same folder, also
// when their connections have other names (the same account signs in with
// another token, so the type and the folder are compared, and the name
// where it is the same).
func sameFolder(here, there keyring.Vault, hereRemotes, thereRemotes rcloneconf.Sections) bool {
	if here.Location.CleanPath() != there.Location.CleanPath() {
		return false
	}
	if here.Location.IsLocal() || there.Location.IsLocal() {
		return here.Location.IsLocal() && there.Location.IsLocal()
	}
	if here.Location.Remote == there.Location.Remote {
		return true
	}
	h, t := hereRemotes[here.Location.Remote], thereRemotes[there.Location.Remote]
	return h != nil && t != nil && h["type"] == t["type"] && here.Keys == there.Keys
}

// ImportExport adds the vaults with the given ids of an export file (all
// when ids is empty), with the connections they need.
func (a *App) ImportExport(ctx context.Context, raw []byte, password string, ids []string) (ImportResult, error) {
	res := ImportResult{Clouds: []string{}, Vaults: []VaultInfo{}, Skipped: []Skipped{}}
	k, err := a.keyringOrErr()
	if err != nil {
		return res, err
	}
	e, err := openExport(raw, password)
	if err != nil {
		return res, err
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var chosen []keyring.Vault
	for _, v := range e.Vaults {
		if len(want) == 0 || want[v.ID] {
			chosen = append(chosen, v)
		}
	}
	if len(chosen) == 0 {
		return res, userr.New(http.StatusBadRequest, "Choose at least one vault.", "Tick the vaults that should be added.")
	}
	// Only the connections the chosen vaults need.
	var ids2 []string
	for _, v := range chosen {
		ids2 = append(ids2, v.ID)
	}
	need := keyring.Data{Vaults: e.Vaults, Remotes: e.Remotes, Apps: e.Apps, Labels: e.Labels}.MakeExport(ids2, e.From, e.Made)

	a.mu.Lock()
	conf := a.conf
	a.mu.Unlock()
	names := make([]string, 0, len(need.Remotes))
	for n := range need.Remotes {
		names = append(names, n)
	}
	sort.Strings(names)
	// A connection of the same name and kind here is used when every
	// chosen vault on it opens through it: the same account, signed in on
	// both computers, then stays one connection.
	reuse := map[string]bool{}
	for _, name := range names {
		existing, ok := conf.Snapshot()[name]
		if !ok || existing["type"] != need.Remotes[name]["type"] || equalSection(existing, need.Remotes[name]) {
			continue
		}
		fits := false
		for _, v := range chosen {
			if v.Location.Remote != name {
				continue
			}
			vctx, cancel := context.WithTimeout(ctx, time.Minute)
			ver, err := vault.Verify(vctx, v.Location, v.Crypt, v.Keys)
			cancel()
			fits = err == nil && ver.Verdict == vault.VerdictMatch
			if !fits {
				break
			}
		}
		reuse[name] = fits
	}
	renamed := map[string]string{}
	addedFrom := map[string]bool{}
	for _, name := range names {
		target := name
		if existing, ok := conf.Snapshot()[name]; ok {
			if reuse[name] || equalSection(existing, need.Remotes[name]) {
				continue // the same connection is there already
			}
			target = freeName(conf, name)
			renamed[name] = target
		}
		for key, value := range need.Remotes[name] {
			conf.SetValue(target, key, value)
		}
		res.Clouds = append(res.Clouds, target)
		addedFrom[name] = true
	}
	// A connection that points to another one (an alias) follows a rename.
	for _, target := range res.Clouds {
		if inner, p := rcloneconf.SplitRemotePath(conf.Snapshot()[target]["remote"]); inner != "" {
			if to, ok := renamed[inner]; ok {
				conf.SetValue(target, "remote", to+":"+p)
			}
		}
	}
	if len(res.Clouds) > 0 {
		err := k.Update(func(d *keyring.Data) error {
			for _, from := range names {
				if _, added := addedFrom[from]; !added {
					continue
				}
				to := from
				if r, ok := renamed[from]; ok {
					to = r
				}
				if app, ok := need.Apps[from]; ok {
					if d.Apps == nil {
						d.Apps = map[string]rcloneconf.App{}
					}
					d.Apps[to] = app
				}
				if label, ok := need.Labels[from]; ok {
					if d.Labels == nil {
						d.Labels = map[string]string{}
					}
					if _, has := d.Labels[to]; !has {
						d.Labels[to] = label
					}
				}
			}
			return nil
		})
		if err == nil {
			err = conf.Save()
		}
		if err != nil {
			return res, userr.Wrap(err, http.StatusInternalServerError, "The keyring could not be saved.", "The log has the details.")
		}
	}

	for _, v := range chosen {
		loc := v.Location
		if to, ok := renamed[loc.Remote]; ok {
			loc.Remote = to
		}
		s := VaultSpec{Name: v.Name, Location: loc, Crypt: v.Crypt, Keys: v.Keys, Profile: v.Profile}
		if err := s.check(); err != nil {
			res.Skipped = append(res.Skipped, Skipped{v.Name, "Its settings are not valid."})
			continue
		}
		vctx, cancel := context.WithTimeout(ctx, time.Minute)
		ver, err := vault.Verify(vctx, s.Location, s.Crypt, s.Keys)
		cancel()
		if err != nil {
			a.log.Warn("import: vault not reachable", "vault", v.ID, "err", err)
			reason := "Its folder could not be reached. Import again when the connection works."
			if loc.IsLocal() {
				reason = "Its folder is not on this computer. Add it by hand with the keys of its emergency sheet."
			}
			res.Skipped = append(res.Skipped, Skipped{v.Name, reason})
			continue
		}
		if ver.Verdict == vault.VerdictMismatch || ver.Verdict == vault.VerdictNotVault {
			res.Skipped = append(res.Skipped, Skipped{v.Name, "Its keys do not fit the folder."})
			continue
		}
		if ver.Verdict == vault.VerdictEmpty && loc.IsLocal() {
			res.Skipped = append(res.Skipped, Skipped{v.Name, "Its folder is not on this computer. Add it by hand with the keys of its emergency sheet."})
			continue
		}
		added, err := a.saveNewVault(k, s)
		if err != nil {
			res.Skipped = append(res.Skipped, Skipped{v.Name, "It is in the list already."})
			continue
		}
		if v.Custom != nil {
			custom := *v.Custom
			err := k.Update(func(d *keyring.Data) error {
				for i := range d.Vaults {
					if d.Vaults[i].ID == added.ID {
						d.Vaults[i].Custom = &custom
					}
				}
				return nil
			})
			if err != nil {
				a.log.Warn("import: own tuning not kept", "vault", added.ID, "err", err)
			}
			added.Custom = &custom
		}
		res.Vaults = append(res.Vaults, added)
	}
	a.log.Info("export file imported", "clouds", len(res.Clouds), "vaults", len(res.Vaults), "skipped", len(res.Skipped))
	return res, nil
}
