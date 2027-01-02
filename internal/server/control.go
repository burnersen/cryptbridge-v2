// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/burnersen/CryptCentral/internal/control"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// ControlHandler answers the local door of the program (package control):
// the menu in the terminal and the tray icon of a server's desktop. It is
// served on a Unix socket only the program's user can open, so it asks for
// no key and no session.
func (s *Server) ControlHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+control.PathStatus, s.ctlStatus)
	mux.HandleFunc("POST "+control.PathVault, requireJSON(s.ctlVault))
	mux.HandleFunc("POST "+control.PathRemove, requireJSON(s.ctlRemove))
	mux.HandleFunc("POST "+control.PathRemote, requireJSON(s.ctlRemote))
	mux.HandleFunc("GET "+control.PathSecond, s.ctlSecond)
	mux.HandleFunc("POST "+control.PathSecond, requireJSON(s.ctlSecondOff))
	mux.HandleFunc("POST "+control.PathImport, requireJSON(s.ctlImport))
	mux.HandleFunc("GET "+control.PathReport, s.ctlReport)
	mux.HandleFunc("POST "+control.PathExport, requireJSON(s.apiExport))
	mux.HandleFunc("POST "+control.PathImportPeek, requireJSON(s.apiImportPeek))
	mux.HandleFunc("POST "+control.PathImportFile, requireJSON(s.apiImportExport))
	return mux
}

func (s *Server) ctlStatus(w http.ResponseWriter, r *http.Request) {
	out := control.Status{
		Version:  s.opt.Version,
		Setup:    !s.app.HasKeyring(),
		Unlocked: s.app.Unlocked(),
		Service:  s.opt.Service,
		URL:      s.Address(),
		MountDir: s.app.MountDir(),
		Vaults:   []control.Vault{},
		Remote:   s.remoteView(),
	}
	if out.Unlocked {
		st := s.app.Status()
		out.State, out.Uploads, out.Drives = st.State, st.Uploads, st.Drives
		list, err := s.app.Vaults()
		if err != nil {
			s.fail(w, r, err)
			return
		}
		byID := map[string]int{}
		for i, vs := range st.Vaults {
			byID[vs.ID] = i
		}
		for _, v := range list {
			cv := control.Vault{Name: v.Name, Where: v.Where, Drive: v.Drive, Mount: v.Mount,
				AutoConnect: v.AutoConnect, DriveState: v.DriveState, DriveProblem: v.DriveProblem}
			if i, ok := byID[v.ID]; ok {
				cv.VaultStatus = st.Vaults[i]
			} else {
				cv.ID = v.ID
			}
			out.Vaults = append(out.Vaults, cv)
		}
	}
	writeJSON(w, out)
}

// remoteView is the access from other devices for the menu.
func (s *Server) remoteView() control.Remote {
	s.mu.Lock()
	live, p, rm := s.liveRemote, s.prefs, s.remote
	s.mu.Unlock()
	out := control.Remote{On: live != "", Paused: p.RemotePaused, Set: s.remoteAddress(p) != "", Address: live, Hosts: []string{}}
	if rm != nil && rm.opt.Hosts != nil {
		out.Hosts = rm.opt.Hosts
	}
	return out
}

