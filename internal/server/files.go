// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// The file manager: new folder, rename, upload and the ZIP download answer
// at once; move, copy, trash and delete run as jobs (package jobs), and
// the page follows them under /api/jobs.

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"time"

	"github.com/rclone/rclone/fs"

	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/jobs"
	"github.com/burnersen/CryptCentral/internal/recycle"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// maxBatch is the most items one action takes.
const maxBatch = 10000

// fileErr explains an error of a change for the user.
func fileErr(err error) error {
	if _, ok := userr.As(err); ok {
		return err
	}
	switch {
	case errors.Is(err, drive.ErrBadName):
		return userr.Wrap(err, http.StatusBadRequest, "This name is not possible.", `Leave out / \ : * ? " < > | and spaces or a dot at the end, and keep it shorter than 150 characters.`)
	case errors.Is(err, drive.ErrExists):
		return userr.Wrap(err, http.StatusConflict, "This name is taken in this folder.", "Choose another name.")
	case errors.Is(err, drive.ErrProtected):
		return userr.Wrap(err, http.StatusForbidden, "This part of the vault can not be changed.", "The top of the vault and its check file stay as they are.")
	case errors.Is(err, drive.ErrDiskProtected):
		return userr.Wrap(err, http.StatusForbidden, "This place of the computer is not changed here.", "It is the top of a disk, belongs to the running system, or holds a vault or the files of this program.")
	case errors.Is(err, drive.ErrDiskClosed):
		return userr.Wrap(err, http.StatusForbidden, "This folder stays closed.", "CryptCentral keeps its own files here: keys, sign-ins and settings.")
	case errors.Is(err, drive.ErrLinkStays):
		return userr.Wrap(err, http.StatusBadRequest, "A link can not be moved there.", "Copy it instead: then what it leads to is copied.")
	case errors.Is(err, drive.ErrSomeStay):
		return userr.Wrap(err, http.StatusConflict, "Everything is moved but a few entries, they stayed in the old folder.", "Links can not be moved there, or something in it is open.")
	case errors.Is(err, drive.ErrIntoItself):
		return userr.Wrap(err, http.StatusBadRequest, "A folder can not go into itself.", "Choose another target folder.")
	case errors.Is(err, drive.ErrBadPath):
		return userr.Wrap(err, http.StatusBadRequest, "The request is not valid.", "Reload the page.")
	case errors.Is(err, drive.ErrNotFound), errors.Is(err, fs.ErrorObjectNotFound), errors.Is(err, fs.ErrorDirNotFound):
		return userr.Wrap(err, http.StatusNotFound, "This file or folder was not found.", "It may have been moved or deleted. Read the folder afresh.")
	case errors.Is(err, recycle.ErrNoTrash):
		return userr.Wrap(err, http.StatusConflict, "It could not go into the trash of this computer.", "Nothing was deleted. Delete it in the file manager of the computer.")
	case errors.Is(err, os.ErrPermission):
		return userr.Wrap(err, http.StatusForbidden, "The computer does not allow the change.", "Check the rights of the folder, and whether another program has the file open.")
	case errors.Is(err, context.Canceled):
		return userr.Wrap(err, http.StatusConflict, "Stopped.", "What was done until then stays done.")
	default:
		return userr.Wrap(err, http.StatusBadGateway, "The vault refused the change.", "Check the connection and try again. The log has the details.")
	}
}

// vaultLabel is the name of a vault, for the notes of the trash.
func (s *Server) vaultLabel(id string) string {
	if app.IsDisk(id) {
		return s.app.DiskName(id)
	}
	list, err := s.app.Vaults()
	if err != nil {
		return ""
	}
	for _, v := range list {
		if v.ID == id {
			return v.Name
		}
	}
	return ""
}

func checkPaths(paths []string) error {
	if len(paths) == 0 || len(paths) > maxBatch {
		return userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page.")
	}
	for _, p := range paths {
		if _, err := drive.Clean(p); err != nil {
			return userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page.")
		}
	}
	return nil
}

func (s *Server) apiMkdir(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Dir   string `json:"dir"`
		Name  string `json:"name"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := d.Mkdir(r.Context(), req.Dir, req.Name)
	if err != nil {
		s.fail(w, r, fileErr(err))
		return
	}
	writeJSON(w, map[string]string{"path": p})
}

func (s *Server) apiRename(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
		Name  string `json:"name"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := d.Rename(r.Context(), req.Path, req.Name)
	if err != nil {
		s.fail(w, r, fileErr(err))
		return
	}
	s.positionsMoved(req.Vault, req.Path, req.Vault, p)
	writeJSON(w, map[string]string{"path": p})
}

