// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"math"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/webdav"

	"github.com/burnersen/CryptCentral/internal/access"
	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/drive"
)

// WebDAV for video players (Infuse, Kodi, VLC) and file apps, at /dav/ of
// the access from other devices, as the LAN access of CryptBridge. Every
// vault the account may reach is a folder; inside, the account sees what
// is ticked for it. Accounts that watch only may read; administrators also
// make folders, upload, move, copy and delete (into the trash of the
// vault). Players sign in with HTTP Basic on every request: a checked
// password is kept for some minutes as a salted hash in memory, so the
// slow Argon2id runs once, not for every piece of a film. Players have
// streaming passwords of their own (access/player.go), only for reading; an
// account with a second step gets in here with these alone.

const (
	davPrefix   = "/dav"
	davAuthKeep = 10 * time.Minute
	// davProved: a player that had the right password keeps a line of its own
	// for so long (access/gate.go).
	davProved = 30 * 24 * time.Hour
	davWrongs = 1000 // refused pairs kept
	davRealm  = `Basic realm="CryptCentral", charset="UTF-8"`
)

type davAuth struct {
	mu    sync.Mutex
	salt  []byte
	byKey map[string]davAuthEntry
	wrong map[string]davWrong      // a player with an old password asks again and again
	busy  map[string]chan struct{} // being checked now
	now   func() time.Time
}

type davWrong struct {
	state string // app.PlayerState when it was wrong
	until time.Time
}

type davAuthEntry struct {
	account string
	hash    string // of the account's password when it was checked
	player  string // the streaming password it was, "" for the account's own
	refused bool   // right, but not good here any more (app.PlayerNeedsOwn)
	until   time.Time
}

func newDavAuth() *davAuth {
	salt := make([]byte, 32)
	_, _ = rand.Read(salt) // never fails (Go 1.24 and newer)
	return &davAuth{salt: salt, byKey: map[string]davAuthEntry{}, wrong: map[string]davWrong{}, busy: map[string]chan struct{}{}, now: time.Now}
}

func (a *davAuth) key(name, password string) string {
	h := sha256.New()
	h.Write(a.salt)
	h.Write([]byte(strings.ToLower(strings.TrimSpace(name))))
	h.Write([]byte{0})
	h.Write([]byte(password))
	return hex.EncodeToString(h.Sum(nil))
}

// known answers a pair checked a moment ago for the account as it is now;
// player is the id of a streaming password.
func (a *davAuth) known(key string, lookup func(id string) (access.Account, bool)) (acc access.Account, player string, v app.PlayerVerdict) {
	a.mu.Lock()
	e, ok := a.byKey[key]
	a.mu.Unlock()
	if !ok || a.now().After(e.until) {
		return access.Account{}, "", app.PlayerWrong
	}
	acc, found := lookup(e.account)
	switch {
	case !found:
	case e.player != "":
		p, _ := acc.PlayerByID(e.player)
		if p.ID != "" && p.Works(a.now()) {
			return acc, e.player, app.PlayerOK
		}
		return acc, e.player, app.PlayerNeedsOwn
	case acc.Hash != e.hash || e.refused != acc.NeedsStep():
		// Looked at anew: another password, a second step on or off.
	case e.refused:
		return acc, "", app.PlayerNeedsOwn
	default:
		return acc, "", app.PlayerOK
	}
	a.mu.Lock()
	delete(a.byKey, key)
	a.mu.Unlock()
	return access.Account{}, "", app.PlayerWrong
}

func (a *davAuth) remember(key string, acc access.Account, player string, refused bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	for k, e := range a.byKey { // small: one entry per device and account
		if now.After(e.until.Add(davProved)) {
			delete(a.byKey, k)
		}
	}
	a.byKey[key] = davAuthEntry{account: acc.ID, hash: acc.Hash, player: player, refused: refused, until: now.Add(davAuthKeep)}
}

// proved: the pair was right before, for the account as it is now.
func (a *davAuth) proved(key string, lookup func(id string) (access.Account, bool)) bool {
	a.mu.Lock()
	e, ok := a.byKey[key]
	a.mu.Unlock()
	if !ok {
		return false
	}
	acc, found := lookup(e.account)
	return found && acc.Hash == e.hash
}

