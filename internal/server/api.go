// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"context"
	"errors"

	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/burnersen/cryptbridge-v2/internal/app"
	"github.com/burnersen/cryptbridge-v2/internal/browsers"
	"github.com/burnersen/cryptbridge-v2/internal/drive"
	"github.com/burnersen/cryptbridge-v2/internal/jobs"
	"github.com/burnersen/cryptbridge-v2/internal/probe"
	"github.com/burnersen/cryptbridge-v2/internal/rcloneconf"
	"github.com/burnersen/cryptbridge-v2/internal/tuning"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
	"github.com/burnersen/cryptbridge-v2/internal/vault"
)

const (
	maxTextBytes  = 1 << 20 // text files are shown up to 1 MiB
	continueItems = 30
	searchTimeout = 60 * time.Second
)

// ---------- lock screen ----------

func (s *Server) apiState(w http.ResponseWriter, r *http.Request) {
	unlocked := s.app.Unlocked() && s.sessions.valid(r, false)
	writeJSON(w, map[string]any{
		"version":     s.opt.Version,
		"setup":       !s.app.HasKeyring(),
		"unlocked":    unlocked,
		"minPassword": 8,
		"autostart":   s.opt.Autostart != nil,
		"service":     s.opt.Service,
	})
}

type passwordRequest struct {
	Password string `json:"password"`
}

func (s *Server) apiSetup(w http.ResponseWriter, r *http.Request) {
	var req passwordRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.Setup(req.Password); err != nil {
		s.fail(w, r, err)
		return
	}
	s.startSession(w, r)
}

func (s *Server) apiUnlock(w http.ResponseWriter, r *http.Request) {
	var req passwordRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if d := s.brake.wait(); d > 0 {
		s.fail(w, r, userr.New(http.StatusTooManyRequests, "Too many wrong tries.", "Wait {seconds} seconds, then try again.").
			With("seconds", strconv.Itoa(int(d.Seconds())+1)))
		return
	}
	if err := s.app.Unlock(req.Password); err != nil {
		if userr.Status(err) == http.StatusUnauthorized {
			s.brake.failed()
			s.log.Warn("wrong master password")
		}
		s.fail(w, r, err)
		return
	}
	s.brake.succeeded()
	s.startSession(w, r)
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request) {
	if err := s.sessions.start(w, fromFar(r)); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "Something went wrong.", "The log file has the details."))
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiLock(w http.ResponseWriter, r *http.Request) {
	s.sessions.end(w, r)
	writeJSON(w, map[string]bool{"ok": true})
}

// apiReset moves the keyring aside, for a forgotten master password. The
// page asks twice before; the request must carry the confirmation word.
func (s *Server) apiReset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Confirm string `json:"confirm"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if req.Confirm != "RESET" {
		s.fail(w, r, userr.New(http.StatusBadRequest, "Type RESET to confirm.", ""))
		return
	}
	if err := s.app.ResetMaster(); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// ---------- vaults ----------

func (s *Server) apiVaults(w http.ResponseWriter, r *http.Request) {
	list, err := s.app.Vaults()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]any{"vaults": list})
}

// apiDisks: GET /api/disks: the drives and folders of "This computer", for
// the owner and administrators. Without files: looking is /api/list.
func (s *Server) apiDisks(w http.ResponseWriter, _ *http.Request) {
	list := s.app.Disks()
	host, err := os.Hostname()
	if err != nil {
		host = "" // only a name to show
	}
	writeJSON(w, map[string]any{"disks": list, "host": host, "server": s.opt.Service})
}

func (s *Server) apiProfiles(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"profiles": tuning.Profiles()})
}

func (s *Server) apiInspect(w http.ResponseWriter, r *http.Request) {
	var spec app.VaultSpec
	if err := readJSON(r, &spec); err != nil {
		s.fail(w, r, err)
		return
	}
	res, err := s.app.Inspect(r.Context(), spec)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, res)
}

func (s *Server) apiAddVault(w http.ResponseWriter, r *http.Request) {
	var req struct {
		app.VaultSpec
		Confirm bool `json:"confirm"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	v, err := s.app.AddVault(r.Context(), req.VaultSpec, req.Confirm)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]any{"vault": v})
}

