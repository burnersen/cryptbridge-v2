// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Several servers in one page, as a switcher: the owner keeps a list of
// the other places CryptCentral runs (the PC at home, a server), and
// everyone who uses this page finds them in the menu. A click goes to
// the page of the other server, which asks for its own sign-in; this
// program never talks to the other server and keeps no password of it.

import (
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/burnersen/CryptCentral/internal/rescue"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// otherServer is one entry of the list.
type otherServer struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

const (
	maxServers    = 20
	maxServerName = 60 // the text of cleanServers names it too
	maxServerURL  = 300
)

// cleanServers checks the list the owner sends: addresses of web pages
// (http or https, no name and password in them), every one once.
func cleanServers(list []otherServer) ([]otherServer, error) {
	if len(list) > maxServers {
		return nil, userr.New(http.StatusBadRequest, "These are too many servers.", "At most {n}.").With("n", "20")
	}
	out := []otherServer{}
	seen := map[string]bool{}
	for _, e := range list {
		u, err := url.Parse(strings.TrimSpace(e.URL))
		if err != nil || len(e.URL) > maxServerURL || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
			return nil, userr.New(http.StatusBadRequest, "This is not the address of a server.", "Type it as in the browser, for example https://vault.example.org or http://192.168.1.20:47824.")
		}
		u.Fragment, u.RawQuery = "", ""
		if u.Path == "" {
			u.Path = "/"
		}
		name := strings.Join(strings.Fields(e.Name), " ")
		if name == "" {
			name = u.Hostname()
		}
		if utf8.RuneCountInString(name) > maxServerName || strings.ContainsFunc(name, unicode.IsControl) {
			return nil, userr.New(http.StatusBadRequest, "The name is too long.", "At most {n} characters.").With("n", "60")
		}
		if seen[u.String()] {
			return nil, userr.New(http.StatusBadRequest, "This server is in the list already.", "Every address goes in once.")
		}
		seen[u.String()] = true
		out = append(out, otherServer{Name: name, URL: u.String()})
	}
	return out, nil
}

// apiRescue hands out the rescue file (package rescue): GET /api/rescue.
func (s *Server) apiRescue(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+rescue.FileName+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(rescue.Page()) // ignore: the connection may be gone
}

// apiServers: GET /api/servers, for everyone who is signed in.
func (s *Server) apiServers(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	list := append([]otherServer{}, s.prefs.Servers...)
	s.mu.Unlock()
	writeJSON(w, map[string]any{"servers": list})
}

// apiSetServers: POST /api/servers {servers}, the owner only.
func (s *Server) apiSetServers(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Servers []otherServer `json:"servers"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	list, err := cleanServers(req.Servers)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.mu.Lock()
	p := s.prefs
	s.mu.Unlock()
	p.Servers = list
	if err := s.savePrefs(p); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The settings could not be saved.", "The log has the details."))
		return
	}
	writeJSON(w, map[string]any{"servers": list})
}
