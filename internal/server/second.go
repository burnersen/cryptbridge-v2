// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"

	"github.com/burnersen/cryptbridge-v2/internal/access"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

// The second step of the sign-in (0.55, the user's wish; the rules are in
// access/step.go): for every account and for the owner, off until someone
// switches it on. It is asked for on other devices only. Whoever sits at the
// computer itself needs the master password alone, there the owner can also
// switch it off again without a code when the phone is gone (or with
// "cryptbridge-v2 2fa off", control.go).
//
// A page that sent the right password without a code gets needsCode and
// asks for it. A device may be remembered for 30 days (a cookie per account).

const (
	deviceCookie = "cb2_device_"    // and the id of the account, or "owner"
	pendingTime  = 15 * time.Minute // to scan the picture and type the first code
)

// stepAnswer is the part of a sign-in for the second step.
type stepAnswer struct {
	Code  string `json:"code"`
	Trust bool   `json:"trust"` // do not ask this device again for 30 days
}

// secondSteps are the ones being set up, by account ("" the owner).
type secondSteps struct {
	mu      sync.Mutex
	pending map[string]pendingStep
	// checking lets one code be checked after the other, so the brakes
	// count also when many are sent at the same moment.
	checking sync.Mutex
}

type pendingStep struct {
	secret string
	since  time.Time
}

func deviceCookieName(id string) string {
	if id == "" {
		id = "owner"
	}
	return deviceCookie + id
}

// farKey marks a request of the owner from another device.
type farKey struct{}

func fromFar(r *http.Request) bool {
	far, _ := r.Context().Value(farKey{}).(bool)
	return far
}

func errTooMany(wait time.Duration) error {
	return userr.New(http.StatusTooManyRequests, "Too many wrong tries.", "Wait {seconds} seconds, then try again.").
		With("seconds", strconv.Itoa(int(wait.Seconds())+1))
}

func errBadCode(status int) error {
	return userr.New(status, "The code is not right, or it was used already.", "Wait for the next one in the app, or take a spare code.")
}

// checkCode takes a code of id, slowed down by the brakes after wrong ones.
func (s *Server) checkCode(id, code string, status int, brakes ...*brake) error {
	s.steps.checking.Lock()
	defer s.steps.checking.Unlock()
	for _, b := range brakes {
		if d := b.wait(); d > 0 {
			return errTooMany(d)
		}
	}
	err := s.app.CheckCode(id, code)
	if errors.Is(err, access.ErrWrongCode) {
		for _, b := range brakes {
			b.failed()
		}
		return errBadCode(status)
	}
	return err
}

// secondStep is what a sign-in with the right password still has to pass.
// It answers the request itself when it does not go on: refused is the line
// of the log fail2ban counts.
func (rm *remote) secondStep(w http.ResponseWriter, r *http.Request, id string, a stepAnswer, refused string, brakes ...*brake) bool {
	st, err := rm.s.app.StepInfo(id)
	if err != nil {
		rm.s.fail(w, r, err)
		return false
	}
	if !st.On {
		return true
	}
	if c, err := r.Cookie(deviceCookieName(id)); err == nil && rm.s.app.KnowsDevice(id, c.Value) {
		return true
	}
	if access.Digits(a.Code) == "" {
		writeJSON(w, map[string]bool{"needsCode": true})
		return false
	}
	if err := rm.s.checkCode(id, a.Code, http.StatusUnauthorized, brakes...); err != nil {
		if userr.Status(err) == http.StatusUnauthorized {
			rm.s.log.Warn(refused, "client", rm.client(r), "why", "code")
		}
		rm.s.fail(w, r, err)
		return false
	}
	if a.Trust {
		token, err := rm.s.app.TrustDevice(id)
		if err != nil { // signed in all the same, only asked again next time
			rm.s.log.Warn("device could not be remembered", "err", err)
			return true
		}
		http.SetCookie(w, &http.Cookie{Name: deviceCookieName(id), Value: token, Path: "/", HttpOnly: true, Secure: rm.secure(r),
			SameSite: http.SameSiteStrictMode, MaxAge: int(access.TrustTime / time.Second)})
	}
	return true
}

