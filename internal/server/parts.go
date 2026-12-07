// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/drive"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

// Uploads in parts: the page sends a big file in pieces. They are kept in
// <data>/uploads until the last one has arrived; then the whole file goes
// into the vault like an upload in one piece. When a piece is lost on the
// way, the page is reloaded or the program starts again, the page asks how
// much is here and goes on from there: a file is known by its vault, path,
// size and time, so choosing the same file again finds its parts.
//
//	GET  /api/upload/part?vault=&path=&size=&modified=          {have, exists, sent}
//	PUT  /api/upload/part?vault=&path=&size=&modified=&offset=  a piece; {have}
//	POST /api/upload/finish  {vault, path, size, modified, mode} into the vault
//	POST /api/upload/forget  {vault, path, size, modified}      drop the parts
const (
	partMax     = 64 << 20           // the biggest piece taken at once
	partsKeep   = 7 * 24 * time.Hour // parts nobody went on with are removed after this
	partsFolder = "uploads"
)

// parts are the files on their way in pieces. busy keeps two requests of
// one file apart (a piece still arriving while the page already asks).
// sent counts, while a file goes from here into the vault (finish), how
// much of it went: the page shows it, the cloud can take long for a film.
// arriving holds the files whose pieces are coming, with their vault and
// the time of the last piece: the tray shows them as uploads on their way
// (App.SetArriving); a file without a piece for arrivingIdle no longer counts.
type parts struct {
	dir      string
	mu       sync.Mutex
	busy     map[string]bool
	sent     map[string]*atomic.Int64
	arriving map[string]arrival
	now      func() time.Time
}

type arrival struct {
	vault string
	last  time.Time
}

// arrivingIdle: the page sends the next piece at once, or tries again
// within half a minute; longer, and it was closed or stopped.
const arrivingIdle = 45 * time.Second

func newParts(dataDir string) *parts {
	return &parts{dir: filepath.Join(dataDir, partsFolder), busy: map[string]bool{}, sent: map[string]*atomic.Int64{},
		arriving: map[string]arrival{}, now: time.Now}
}

// arrive notes a piece of the file name of vault; gone ends the count
// (finished: the drive counts it from there; or dropped).
func (ps *parts) arrive(name, vault string) {
	ps.mu.Lock()
	ps.arriving[name] = arrival{vault: vault, last: ps.now()}
	ps.mu.Unlock()
}

func (ps *parts) gone(name string) {
	ps.mu.Lock()
	delete(ps.arriving, name)
	ps.mu.Unlock()
}

// Arriving counts, by vault, the files whose pieces are coming now.
func (ps *parts) Arriving() map[string]int {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	out := map[string]int{}
	now := ps.now()
	for name, a := range ps.arriving {
		if now.Sub(a.last) > arrivingIdle {
			delete(ps.arriving, name)
			continue
		}
		out[a.vault]++
	}
	return out
}

// sending gives how much of the file name went into the vault; false when
// it is not on its way there.
func (ps *parts) sending(name string) (int64, bool) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if n, ok := ps.sent[name]; ok {
		return n.Load(), true
	}
	return 0, false
}

// countReader counts what is read through it.
type countReader struct {
	r io.Reader
	n *atomic.Int64
}

func (c countReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n.Add(int64(n))
	return n, err
}

// sweep removes parts older than partsKeep. Called at the start.
func (ps *parts) sweep(now time.Time) {
	list, err := os.ReadDir(ps.dir)
	if err != nil {
		return // no folder yet: nothing to remove
	}
	for _, e := range list {
		if info, err := e.Info(); err == nil && !e.IsDir() && now.Sub(info.ModTime()) > partsKeep {
			_ = os.Remove(filepath.Join(ps.dir, e.Name())) // ignore: tried again at the next start
		}
	}
}

// partKey is one file on its way.
type partKey struct {
	Vault    string `json:"vault"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"` // ms since 1970, as the browser gives it
}

func (k partKey) file(ps *parts) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%d", k.Vault, k.Path, k.Size, k.Modified)))
	return filepath.Join(ps.dir, hex.EncodeToString(sum[:16])+".part")
}

// lock marks a file as busy; false when another request has it.
func (ps *parts) lock(k partKey) (string, bool) {
	name := k.file(ps)
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.busy[name] {
		return name, false
	}
	ps.busy[name] = true
	return name, true
}

func (ps *parts) unlock(name string) {
	ps.mu.Lock()
	delete(ps.busy, name)
	ps.mu.Unlock()
}

// have is how much of a file is here.
func have(name string) int64 {
	if info, err := os.Stat(name); err == nil {
		return info.Size()
	}
	return 0
}

func errPartBusy() error {
	return userr.New(http.StatusConflict, "A piece of this file is still arriving.", "Wait a moment: the upload goes on by itself.")
}

func errPartBad() error {
	return userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page.")
}

// partKeyOf reads the file from the query and checks vault and path.
func (s *Server) partKeyOf(r *http.Request) (partKey, *drive.Drive, error) {
	q := r.URL.Query()
	k := partKey{Vault: q.Get("vault"), Path: q.Get("path")}
	var err1, err2 error
	k.Size, err1 = strconv.ParseInt(q.Get("size"), 10, 64)
	k.Modified, err2 = strconv.ParseInt(q.Get("modified"), 10, 64)
	if err1 != nil || err2 != nil {
		return k, nil, errPartBad()
	}
	return s.checkPartKey(k)
}

func (s *Server) checkPartKey(k partKey) (partKey, *drive.Drive, error) {
	p, err := drive.Clean(k.Path)
	if err != nil || p == "" || k.Size <= 0 || k.Modified < 0 {
		return k, nil, errPartBad()
	}
	k.Path = p
	d, err := s.app.Drive(k.Vault)
	if err != nil {
		return k, nil, err
	}
	return k, d, nil
}

