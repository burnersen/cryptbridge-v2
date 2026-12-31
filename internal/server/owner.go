// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"net/http"
	"strconv"

	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

// The owner on a server without a screen: with ownerFromOtherDevices the
// sign-in page of other devices also takes the master password, but only
// over HTTPS (a reverse proxy such as Caddy in front, trustProxy). The
// owner then gets the whole page, as on the computer itself: vaults,
// clouds, accounts, settings. The session is the owner's session of the
// page (session.go): it locks after the set idle time, and its cookie is
// Secure. Wrong master passwords slow down per address and in all. With a
// second step (second.go) a code is asked for too.

// ownerHere reports whether the request comes from the signed-in owner.
func (rm *remote) ownerHere(r *http.Request) bool {
	return rm.owner != nil && rm.secure(r) && rm.s.sessions.valid(r, false)
}

func (rm *remote) apiOwnerUnlock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		passwordRequest
		stepAnswer
	}
	if err := readJSON(r, &req); err != nil {
		rm.s.fail(w, r, err)
		return
	}
	if !rm.secure(r) {
		rm.s.fail(w, r, userr.New(http.StatusForbidden, "The owner signs in only over HTTPS.", "Open the address with https://."))
		return
	}
	if !rm.s.app.HasKeyring() {
		rm.s.fail(w, r, userr.New(http.StatusConflict, "There is no master password yet.", "Run the setup on the server first."))
		return
	}
	byAddr := rm.brakes.get("owner:" + rm.client(r))
	if d := max(byAddr.wait(), rm.s.brake.wait()); d > 0 {
		rm.s.fail(w, r, userr.New(http.StatusTooManyRequests, "Too many wrong tries.", "Wait {seconds} seconds, then try again.").
			With("seconds", strconv.Itoa(int(d.Seconds())+1)))
		return
	}
	if err := rm.s.app.Unlock(req.Password); err != nil {
		if userr.Status(err) == http.StatusUnauthorized {
			byAddr.failed()
			rm.s.brake.failed()
			rm.s.log.Warn("owner sign-in from another device refused", "client", rm.client(r))
		}
		rm.s.fail(w, r, err)
		return
	}
	if !rm.secondStep(w, r, "", req.stepAnswer, "owner sign-in from another device refused", byAddr, rm.s.brake) {
		return
	}
	byAddr.succeeded()
	rm.s.brake.succeeded()
	if err := rm.s.sessions.start(w, true); err != nil {
		rm.s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "Something went wrong.", "The log has the details."))
		return
	}
	rm.s.log.Info("owner signed in from another device", "client", rm.client(r))
	writeJSON(w, map[string]bool{"ok": true})
}
