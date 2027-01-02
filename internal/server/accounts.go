// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"net"
	"net/http"

	"github.com/burnersen/CryptCentral/internal/access"
	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// The accounts for other devices, managed by the owner on this computer
// (remote.go is where they sign in).

func (s *Server) apiAccounts(w http.ResponseWriter, r *http.Request) {
	list, err := s.app.Accounts()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := s.networkView()
	out["accounts"] = list
	writeJSON(w, out)
}

// interfaceAddrs lists the addresses of this computer's network cards.
var interfaceAddrs = net.InterfaceAddrs

// remoteLinks are the addresses other devices type into their browser:
// the host names (https behind a proxy), and with an address of every
// card the IP addresses in the home network.
func remoteLinks(listen string, opt RemoteOptions, addrs func() ([]net.Addr, error)) []string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return nil
	}
	links := []string{}
	for _, name := range opt.Hosts {
		if opt.TrustProxy {
			links = append(links, "https://"+name+"/")
		} else {
			links = append(links, "http://"+net.JoinHostPort(name, port)+"/")
		}
	}
	ip := net.ParseIP(host)
	switch {
	case ip != nil && ip.IsLoopback():
		// Only a proxy on this computer reaches it: the host names say it.
	case host == "" || (ip != nil && ip.IsUnspecified()):
		list, err := addrs()
		if err != nil {
			break
		}
		for _, a := range list {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.IsLoopback() || n.IP.IsLinkLocalUnicast() || n.IP.To4() == nil {
				continue // IPv6 and link-local addresses are hard to type on a TV
			}
			links = append(links, "http://"+net.JoinHostPort(n.IP.String(), port)+"/")
		}
	default:
		links = append(links, "http://"+net.JoinHostPort(host, port)+"/")
	}
	return links
}

type accountRequest struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Password string `json:"password"` // a secret: never logged
	Admin    bool   `json:"admin"`
	Must     bool   `json:"must"`
}

func (s *Server) apiAddAccount(w http.ResponseWriter, r *http.Request) {
	var req accountRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	acc, err := s.app.AddAccount(req.Name, req.Password, req.Admin)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]any{"account": acc})
}

func (s *Server) apiChangeAccount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		accountRequest
		What string `json:"what"` // name, password, admin, must, stepoff
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	var err error
	switch req.What {
	case "name":
		err = s.app.RenameAccount(req.ID, req.Name)
	case "password":
		err = s.app.SetAccountPassword(req.ID, req.Password)
	case "admin":
		err = s.app.SetAccountAdmin(req.ID, req.Admin)
	case "must":
		err = s.app.SetMustStep(req.ID, req.Must)
	case "stepoff": // the phone with the codes is gone
		if req.ID == "" { // the owner's goes through apiSecond, with the password
			err = userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page.")
			break
		}
		err = s.app.EndStep(req.ID)
	default:
		err = userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page.")
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiRemoveAccount(w http.ResponseWriter, r *http.Request) {
	var req idRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.RemoveAccount(req.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.forgetLook(req.ID)
	s.forgetPlaces(req.ID)
	if err := s.keepSearches(req.ID, nil); err != nil {
		s.log.Warn("the searches of a removed account stay in the settings", "err", err)
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// tickEntry is a folder or file in the list of ticks of an account.
type tickEntry struct {
	drive.Entry
	State access.State `json:"state"`
}

// apiTicks lists a folder of a vault with what the account sees of each
// entry, as vault-player's list of ticks: one folder at a time.
func (s *Server) apiTicks(w http.ResponseWriter, r *http.Request) {
	acc, ok := s.app.Account(r.URL.Query().Get("account"))
	if !ok {
		s.fail(w, r, userr.New(http.StatusNotFound, "This account does not exist.", "Reload the page."))
		return
	}
	d, id, p, err := s.vaultAndPath(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list, err := d.List(p)
	if err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusNotFound, "This folder could not be read.", "It may have been moved or deleted. Go one folder up or read afresh."))
		return
	}
	out := []tickEntry{}
	for _, e := range list {
		out = append(out, tickEntry{Entry: e, State: acc.StateOf(id, e.Path)})
	}
	writeJSON(w, map[string]any{"entries": out, "state": acc.StateOf(id, p), "admin": acc.Admin})
}

func (s *Server) apiTick(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Account string `json:"account"`
		Vault   string `json:"vault"`
		Path    string `json:"path"`
		Allow   bool   `json:"allow"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := drive.Clean(req.Path)
	if err != nil {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	if err := s.app.Tick(req.Account, req.Vault, p, req.Allow); err != nil {
		s.fail(w, r, err)
		return
	}
	acc, _ := s.app.Account(req.Account)
	writeJSON(w, map[string]any{"state": acc.StateOf(req.Vault, p)})
}
