// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rclone/rclone/lib/diskusage"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/jobs"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// Uploads in parts: the page sends a big file in pieces. They are kept in
// <data>/uploads until the last one has arrived; then the whole file goes
// into the vault as a job of its own, also when the page is closed. When a
// piece is lost on the way, the page is reloaded or the program starts
// again, the page asks how much is here and goes on from there: a file is
// known by its vault, path, size and time, so choosing the same file again
// finds its parts.
//
//	GET  /api/upload/part?vault=&path=&size=&modified=          {have, exists, saving, wait}
//	PUT  /api/upload/part?vault=&path=&size=&modified=&offset=  a piece; {have}
//	POST /api/upload/finish  {vault, path, size, modified, mode} into the vault; {job}
//	POST /api/upload/forget  {vault, path, size, modified}      drop the parts
const (
	partMax     = 64 << 20           // the biggest piece taken at once
	partsKeep   = 7 * 24 * time.Hour // parts nobody went on with are removed after this
	partsFolder = "uploads"
	partsRoom   = 1 << 30 // bytes that stay free beside a file on its way
)

// parts are the files on their way in pieces. busy keeps two requests of
// one file apart (a piece still arriving while the page already asks).
// handed holds the whole files a job puts into their vault, true while one
// waits for its turn (once it goes, the drive counts it).
// arriving holds the files whose pieces are coming, with their vault and
// the time of the last piece: the tray shows them as uploads on their way
// (App.SetArriving); a file without a piece for arrivingIdle no longer counts.
type parts struct {
	dir      string
	mu       sync.Mutex
	busy     map[string]bool
	handed   map[string]handed
	arriving map[string]arrival
	now      func() time.Time
}

type handed struct {
	vault   string
	waiting bool
}

type arrival struct {
	vault string
	last  time.Time
}

// arrivingIdle: the page sends the next piece at once, or tries again
// within half a minute; longer, and it was closed or stopped.
const arrivingIdle = 45 * time.Second

func newParts(dataDir string) *parts {
	return &parts{dir: filepath.Join(dataDir, partsFolder), busy: map[string]bool{}, handed: map[string]handed{},
		arriving: map[string]arrival{}, now: time.Now}
}

// arrive notes a piece of the file name of vault; gone ends the count
// (handed over or dropped).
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

// handOver notes a whole file a job takes over, saving that it goes into
// its vault now, saved that the job has ended.
func (ps *parts) handOver(name, vault string) {
	ps.mu.Lock()
	delete(ps.arriving, name)
	ps.handed[name] = handed{vault: vault, waiting: true}
	ps.mu.Unlock()
}

func (ps *parts) saving(name string) {
	ps.mu.Lock()
	ps.handed[name] = handed{vault: ps.handed[name].vault}
	ps.mu.Unlock()
}

func (ps *parts) saved(name string) {
	ps.mu.Lock()
	delete(ps.handed, name)
	ps.mu.Unlock()
}

// inHand reports whether a job has the file name, and how many files jobs
// have in all.
func (ps *parts) inHand(name string) (bool, int) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	_, ok := ps.handed[name]
	return ok, len(ps.handed)
}

// Arriving counts, by vault, the files whose pieces are coming now and the
// whole ones that wait for their turn.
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
	for _, h := range ps.handed {
		if h.waiting {
			out[h.vault]++
		}
	}
	return out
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
	file := k.file(s.parts)
	here := have(file)
	mine, all := s.parts.inHand(file)
	out := map[string]any{"have": here, "exists": nameTaken(d, k.Path)}
	if mine {
		out["saving"] = true // whole, on its way into the vault already
	} else if all > 0 && !s.parts.fits(k.Size-here) {
		out["wait"] = true // the files before it make room once they are in their vault
	}
	writeJSON(w, out)
}

// fits reports whether the disk has room for n more bytes of a file. Files
// come from this computer much faster than they go into a cloud: without
// it a folder of films would fill the disk.
func (ps *parts) fits(n int64) bool {
	du, err := diskusage.New(filepath.Dir(ps.dir))
	return err != nil || int64(du.Available) >= n+partsRoom // not known: a full disk is said when it comes
}

