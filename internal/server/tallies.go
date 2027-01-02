// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/burnersen/CryptCentral/internal/access"
	"github.com/burnersen/CryptCentral/internal/atomicfile"
)

// The notice on the page when somebody tries to get in from another device
// (0.66, the user's wish). access/tally.go counts and decides; nothing is
// blocked or slowed down here (that is tries.go). The owner hears of all
// accounts and the master password, an account only of itself.

func (s *Server) openTally() *access.Tally {
	file := filepath.Join(s.opt.DataDir, "signin-tries.json")
	kept, _ := os.ReadFile(file) // ignore: none yet, then it starts anew
	return access.NewTally(time.Now, kept, func(raw []byte) {
		if err := atomicfile.Write(file, raw, 0o600); err != nil {
			s.log.Warn("the tries at the sign-in could not be kept", "err", err)
		}
	})
}

// tallyWho names an account in the tally; "" is the owner.
func tallyWho(id string) string {
	if id == "" {
		return access.TallyOwner
	}
	return id
}

// apiTries: POST /api/tries {until?}. until closes the notice made then.
func (s *Server) apiTries(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Until int64 `json:"until"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	sender := whoOf(r)
	reader := tallyWho(sender.accountID())
	if req.Until > 0 {
		s.tally.Close(reader, req.Until)
	}
	s.mu.Lock()
	rm := s.remote
	s.mu.Unlock()
	line := access.GateLine{} // this computer itself
	if rm != nil && (!sender.owner || fromFar(r)) {
		line = access.LineOf(rm.client(r))
	}
	n, show := s.tally.Notice(reader, line)
	if !show {
		writeJSON(w, map[string]any{})
		return
	}
	out := map[string]any{"notice": n}
	// The advice to switch the second step on, where it would help.
	if st, err := s.app.StepInfo(sender.accountID()); err == nil && !st.On {
		out["advise"] = !sender.owner || rm != nil && rm.opt.Owner
	}
	if sender.owner { // whose password it was
		names := []string{}
		for _, id := range n.Who {
			if acc, ok := s.app.Account(id); ok {
				names = append(names, acc.Name)
			} else if id == access.TallyOwner {
				out["master"] = true
			}
		}
		out["names"] = names
	}
	writeJSON(w, out)
}