// positionsMoved lets the saved positions follow a renamed or moved file.
// The ticks of the accounts follow too.
func (s *Server) positionsMoved(fromVault, from, toVault, to string) {
	for _, lib := range s.app.Libraries() { // none while locked: they stay where they were
		if err := lib.Moved(fromVault, drive.MustClean(from), toVault, to); err != nil {
			s.log.Warn("positions could not follow a move", "err", err)
		}
	}
	s.app.TicksMoved(fromVault, drive.MustClean(from), toVault, to)
	s.placesMoved(fromVault, drive.MustClean(from), toVault, to)
}

// startJob answers with the id of a new job.
func (s *Server) startJob(w http.ResponseWriter, r *http.Request, info jobs.Job, paths []string, fn func(ctx context.Context, prog *drive.Progress) error) {
	s.startStepsJob(w, r, info, paths, func(ctx context.Context, prog *drive.Progress, _ jobs.Steps) error { return fn(ctx, prog) })
}

func (s *Server) startStepsJob(w http.ResponseWriter, r *http.Request, info jobs.Job, paths []string, fn func(ctx context.Context, prog *drive.Progress, steps jobs.Steps) error) {
	info.Count = len(paths)
	if len(paths) > 0 {
		info.Title = path.Base(paths[0])
	}
	id := s.jobs.StartSteps(jobOf(r, info), func(ctx context.Context, prog *drive.Progress, steps jobs.Steps) error {
		err := fn(ctx, prog, steps)
		if err != nil && !errors.Is(err, context.Canceled) {
			s.log.Warn("job failed", "kind", info.Kind, "err", err)
		}
		return err
	})
	writeJSON(w, map[string]string{"job": id})
}

