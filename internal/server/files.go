// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

// The file manager: new folder, rename, upload and the ZIP download answer
// at once; move, copy, trash and delete run as jobs (package jobs), and
// the page follows them under /api/jobs.

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"path"
	"strconv"
	"time"

	"github.com/rclone/rclone/fs"

	"github.com/burnersen/cryptbridge-v2/internal/drive"
	"github.com/burnersen/cryptbridge-v2/internal/jobs"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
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
		return userr.Wrap(err, http.StatusForbidden, "This part of the vault can not be changed.", "The top of the vault, its check file and its trash stay as they are.")
	case errors.Is(err, drive.ErrIntoItself):
		return userr.Wrap(err, http.StatusBadRequest, "A folder can not go into itself.", "Choose another target folder.")
	case errors.Is(err, drive.ErrBadSlot):
		return userr.Wrap(err, http.StatusNotFound, "This trash entry is gone or damaged.", "Open the trash again.")
	case errors.Is(err, drive.ErrBadPath):
		return userr.Wrap(err, http.StatusBadRequest, "The request is not valid.", "Reload the page.")
	case errors.Is(err, drive.ErrStillThere):
		return userr.Wrap(err, http.StatusBadGateway, "The cloud took the delete, but still shows the file.", "Read the folder afresh in a minute. If it is still there, try again; the log has the details.")
	case errors.Is(err, drive.ErrNotFound), errors.Is(err, fs.ErrorObjectNotFound), errors.Is(err, fs.ErrorDirNotFound):
		return userr.Wrap(err, http.StatusNotFound, "This file or folder was not found.", "It may have been moved or deleted. Read the folder afresh.")
	case errors.Is(err, context.Canceled):
		return userr.Wrap(err, http.StatusConflict, "Stopped.", "What was done until then stays done.")
	default:
		return userr.Wrap(err, http.StatusBadGateway, "The vault refused the change.", "Check the connection and try again. The log has the details.")
	}
}

// vaultLabel is the name of a vault, for the notes of the trash.
func (s *Server) vaultLabel(id string) string {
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
}

// startJob answers with the id of a new job.
func (s *Server) startJob(w http.ResponseWriter, info jobs.Job, paths []string, fn func(ctx context.Context, prog *drive.Progress) error) {
	info.Count = len(paths)
	if len(paths) > 0 {
		info.Title = path.Base(paths[0])
	}
	id := s.jobs.Start(info, func(ctx context.Context, prog *drive.Progress) error {
		err := fn(ctx, prog)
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
	if err := readJSON(r, &req); err != nil {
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
	kind := "copy"
	if req.Move {
		kind = "move"
	}
	s.startJob(w, jobs.Job{Kind: kind, Vault: req.Vault, Target: req.ToVault, Dir: dir}, req.Paths, func(ctx context.Context, prog *drive.Progress) error {
		var done func(from, to string)
		if req.Move {
			done = func(from, to string) { s.positionsMoved(req.Vault, from, req.ToVault, to) }
		}
		return src.Transfer(ctx, req.Paths, dst, dir, req.Move, prog, done)
	})
}

// pathsRequest is a vault and some of its files and folders.
type pathsRequest struct {
	Vault string   `json:"vault"`
	Paths []string `json:"paths"`
	Link  bool     `json:"link"` // apiZip: a link that leaves the page (stream.go)
}

func (s *Server) readPaths(w http.ResponseWriter, r *http.Request) (*drive.Drive, pathsRequest, bool) {
	var req pathsRequest
	if err := readJSON(r, &req); err != nil {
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
	s.startJob(w, jobs.Job{Kind: "delete", Vault: req.Vault}, req.Paths, func(ctx context.Context, prog *drive.Progress) error {
		return d.Delete(ctx, req.Paths, prog)
	})
}

// ---------- trash ----------

func (s *Server) apiTrashList(w http.ResponseWriter, r *http.Request) {
	d, err := s.app.Drive(r.URL.Query().Get("vault"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n, err := d.PurgeTrash(r.Context(), time.Now()); err != nil {
		s.log.Warn("trash: old entries could not be deleted", "err", err)
	} else if n > 0 {
		s.log.Info("trash: old entries deleted", "count", n)
	}
	list, err := d.TrashList(r.Context())
	if err != nil {
		s.fail(w, r, fileErr(err))
		return
	}
	writeJSON(w, map[string]any{"entries": list, "days": drive.TrashDays})
}

type slotsRequest struct {
	Vault string   `json:"vault"`
	Slots []string `json:"slots"`
}

func (s *Server) readSlots(w http.ResponseWriter, r *http.Request) (*drive.Drive, slotsRequest, bool) {
	var req slotsRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return nil, req, false
	}
	if len(req.Slots) == 0 || len(req.Slots) > maxBatch {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return nil, req, false
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return nil, req, false
	}
	return d, req, true
}

func (s *Server) apiRestore(w http.ResponseWriter, r *http.Request) {
	d, req, ok := s.readSlots(w, r)
	if !ok {
		return
	}
	s.startJob(w, jobs.Job{Kind: "restore", Vault: req.Vault}, nil, func(ctx context.Context, prog *drive.Progress) error {
		return d.Restore(ctx, req.Slots, prog)
	})
}

func (s *Server) apiPurge(w http.ResponseWriter, r *http.Request) {
	d, req, ok := s.readSlots(w, r)
	if !ok {
		return
	}
	s.startJob(w, jobs.Job{Kind: "purge", Vault: req.Vault}, nil, func(ctx context.Context, prog *drive.Progress) error {
		return d.DeleteFromTrash(ctx, req.Slots, prog)
	})
}

func (s *Server) apiEmptyTrash(w http.ResponseWriter, r *http.Request) {
	var req idRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	d, err := s.app.Drive(req.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.startJob(w, jobs.Job{Kind: "empty", Vault: req.ID}, nil, func(ctx context.Context, _ *drive.Progress) error {
		return d.EmptyTrash(ctx)
	})
}

// ---------- jobs ----------

// jobView is a job with its error as message and hint for the page.
type jobView struct {
	jobs.Job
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

func (s *Server) apiJobs(w http.ResponseWriter, r *http.Request) {
	list := s.jobs.List()
	out := make([]jobView, 0, len(list))
	for _, j := range list {
		out = append(out, viewOf(j))
	}
	writeJSON(w, map[string]any{"jobs": out})
}

func (s *Server) apiCancelJob(w http.ResponseWriter, r *http.Request) {
	var req idRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"cancelled": s.jobs.Cancel(req.ID)})
}

func (s *Server) apiClearJobs(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	s.jobs.Clear()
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
	name := "CryptBridge"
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
	out := map[string]any{"url": url}
	if req.Link {
		out["minutes"] = int(linkLife / time.Minute)
	}
	writeJSON(w, out)
}
