// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"net/http"
	"time"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/sheet"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// lengthsMax: films of one request, the page asks for more in parts.
const lengthsMax = 200

// apiLengths: POST /api/lengths {vault, films}: how long these films are, as
// far as it is known already: from their overview or because they were
// played (0.73, the length on the picture of a row). No film is read for it,
// and it is asked for after the list is shown, so no list waits for it.
func (s *Server) apiLengths(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Films []struct {
			Path     string    `json:"path"`
			Size     int64     `json:"size"`
			Modified time.Time `json:"modified"`
		} `json:"films"`
	}
	if err := readList(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if len(req.Films) > lengthsMax {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	who, has := whoOf(r), s.keptSheets(req.Vault)
	out := map[string]float64{}
	for _, f := range req.Films {
		if r.Context().Err() != nil {
			return // the page went on
		}
		if !who.sees(req.Vault, f.Path) {
			continue
		}
		e := drive.Entry{Path: f.Path, Size: f.Size, Modified: f.Modified, Kind: "video"}
		key := factsKey(req.Vault, f.Path, f.Size, f.Modified)
		seconds, known := s.filmLengths.get(key)
		if !known && has(e) {
			seconds = s.sheetLength(req.Vault, e)
			s.filmLengths.put(key, seconds)
		}
		if seconds > 0 {
			out[f.Path] = seconds
		}
	}
	writeJSON(w, map[string]any{"lengths": out})
}

// sheetLength is the length the overview of a film was made with; 0: not known.
func (s *Server) sheetLength(vault string, e drive.Entry) float64 {
	k, err := s.app.Keyring()
	if err != nil {
		return 0
	}
	raw, ok := s.sheetCache().Peek(k, sheetKey(vault, e))
	if !ok || len(raw) == 0 {
		return 0
	}
	have, err := sheet.Unpack(raw)
	if err != nil {
		return 0
	}
	return have.Film.Info.Duration
}