// refused: the pair was wrong a moment ago, and nothing changed since.
func (a *davAuth) refused(key, state string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	w, ok := a.wrong[key]
	if !ok || w.state != state || a.now().After(w.until) {
		return false
	}
	w.until = a.now().Add(davAuthKeep)
	a.wrong[key] = w
	return true
}

func (a *davAuth) refuse(key, state string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if len(a.wrong) >= davWrongs {
		for k, w := range a.wrong {
			if now.After(w.until) {
				delete(a.wrong, k)
			}
		}
	}
	if len(a.wrong) >= davWrongs { // somebody guesses: never grows without end
		a.wrong = map[string]davWrong{}
	}
	a.wrong[key] = davWrong{state: state, until: now.Add(davAuthKeep)}
}

// turn lets the requests with the same password be checked one after the
// other: a player begins with several at once, and only the first needs the
// slow check. ok is false when the request is over.
func (a *davAuth) turn(ctx context.Context, key string) (done func(), ok bool) {
	for {
		a.mu.Lock()
		other := a.busy[key]
		if other == nil {
			mine := make(chan struct{})
			a.busy[key] = mine
			a.mu.Unlock()
			return func() {
				a.mu.Lock()
				delete(a.busy, key)
				a.mu.Unlock()
				close(mine)
			}, true
		}
		a.mu.Unlock()
		select {
		case <-other:
		case <-ctx.Done():
			return nil, false
		}
	}
}

// serveDAV answers everything under /dav/.
func (rm *remote) serveDAV(w http.ResponseWriter, r *http.Request) {
	// Basic credentials stay in a browser that typed them once: another web
	// page must not use them.
	if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" ||
		(r.Header.Get("Origin") != "" && !rm.sameOrigin(r)) {
		http.Error(w, "Forbidden: not sent by this page.", http.StatusForbidden)
		return
	}
	if !rm.s.app.Unlocked() {
		http.Error(w, "The program is locked on its computer. Ask its owner to unlock it.", http.StatusServiceUnavailable)
		return
	}
	sender, ok := rm.davAccount(w, r)
	if !ok {
		return
	}
	fsys := &davFS{s: rm.s, who: sender}
	switch r.Method {
	case http.MethodOptions, http.MethodGet, http.MethodHead, "PROPFIND":
		// read: for everyone
	default:
		if sender.reading {
			http.Error(w, "A streaming password is only for reading.", http.StatusForbidden)
			return
		}
		if !sender.account.Admin {
			http.Error(w, "Only administrators may change files.", http.StatusForbidden)
			return
		}
	}
	switch r.Method {
	case http.MethodPut:
		fsys.put(w, r)
	case http.MethodDelete:
		fsys.remove(w, r)
	case "MKCOL":
		fsys.mkcol(w, r)
	case "MOVE", "COPY":
		fsys.moveOrCopy(w, r)
	default:
		var tw *timedWriter
		if kind := drive.KindOf(path.Base(r.URL.Path)); r.Method == http.MethodGet && (kind == "video" || kind == "audio") {
			defer rm.s.yield.Begin()() // Infuse plays: a conversion gives way (shrink.go)
			fsys.piece = &davPiece{}
			tw = &timedWriter{ResponseWriter: w}
			w = tw
			// Known, or every piece would first read the head of the film.
			w.Header().Set("Content-Type", drive.MimeOf(path.Base(r.URL.Path)))
		}
		h := &webdav.Handler{Prefix: davPrefix, FileSystem: fsys, LockSystem: rm.locks, Logger: func(r *http.Request, err error) {
			if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, os.ErrPermission) {
				rm.s.log.Debug("webdav", "method", r.Method, "err", err)
			}
		}}
		began := time.Now()
		h.ServeHTTP(w, r)
		if p := fsys.piece; p != nil && p.tf != nil {
			rm.s.logPiece(r, p.tf, tw, began)
		}
		if p := fsys.piece; p != nil && p.turn > 0 {
			rm.s.prefetch.after(p.t.d, p.turn, p.t.vault.id, p.t.p, p.tf.pos, p.info.Size(), p.info.ModTime())
		}
	}
}

