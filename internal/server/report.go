// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"net/http"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/report"
)

// apiReport: GET /api/report, the problem report as a download (owner
// only: the end of the log is in it, though without names).
func (s *Server) apiReport(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	w.Header().Set("Content-Disposition", `attachment; filename="`+report.FileName(now)+`"`)
	s.writeReport(w, now)
}

// ctlReport: the report for the command "cryptbridge-v2 report".
func (s *Server) ctlReport(w http.ResponseWriter, r *http.Request) {
	s.writeReport(w, time.Now())
}

func (s *Server) writeReport(w http.ResponseWriter, now time.Time) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	info := report.Info{Version: s.opt.Version, Service: s.opt.Service, Started: time.Unix(0, started), LogFile: s.opt.LogFile, Dump: true}
	if err := report.Write(w, info, now); err != nil {
		s.log.Warn("problem report", "err", err)
	}
}
