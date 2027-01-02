// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/userr"
	"github.com/burnersen/CryptCentral/internal/ytdlp"
)

// Portal logins: the cookies of video portals (a cookies.txt), for videos
// that load only when logged in. They are kept in the keyring, by site,
// and leave it only as the file of one download.

// LoginView is what the page shows of the cookies of a site.
type LoginView struct {
	Site    string `json:"site"`
	Cookies int    `json:"cookies"`
	Saved   int64  `json:"saved"`
	Expires int64  `json:"expires"` // 0: for the session
	Expired bool   `json:"expired"`
}

func errKeyringSave(err error) error {
	return userr.Wrap(err, http.StatusInternalServerError, "The keyring could not be saved.", "The log has the details.")
}

// SaveLogins reads the text of a cookies.txt, or of another form cookies are
// saved in (ytdlp.ToNetscape), and keeps its cookies; the cookies of a site
// replace the ones kept for it. It gives the sites. needSite: the text does
// not say which site it is of, and site does not either.
func (a *App) SaveLogins(text, site string) (names []string, needSite bool, err error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return nil, false, err
	}
	if len(text) > ytdlp.CookiesMax {
		return nil, false, userr.New(http.StatusRequestEntityTooLarge, "This file is too large for a cookies.txt.", "Export only the cookies of the video portal.")
	}
	text, needSite = ytdlp.ToNetscape(text, site)
	if needSite {
		return nil, true, nil
	}
	sites := ytdlp.ParseCookies(text)
	if len(sites) == 0 {
		return nil, false, userr.New(http.StatusUnprocessableEntity, "No cookies found.", "Copy them again, for example with the browser extension of CryptCentral or with Cookie-Editor (JSON, Netscape or header string).")
	}
	now, agent := time.Now().Unix(), ytdlp.CookieAgent(text)
	err = k.Update(func(d *keyring.Data) error {
		if d.Logins == nil {
			d.Logins = map[string]keyring.Login{}
		}
		// Until 0.44.2 "www.zdf.de" counted as a site of its own beside
		// "zdf.de": such an old entry goes with the new cookies.
		for old := range d.Logins {
			if site := ytdlp.SiteOf(old); site != old && sites[site] != nil {
				delete(d.Logins, old)
			}
		}
		for site, lines := range sites {
			d.Logins[site] = keyring.Login{Cookies: strings.Join(lines, "\n"), Saved: now, Agent: agent}
		}
		return nil
	})
	if err != nil {
		return nil, false, errKeyringSave(err)
	}
	for site := range sites {
		names = append(names, site)
	}
	sort.Strings(names)
	return names, false, nil
}

// Logins lists the sites with kept cookies.
func (a *App) Logins() ([]LoginView, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return nil, err
	}
	out := []LoginView{}
	now := time.Now().Unix()
	for site, l := range k.Data().Logins {
		n, expires := ytdlp.CookieStats(l.Cookies)
		out = append(out, LoginView{Site: site, Cookies: n, Saved: l.Saved, Expires: expires, Expired: expires > 0 && expires < now})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Site < out[j].Site })
	return out, nil
}

// DeleteLogin forgets the cookies of a site.
func (a *App) DeleteLogin(site string) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	missing := userr.New(http.StatusNotFound, "There are no logins for this site.", "Reload the page.")
	if !ytdlp.ValidSite(site) {
		return missing
	}
	found := false
	err = k.Update(func(d *keyring.Data) error {
		_, found = d.Logins[site]
		delete(d.Logins, site)
		return nil
	})
	if err != nil {
		return errKeyringSave(err)
	}
	if !found {
		return missing
	}
	return nil
}

// CookieFile is the text of a cookies.txt with all kept cookies, for one
// download; "" when there are none or the program is locked.
func (a *App) CookieFile() string {
	k, err := a.keyringOrErr()
	if err != nil {
		return ""
	}
	sites := map[string]string{}
	for site, l := range k.Data().Logins {
		sites[site] = l.Cookies
	}
	return ytdlp.CookieFile(sites)
}

// HasLogin says whether there are kept cookies of the site of host.
func (a *App) HasLogin(host string) bool {
	k, err := a.keyringOrErr()
	return err == nil && k.Data().Logins[ytdlp.SiteOf(host)].Cookies != ""
}

// LoginAgent is the User-Agent of the browser the kept cookies of the site
// of host come from; "" when there are none or it is not known.
func (a *App) LoginAgent(host string) string {
	k, err := a.keyringOrErr()
	if err != nil {
		return ""
	}
	return k.Data().Logins[ytdlp.SiteOf(host)].Agent
}