// davAccount checks the Basic sign-in of the request; without one it asks
// for it. With a streaming password (0.55) the sender only reads.
func (rm *remote) davAccount(w http.ResponseWriter, r *http.Request) (who, bool) {
	refuse := func(text string) (who, bool) {
		w.Header().Set("WWW-Authenticate", davRealm)
		http.Error(w, text, http.StatusUnauthorized)
		return who{}, false
	}
	name, password, ok := r.BasicAuth()
	if !ok {
		return refuse("Please sign in.")
	}
	key := rm.davAuth.key(name, password)
	acc, player, verdict := rm.davAuth.known(key, rm.s.app.Account)
	if verdict == app.PlayerWrong {
		done, ok := rm.davAuth.turn(r.Context(), key)
		if !ok {
			return who{}, false // nobody waits for the answer any more
		}
		defer done()
		acc, player, verdict = rm.davAuth.known(key, rm.s.app.Account)
	}
	if verdict == app.PlayerWrong {
		state := rm.s.app.PlayerState(name)
		if rm.davAuth.refused(key, state) {
			return refuse("Wrong name or password.")
		}
		if acc, player, verdict = rm.s.app.StreamingPassword(name, password); verdict == app.PlayerWrong {
			line := access.LineOf(rm.client(r))
			if rm.davAuth.proved(key, rm.s.app.Account) {
				line = access.SessionLine(key)
			}
			pass, wait := rm.s.davGate.Enter(line, accountTries(name))
			if wait == 0 && pass.Check(r.Context(), func() { acc, player, verdict = rm.s.app.SignInPlayer(name, password) }) != nil {
				wait = busyWait
			}
			if wait > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
				http.Error(w, "Too many wrong tries. Wait a moment.", http.StatusTooManyRequests)
				return who{}, false
			}
			if verdict == app.PlayerWrong {
				pass.Wrong()
				id, _ := rm.s.app.AccountID(name) // "": no such account
				rm.s.tally.Wrong(line, id)
				rm.davAuth.refuse(key, state)
				rm.s.log.Warn("WebDAV: wrong name or password", "client", rm.client(r))
				return refuse("Wrong name or password.")
			}
			pass.Right()
			rm.s.tally.Right(line, acc.ID, false)
		}
		if verdict == app.PlayerNeedsOwn { // a player still set up as before asks again and again
			rm.s.log.Info("WebDAV: a player needs a streaming password", "account", acc.ID, "client", rm.client(r))
		}
		rm.davAuth.remember(key, acc, player, verdict == app.PlayerNeedsOwn)
	}
	if verdict == app.PlayerNeedsOwn {
		return refuse("Video players need a streaming password for this account. Make one on the page: Menu > Sign-in and security.")
	}
	return who{account: acc, reading: player != ""}, true
}

// ---------- the tree: vaults as folders ----------

// davFS is what one request may see; webdav.Handler reads through it.
// Changes go through the handlers below, not through it.
type davFS struct {
	s   *Server
	who who
	// piece is set for the GET of a film or a song: the file it opens is
	// followed, so the read ahead goes on where the player stopped
	// (prefetch.go, 0.38.4: Infuse asks in pieces, as Safari does).
	piece *davPiece
}

// davPiece is the one file a GET of a film opened.
type davPiece struct {
	t    davTarget
	info os.FileInfo
	tf   *trackedFile
	turn int64 // of prefetcher.begin
}

// davVault is a vault as a folder: its name, made unique.
type davVault struct {
	id, name string
}

// vaults lists the vaults the account reaches, by folder name.
func (f *davFS) vaults() []davVault {
	list, err := f.s.app.Vaults()
	if err != nil {
		return nil
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	used := map[string]bool{}
	var out []davVault
	for _, v := range list {
		name := strings.Map(func(r rune) rune {
			if r == '/' || r == '\\' || r < ' ' {
				return '_'
			}
			return r
		}, v.Name)
		if name == "" || name == "." || name == ".." {
			name = v.ID
		}
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = v.Name + " (" + strconv.Itoa(n) + ")"
		}
		used[strings.ToLower(name)] = true
		if f.who.reaches(v.ID, "") {
			out = append(out, davVault{id: v.ID, name: name})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].name) < strings.ToLower(out[j].name) })
	return out
}

// davTarget is a resolved name: the root (vault ""), a vault (p "") or a
// file or folder in it.
type davTarget struct {
	vault davVault
	d     *drive.Drive
	p     string
}

