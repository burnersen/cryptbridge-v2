// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/access"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

// Passkeys on other devices (0.59, the user's wish; the checks are in
// access/passkey.go): one touch with Face ID, a finger or Windows Hello in
// the place of name, password and code. The password with the code stays as
// the other way in. Browsers know passkeys only at an address with a name
// and HTTPS, and each passkey is for one name.
//
// Every answer belongs to a challenge that was given out here, counts once
// and only for some minutes.

const maxChallenges = 1000

type passkeyChallenges struct {
	mu sync.Mutex
	by map[string]passkeyChallenge
}

type passkeyChallenge struct {
	signIn bool
	id     string // whose new passkey it is for
	since  time.Time
}

func (c *passkeyChallenges) give(p passkeyChallenge) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	text := base64.RawURLEncoding.EncodeToString(b)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.by == nil || len(c.by) >= maxChallenges {
		fresh := map[string]passkeyChallenge{}
		for k, v := range c.by {
			if time.Since(v.since) < access.PasskeyTime && len(fresh) < maxChallenges/2 {
				fresh[k] = v
			}
		}
		c.by = fresh
	}
	p.since = time.Now()
	c.by[text] = p
	return text, nil
}

// take uses a challenge up; ok: it was given out for the same thing.
func (c *passkeyChallenges) take(text string, signIn bool, id string) (ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, have := c.by[text]
	delete(c.by, text)
	return have && p.signIn == signIn && p.id == id && time.Since(p.since) < access.PasskeyTime
}