// apiSecondState says how the second step of the sender stands.
func (s *Server) apiSecondState(w http.ResponseWriter, r *http.Request) {
	sender := whoOf(r)
	st, err := s.app.StepInfo(sender.accountID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := map[string]any{"step": st, "owner": sender.owner}
	if sender.owner {
		s.mu.Lock()
		rm := s.remote
		s.mu.Unlock()
		// Without it nobody signs in with the master password from outside.
		out["far"], out["here"] = rm != nil && rm.opt.Owner, !fromFar(r)
	} else {
		out["players"] = s.app.Players(sender.account)
	}
	writeJSON(w, out)
}

// ownPassword checks the password of the sender again, before the second
// step changes. Wrong is 403: a 401 would lock the page.
func (s *Server) ownPassword(r *http.Request, password string) (brakes []*brake, err error) {
	sender := whoOf(r)
	if sender.owner {
		brakes = []*brake{s.brake}
	} else {
		s.mu.Lock()
		rm := s.remote
		s.mu.Unlock()
		brakes = []*brake{rm.brakes.get("name:" + strings.ToLower(sender.account.Name)), rm.brakes.get("addr:" + rm.client(r))}
	}
	for _, b := range brakes {
		if d := b.wait(); d > 0 {
			return nil, errTooMany(d)
		}
	}
	ok := false
	if sender.owner {
		err := s.app.Unlock(password)
		if err != nil && userr.Status(err) != http.StatusUnauthorized {
			return nil, err
		}
		ok = err == nil
	} else {
		ok = access.CheckPassword(sender.account.Hash, password)
	}
	if !ok {
		for _, b := range brakes {
			b.failed()
		}
		return nil, userr.New(http.StatusForbidden, "Wrong password.", "Check the keyboard layout and Caps Lock.")
	}
	return brakes, nil
}

// apiSecond changes the second step of the sender. What: "begin" (with the
// password, and a secret of one's own if wanted: the secret with its picture), "on" (with the first code: the
// spare codes), "off" and "spare" (with the password and a code), "forget"
// (every device is asked for a code again).
func (s *Server) apiSecond(w http.ResponseWriter, r *http.Request) {
	var req struct {
		What     string `json:"what"`
		Password string `json:"password"`
		Code     string `json:"code"`
		Secret   string `json:"secret"` // begin: a key of one's own, "" makes a new one
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := s.changeSecond(w, r, req.What, req.Password, req.Code, req.Secret)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, out)
}

func (s *Server) changeSecond(w http.ResponseWriter, r *http.Request, what, password, code, own string) (map[string]any, error) {
	sender := whoOf(r)
	id := sender.accountID()
	st, err := s.app.StepInfo(id)
	if err != nil {
		return nil, err
	}
	changed := userr.New(http.StatusConflict, "This was changed on another page.", "Reload the page.")
	switch what {
	case "begin":
		if st.On {
			return nil, changed
		}
		if _, err := s.ownPassword(r, password); err != nil {
			return nil, err
		}
		secret, err := access.NewSecret()
		if own != "" {
			if secret, err = access.OwnSecret(own); err != nil {
				return nil, userr.New(http.StatusBadRequest, "This key cannot be used.", "It has at least 16 characters (best 16 or 32), only the letters A to Z and the digits 2 to 7, and is for codes of six digits that change every 30 seconds.")
			}
		}
		if err != nil {
			return nil, err
		}
		link := access.StepLink(secret, "CryptBridge-v2", stepName(sender, r.Host))
		picture, err := qrPicture(link)
		if err != nil {
			return nil, err
		}
		s.steps.mu.Lock()
		if s.steps.pending == nil {
			s.steps.pending = map[string]pendingStep{}
		}
		s.steps.pending[id] = pendingStep{secret: secret, since: time.Now()}
		s.steps.mu.Unlock()
		return map[string]any{"secret": secret, "link": link, "picture": picture}, nil
	case "on":
		s.steps.mu.Lock()
		p := s.steps.pending[id]
		s.steps.mu.Unlock()
		if p.secret == "" || time.Since(p.since) > pendingTime {
			return nil, userr.New(http.StatusConflict, "That took too long.", "Close this and begin again.")
		}
		codes, err := s.app.StartStep(id, p.secret, code)
		if errors.Is(err, access.ErrWrongCode) {
			return nil, errBadCode(http.StatusForbidden)
		}
		if err != nil {
			return nil, err
		}
		s.steps.mu.Lock()
		delete(s.steps.pending, id)
		s.steps.mu.Unlock()
		return map[string]any{"codes": codes}, s.onlyThisDevice(w, r)
	case "off", "spare":
		if !st.On {
			return nil, changed
		}
		if what == "off" && st.Must {
			return nil, userr.New(http.StatusForbidden, "The owner of the program wants a second step for this account.", "Ask them to change that.")
		}
		brakes, err := s.ownPassword(r, password)
		if err != nil {
			return nil, err
		}
		// At the computer itself the owner needs no code: the way back when
		// the phone is gone.
		if !sender.owner || fromFar(r) {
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
		if what == "spare" {
			codes, err := s.app.NewSpareCodes(id)
			return map[string]any{"codes": codes}, err
		}
		if err := s.app.EndStep(id); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, s.onlyThisDevice(w, r)
	case "forget":
		return map[string]any{"ok": true}, s.app.ForgetDevices(id)
	}
	return nil, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page.")
}

// onlyThisDevice signs every other device of the sender out, this one gets
// a new session.
func (s *Server) onlyThisDevice(w http.ResponseWriter, r *http.Request) error {
	sender := whoOf(r)
	if sender.owner {
		s.sessions.endAll()
		return s.sessions.start(w, fromFar(r))
	}
	s.mu.Lock()
	rm := s.remote
	s.mu.Unlock()
	acc, ok := s.app.Account(sender.account.ID) // as it is now: its stamp is new
	if !ok {
		return errNotShared()
	}
	return rm.sessions.start(w, acc, rm.secure(r))
}

// stepName is what the app on the phone calls the entry.
func stepName(sender who, host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if sender.owner {
		return "Master (" + host + ")"
	}
	return sender.account.Name + " (" + host + ")"
}

// qrPicture draws the text as an SVG, dark on white in every theme.
func qrPicture(text string) (string, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", fmt.Errorf("draw the QR code: %w", err)
	}
	const quiet = 4 // the white edge a camera needs
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %[1]d %[1]d" shape-rendering="crispEdges"><path fill="#fff" d="M0 0h%[1]dv%[1]dH0z"/><path fill="#000" d="`, c.Size+2*quiet)
	for y := range c.Size {
		for x := range c.Size {
			if c.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}

// playerAccount is whose streaming passwords a request changes: the owner
// names the account, everyone else has only the own ones.
func playerAccount(r *http.Request, asked string) string {
	if sender := whoOf(r); !sender.owner {
		return sender.account.ID
	}
	return asked
}

func (s *Server) apiAddPlayer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Account string `json:"account"`
		Name    string `json:"name"`
		Days    int    `json:"days"` // 0: for good
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if req.Days < 0 || req.Days > 3650 {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	pw, err := s.app.AddPlayer(playerAccount(r, req.Account), req.Name, req.Days)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]string{"password": pw})
}

func (s *Server) apiRemovePlayer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Account string `json:"account"`
		ID      string `json:"id"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.RemovePlayer(playerAccount(r, req.Account), req.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