// resolve finds the vault and the path of a name such as /Films/Kids/a.mkv.
func (f *davFS) resolve(name string) (davTarget, error) {
	name = strings.Trim(path.Clean("/"+name), "/")
	if name == "" {
		return davTarget{}, nil
	}
	first, rest, _ := strings.Cut(name, "/")
	for _, v := range f.vaults() {
		if v.name != first {
			continue
		}
		p, err := drive.Clean(rest)
		if err != nil {
			return davTarget{}, os.ErrNotExist
		}
		d, err := f.s.app.Drive(v.id)
		if err != nil {
			return davTarget{}, err
		}
		if d.Internal(p) {
			return davTarget{}, os.ErrNotExist
		}
		return davTarget{vault: v, d: d, p: p}, nil
	}
	return davTarget{}, os.ErrNotExist
}

func (t davTarget) root() bool { return t.vault.id == "" }

// stat returns the entry of a target the account may see.
func (f *davFS) stat(t davTarget) (os.FileInfo, error) {
	switch {
	case t.root():
		return davInfo{name: "/", dir: true}, nil
	case t.p == "":
		return davInfo{name: t.vault.name, dir: true}, nil
	}
	if !f.who.reaches(t.vault.id, t.p) {
		return nil, os.ErrNotExist
	}
	e, err := t.d.Stat(t.p)
	if err != nil {
		return nil, os.ErrNotExist
	}
	if !e.Dir && !f.who.sees(t.vault.id, t.p) {
		return nil, os.ErrNotExist
	}
	return infoOf(e), nil
}

func (f *davFS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	t, err := f.resolve(name)
	if err != nil {
		return nil, err
	}
	return f.stat(t)
}

func (f *davFS) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	t, err := f.resolve(name)
	if err != nil {
		return nil, err
	}
	if flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0 {
		// A LOCK on a new name (macOS Finder, Windows) makes an empty file
		// first; anything else that writes goes through PUT.
		if flag&os.O_CREATE == 0 || !f.who.account.Admin || f.who.reading || t.p == "" {
			return nil, os.ErrPermission
		}
		if _, err := f.stat(t); errors.Is(err, os.ErrNotExist) {
			if _, err := t.d.Upload(ctx, t.p, bytes.NewReader(nil), 0, time.Now(), drive.UploadRefuse); err != nil {
				return nil, davErr(err)
			}
		}
	}
	info, err := f.stat(t)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return &davDir{f: f, t: t, info: info}, nil
	}
	file, _, err := t.d.OpenFile(t.p)
	if err != nil {
		return nil, os.ErrNotExist
	}
	if p := f.piece; p != nil && p.tf == nil {
		p.t, p.info = t, info
		p.tf = &trackedFile{File: file, begin: func(pos int64) { p.turn = f.s.prefetch.begin(t.vault.id, t.p, pos) }}
		return &davFile{File: p.tf, info: info}, nil
	}
	return &davFile{File: file, info: info}, nil
}

// Changes come through the handlers of PUT, DELETE, MKCOL, MOVE and COPY.
func (f *davFS) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	return os.ErrPermission
}
func (f *davFS) RemoveAll(ctx context.Context, name string) error { return os.ErrPermission }
func (f *davFS) Rename(ctx context.Context, oldName, newName string) error {
	return os.ErrPermission
}

// davInfo is a file or folder for WebDAV.
type davInfo struct {
	name string
	size int64
	mod  time.Time
	dir  bool
}

func infoOf(e drive.Entry) davInfo {
	return davInfo{name: e.Name, size: e.Size, mod: e.Modified, dir: e.Dir}
}

func (i davInfo) Name() string       { return i.name }
func (i davInfo) Size() int64        { return i.size }
func (i davInfo) ModTime() time.Time { return i.mod }
func (i davInfo) IsDir() bool        { return i.dir }
func (i davInfo) Sys() any           { return nil }
func (i davInfo) Mode() fs.FileMode {
	if i.dir {
		return fs.ModeDir | 0o555
	}
	return 0o444
}

// ContentType by the name only: reading the start of every file of a
// folder listing would fetch them all from the cloud.
func (i davInfo) ContentType(ctx context.Context) (string, error) {
	if t := mime.TypeByExtension(path.Ext(i.name)); t != "" {
		return t, nil
	}
	return "application/octet-stream", nil
}

// davFile is a file opened for reading.
type davFile struct {
	drive.File
	info os.FileInfo
}