// passkeyHost is the name passkeys of this address are for, "" where there
// are none: without HTTPS, or at an address of numbers.
func (rm *remote) passkeyHost(r *http.Request) string {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if _, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil || !rm.secure(r) {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

func errPasskeyAddress() error {
	return userr.New(http.StatusConflict, "Passkeys do not work at this address.", "Open the page with https:// and the name of the server.")
}

// passkeyAsk is what the browser hands to the device.
func passkeyAsk(challenge, host string) map[string]any {
	return map[string]any{"challenge": challenge, "host": host, "algorithms": access.PasskeyAlgorithms,
		"timeout": access.PasskeyTime.Milliseconds()}
}

type passkeyRequest struct {
	Challenge string               `json:"challenge"` // "": give me one
	Answer    access.PasskeyAnswer `json:"answer"`
}

// apiPasskeySignIn: POST /api/passkey, first without an answer, then with
// it. It says who came in, the owner or an account.
func (rm *remote) apiPasskeySignIn(w http.ResponseWriter, r *http.Request) {
	var req passkeyRequest
	if err := readJSON(r, &req); err != nil {
		rm.s.fail(w, r, err)
		return
	}
	host := rm.passkeyHost(r)
	if host == "" {
		rm.s.fail(w, r, errPasskeyAddress())
		return
	}
	if !rm.s.app.Unlocked() {
		rm.s.fail(w, r, userr.New(http.StatusServiceUnavailable, "The program is locked.", "A passkey cannot unlock it. The owner signs in once with the master password."))
		return
	}
	if req.Challenge == "" {
		c, err := rm.s.passkeys.give(passkeyChallenge{signIn: true})
		if err != nil {
			rm.s.fail(w, r, err)
			return
		}
		writeJSON(w, passkeyAsk(c, host))
		return
	}
	byAddr := rm.brakes.get("passkey:" + rm.client(r))
	if d := byAddr.wait(); d > 0 {
		rm.s.fail(w, r, errTooMany(d))
		return
	}
	id, err := "", error(access.ErrPasskey)
	if rm.s.passkeys.take(req.Challenge, true, "") {
		id, err = rm.s.app.SignInPasskey(req.Answer, req.Challenge, "https://"+r.Host, host)
	}
	if err == nil && id == "" && !rm.opt.Owner {
		err = access.ErrPasskey
	}
	if errors.Is(err, access.ErrPasskey) {
		byAddr.failed()
		// Nobody can guess one, and a device goes on offering a deleted one:
		// not the line fail2ban counts, or it shuts the user's home out.
		rm.s.log.Info("a passkey was not taken", "client", rm.client(r), "err", err)
		rm.s.fail(w, r, userr.New(http.StatusUnauthorized, "This passkey is not known here.", "It was deleted or is for something else. Sign in with the password."))
		return
	}
	if err != nil {
		rm.s.fail(w, r, err)
		return
	}
	byAddr.succeeded()
	if id == "" {
		err = rm.s.sessions.start(w, true)
	} else if acc, ok := rm.s.app.Account(id); ok {
		err = rm.sessions.start(w, acc, true)
	} else {
		err = errNotShared()
	}
	if err != nil {
		rm.s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The sign-in could not be finished.", "Try again."))
		return
	}
	rm.s.log.Info("signed in with a passkey", "account", id, "client", rm.client(r)) // "": the owner
	writeJSON(w, map[string]bool{"ok": true, "owner": id == ""})
}

// apiPasskeys changes the passkeys of the sender. What: "begin" (with the
// password, and a code when the second step is on: what the device needs),
// "add" (its answer and a name), "remove".
func (s *Server) apiPasskeys(w http.ResponseWriter, r *http.Request) {
	var req struct {
		passkeyRequest
		What     string `json:"what"`
		Password string `json:"password"`
		Code     string `json:"code"`
		Name     string `json:"name"`
		ID       string `json:"id"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	sender := whoOf(r)
	id := sender.accountID()
	if req.What == "remove" {
		err := s.app.RemovePasskey(id, req.ID)
		if err == nil { // whoever came in with it is out
			err = s.onlyThisDevice(w, r)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
		return
	}
	host := s.hostOfPasskeys(r)
	if host == "" {
		s.fail(w, r, errPasskeyAddress())
		return
	}
	if req.What == "add" {
		if !s.passkeys.take(req.Challenge, false, id) {
			s.fail(w, r, errTookTooLong())
			return
		}
		if err := s.app.AddPasskey(id, req.Answer, req.Name, req.Challenge, "https://"+r.Host, host); err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
		return
	}
	out, err := s.beginPasskey(r, sender, host, req.Password, req.Code)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, out)
}

// hostOfPasskeys is passkeyHost for a request of somebody signed in; the
// page at the computer itself has none.
func (s *Server) hostOfPasskeys(r *http.Request) string {
	s.mu.Lock()
	rm := s.remote
	s.mu.Unlock()
	if rm == nil || (whoOf(r).owner && !fromFar(r)) {
		return ""
	}
	return rm.passkeyHost(r)
}

func (s *Server) beginPasskey(r *http.Request, sender who, host, password, code string) (map[string]any, error) {
	id := sender.accountID()
	st, err := s.app.StepInfo(id)
	if err != nil {
		return nil, err
	}
	brakes, err := s.ownPassword(r, password)
	if err != nil {
		return nil, err
	}
	if st.On { // a passkey opens the door without it from then on
		err := s.checkCode(id, code, http.StatusForbidden, brakes...)
		if errors.Is(err, access.ErrNeedsCode) {
			return nil, userr.New(http.StatusBadRequest, "The code is missing.", "Type the code of the app, or a spare code.")
		}
		if err != nil {
			return nil, err
		}
	}
	for _, b := range brakes {
		b.succeeded()
	}
	have, err := s.app.Passkeys(id)
	if err != nil {
		return nil, err
	}
	challenge, err := s.passkeys.give(passkeyChallenge{id: id})
	if err != nil {
		return nil, err
	}
	out := passkeyAsk(challenge, host)
	out["name"] = stepName(sender, host)
	// The same person again: a device then replaces its passkey.
	user := sha256.Sum256([]byte("CryptBridge-v2 " + id))
	out["user"] = base64.RawURLEncoding.EncodeToString(user[:])
	exclude := []string{}
	for _, p := range have {
		if p.Host == host {
			exclude = append(exclude, p.ID)
		}
	}
	out["exclude"] = exclude
	return out, nil
}