func (s *Server) apiTransfer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault   string   `json:"vault"`
		Paths   []string `json:"paths"`
		ToVault string   `json:"toVault"`
		ToDir   string   `json:"toDir"`
		Move    bool     `json:"move"`
	}
	if err := readList(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := checkPaths(req.Paths); err != nil {
		s.fail(w, r, err)
		return
	}
	if req.ToVault == "" {
		req.ToVault = req.Vault
	}
	src, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	dst, err := s.app.Drive(req.ToVault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	dir, err := drive.Clean(req.ToDir)
	if err != nil {
		s.fail(w, r, fileErr(err))
		return
	}
	info := jobs.Job{Kind: "copy", Vault: req.Vault, Target: req.ToVault, Dir: dir, Count: len(req.Paths)}
	if len(req.Paths) > 0 {
		info.Title = path.Base(req.Paths[0])
	}
	if !req.Move {
		s.startJob(w, r, info, req.Paths, func(ctx context.Context, prog *drive.Progress) error {
			return src.Transfer(ctx, req.Paths, dst, dir, false, prog, nil)
		})
		return
	}
	info.Kind = "move"
	id := s.jobs.StartLive(jobOf(r, info), func(ctx context.Context, prog *drive.Progress, _ jobs.Steps, live jobs.Live) error {
		var stayed moveLive
		err := src.Move(ctx, req.Paths, dst, dir, prog,
			func(from, to string) { s.positionsMoved(req.Vault, from, req.ToVault, to) },
			func(p string) {
				if stayed.Count++; len(stayed.Left) < maxLeft {
					stayed.Left = append(stayed.Left, path.Base(p))
				}
			})
		if stayed.Count > 0 {
			live(stayed)
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			s.log.Warn("job failed", "kind", info.Kind, "err", err)
		}
		return err
	})
	writeJSON(w, map[string]string{"job": id})
}

// maxLeft is how many names of a moveLive the page gets.
const maxLeft = 50

// moveLive is what the job "move" tells: what stayed where it was, because
// the target has the name already.
type moveLive struct {
	Left  []string `json:"left"`  // names, maxLeft at most
	Count int      `json:"count"` // all of them
}

// pathsRequest is a vault and some of its files and folders.
type pathsRequest struct {
	Vault string   `json:"vault"`
	Paths []string `json:"paths"`
	Link  bool     `json:"link"` // apiZip: a link that leaves the page (stream.go)
	// ForGood: the page asked whether to delete for good (apiDelete).
	ForGood bool `json:"forGood"`
}

func (s *Server) readPaths(w http.ResponseWriter, r *http.Request) (*drive.Drive, pathsRequest, bool) {
	var req pathsRequest
	if err := readList(r, &req); err != nil {
		s.fail(w, r, err)
		return nil, req, false
	}
	if err := checkPaths(req.Paths); err != nil {
		s.fail(w, r, err)
		return nil, req, false
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return nil, req, false
	}
	return d, req, true
}

// apiTrash is what pages of earlier versions call to delete: since 0.27
// nothing goes into the trash any more, it deletes as apiDelete does (a
// move into the trash did not stick on some clouds, see drive.Delete).
func (s *Server) apiTrash(w http.ResponseWriter, r *http.Request) { s.apiDelete(w, r) }

func (s *Server) apiDelete(w http.ResponseWriter, r *http.Request) {
	d, req, ok := s.readPaths(w, r)
	if !ok {
		return
	}
	if d.Plain() && !req.ForGood && !d.TrashFor(req.Paths) {
		// The page promised the trash, but there is none (any more).
		s.fail(w, r, userr.New(http.StatusConflict, "This disk has no trash.", "Nothing was deleted. Reload the page and delete again: it then asks whether to delete for good."))
		return
	}
	s.startStepsJob(w, r, jobs.Job{Kind: "delete", Vault: req.Vault}, req.Paths, func(ctx context.Context, prog *drive.Progress, steps jobs.Steps) error {
		if err := s.sources.free(ctx, req.Vault, req.Paths, func() { steps("source", -1) }); err != nil {
			return err
		}
		steps("", 0)
		return d.Delete(ctx, req.Paths, prog)
	})
}

// ---------- jobs ----------

// jobView is a job with its error as message and hint for the page.
type jobView struct {
	jobs.Job
	// By names the account that started the job, for someone else who sees
	// it; "" for one's own.
	By    string `json:"by,omitempty"`
	Error *struct {
		Msg  string            `json:"msg"`
		Hint string            `json:"hint"`
		Args map[string]string `json:"args,omitempty"`
	} `json:"error,omitempty"`
}

func viewOf(j jobs.Job) jobView {
	v := jobView{Job: j}
	if j.Error != nil {
		if ue, ok := userr.As(fileErr(j.Error)); ok {
			v.Error = &struct {
				Msg  string            `json:"msg"`
				Hint string            `json:"hint"`
				Args map[string]string `json:"args,omitempty"`
			}{ue.Msg, ue.Hint, ue.Args}
		}
	}
	return v
}

// jobOf notes in info who started the job: the sender of r.
func jobOf(r *http.Request, info jobs.Job) jobs.Job {
	if w := whoOf(r); !w.owner {
		info.Owner, info.By = w.account.ID, w.account.Name
	}
	return info
}

// mayJob: whose jobs the sender sees, stops and clears (0.39, the user's
// wish). The owner: every one. An administrator: the own ones and those of
// accounts that only watch, never the owner's or another administrator's.
// Everyone else: the own ones.
func (s *Server) mayJob(w who, j jobs.Job) bool {
	switch {
	case w.owner:
		return true
	case w.account.ID == "" || j.Owner == "":
		return false
	case j.Owner == w.account.ID:
		return true
	case !w.account.Admin:
		return false
	}
	acc, ok := s.app.Account(j.Owner)
	return ok && !acc.Admin
}

func (s *Server) apiJobs(w http.ResponseWriter, r *http.Request) {
	list, me := s.jobs.List(), whoOf(r)
	out := make([]jobView, 0, len(list))
	for _, j := range list {
		if !s.mayJob(me, j) {
			continue
		}
		v := viewOf(j)
		if j.Owner != me.accountID() {
			v.By = j.By
		}
		out = append(out, v)
	}
	writeJSON(w, map[string]any{"jobs": out})
}

func (s *Server) apiCancelJob(w http.ResponseWriter, r *http.Request) {
	var req idRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	// Someone else's job is as good as not there.
	j, ok := s.jobs.Get(req.ID)
	writeJSON(w, map[string]bool{"cancelled": ok && s.mayJob(whoOf(r), j) && s.jobs.Cancel(req.ID)})
}

// apiFinishJob ends the recording of a live stream and keeps it.
func (s *Server) apiFinishJob(w http.ResponseWriter, r *http.Request) {
	var req idRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	j, ok := s.jobs.Get(req.ID)
	writeJSON(w, map[string]bool{"finishing": ok && s.mayJob(whoOf(r), j) && s.jobs.Finish(req.ID)})
}

// apiPauseJob: POST /api/jobs/pause {id, on}: a download takes a break, or
// goes on; one that waits for its next try begins at once.
func (s *Server) apiPauseJob(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
		On bool   `json:"on"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	j, ok := s.jobs.Get(req.ID)
	writeJSON(w, map[string]bool{"ok": ok && s.mayJob(whoOf(r), j) && s.jobs.Pause(req.ID, req.On)})
}

func (s *Server) apiClearJobs(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"` // only this one; "" clears all that ended
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	me := whoOf(r)
	s.jobs.Clear(func(j jobs.Job) bool { return s.mayJob(me, j) && (req.ID == "" || j.ID == req.ID) })
	writeJSON(w, map[string]bool{"ok": true})
}

// ---------- upload and download ----------

// apiUpload takes one file: PUT /api/upload?vault=&path=&modified=&mode=
// with the file as the body. The page sends files one after the other and
// shows the progress itself.
func (s *Server) apiUpload(w http.ResponseWriter, r *http.Request) {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/octet-stream" {
		http.Error(w, "Send the file as application/octet-stream.", http.StatusUnsupportedMediaType)
		return
	}
	q := r.URL.Query()
	mode := drive.UploadMode(q.Get("mode"))
	if mode != drive.UploadRefuse && mode != drive.UploadReplace && mode != drive.UploadKeep {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	modified := time.Now()
	if ms, err := strconv.ParseInt(q.Get("modified"), 10, 64); err == nil && ms > 0 {
		modified = time.UnixMilli(ms)
	}
	d, err := s.app.Drive(q.Get("vault"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// A big file takes long: no deadline for reading it.
	_ = http.NewResponseController(w).SetReadDeadline(time.Time{}) // ignore: the server sets none anyway
	p, err := d.Upload(r.Context(), q.Get("path"), r.Body, r.ContentLength, modified, mode)
	if err != nil {
		s.fail(w, r, fileErr(err))
		return
	}
	writeJSON(w, map[string]string{"path": p})
}

// apiZip gives the address of a ZIP file of folders and files. The
// address is a stream address, so the browser downloads it by itself;
// with "link" a short one that leaves the page (stream.go).
func (s *Server) apiZip(w http.ResponseWriter, r *http.Request) {
	_, req, ok := s.readPaths(w, r)
	if !ok {
		return
	}
	name := "CryptCentral"
	if len(req.Paths) == 1 && req.Paths[0] != "" {
		name = path.Base(req.Paths[0])
	} else if v := s.vaultLabel(req.Vault); v != "" {
		name = v
	}
	url, err := s.streams.zipURL(req.Vault, req.Paths, name+".zip", req.Link)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if req.Link {
		writeJSON(w, s.linkAnswer(r, url))
		return
	}
	writeJSON(w, map[string]any{"url": url})
}

// countTime is how long the window "Info" may count a folder.
const countTime = 20 * time.Second

// apiInfo counts what one folder holds (files, folders, bytes).
func (s *Server) apiInfo(w http.ResponseWriter, r *http.Request) {
	d, req, ok := s.readPaths(w, r)
	if !ok {
		return
	}
	if len(req.Paths) != 1 {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), countTime)
	defer cancel()
	if sizes, more := d.DiskSizes(ctx, req.Paths); !more && len(sizes) == 1 { // what its row says
		writeJSON(w, sizes[req.Paths[0]])
		return
	}
	c, err := d.FolderSize(ctx, req.Paths[0])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, c)
}

// apiSizes gives the sizes of the folders of a list in one answer: kept
// ones at once (drive.FolderSize), the others counted one after the other
// until the time is up; those left out come with the next look.
func (s *Server) apiSizes(w http.ResponseWriter, r *http.Request) {
	d, req, ok := s.readPaths(w, r)
	if !ok {
		return
	}
	if app.IsDisk(req.Vault) { // never counted through for this, a disk has a million files
		sizes, more := d.DiskSizes(r.Context(), req.Paths)
		if d.DiskIndex() == nil { // just started, or switched off
			more = s.diskSearch().On && !s.app.DiskSearchState().Ready
		}
		writeJSON(w, map[string]any{"sizes": sizes, "more": more})
		return
	}
	// Counted to the end also when the page went on (0.67, app.js leaving):
	// the count is kept, so the next look at this folder has it at once.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), countTime)
	defer cancel()
	out := map[string]drive.Count{}
	for _, p := range req.Paths {
		if ctx.Err() != nil {
			break
		}
		c, err := d.FolderSize(ctx, p)
		if err == nil && !c.Partial {
			out[p] = c
		}
	}
	writeJSON(w, map[string]any{"sizes": out})
}
