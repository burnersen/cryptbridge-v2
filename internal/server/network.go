// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/burnersen/CryptCentral/internal/firewall"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// The access from other devices in the home network, switched on in the
// page (Menu > Accounts for other devices) with a port of its own, as the
// LAN access of CryptBridge. remoteAddress in the settings file wins over
// the switch (a server behind Caddy).

const (
	defaultHomePort = 47824
	firewallWait    = 3 * time.Minute // the user answers the question of Windows
)

func homePort(p prefs) int {
	if p.HomePort == 0 {
		return defaultHomePort
	}
	return p.HomePort
}

// StartRemote opens the access from other devices as set in the settings
// file or on the page, and returns its address ("" when off).
func (s *Server) StartRemote() (string, error) {
	s.mu.Lock()
	p := s.prefs
	s.mu.Unlock()
	addr := s.remoteAddress(p)
	if addr == "" || s.opt.SetRemote == nil || p.RemotePaused {
		return "", nil
	}
	if err := s.opt.SetRemote(addr); err != nil {
		return addr, err
	}
	s.mu.Lock()
	s.liveRemote = addr
	s.mu.Unlock()
	return addr, nil
}

// remoteAddress is where the access from other devices listens when it is
// on: the address of the settings file, else the port of the switch on the
// page; "" when neither.
func (s *Server) remoteAddress(p prefs) string {
	if s.opt.RemoteAddress != "" {
		return s.opt.RemoteAddress
	}
	if p.HomeNetwork {
		return ":" + strconv.Itoa(homePort(p))
	}
	return ""
}

// programFile is this program's file, for the rule of the firewall.
func programFile() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		return real
	}
	return exe
}

// networkView is what the dialog of the accounts shows about the access.
func (s *Server) networkView() map[string]any {
	s.mu.Lock()
	live, p, rm := s.liveRemote, s.prefs, s.remote
	s.mu.Unlock()
	out := map[string]any{
		"remote":  live != "",
		"address": live,
		"fixed":   s.opt.RemoteAddress != "",
		"offered": s.opt.SetRemote != nil,
		"port":    homePort(p),
		"links":   []string{},
	}
	if live != "" && rm != nil {
		out["hosts"] = rm.opt.Hosts
		out["links"] = remoteLinks(live, rm.opt, interfaceAddrs)
	}
	return out
}

func (s *Server) apiNetwork(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On   bool `json:"on"`
		Port int  `json:"port"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if s.opt.SetRemote == nil {
		s.fail(w, r, userr.New(http.StatusConflict, "The access from other devices cannot be switched here.", ""))
		return
	}
	if s.opt.RemoteAddress != "" {
		s.fail(w, r, userr.New(http.StatusConflict, "The access is set in the settings file (remoteAddress).", "Change it there, or empty it to switch it here."))
		return
	}
	if req.Port < 1024 || req.Port > 65535 || req.Port == s.opt.Port {
		s.fail(w, r, userr.New(http.StatusBadRequest, "Choose a port between 1024 and 65535.", "Not the port of this page ({port}).").
			With("port", strconv.Itoa(s.opt.Port)))
		return
	}
	note := ""
	addr := ""
	if req.On {
		addr = ":" + strconv.Itoa(req.Port)
		// Windows: the rule first, so Windows does not ask its own
		// question (which allows all ports) when the port opens.
		if st, err := firewall.Check(r.Context(), programFile(), req.Port); err == nil && st.Supported && !st.OK() {
			note = s.allowFirewall(r.Context(), req.Port)
		}
	}
	if err := s.opt.SetRemote(addr); err != nil {
		s.log.Warn("access from other devices could not start", "address", addr, "err", err)
		s.fail(w, r, userr.Wrap(err, http.StatusConflict, "Port {port} is used by another program.", "Choose another port.").
			With("port", strconv.Itoa(req.Port)))
		return
	}
	s.mu.Lock()
	s.liveRemote = addr
	p := s.prefs
	s.mu.Unlock()
	p.HomeNetwork, p.HomePort = req.On, req.Port
	p.RemotePaused = false // the switch on the page wins over a pause of the menu
	if err := s.savePrefs(p); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The setting could not be saved.", "Check that the program may write to its data folder."))
		return
	}
	s.log.Info("access from other devices switched", "on", req.On, "port", req.Port)
	out := s.networkView()
	out["note"] = note
	writeJSON(w, out)
}

// allowFirewall makes the rule; the answer is a note for the page ("" when
// it worked).
func (s *Server) allowFirewall(ctx context.Context, port int) string {
	ctx, cancel := context.WithTimeout(ctx, firewallWait)
	defer cancel()
	err := firewall.Allow(ctx, programFile(), port)
	switch {
	case err == nil:
		s.log.Info("firewall rule for the home network made", "port", port)
		return ""
	case errors.Is(err, firewall.ErrDeclined):
		return "declined"
	default:
		s.log.Warn("firewall rule could not be made", "err", err)
		return "failed"
	}
}

func (s *Server) apiFirewall(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	port := homePort(s.prefs)
	live := s.liveRemote
	s.mu.Unlock()
	if _, p, err := net.SplitHostPort(live); err == nil {
		port, _ = strconv.Atoi(p) // an address the program listens on has a port
	}
	st, err := firewall.Check(r.Context(), programFile(), port)
	if err != nil {
		s.log.Warn("firewall could not be read", "err", err)
	}
	writeJSON(w, map[string]any{"firewall": st, "ok": st.OK(), "port": port})
}

func (s *Server) apiAllowFirewall(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	port := homePort(s.prefs)
	s.mu.Unlock()
	switch s.allowFirewall(r.Context(), port) {
	case "declined":
		s.fail(w, r, userr.New(http.StatusConflict, "The firewall was not changed.", "Windows asks for permission first: click Yes there."))
	case "failed":
		s.fail(w, r, userr.New(http.StatusInternalServerError, "The firewall could not be changed.", "The log has the details."))
	default:
		s.apiFirewall(w, r)
	}
}
