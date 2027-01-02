// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/burnersen/CryptCentral/internal/access"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// Who waits where before a password is checked (0.65, the user's wish:
// whoever has the right login gets in, always, and nobody else can shut them
// out). The rules are in access/gate.go. Two gates: one for the page, one for
// WebDAV (dav.go), so a TV with an old password is in nobody's way at the
// page. Nothing here blocks an address, and no fail2ban reads the log: the
// words of these lines are on purpose not those of 0.64 and before, which the
// rule of an older setup counted.
//
// A browser somebody signed in with gets a cookie for each account that says
// only that: it is known. The cookie opens nothing.

const (
	knownCookie = "cc_known_" // and the id of the account, or "owner"
	ownerTries  = "owner"     // the master password, as it is counted
)

// accountTries is how the tries for an account are counted.
func accountTries(name string) string { return "name:" + strings.ToLower(strings.TrimSpace(name)) }

func errTooMany(wait time.Duration) error {
	return userr.New(http.StatusTooManyRequests, "Too many wrong tries.", "Wait {seconds} seconds, then try again.").
		With("seconds", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
}

// busyWait is said when so many sign in that a try was not checked.
const busyWait = 2 * time.Second

func knownCookieName(id string) string {
	if id == "" {
		id = "owner"
	}
	return knownCookie + id
}

// setKnown makes this browser a known one for id ("" the owner). Without the
// cookie everything works, it only waits with the others of its connection.
func (s *Server) setKnown(w http.ResponseWriter, id string, secure bool) {
	mac := s.app.KnownMac(id)
	if mac == nil {
		return
	}
	if c, err := access.NewKnown(id, time.Now(), mac); err == nil {
		http.SetCookie(w, &http.Cookie{Name: knownCookieName(id), Value: c, Path: "/", HttpOnly: true, Secure: secure,
			SameSite: http.SameSiteStrictMode, MaxAge: int(access.KnownTime / time.Second)})
	}
}

// line is where a device waits that wants to sign in as id; known says that
// there is such an account (or the owner).
func (rm *remote) line(r *http.Request, id string, known bool) access.GateLine {
	if c, err := r.Cookie(knownCookieName(id)); err == nil && known {
		if mac := rm.s.app.KnownMac(id); mac != nil {
			if l, ok := access.KnownLine(c.Value, id, time.Now(), mac); ok {
				return l
			}
		}
	}
	return access.LineOf(rm.client(r))
}

// ownLine is the line of somebody signed in, or of this computer itself.
func (s *Server) ownLine(r *http.Request) access.GateLine {
	name := ""
	switch {
	case !whoOf(r).owner && whoOf(r).account.ID != "":
		name = accountCookie
	case fromFar(r):
		name = sessionCookie
	}
	if c, err := r.Cookie(name); name != "" && err == nil {
		return access.SessionLine(hashToken(c.Value))
	}
	return access.SessionLine("this computer")
}

// tryMaster runs check, which asks for the master password once more or opens
// the keyring with it: a wrong one is 401.
func (s *Server) tryMaster(r *http.Request, check func() error) error {
	pass, wait := s.gate.Enter(s.ownLine(r), ownerTries)
	if wait > 0 {
		return errTooMany(wait)
	}
	err := tryOn(r, pass, check)
	if err == nil {
		pass.Right()
	}
	return err
}

// tryOn is check in its turn. The pass stays open when it was right: the
// second step may follow; whoever asks for none calls Right.
func tryOn(r *http.Request, pass *access.GatePass, check func() error) error {
	var err error
	if busy := pass.Check(r.Context(), func() { err = check() }); busy != nil {
		return errTooMany(busyWait)
	}
	switch {
	case err == nil:
		return nil
	case userr.Status(err) == http.StatusUnauthorized:
		pass.Wrong()
	default:
		pass.Undo()
	}
	return err
}
