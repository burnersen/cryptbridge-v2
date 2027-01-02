// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"

	"github.com/burnersen/CryptCentral/internal/access"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// The second step of the sign-in (0.55, the user's wish; the rules are in
// access/step.go): for every account and for the owner, off until someone
// switches it on. It is asked for on other devices only. Whoever sits at the
// computer itself needs the master password alone, there the owner can also
// switch it off again without a code when the phone is gone (or with
// "cryptcentral 2fa off", control.go).
//
// A page that sent the right password without a code gets needsCode and
// asks for it. A device may be remembered for 30 days (a cookie per account).

const (
	deviceCookie = "cc_device_"     // and the id of the account, or "owner"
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

func errBadCode(status int) error {
	return userr.New(status, "The code is not right, or it was used already.", "Wait for the next one in the app, or take a spare code.")
}

// checkCode takes a code of id after the right password (pass). A wrong one
// counts like a wrong password (access/gate.go).
func (s *Server) checkCode(pass *access.GatePass, id, code string, status int) error {
	var err error
	spare := len(access.Digits(code)) == access.SpareDigits
	wait := pass.Code(spare, func() bool {
		err = s.app.CheckCode(id, code)
		return !errors.Is(err, access.ErrWrongCode)
	})
	switch {
	case wait > 0:
		pass.Undo()
		return errTooMany(wait)
	case errors.Is(err, access.ErrWrongCode):
		pass.Wrong()
		return errBadCode(status)
	case err != nil: // none was typed, for example
		pass.Undo()
	}
	return err
}

// secondStep is what a sign-in with the right password still has to pass.
// It answers the request itself when it does not go on.
func (rm *remote) secondStep(w http.ResponseWriter, r *http.Request, id string, a stepAnswer, pass *access.GatePass) bool {
	st, err := rm.s.app.StepInfo(id)
	if err != nil {
		pass.Undo()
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
		pass.Undo() // not wrong, but it proved nothing either
		rm.s.tally.NoCode(rm.line(r, id, true), tallyWho(id))
		writeJSON(w, map[string]bool{"needsCode": true})
		return false
	}
	if err := rm.s.checkCode(pass, id, a.Code, http.StatusUnauthorized); err != nil {
		if userr.Status(err) == http.StatusUnauthorized {
			rm.s.tally.WrongCode(rm.line(r, id, true), tallyWho(id))
			rm.s.log.Warn("wrong code from another device, after the right password", "client", rm.client(r))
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
	keys, err := s.app.Passkeys(sender.accountID())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// host: the name a new passkey would be for, "" where there are none.
	out := map[string]any{"step": st, "owner": sender.owner, "passkeys": keys, "host": s.hostOfPasskeys(r)}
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
// step changes. Wrong is 403: a 401 would lock the page. The caller ends the
// pass: Right, or what checkCode says.
func (s *Server) ownPassword(r *http.Request, password string) (*access.GatePass, error) {
	sender := whoOf(r)
	name := ownerTries
	if !sender.owner {
		name = accountTries(sender.account.Name)
	}
	pass, wait := s.gate.Enter(s.ownLine(r), name)
	if wait > 0 {
		return nil, errTooMany(wait)
	}
	err := tryOn(r, pass, func() error {
		if sender.owner {
			return s.app.Unlock(password)
		}
		if !access.CheckPassword(sender.account.Hash, password) {
			return userr.New(http.StatusUnauthorized, "Wrong password.", "")
		}
		return nil
	})
	if err != nil && userr.Status(err) == http.StatusUnauthorized {
		return nil, userr.New(http.StatusForbidden, "Wrong password.", "Check the keyboard layout and Caps Lock.")
	}
	return pass, err
}

// apiSecond changes the second step of the sender. What: "begin" (with the
// password: a new secret with its picture), "own" (another secret in its
// place), "on" (with the first code: the spare codes), "off" and
// "spare" (with the password and a code), "forget" (every device is asked
// for a code again).
func (s *Server) apiSecond(w http.ResponseWriter, r *http.Request) {
	var req secondRequest
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := s.changeSecond(w, r, req)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, out)
}

type secondRequest struct {
	What     string `json:"what"`
	Password string `json:"password"`
	Code     string `json:"code"`
	// own: the secret that is offered now, and the user's own one as a text
	// or a picture of its QR code (none of the two: a new one is made).
	Was     string `json:"was"`
	Secret  string `json:"secret"`
	Picture []byte `json:"picture"`
}

func (s *Server) changeSecond(w http.ResponseWriter, r *http.Request, req secondRequest) (map[string]any, error) {
	what, password, code := req.What, req.Password, req.Code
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
		pass, err := s.ownPassword(r, password)
		if err != nil {
			return nil, err
		}
		pass.Right()
		secret, err := access.NewSecret()
		if err != nil {
			return nil, err
		}
		return s.offerStep(sender, r.Host, secret, time.Now())
	case "own":
		if st.On {
			return nil, changed
		}
		// The password was asked for when it began. Only the page that shows
		// the secret of now may put another one in its place.
		p := s.pendingStep(id)
		if p.secret == "" || subtle.ConstantTimeCompare([]byte(p.secret), []byte(req.Was)) != 1 {
			return nil, errTookTooLong()
		}
		secret, err := ownSecret(req.Secret, req.Picture)
		if err != nil {
			return nil, err
		}
		return s.offerStep(sender, r.Host, secret, p.since)
	case "on":
		p := s.pendingStep(id)
		if p.secret == "" {
			return nil, errTookTooLong()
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
		pass, err := s.ownPassword(r, password)
		if err != nil {
			return nil, err
		}
		// At the computer itself the owner needs no code: the way back when
		// the phone is gone.
		if !sender.owner || fromFar(r) {
			err := s.checkCode(pass, id, code, http.StatusForbidden)
			if errors.Is(err, access.ErrNeedsCode) {
				return nil, userr.New(http.StatusBadRequest, "The code is missing.", "Type the code of the app, or a spare code.")
			}
			if err != nil {
				return nil, err
			}
		}
		pass.Right()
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

func errTookTooLong() error {
	return userr.New(http.StatusConflict, "That took too long.", "Close this and begin again.")
}

// pendingStep is the second step being set up; without a secret there is
// none, or its time is over.
func (s *Server) pendingStep(id string) pendingStep {
	s.steps.mu.Lock()
	defer s.steps.mu.Unlock()
	p := s.steps.pending[id]
	if time.Since(p.since) > pendingTime {
		return pendingStep{}
	}
	return p
}

// offerStep shows a secret as a picture and a text. It counts only once its
// first code came.
func (s *Server) offerStep(sender who, host, secret string, since time.Time) (map[string]any, error) {
	link := access.StepLink(secret, "CryptCentral", stepName(sender, host))
	picture, err := qrPicture(link)
	if err != nil {
		return nil, err
	}
	s.steps.mu.Lock()
	defer s.steps.mu.Unlock()
	if s.steps.pending == nil {
		s.steps.pending = map[string]pendingStep{}
	}
	s.steps.pending[sender.accountID()] = pendingStep{secret: secret, since: since}
	return map[string]any{"secret": secret, "link": link, "picture": picture}, nil
}

// ownSecret is the key the user gave, or a new one when nothing was given.
func ownSecret(typed string, picture []byte) (string, error) {
	if len(picture) > 0 {
		var err error
		if typed, err = access.ReadQR(picture); err != nil {
			return "", userr.Wrap(err, http.StatusBadRequest, "No QR code was found in the picture.", "Take one on which the whole QR code is sharp and large, or type the text.")
		}
	} else if typed == "" {
		return access.NewSecret()
	}
	secret, err := access.OwnSecret(typed)
	switch {
	case errors.Is(err, access.ErrManySecrets):
		return "", userr.Wrap(err, http.StatusBadRequest, "This QR code holds several entries.", "Choose only one entry in the app when you make it.")
	case err != nil && len(picture) > 0:
		return "", userr.Wrap(err, http.StatusBadRequest, "This QR code is not for 2FA.", "It has to be the one a program shows when 2FA is switched on, for codes of six digits that change every 30 seconds.")
	case err != nil:
		return "", userr.Wrap(err, http.StatusBadRequest, "This text cannot be used.", "It has at least 16 characters (best 16 or 32), only the letters A to Z and the digits 2 to 7, and is for codes of six digits that change every 30 seconds.")
	}
	return secret, nil
}

// onlyThisDevice signs every other device of the sender out, this one gets
// a new session.
func (s *Server) onlyThisDevice(w http.ResponseWriter, r *http.Request) error {
	sender := whoOf(r)
	if sender.owner {
		s.sessions.endAll()
		return s.startOwner(w, fromFar(r))
	}
	s.mu.Lock()
	rm := s.remote
	s.mu.Unlock()
	acc, ok := s.app.Account(sender.account.ID) // as it is now: its stamp is new
	if !ok {
		return errNotShared()
	}
	return rm.startAccount(w, r, acc)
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