func (f *davFile) Readdir(int) ([]fs.FileInfo, error) { return nil, os.ErrInvalid }
func (f *davFile) Stat() (fs.FileInfo, error)         { return f.info, nil }
func (f *davFile) Write([]byte) (int, error)          { return 0, os.ErrPermission }

// davDir is the root, a vault or a folder: only its entries can be read.
type davDir struct {
	f    *davFS
	t    davTarget
	info os.FileInfo
	list []fs.FileInfo
	read bool
	pos  int
}

func (d *davDir) Close() error                   { return nil }
func (d *davDir) Read([]byte) (int, error)       { return 0, os.ErrInvalid }
func (d *davDir) Seek(int64, int) (int64, error) { return 0, os.ErrInvalid }
func (d *davDir) Write([]byte) (int, error)      { return 0, os.ErrPermission }
func (d *davDir) Stat() (fs.FileInfo, error)     { return d.info, nil }
func (d *davDir) entries() ([]fs.FileInfo, error) {
	if d.read {
		return d.list, nil
	}
	d.read = true
	if d.t.root() {
		for _, v := range d.f.vaults() {
			d.list = append(d.list, davInfo{name: v.name, dir: true})
		}
		return d.list, nil
	}
	list, err := d.t.d.List(d.t.p)
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		if (e.Dir && d.f.who.reaches(d.t.vault.id, e.Path)) || (!e.Dir && d.f.who.sees(d.t.vault.id, e.Path)) {
			d.list = append(d.list, infoOf(e))
		}
	}
	return d.list, nil
}

func (d *davDir) Readdir(count int) ([]fs.FileInfo, error) {
	list, err := d.entries()
	if err != nil {
		return nil, err
	}
	rest := list[d.pos:]
	if count <= 0 {
		d.pos = len(list)
		return rest, nil
	}
	if len(rest) == 0 {
		return nil, io.EOF
	}
	n := min(count, len(rest))
	d.pos += n
	return rest[:n], nil
}

// ---------- changes, for administrators ----------

// target resolves the path of a request, for a change: never the root or a
// vault itself.
func (f *davFS) target(w http.ResponseWriter, r *http.Request, raw string) (davTarget, bool) {
	name, ok := strings.CutPrefix(raw, davPrefix+"/")
	if !ok {
		http.Error(w, "Not found.", http.StatusNotFound)
		return davTarget{}, false
	}
	t, err := f.resolve(name)
	if err != nil {
		davFail(w, err)
		return davTarget{}, false
	}
	if t.p == "" {
		http.Error(w, "The vault folders themselves cannot be changed.", http.StatusForbidden)
		return davTarget{}, false
	}
	return t, true
}