// apiPartState tells how much of a file is here, and whether its name is
// taken in the vault (the page asks what to do before it sends anything).
func (s *Server) apiPartState(w http.ResponseWriter, r *http.Request) {
	k, d, err := s.partKeyOf(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	exists := false
	dir, name := "", k.Path
	if i := strings.LastIndex(k.Path, "/"); i >= 0 {
		dir, name = k.Path[:i], k.Path[i+1:]
	}
	if list, err := d.List(dir); err == nil {
		for _, e := range list {
			if strings.EqualFold(e.Name, name) {
				exists = true
				break
			}
		}
	}
	file := k.file(s.parts)
	out := map[string]any{"have": have(file), "exists": exists}
	if n, ok := s.parts.sending(file); ok {
		out["sent"] = n
	}
	writeJSON(w, out)
}

// apiPartPut takes one piece. It must start where the parts end; what
// arrives of a piece before the connection breaks is kept.
func (s *Server) apiPartPut(w http.ResponseWriter, r *http.Request) {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/octet-stream" {
		http.Error(w, "Send the piece as application/octet-stream.", http.StatusUnsupportedMediaType)
		return
	}
	k, _, err := s.partKeyOf(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 || offset >= k.Size {
		s.fail(w, r, errPartBad())
		return
	}
	name, ok := s.parts.lock(k)
	if !ok {
		s.fail(w, r, errPartBusy())
		return
	}
	defer s.parts.unlock(name)
	s.parts.arrive(name, k.Vault)
	defer s.parts.arrive(name, k.Vault) // the time counts from the end of the piece
	if have(name) != offset {
		s.fail(w, r, userr.New(http.StatusConflict, "The upload is further than the page thought.", "It goes on from where it is by itself."))
		return
	}
	if err := os.MkdirAll(s.parts.dir, 0o700); err != nil {
		s.fail(w, r, errPartKeep(err))
		return
	}
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		s.fail(w, r, errPartKeep(err))
		return
	}
	// A piece of a slow connection takes long: no deadline for reading it.
	_ = http.NewResponseController(w).SetReadDeadline(time.Time{}) // ignore: the server sets none anyway
	limit := min(int64(partMax), k.Size-offset)
	n, err := io.Copy(f, io.LimitReader(r.Body, limit+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > limit {
		// More than the file has left: cut back to where it was.
		_ = os.Truncate(name, offset) // ignore: the next request sees the size and says so
		s.fail(w, r, errPartBad())
		return
	}
	if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			s.fail(w, r, errPartKeep(err))
			return
		}
		// The connection broke: what arrived stays, the page asks and goes on.
		s.fail(w, r, userr.Wrap(err, http.StatusBadRequest, "A piece of the file did not arrive completely.", "The upload goes on where it stopped."))
		return
	}
	writeJSON(w, map[string]int64{"have": have(name)})
}

func errPartKeep(err error) error {
	return userr.Wrap(err, http.StatusInsufficientStorage, "The upload could not be kept on this computer.", "Is its disk full? Make room and choose the file again: the upload goes on where it stopped.")
}

// apiPartFinish puts the whole file into the vault once every piece is
// here, and drops the parts. Refused for a name that is taken (without a
// mode), the parts stay: the page asks and finishes again.
func (s *Server) apiPartFinish(w http.ResponseWriter, r *http.Request) {
	var req struct {
		partKey
		Mode string `json:"mode"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	mode := drive.UploadMode(req.Mode)
	if mode != drive.UploadRefuse && mode != drive.UploadReplace && mode != drive.UploadKeep {
		s.fail(w, r, errPartBad())
		return
	}
	k, d, err := s.checkPartKey(req.partKey)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	name, ok := s.parts.lock(k)
	if !ok {
		s.fail(w, r, errPartBusy())
		return
	}
	defer s.parts.unlock(name)
	if have(name) != k.Size {
		s.fail(w, r, userr.New(http.StatusConflict, "The upload is not complete yet.", "Choose the same file again in the same folder: it goes on where it stopped."))
		return
	}
	f, err := os.Open(name)
	if err != nil {
		s.fail(w, r, errPartKeep(err))
		return
	}
	s.parts.gone(name) // from here the drive counts it (Drive.Sending)
	sent := new(atomic.Int64)
	s.parts.mu.Lock()
	s.parts.sent[name] = sent
	s.parts.mu.Unlock()
	p, err := d.Upload(r.Context(), k.Path, countReader{f, sent}, k.Size, time.UnixMilli(k.Modified), mode)
	s.parts.mu.Lock()
	delete(s.parts.sent, name)
	s.parts.mu.Unlock()
	_ = f.Close() // ignore: only read
	if err != nil {
		s.fail(w, r, fileErr(err))
		return
	}
	if err := os.Remove(name); err != nil {
		s.log.Warn("upload parts not removed", "err", err) // removed at a later start
	}
	writeJSON(w, map[string]string{"path": p})
}

// apiPartForget drops the parts of a file: the upload was stopped.
func (s *Server) apiPartForget(w http.ResponseWriter, r *http.Request) {
	var req partKey
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	k, _, err := s.checkPartKey(req)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	name, ok := s.parts.lock(k)
	if !ok {
		s.fail(w, r, errPartBusy())
		return
	}
	defer s.parts.unlock(name)
	s.parts.gone(name)
	if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Warn("upload parts not removed", "err", err) // removed at a later start
	}
	writeJSON(w, map[string]bool{"ok": true})
}
