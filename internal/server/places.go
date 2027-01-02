// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Favorites and the folders used last (0.67, the user's wish): folders of
// the vaults and of this computer, everyone their own, by account as the
// look (look.go). Names of a vault do not belong on a disk in the clear, so
// the file is sealed with the keyring, not a part of settings.json.

import (
	"encoding/json"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/atomicfile"
	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/userr"
)

const (
	placesLabel   = "places"
	maxFavorites  = 60
	maxRecent     = 12
	maxPlaceName  = 60
	maxPlacesFile = 4 << 20
)

// place is a folder; Name is the one the user gave it, "": its own.
type place struct {
	Vault string `json:"vault"`
	Path  string `json:"path"`
	Name  string `json:"name,omitempty"`
}

func (p place) same(q place) bool { return p.Vault == q.Vault && p.Path == q.Path }

type personPlaces struct {
	Favorites []place `json:"favorites,omitempty"`
	Recent    []place `json:"recent,omitempty"` // the newest first
}

// places holds the lists; the disk is written outside mu, so nobody who
// reads waits for it.
type places struct {
	mu   sync.Mutex
	of   *keyring.Keyring // whose lists these are: another keyring reads anew
	all  map[string]personPlaces
	gen  int
	disk sync.Mutex
	done int // the newest gen on the disk (under disk)
}

func (s *Server) placesFile() string { return filepath.Join(s.opt.DataDir, "places") }

// readPlaces reads the lists once for each keyring (under mu).
func (s *Server) readPlaces(k *keyring.Keyring) {
	if s.places.of == k && s.places.all != nil {
		return
	}
	s.places.of, s.places.all = k, map[string]personPlaces{}
	raw, err := os.ReadFile(s.placesFile())
	if err != nil || len(raw) > maxPlacesFile {
		return // none yet
	}
	plain, err := k.Unseal(placesLabel, raw)
	if err == nil {
		err = json.Unmarshal(plain, &s.places.all)
	}
	if err != nil {
		s.log.Warn("the favorites cannot be read, starting with none", "err", err)
		s.places.all = map[string]personPlaces{}
	}
}

// changePlaces changes the lists of all with change, which gets slices it
// may keep but not write into, and says whether anything is new.
func (s *Server) changePlaces(change func(all map[string]personPlaces) bool) error {
	k, err := s.app.Keyring()
	if err != nil {
		return err
	}
	pl := &s.places
	pl.mu.Lock()
	s.readPlaces(k)
	if !change(pl.all) {
		pl.mu.Unlock()
		return nil
	}
	pl.gen++
	gen := pl.gen
	plain, err := json.Marshal(pl.all)
	pl.mu.Unlock()
	if err != nil {
		return err
	}
	sealed, err := k.Seal(placesLabel, plain)
	if err != nil {
		return err
	}
	pl.disk.Lock()
	defer pl.disk.Unlock()
	if gen < pl.done {
		return nil // a newer one is there already
	}
	if err := atomicfile.Write(s.placesFile(), sealed, 0o600); err != nil {
		return err
	}
	pl.done = gen
	return nil
}

// placeView is a place as the page shows it.
type placeView struct {
	place
	Where string `json:"where"` // the vault and the way in it, or the path on the disk
	Plain bool   `json:"plain"` // a folder on this computer, not encrypted
}