// ctlVault connects the drive of a vault and keeps it connected after every
// start, or disconnects it and keeps it off: "on" and "off" in the menu,
// as the first CryptBridge's vaults.
func (s *Server) ctlVault(w http.ResponseWriter, r *http.Request) {
	var req control.VaultRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if req.On {
		if _, err := s.app.ConnectDrive(req.ID, ""); err != nil {
			s.fail(w, r, err)
			return
		}
	} else if err := s.app.DisconnectDrive(req.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.SetAutoConnect(req.ID, req.On); err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.Info("drive switched in the menu", "vault", req.ID, "on", req.On)
	writeJSON(w, map[string]bool{"ok": true})
}

// ctlRemove removes a vault from this computer: its key, its drive, its
// place in the accounts. Nothing in the vault itself is touched. While
// files of it wait for their upload, only with force.
func (s *Server) ctlRemove(w http.ResponseWriter, r *http.Request) {
	var req control.VaultRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if !req.Force {
		for _, v := range s.app.Status().Vaults {
			if n := v.Uploads.Pending(); v.ID == req.ID && n > 0 {
				s.fail(w, r, userr.New(http.StatusConflict, "{files} files of this vault still wait for their upload.",
					"They would be lost. Wait until they are uploaded, or remove the vault anyway.").With("files", strconv.Itoa(n)))
				return
			}
		}
	}
	if err := s.app.RemoveVault(req.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.Info("vault removed in the menu", "vault", req.ID, "forced", req.Force)
	writeJSON(w, map[string]bool{"ok": true})
}

// ctlRemote switches the access from other devices (page and WebDAV, the
// streaming of a server). Off stays off after a restart of the program
// until it is switched on again; Caddy keeps the ports and answers with an
// error meanwhile.
func (s *Server) ctlRemote(w http.ResponseWriter, r *http.Request) {
	var req control.RemoteRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	s.mu.Lock()
	p := s.prefs
	s.mu.Unlock()
	if s.opt.SetRemote == nil || s.remoteAddress(p) == "" {
		s.fail(w, r, userr.New(http.StatusConflict, "There is no access for other devices to switch.",
			"Switch it on in Menu > Accounts for other devices, or set it up with the server setup."))
		return
	}
	p.RemotePaused = !req.On
	if err := s.savePrefs(p); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The setting could not be saved.", "Check that the program may write to its data folder."))
		return
	}
	if req.On {
		if addr, err := s.StartRemote(); err != nil {
			s.log.Warn("access from other devices could not start", "address", addr, "err", err)
			s.fail(w, r, userr.Wrap(err, http.StatusConflict, "The address for other devices ({address}) cannot be used.", "Another program may use its port.").
				With("address", addr))
			return
		}
	} else {
		if err := s.opt.SetRemote(""); err != nil {
			s.fail(w, r, err)
			return
		}
		s.mu.Lock()
		s.liveRemote = ""
		s.mu.Unlock()
	}
	s.log.Info("access from other devices switched in the menu", "on", req.On)
	writeJSON(w, map[string]bool{"ok": true})
}

// ctlSecond says who has a second step at the sign-in (second.go).
func (s *Server) ctlSecond(w http.ResponseWriter, r *http.Request) {
	owner, err := s.app.StepInfo("")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list, err := s.app.Accounts()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := control.Second{Owner: owner.On, Accounts: []control.SecondAccount{}}
	for _, a := range list {
		out.Accounts = append(out.Accounts, control.SecondAccount{Name: a.Name, On: a.Step, Must: a.Must})
	}
	writeJSON(w, out)
}

// ctlSecondOff switches a second step off: the way back in on a server
// without a desktop when the phone with the codes is gone. Whoever reaches
// this door has the user of the program already.
func (s *Server) ctlSecondOff(w http.ResponseWriter, r *http.Request) {
	var req control.SecondOffRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	id := ""
	if !req.Owner {
		list, err := s.app.Accounts()
		if err != nil {
			s.fail(w, r, err)
			return
		}
		for _, a := range list {
			if strings.EqualFold(a.Name, strings.TrimSpace(req.Name)) {
				id = a.ID
			}
		}
		if id == "" {
			s.fail(w, r, userr.New(http.StatusNotFound, "This account does not exist.", ""))
			return
		}
	}
	if err := s.app.EndStep(id); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// ctlImport imports an rclone configuration, as the page does: the server
// setup takes over the vaults of the first CryptBridge with it.
func (s *Server) ctlImport(w http.ResponseWriter, r *http.Request) {
	var req control.ImportRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	res, err := s.app.ImportRclone(r.Context(), req.Text, req.OnlyExisting)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, res)
}