func (f *davFS) put(w http.ResponseWriter, r *http.Request) {
	t, ok := f.target(w, r, r.URL.Path)
	if !ok {
		return
	}
	if parent := parentDir(t.p); parent != "" {
		if e, err := t.d.Stat(parent); err != nil || !e.Dir {
			http.Error(w, "The folder does not exist.", http.StatusConflict)
			return
		}
	}
	existed := false
	if e, err := t.d.Stat(t.p); err == nil {
		if e.Dir {
			http.Error(w, "A folder has this name.", http.StatusMethodNotAllowed)
			return
		}
		existed = true
	}
	size := r.ContentLength // -1 when sent in chunks
	if _, err := t.d.Upload(r.Context(), t.p, r.Body, size, time.Now(), drive.UploadReplace); err != nil {
		davFail(w, err)
		return
	}
	if existed {
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
}

func (f *davFS) remove(w http.ResponseWriter, r *http.Request) {
	t, ok := f.target(w, r, r.URL.Path)
	if !ok {
		return
	}
	if _, err := t.d.Stat(t.p); err != nil {
		davFail(w, os.ErrNotExist)
		return
	}
	if len(f.s.sources.needed(t.vault.id, []string{t.p})) > 0 {
		http.Error(w, "A running task still needs this file.", http.StatusLocked)
		return
	}
	// As from the page: for good, in a folder without encryption into the
	// trash of the computer.
	if err := t.d.Delete(r.Context(), []string{t.p}, nil); err != nil {
		davFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *davFS) mkcol(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > 0 {
		http.Error(w, "MKCOL takes no body.", http.StatusUnsupportedMediaType)
		return
	}
	t, ok := f.target(w, r, r.URL.Path)
	if !ok {
		return
	}
	if _, err := t.d.Stat(t.p); err == nil {
		http.Error(w, "It exists already.", http.StatusMethodNotAllowed)
		return
	}
	parent := parentDir(t.p)
	if parent != "" {
		if e, err := t.d.Stat(parent); err != nil || !e.Dir {
			http.Error(w, "The folder above does not exist.", http.StatusConflict)
			return
		}
	}
	if _, err := t.d.Mkdir(r.Context(), parent, path.Base(t.p)); err != nil {
		davFail(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// moveOrCopy: MOVE and COPY, also between vaults. A target that exists is
// moved into the trash first (with Overwrite: F it is refused).
func (f *davFS) moveOrCopy(w http.ResponseWriter, r *http.Request) {
	moving := r.Method == "MOVE"
	src, ok := f.target(w, r, r.URL.Path)
	if !ok {
		return
	}
	u, err := url.Parse(r.Header.Get("Destination"))
	if err != nil || (u.Host != "" && !strings.EqualFold(u.Host, r.Host)) {
		http.Error(w, "The destination is not valid.", http.StatusBadGateway)
		return
	}
	dst, ok := f.target(w, r, u.Path)
	if !ok {
		return
	}
	if _, err := src.d.Stat(src.p); err != nil {
		davFail(w, os.ErrNotExist)
		return
	}
	if src.vault.id == dst.vault.id && (dst.p == src.p || strings.HasPrefix(dst.p, src.p+"/")) {
		http.Error(w, "A folder cannot go into itself.", http.StatusForbidden)
		return
	}
	dir, name := parentDir(dst.p), path.Base(dst.p)
	if dir != "" {
		if e, err := dst.d.Stat(dir); err != nil || !e.Dir {
			http.Error(w, "The folder of the destination does not exist.", http.StatusConflict)
			return
		}
	}
	existed := false
	if _, err := dst.d.Stat(dst.p); err == nil {
		if r.Header.Get("Overwrite") == "F" {
			http.Error(w, "The destination exists.", http.StatusPreconditionFailed)
			return
		}
		if len(f.s.sources.needed(dst.vault.id, []string{dst.p})) > 0 {
			http.Error(w, "A running task still needs this file.", http.StatusLocked)
			return
		}
		if err := dst.d.Delete(r.Context(), []string{dst.p}, nil); err != nil {
			davFail(w, err)
			return
		}
		existed = true
	}
	if moving && src.vault.id == dst.vault.id && parentDir(src.p) == dir {
		if _, err := src.d.Rename(r.Context(), src.p, name); err != nil {
			davFail(w, err)
			return
		}
		f.s.positionsMoved(src.vault.id, src.p, dst.vault.id, dst.p)
	} else {
		arrived := ""
		err := src.d.Transfer(r.Context(), []string{src.p}, dst.d, dir, moving, nil, func(from, to string) {
			if from == src.p {
				arrived = to
			}
		})
		if err == nil && arrived != "" && path.Base(arrived) != name {
			_, err = dst.d.Rename(r.Context(), arrived, name)
		}
		if err != nil {
			davFail(w, err)
			return
		}
		if moving {
			f.s.positionsMoved(src.vault.id, src.p, dst.vault.id, dst.p)
		}
	}
	if existed {
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
}

func parentDir(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i]
	}
	return ""
}

// davErr turns a vault's error into what webdav.Handler understands.
func davErr(err error) error {
	switch {
	case errors.Is(err, drive.ErrProtected), errors.Is(err, drive.ErrBadName), errors.Is(err, drive.ErrBadPath):
		return os.ErrPermission
	case errors.Is(err, drive.ErrExists):
		return os.ErrExist
	}
	return err
}

func davFail(w http.ResponseWriter, err error) {
	switch err = davErr(err); {
	case errors.Is(err, os.ErrNotExist):
		http.Error(w, "Not found.", http.StatusNotFound)
	case errors.Is(err, os.ErrPermission):
		http.Error(w, "Not allowed here.", http.StatusForbidden)
	case errors.Is(err, os.ErrExist):
		http.Error(w, "The name is taken.", http.StatusPreconditionFailed)
	default:
		http.Error(w, "The vault could not do it: "+err.Error(), http.StatusBadGateway)
	}
}