// viewPlaces leaves out what r may not see and what is not there now: a
// stick comes back with its favorites, an account gets its ticks back.
func (s *Server) viewPlaces(r *http.Request, list []place, vaults map[string]app.VaultInfo) []placeView {
	who := whoOf(r)
	out := []placeView{}
	for _, p := range list {
		if !who.reaches(p.Vault, p.Path) {
			continue
		}
		v := placeView{place: p}
		if app.IsDisk(p.Vault) {
			name := s.app.DiskName(p.Vault)
			if name == "" {
				continue
			}
			if !strings.HasSuffix(name, "/") {
				name += string(filepath.Separator)
			}
			v.Where, v.Plain = name+filepath.FromSlash(p.Path), true
		} else {
			vault, ok := vaults[p.Vault]
			if !ok {
				continue
			}
			v.Where, v.Plain = vault.Name, vault.Plain
			if p.Path != "" {
				v.Where += " › " + strings.ReplaceAll(p.Path, "/", " › ")
			}
		}
		if v.Name == "" {
			if v.Name = path.Base(p.Path); p.Path == "" {
				v.Name = strings.TrimSuffix(v.Where, `\`)
			}
		}
		out = append(out, v)
	}
	return out
}

// apiPlaces: GET /api/places, those of who asks.
func (s *Server) apiPlaces(w http.ResponseWriter, r *http.Request) {
	k, err := s.app.Keyring()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.places.mu.Lock()
	s.readPlaces(k)
	mine := s.places.all[lookKey(r)]
	s.places.mu.Unlock()
	list, err := s.app.Vaults()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	vaults := map[string]app.VaultInfo{}
	for _, v := range list {
		vaults[v.ID] = v
	}
	writeJSON(w, map[string]any{"favorites": s.viewPlaces(r, mine.Favorites, vaults), "recent": s.viewPlaces(r, mine.Recent, vaults)})
}

// apiSetPlaces: POST /api/places {do, vault, path, name, list}:
//
//	add, remove   a favorite
//	rename        gives a favorite a name of its own, "": the one of the folder
//	order         the favorites in the order of list
//	visit, leave  the folders used last: one more, or one that is gone
//	clear         ... none any more
func (s *Server) apiSetPlaces(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Do string `json:"do"`
		place
		List []place `json:"list"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	at := place{Vault: req.Vault, Name: strings.TrimSpace(req.Name)}
	clean, err := drive.Clean(req.Path)
	if err != nil {
		s.fail(w, r, fileErr(err))
		return
	}
	at.Path = clean
	if (req.Do == "add" || req.Do == "visit") && (at.Vault == "" || !whoOf(r).reaches(at.Vault, at.Path)) {
		s.fail(w, r, errNotShared())
		return
	}
	if utf8.RuneCountInString(at.Name) > maxPlaceName {
		s.fail(w, r, userr.New(http.StatusBadRequest, "This name is too long.", "Give it a short name."))
		return
	}
	full := false
	err = s.changePlaces(func(all map[string]personPlaces) bool {
		mine, key := all[lookKey(r)], lookKey(r)
		i := slices.IndexFunc(mine.Favorites, at.same)
		j := slices.IndexFunc(mine.Recent, at.same)
		switch req.Do {
		case "add":
			if i >= 0 {
				return false
			}
			if full = len(mine.Favorites) >= maxFavorites; full {
				return false
			}
			mine.Favorites = append(slices.Clone(mine.Favorites), at)
		case "remove":
			if i < 0 {
				return false
			}
			mine.Favorites = slices.Delete(slices.Clone(mine.Favorites), i, i+1)
		case "rename":
			if i < 0 || mine.Favorites[i].Name == at.Name {
				return false
			}
			mine.Favorites = slices.Clone(mine.Favorites)
			mine.Favorites[i].Name = at.Name
		case "order":
			mine.Favorites = inOrder(mine.Favorites, req.List)
		case "visit":
			if j == 0 {
				return false
			}
			list := slices.Clone(mine.Recent)
			if j > 0 {
				list = slices.Delete(list, j, j+1)
			}
			list = slices.Insert(list, 0, place{Vault: at.Vault, Path: at.Path})
			mine.Recent = list[:min(len(list), maxRecent)]
		case "leave":
			if j < 0 {
				return false
			}
			mine.Recent = slices.Delete(slices.Clone(mine.Recent), j, j+1)
		case "clear":
			mine.Recent = nil
		default:
			return false
		}
		all[key] = mine
		return true
	})
	switch {
	case err != nil:
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The favorites could not be saved.", "The log has the details."))
	case full:
		s.fail(w, r, userr.New(http.StatusBadRequest, "There are too many favorites.", "Remove one you no longer need."))
	default:
		s.apiPlaces(w, r)
	}
}

// inOrder sorts have as wanted names them; what wanted does not know (a
// stick that is not plugged in) keeps its order behind.
func inOrder(have, wanted []place) []place {
	out := slices.Clone(have)
	rank := func(p place) int {
		if i := slices.IndexFunc(wanted, p.same); i >= 0 {
			return i
		}
		return len(wanted)
	}
	slices.SortStableFunc(out, func(a, b place) int { return rank(a) - rank(b) })
	return out
}

// placesMoved lets the lists of all follow a folder that was renamed or moved.
func (s *Server) placesMoved(fromVault, from, toVault, to string) {
	follow := func(list []place) ([]place, bool) {
		var out []place
		for i, p := range list {
			if p.Vault != fromVault || (p.Path != from && !strings.HasPrefix(p.Path, from+"/")) {
				continue
			}
			if out == nil {
				out = slices.Clone(list)
			}
			out[i].Vault, out[i].Path = toVault, to+strings.TrimPrefix(p.Path, from)
		}
		return out, out != nil
	}
	err := s.changePlaces(func(all map[string]personPlaces) bool {
		changed := false
		for id, mine := range all {
			f, a := follow(mine.Favorites)
			r, b := follow(mine.Recent)
			if a {
				mine.Favorites = f
			}
			if b {
				mine.Recent = r
			}
			if a || b {
				all[id], changed = mine, true
			}
		}
		return changed
	})
	if err != nil {
		s.log.Warn("favorites could not follow a move", "err", err)
	}
}

// forgetPlaces drops the lists of an account that is gone.
func (s *Server) forgetPlaces(id string) {
	err := s.changePlaces(func(all map[string]personPlaces) bool {
		_, had := all[id]
		delete(all, id)
		return had
	})
	if err != nil {
		s.log.Warn("the favorites of a removed account stay", "err", err)
	}
}