// apiAddFolder adds an ordinary folder without encryption.
func (s *Server) apiAddFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	v, err := s.app.AddFolder(req.Name, req.Path)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]any{"vault": v})
}

func (s *Server) apiCreateVault(w http.ResponseWriter, r *http.Request) {
	var spec app.VaultSpec
	if err := readJSON(r, &spec); err != nil {
		s.fail(w, r, err)
		return
	}
	v, err := s.app.CreateVault(r.Context(), spec)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]any{"vault": v})
}

func (s *Server) apiUpdateVault(w http.ResponseWriter, r *http.Request) {
	var c app.VaultChange
	if err := readJSON(r, &c); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.UpdateVault(c); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

type idRequest struct {
	ID string `json:"id"`
}

func (s *Server) apiRemoveVault(w http.ResponseWriter, r *http.Request) {
	var req idRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.RemoveVault(req.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiSheet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       string `json:"id"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if d := s.brake.wait(); d > 0 {
		s.fail(w, r, userr.New(http.StatusTooManyRequests, "Too many wrong tries.", "Wait {seconds} seconds, then try again.").
			With("seconds", strconv.Itoa(int(d.Seconds())+1)))
		return
	}
	sheet, err := s.app.Sheet(req.ID, req.Password)
	if err != nil {
		if userr.Status(err) == http.StatusUnauthorized {
			s.brake.failed()
		}
		s.fail(w, r, err)
		return
	}
	s.brake.succeeded()
	writeJSON(w, sheet)
}

// ---------- files ----------

// vaultAndPath reads ?vault= and ?path= and opens the vault.
func (s *Server) vaultAndPath(r *http.Request) (*drive.Drive, string, string, error) {
	id := r.URL.Query().Get("vault")
	p, err := drive.Clean(r.URL.Query().Get("path"))
	if err != nil {
		return nil, "", "", userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page.")
	}
	d, err := s.app.Drive(id)
	if err != nil {
		return nil, "", "", err
	}
	return d, id, p, nil
}

func (s *Server) apiList(w http.ResponseWriter, r *http.Request) {
	d, id, p, err := s.vaultAndPath(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	who := whoOf(r)
	if !who.reaches(id, p) {
		s.fail(w, r, errNotShared())
		return
	}
	list, err := d.ListAll(p)
	if errors.Is(err, drive.ErrDiskClosed) {
		s.fail(w, r, fileErr(err))
		return
	}
	if errors.Is(err, os.ErrPermission) {
		s.fail(w, r, userr.Wrap(err, http.StatusForbidden, "The computer does not let you into this folder.", "It belongs to the system or to another user."))
		return
	}
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusNotFound, "This folder could not be read.", "It may have been moved or deleted. Go one folder up or read afresh."))
		return
	}
	if !who.owner {
		kept := list[:0]
		for _, e := range list {
			if who.reaches(id, e.Path) {
				kept = append(kept, e)
			}
		}
		list = kept
	}
	// What the system hides comes only when the page asks for it; else it
	// says how much there is.
	hidden := 0
	for _, e := range list {
		if e.Hidden {
			hidden++
		}
	}
	if r.URL.Query().Get("hidden") != "1" {
		list = slices.DeleteFunc(list, func(e drive.Entry) bool { return e.Hidden })
	}
	entries, has := s.withWatched(r, id, list), s.keptSheets(id)
	for i, e := range list {
		entries[i].Overview = has(e)
	}
	writeJSON(w, map[string]any{"entries": entries, "hidden": hidden})
}

// listEntry is an entry of a folder with how far the sender watched it.
type listEntry struct {
	drive.Entry
	Watched  *watched `json:"watched,omitempty"`
	Overview bool     `json:"overview,omitempty"` // a film that has its overview already (overview.go)
}

type watched struct {
	Position float64 `json:"position"` // seconds
	Duration float64 `json:"duration"` // seconds, 0 if unknown
	Seen     bool    `json:"seen"`
}

// withWatched marks the films and songs the sender started (0.29.14):
// the row shows how far, or that it was watched to the end.
func (s *Server) withWatched(r *http.Request, vault string, list []drive.Entry) []listEntry {
	out := make([]listEntry, len(list))
	lib, err := s.app.LibraryOf(whoOf(r).accountID())
	for i, e := range list {
		out[i].Entry = e
		if err != nil || e.Dir || (e.Kind != "video" && e.Kind != "audio") {
			continue
		}
		if it, ok := lib.Get(vault, e.Path); ok && it.Started() {
			out[i].Watched = &watched{it.Position, it.Duration, it.Seen}
		}
	}
	return out
}

// changesWait is how long /api/changes waits for a change before it
// answers anyway (well below the time a proxy cuts a quiet request).
var changesWait = 25 * time.Second

// apiChanges waits until the vault changes (0.29.12): a report of its
// cloud or a change made through this program, from any page or device.
// The page asks again at once and shows its folder anew when the number
// moved. ?since= is the number the page knows; without it the answer comes
// at once. reports tells whether the cloud reports changes made elsewhere;
// without reports the page reads its folder again now and then itself.
func (s *Server) apiChanges(w http.ResponseWriter, r *http.Request) {
	d, id, p, err := s.vaultAndPath(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !whoOf(r).reaches(id, p) {
		s.fail(w, r, errNotShared())
		return
	}
	gen := d.Changes()
	if since, err := strconv.ParseUint(r.URL.Query().Get("since"), 10, 64); err == nil {
		ctx, cancel := context.WithTimeout(r.Context(), changesWait)
		gen = d.WaitChange(ctx, since)
		cancel()
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"gen": strconv.FormatUint(gen, 10), "reports": d.Reports()})
}

func (s *Server) apiRefresh(w http.ResponseWriter, r *http.Request) {
	var req idRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if !whoOf(r).reaches(req.ID, "") {
		s.fail(w, r, errNotShared())
		return
	}
	d, err := s.app.Drive(req.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d.Refresh()
	writeJSON(w, map[string]bool{"ok": true})
}

// apiOpen gives the stream address of a file, and its position.
func (s *Server) apiOpen(w http.ResponseWriter, r *http.Request) {
	vault, p, ok := s.readFile(w, r)
	if !ok {
		return
	}
	url, err := s.streams.url(vault, p)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var position float64
	if lib, err := s.app.LibraryOf(whoOf(r).accountID()); err == nil {
		if it, ok := lib.Get(vault, p); ok && !it.Seen {
			position = it.Position
		}
	}
	writeJSON(w, map[string]any{"url": url, "position": position})
}

// apiLink gives a link of one file that leaves the page: the home screen
// app of an iPhone hands it to Safari, which asks where to save. Short,
// longer only while somebody watches it, and for this file only (stream.go).
func (s *Server) apiLink(w http.ResponseWriter, r *http.Request) {
	vault, p, ok := s.readFile(w, r)
	if !ok {
		return
	}
	url, err := s.streams.linkURL(vault, p)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := s.linkAnswer(r, url)
	out["whileUsed"] = true // streams.use
	writeJSON(w, out)
}

// readFile reads {vault, path} of a file the asker may see and that is
// there.
func (s *Server) readFile(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	var req struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return "", "", false
	}
	p, err := drive.Clean(req.Path)
	if err != nil || p == "" {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return "", "", false
	}
	if !whoOf(r).sees(req.Vault, p) {
		s.fail(w, r, errNotShared())
		return "", "", false
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return "", "", false
	}
	if _, err := d.Stat(p); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusNotFound, "This file was not found.", "It may have been moved or deleted. Read the folder afresh."))
		return "", "", false
	}
	return req.Vault, p, true
}

// apiProbe says what is inside a film: picture and sound and their
// languages, read from its header (package probe). The page asks the
// browser whether it can play them. A file whose header cannot be read
// gives an answer without tracks, not an error: it may still play.
func (s *Server) apiProbe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
		Order bool   `json:"order"` // only: did the pictures lose their order (orderLost)
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := drive.Clean(req.Path)
	if err != nil || p == "" {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	if !whoOf(r).sees(req.Vault, p) {
		s.fail(w, r, errNotShared())
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if req.Order {
		writeJSON(w, map[string]bool{"lost": s.orderLost(r.Context(), d, p)})
		return
	}
	f, fi, err := d.OpenFile(p)
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusNotFound, "This file was not found.", "It may have been moved or deleted. Read the folder afresh."))
		return
	}
	defer f.Close() // read only
	info, err := probe.File(f, fi.Size(), p)
	if err != nil {
		s.log.Info("probe: header not readable", "err", err)
	}
	s.prefetch.noteLength(req.Vault, p, fi.Size(), fi.ModTime(), info.Duration) // how far to read ahead (prefetch.go)
	writeJSON(w, info)
}

func (s *Server) apiText(w http.ResponseWriter, r *http.Request) {
	d, id, p, err := s.vaultAndPath(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !whoOf(r).sees(id, p) {
		s.fail(w, r, errNotShared())
		return
	}
	f, info, err := d.OpenFile(p)
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusNotFound, "This file was not found.", "It may have been moved or deleted. Read the folder afresh."))
		return
	}
	defer f.Close() // read only
	raw, err := io.ReadAll(io.LimitReader(f, maxTextBytes))
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusBadGateway, "The file could not be read.", "Check the connection and try again."))
		return
	}
	text := strings.ToValidUTF8(string(raw), "�")
	if !utf8.Valid(raw) {
		text = latin1(raw) // older text files from Windows
	}
	writeJSON(w, map[string]any{"text": text, "truncated": info.Size() > maxTextBytes})
}

// latin1 reads bytes as Windows-1252/ISO-8859-1, the usual encoding of old
// text files that are not UTF-8.
func latin1(b []byte) string {
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

// ---------- continue watching ----------

func (s *Server) apiPosition(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault    string  `json:"vault"`
		Path     string  `json:"path"`
		Position float64 `json:"position"`
		Duration float64 `json:"duration"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := drive.Clean(req.Path)
	if err != nil || p == "" || req.Position < 0 || req.Duration < 0 || req.Position > 1e7 || req.Duration > 1e7 {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	if !s.vaultKnown(req.Vault) {
		s.fail(w, r, userr.New(http.StatusNotFound, "This vault is not known.", "Reload the page."))
		return
	}
	if !whoOf(r).sees(req.Vault, p) {
		s.fail(w, r, errNotShared())
		return
	}
	lib, err := s.app.LibraryOf(whoOf(r).accountID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := lib.Set(req.Vault, p, req.Position, req.Duration, time.Now()); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The position could not be saved.", "The log has the details."))
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) vaultKnown(id string) bool {
	if app.IsDisk(id) {
		return s.app.DiskName(id) != ""
	}
	list, err := s.app.Vaults()
	if err != nil {
		return false
	}
	for _, v := range list {
		if v.ID == id {
			return true
		}
	}
	return false
}

func (s *Server) apiContinue(w http.ResponseWriter, r *http.Request) {
	who := whoOf(r)
	lib, err := s.app.LibraryOf(who.accountID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	type item struct {
		Vault    string  `json:"vault"`
		Path     string  `json:"path"`
		Name     string  `json:"name"`
		Kind     string  `json:"kind"`
		Position float64 `json:"position"`
		Duration float64 `json:"duration"`
	}
	out := []item{}
	for _, it := range lib.Continue(continueItems) {
		if !s.vaultKnown(it.Vault) || !who.sees(it.Vault, it.Path) {
			continue
		}
		name := it.Path[strings.LastIndex(it.Path, "/")+1:]
		out = append(out, item{it.Vault, it.Path, name, drive.KindOf(name), it.Position, it.Duration})
	}
	writeJSON(w, map[string]any{"items": out})
}

func (s *Server) apiContinueHide(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	lib, err := s.app.LibraryOf(whoOf(r).accountID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := lib.Hide(req.Vault, req.Path); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The position could not be saved.", "The log has the details."))
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// apiContinueClear empties "continue watching" of the sender; the
// positions stay (0.29.14).
func (s *Server) apiContinueClear(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	lib, err := s.app.LibraryOf(whoOf(r).accountID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := lib.HideAll(); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The position could not be saved.", "The log has the details."))
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// ---------- clouds ----------

func (s *Server) apiRemotes(w http.ResponseWriter, r *http.Request) {
	list, err := s.app.Remotes()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]any{"remotes": list})
}

func (s *Server) apiBackends(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"backends": rcloneconf.Backends()})
}

func (s *Server) apiImport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	res, err := s.app.ImportRclone(r.Context(), req.Text, false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, res)
}

func (s *Server) apiCreateRemote(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name         string            `json:"name"`
		Type         string            `json:"type"`
		Params       map[string]string `json:"params"`
		ClientID     string            `json:"clientId"`
		ClientSecret string            `json:"clientSecret"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	own := rcloneconf.App{ClientID: req.ClientID, ClientSecret: req.ClientSecret}
	asked, err := s.app.CreateRemote(r.Context(), req.Name, req.Type, req.Params, own)
	s.doneOrAsked(w, r, asked, err)
}

// doneOrAsked answers a step of making a connection: done, or a question
// of rclone for the user.
func (s *Server) doneOrAsked(w http.ResponseWriter, r *http.Request, asked *app.Asked, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if asked != nil {
		writeJSON(w, map[string]any{"ok": false, "ask": asked})
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// apiRemoteLabel gives a connection a name of the user's own.
func (s *Server) apiRemoteLabel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  string `json:"name"`
		Label string `json:"label"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.SetRemoteLabel(req.Name, req.Label); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// apiRemoteSpace tells the space of a connection's account.
func (s *Server) apiRemoteSpace(w http.ResponseWriter, r *http.Request) {
	sp, err := s.app.RemoteSpace(r.Context(), r.URL.Query().Get("name"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, sp)
}

// apiAnswer answers rclone's question while a connection is being made.
func (s *Server) apiAnswer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ticket string `json:"ticket"`
		Answer string `json:"answer"`
		Cancel bool   `json:"cancel"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if req.Cancel {
		s.app.CancelAsk(req.Ticket)
		writeJSON(w, map[string]bool{"ok": true})
		return
	}
	asked, err := s.app.Answer(r.Context(), req.Ticket, req.Answer)
	s.doneOrAsked(w, r, asked, err)
}

// apiRemoteApp saves the own app of a connection (empty codes: rclone's
// shared app again).
func (s *Server) apiRemoteApp(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name         string `json:"name"`
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.SetRemoteApp(req.Name, req.ClientID, req.ClientSecret); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// apiSignIn signs in to a connection anew. A running copy or move in one
// of its vaults would lose its connection: it has to end first.
func (s *Server) apiSignIn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		User     string `json:"user"`     // MEGA
		Password string `json:"password"` // MEGA, a secret: never logged
		Code     string `json:"code"`     // MEGA's two-factor code
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	on := map[string]bool{}
	for _, id := range s.app.VaultsOn(req.Name) {
		on[id] = true
	}
	for _, j := range s.jobs.List() {
		if j.State == jobs.Running && (on[j.Vault] || on[j.Target]) {
			s.fail(w, r, userr.New(http.StatusConflict, "A task in a vault of this connection is still running.", "Wait until it is done, or cancel it, then sign in again."))
			return
		}
	}
	if req.User != "" || req.Password != "" {
		err := s.app.SignInMega(r.Context(), req.Name, map[string]string{"user": req.User, "pass": req.Password, "2fa": req.Code})
		s.doneOrAsked(w, r, nil, err)
		return
	}
	asked, err := s.app.SignInAgain(r.Context(), req.Name)
	s.doneOrAsked(w, r, asked, err)
}

func (s *Server) apiRemoveRemote(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.RemoveRemote(req.Name); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiBrowse(w http.ResponseWriter, r *http.Request) {
	var loc vault.Location
	if err := readJSON(r, &loc); err != nil {
		s.fail(w, r, err)
		return
	}
	folders, err := s.app.Browse(r.Context(), loc)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]any{"folders": folders})
}

// ---------- settings ----------

func (s *Server) apiSettings(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	p := s.prefs
	s.mu.Unlock()
	writeJSON(w, settingsOf(p))
}

func (s *Server) apiSaveSettings(w http.ResponseWriter, r *http.Request) {
	// What the page leaves out stays as it is.
	s.mu.Lock()
	p := s.prefs
	s.mu.Unlock()
	if err := readJSON(r, &p); err != nil {
		s.fail(w, r, err)
		return
	}
	if p.LockMinutes < 0 || p.LockMinutes > maxLockMinutes {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The lock time must be between 0 and 1440 minutes.", "0 means: never lock by itself."))
		return
	}
	if p.UploadsParallel == 0 {
		p.UploadsParallel = app.DefaultUploadsParallel
	}
	if err := app.CheckUploadLimits(p.UploadsParallel, p.UploadMaxMBps); err != nil {
		s.fail(w, r, err)
		return
	}
	if !browsers.Known(p.Browser) {
		s.fail(w, r, userr.New(http.StatusBadRequest, "This browser is not installed.", "Choose another one, or the default browser."))
		return
	}
	filter, err := cleanNameFilter(p.NameFilter)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p.NameFilter = filter
	if err := s.savePrefs(p); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The settings could not be saved.", "The log has the details."))
		return
	}
	app.SetUploadLimits(p.UploadsParallel, p.UploadMaxMBps)
	writeJSON(w, map[string]bool{"ok": true})
}

// apiBrowsers is what "Open in another browser" needs: the browsers of
// this computer and the bare address (any browser, then the master
// password). The address with the key is not told any more (0.39): nobody
// needs it once there is a master password.
func (s *Server) apiBrowsers(w http.ResponseWriter, r *http.Request) {
	list := browsers.List()
	if list == nil {
		list = []browsers.Browser{}
	}
	writeJSON(w, map[string]any{
		"browsers": list,
		"address":  "http://" + ListenAddr(s.opt.Port) + "/",
	})
}

func (s *Server) apiChangeMaster(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if d := s.brake.wait(); d > 0 {
		s.fail(w, r, userr.New(http.StatusTooManyRequests, "Too many wrong tries.", "Wait {seconds} seconds, then try again.").
			With("seconds", strconv.Itoa(int(d.Seconds())+1)))
		return
	}
	if err := s.app.ChangeMaster(req.Old, req.New); err != nil {
		if userr.Status(err) == http.StatusUnauthorized {
			s.brake.failed()
		}
		s.fail(w, r, err)
		return
	}
	s.brake.succeeded()
	// Other open pages must sign in with the new password.
	s.sessions.endAll()
	if s.opt.Service {
		// The service still holds the old one for the next start.
		s.log.Warn("master password changed: the service needs the new one (cryptbridge-v2-setup master)")
	}
	s.startSession(w, r)
}

// ---------- start with the computer ----------

func (s *Server) apiAutostart(w http.ResponseWriter, r *http.Request) {
	if s.opt.Autostart == nil {
		writeJSON(w, map[string]bool{"supported": false, "enabled": false})
		return
	}
	on, err := s.opt.Autostart.Enabled()
	if err != nil {
		s.log.Warn("autostart unreadable", "err", err)
	}
	writeJSON(w, map[string]bool{"supported": true, "enabled": on})
}

func (s *Server) apiSetAutostart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if s.opt.Autostart == nil {
		s.fail(w, r, userr.New(http.StatusNotFound, "Starting with the computer is not possible here.", "Start the program yourself."))
		return
	}
	if err := s.opt.Autostart.Set(req.Enabled); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The start with the computer could not be changed.", "The log has the details."))
		return
	}
	s.log.Info("autostart changed", "enabled", req.Enabled)
	writeJSON(w, map[string]bool{"supported": true, "enabled": req.Enabled})
}