// nameTaken reports whether p, in any case, is in the vault already.
func nameTaken(d *drive.Drive, p string) bool {
	dir, name := "", p
	if i := strings.LastIndex(p, "/"); i >= 0 {
		dir, name = p[:i], p[i+1:]
	}
	list, err := d.List(dir)
	if err != nil {
		return false // a folder that is not there yet
	}
	for _, e := range list {
		if strings.EqualFold(e.Name, name) {
			return true
		}
	}
	return false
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

// apiPartFinish hands the whole file over to a job once every piece is
// here (savePart). Refused for a name that is taken (without a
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
	started := false // the job gives the lock back then
	defer func() {
		if !started {
			s.parts.unlock(name)
		}
	}()
	if have(name) != k.Size {
		s.fail(w, r, userr.New(http.StatusConflict, "The upload is not complete yet.", "Choose the same file again in the same folder: it goes on where it stopped."))
		return
	}
	// A taken name is asked about now, while the page is there to ask.
	if mode == drive.UploadRefuse && nameTaken(d, k.Path) {
		s.fail(w, r, fileErr(drive.ErrExists))
		return
	}
	dir := path.Dir(k.Path)
	if dir == "." {
		dir = ""
	}
	s.parts.handOver(name, k.Vault)
	started = true
	info := jobOf(r, jobs.Job{Kind: "upload", Vault: k.Vault, Dir: dir, Count: 1, Title: path.Base(k.Path)})
	id := s.jobs.StartSteps(info, func(ctx context.Context, _ *drive.Progress, steps jobs.Steps) error {
		defer s.parts.unlock(name)
		defer s.parts.saved(name)
		err := s.savePart(ctx, d, k, name, mode, steps)
		if err != nil && !errors.Is(err, context.Canceled) {
			s.log.Warn("job failed", "kind", "upload", "err", err)
		}
		return err
	})
	writeJSON(w, map[string]string{"job": id})
}

// savePart is the job: the whole file goes from here into the vault, also
// when the page that sent it is closed (0.39: before, it went with the
// request and stopped with it). One file at a time, the others wait. When it
// fails or the program ends, the parts stay: choosing the same file again
// goes on with them.
func (s *Server) savePart(ctx context.Context, d *drive.Drive, k partKey, name string, mode drive.UploadMode, steps jobs.Steps) error {
	drop := func() {
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Warn("upload parts not removed", "err", err) // removed at a later start
		}
	}
	steps("turn", -1)
	select {
	case s.partSlot <- struct{}{}:
		defer func() { <-s.partSlot }()
	case <-ctx.Done():
		if context.Cause(ctx) == jobs.ErrStopped {
			drop()
		}
		return ctx.Err()
	}
	if s.beforeSave != nil {
		s.beforeSave()
	}
	steps("save", 0)
	s.parts.saving(name)
	put := func(mode drive.UploadMode) error {
		f, err := os.Open(name)
		if err != nil {
			return errPartKeep(err)
		}
		defer f.Close() // read only
		_, err = d.Upload(ctx, k.Path, &counting{r: f, size: k.Size, steps: steps}, k.Size, time.UnixMilli(k.Modified), mode)
		return err
	}
	err := put(mode)
	if errors.Is(err, drive.ErrExists) && mode == drive.UploadRefuse {
		// The name was taken since the page asked, and nobody may be there
		// to answer now: both files stay.
		err = put(drive.UploadKeep)
	}
	switch {
	case err == nil:
		drop()
		return nil
	case ctx.Err() != nil:
		if context.Cause(ctx) == jobs.ErrStopped {
			drop() // stopped on purpose: the parts are of no use any more
		}
		return ctx.Err()
	}
	return userr.Wrap(err, http.StatusBadGateway, "The file did not get into the vault.", "Choose the same file again in the same folder: it goes on where it stopped.")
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
