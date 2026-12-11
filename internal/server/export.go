package server

// Export and import of vaults (0.30, app/export.go). The file travels as
// text inside JSON: it is a small JSON document itself (a few KB per
// vault), so the page reads it with FileReader and makes the download
// from a Blob.

import (
	"net/http"
	"strconv"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

// exportFileName is the name the page saves the file under.
func exportFileName(now time.Time) string {
	return "CryptBridge-v2-vaults-" + now.Format("2006-01-02") + ".cb2export"
}

// apiExport: POST /api/vaults/export {ids, master, password} gives the
// sealed file. The master password goes through the brake of the
// emergency sheet: the file holds the keys of the vaults.
func (s *Server) apiExport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs      []string `json:"ids"`
		Master   string   `json:"master"`
		Password string   `json:"password"`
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
	raw, err := s.app.ExportVaults(req.IDs, req.Master, req.Password, s.opt.Version)
	if err != nil {
		if userr.Status(err) == http.StatusUnauthorized {
			s.brake.failed()
		}
		s.fail(w, r, err)
		return
	}
	s.brake.succeeded()
	writeJSON(w, map[string]string{"name": exportFileName(time.Now()), "content": string(raw)})
}

// apiImportPeek: POST /api/vaults/import/peek {file, password} says what
// an export file holds, before anything is added.
func (s *Server) apiImportPeek(w http.ResponseWriter, r *http.Request) {
	var req struct {
		File     string `json:"file"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := s.app.PeekExport([]byte(req.File), req.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, p)
}

// apiImportExport: POST /api/vaults/import {file, password, ids} adds the
// chosen vaults of an export file.
func (s *Server) apiImportExport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		File     string   `json:"file"`
		Password string   `json:"password"`
		IDs      []string `json:"ids"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	res, err := s.app.ImportExport(r.Context(), []byte(req.File), req.Password, req.IDs)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, res)
}
