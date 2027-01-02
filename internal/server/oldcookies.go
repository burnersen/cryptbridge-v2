// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Browsers still hold the cookies of a version before 1.0.0, under the name
// the program had then (package oldname). With the first request they get the
// name of today, so nobody has to type the master password at the door or
// the code of the second step again only because the program was renamed.

import (
	"net/http"
	"strings"
	"time"

	"github.com/burnersen/CryptCentral/internal/access"
	"github.com/burnersen/CryptCentral/internal/oldname"
)

// renewCookies gives every cookie of before 1.0.0 its new name, in the
// request (so this one works already) and in the browser. Who may come in is
// decided behind it as always: a value is only passed on, never believed.
func renewCookies(next http.Handler, secure func(*http.Request) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Cookie"), oldname.Cookie) {
			r = r.Clone(r.Context())
			for _, c := range r.Cookies() {
				rest, old := strings.CutPrefix(c.Name, oldname.Cookie)
				if !old {
					continue
				}
				http.SetCookie(w, &http.Cookie{Name: c.Name, Path: "/", MaxAge: -1, Secure: secure(r), SameSite: http.SameSiteStrictMode})
				name := "cc_" + rest
				if _, err := r.Cookie(name); err == nil {
					continue // it has the new one already
				}
				stays := oldCookieStays(name)
				if stays == 0 {
					continue
				}
				r.AddCookie(&http.Cookie{Name: name, Value: c.Value})
				http.SetCookie(w, &http.Cookie{Name: name, Value: c.Value, Path: "/", MaxAge: int(stays / time.Second),
					HttpOnly: name != themeCookie && name != langCookie, // the page reads and writes these two itself
					Secure:   secure(r), SameSite: http.SameSiteStrictMode})
			}
		}
		next.ServeHTTP(w, r)
	})
}

// oldCookieStays is how long a cookie is kept under its new name, 0 when it
// is not taken over: sessions end with the program anyway, and a known
// browser (tries.go) becomes one again with the next sign-in.
func oldCookieStays(name string) time.Duration {
	switch {
	case name == sessionCookie, name == accountCookie, strings.HasPrefix(name, knownCookie):
		return 0
	case strings.HasPrefix(name, deviceCookie):
		return access.TrustTime // the program itself knows when it ends
	}
	return cookieDays * 24 * time.Hour // the key of the page (cc_PORT), theme and language
}
