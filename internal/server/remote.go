// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Access from other devices: a second address (setting remoteAddress) for
// the TV, the phone, a PC in the network, or a reverse proxy such as Caddy
// on a server. Nobody gets in there with the master password: people sign
// in with an account (package access) the owner made on this computer.
// Users only watch what is ticked for them, administrators also change
// files. What only the owner may do (settings, cloud connections, vaults,
// drives, accounts, the master password, ending the program) does not
// exist on this address at all.
//
// The checks, from the outside in:
//
//   - Host: an IP address (a LAN address cannot be used for DNS
//     rebinding) or one of the host names in remoteHosts.
//   - Every POST must come from the page itself: its Origin is the address
//     it was sent to; and it must be JSON (requireJSON).
//   - The session cookie of an account: HttpOnly, SameSite=Strict, Secure
//     over HTTPS; kept as SHA-256 only, ends after 30 days without use,
//     when the account is removed or its password changes.
//   - Wrong passwords cost time, never the way in (tries.go).
//   - The routes of an account: users read and watch, and every vault,
//     folder and file is checked against the ticks of the account.
//   - WebDAV for players and file apps at /dav/ (dav.go): HTTP Basic with
//     the same accounts, and refused from other web pages.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/webdav"

	"github.com/burnersen/CryptCentral/internal/access"
	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/userr"
)

const (
	accountCookie = "cc_account"
	// accountIdle: a TV or phone stays signed in while it is used at least
	// once a month.
	accountIdle = 30 * 24 * time.Hour
)

// RemoteOptions are the settings of the access from other devices.
type RemoteOptions struct {
	// Hosts are the host names the access answers to (besides IP
	// addresses), e.g. the name of a server behind Caddy.
	Hosts []string
	// TrustProxy: requests from this computer itself come through a
	// reverse proxy (Caddy); its X-Forwarded-Proto and X-Forwarded-For
	// tell the scheme and the address of the device.
	TrustProxy bool
	// Owner: the owner signs in with the master password here too and gets
	// the whole page, but only over HTTPS (a server without a screen).
	Owner bool
}

// who is who sent a request: the owner (the page on this computer, with
// the master password) or an account.
type who struct {
	owner   bool
	account access.Account
	reading bool // a video player with a streaming password: never changes anything
}

type whoKey struct{}

func withWho(r *http.Request, w who) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), whoKey{}, w))
}

// whoOf returns who sent r. A request without one is nobody: no owner, an
// account without rights.
func whoOf(r *http.Request) who {
	w, _ := r.Context().Value(whoKey{}).(who)
	return w
}

// accountID is "" for the owner, else the id of the account.
func (w who) accountID() string {
	if w.owner {
		return ""
	}
	return w.account.ID
}

// sees reports whether the sender may see file or folder p of the vault.
func (w who) sees(vault, p string) bool {
	if app.IsDisk(vault) && !w.owner && !w.account.Admin {
		return false // whatever a rule says
	}
	return w.owner || (w.account.ID != "" && w.account.Allowed(vault, p))
}

// reaches reports whether the sender may go into folder p.
func (w who) reaches(vault, p string) bool {
	if app.IsDisk(vault) && !w.owner && !w.account.Admin {
		return false
	}
	return w.owner || (w.account.ID != "" && w.account.Reachable(vault, p))
}

func errNotShared() error {
	return userr.New(http.StatusNotFound, "This was not found.", "It may not be shared with you. Ask the owner of the program.")
}

// accountSessions are the signed-in devices, by the hash of their token.
type accountSessions struct {
	mu     sync.Mutex
	byHash map[string]accountSession
	now    func() time.Time
}

type accountSession struct {
	account string
	stamp   string // of the account when the session began (access.Account.Stamp)
	last    time.Time
}

func newAccountSessions() *accountSessions {
	return &accountSessions{byHash: map[string]accountSession{}, now: time.Now}
}

func (s *accountSessions) start(w http.ResponseWriter, acc access.Account, secure bool) error {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	token := hex.EncodeToString(b)
	s.mu.Lock()
	s.byHash[hashToken(token)] = accountSession{account: acc.ID, stamp: acc.Stamp(), last: s.now()}
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: accountCookie, Value: token, Path: "/", HttpOnly: true, Secure: secure,
		SameSite: http.SameSiteStrictMode, MaxAge: int(accountIdle / time.Second)})
	return nil
}

// find returns the account of the request's session; lookup gives the
// account as it is now. A removed account, a changed password and a second
// step switched on or off end the session.
func (s *accountSessions) find(r *http.Request, lookup func(id string) (access.Account, bool)) (access.Account, bool) {
	c, err := r.Cookie(accountCookie)
	if err != nil {
		return access.Account{}, false
	}
	h := hashToken(c.Value)
	s.mu.Lock()
	sess, ok := s.byHash[h]
	s.mu.Unlock()
	if !ok {
		return access.Account{}, false
	}
	acc, found := lookup(sess.account)
	if !found || acc.Stamp() != sess.stamp || s.now().Sub(sess.last) > accountIdle {
		s.mu.Lock()
		delete(s.byHash, h)
		s.mu.Unlock()
		return access.Account{}, false
	}
	s.mu.Lock()
	sess.last = s.now()
	s.byHash[h] = sess
	s.mu.Unlock()
	return acc, true
}

func (s *accountSessions) end(w http.ResponseWriter, r *http.Request, secure bool) {
	if c, err := r.Cookie(accountCookie); err == nil {
		s.mu.Lock()
		delete(s.byHash, hashToken(c.Value))
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: accountCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
}

// remote is the access from other devices.
type remote struct {
	s        *Server
	opt      RemoteOptions
	sessions *accountSessions
	owner    http.Handler      // the owner's page, with Owner (owner.go)
	davAuth  *davAuth          // WebDAV sign-ins checked a moment ago (dav.go)
	locks    webdav.LockSystem // WebDAV locks of file apps
}

// hostOK lets IP addresses and the configured host names through.
func (rm *remote) hostOK(host string) bool {
	h := host
	if x, _, err := net.SplitHostPort(host); err == nil {
		h = x
	}
	h = strings.TrimSuffix(strings.Trim(h, "[]"), ".")
	if _, err := netip.ParseAddr(h); err == nil {
		return true
	}
	for _, name := range rm.opt.Hosts {
		if strings.EqualFold(h, name) {
			return true
		}
	}
	return false
}

// fromProxy reports whether r came through the trusted reverse proxy on
// this computer.
func (rm *remote) fromProxy(r *http.Request) bool {
	if !rm.opt.TrustProxy {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// secure reports whether the device talks HTTPS with us (or the proxy).
func (rm *remote) secure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return rm.fromProxy(r) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// client is the address of the device, for its line (tries.go) and the log.
func (rm *remote) client(r *http.Request) string {
	if rm.fromProxy(r) {
		if f := r.Header.Get("X-Forwarded-For"); f != "" {
			parts := strings.Split(f, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// sameOrigin: a POST must come from the page at the address it was sent
// to.
func (rm *remote) sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" || o == "null" {
		return r.Header.Get("Sec-Fetch-Site") == "same-origin"
	}
	scheme := "http://"
	if rm.secure(r) {
		scheme = "https://"
	}
	return strings.EqualFold(o, scheme+r.Host)
}

// RemoteHandler is the page for other devices.
func (s *Server) RemoteHandler(opt RemoteOptions) http.Handler {
	rm := &remote{s: s, opt: opt, sessions: newAccountSessions(), davAuth: newDavAuth(), locks: webdav.NewMemLS()}
	s.mu.Lock()
	s.remote = rm
	s.mu.Unlock()
	mux := http.NewServeMux()
	if opt.Owner {
		rm.owner = s.ownerMux()
		mux.HandleFunc("POST /api/owner/unlock", requireJSON(rm.apiOwnerUnlock))
	}
	mux.HandleFunc("GET /{$}", s.servePage)
	mux.HandleFunc("GET /assets/{file}", s.serveAsset)
	mux.HandleFunc("GET /manifest.webmanifest", s.serveAsset)
	mux.HandleFunc("GET /sw.js", s.serveAsset)
	mux.HandleFunc("GET /stream/", s.serveStream)
	iconRoutes(mux)
	mux.HandleFunc("/dav/", rm.serveDAV)
	mux.HandleFunc("/dav", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			http.Redirect(w, r, "/dav/", http.StatusMovedPermanently)
			return
		}
		r.URL.Path = "/dav/"
		rm.serveDAV(w, r)
	})
	mux.HandleFunc("GET /api/state", rm.apiState)
	mux.HandleFunc("POST /api/account/signin", requireJSON(rm.apiSignIn))
	mux.HandleFunc("POST /api/account/signout", requireJSON(rm.apiSignOut))
	mux.HandleFunc("POST /api/passkey", requireJSON(rm.apiPasskeySignIn))
	// Also for an account that has to set its second step up first.
	mux.HandleFunc("GET /api/second", rm.signedIn(s.apiSecondState))
	mux.HandleFunc("POST /api/second", rm.signedIn(requireJSON(s.apiSecond)))

	// Every account: read and watch, checked against its ticks.
	for pattern, h := range map[string]http.HandlerFunc{
		"GET /api/vaults":            rm.apiVaults,
		"GET /api/servers":           s.apiServers,
		"GET /api/look":              s.apiLook,
		"POST /api/look":             requireJSON(s.apiSetLook),
		"GET /api/list":              s.apiList,
		"GET /api/changes":           s.apiChanges,
		"GET /api/search":            s.apiSearch,
		"GET /api/searches":          s.apiSearches,
		"POST /api/searches":         requireJSON(s.apiSetSearches),
		"GET /api/places":            s.apiPlaces,
		"POST /api/places":           requireJSON(s.apiSetPlaces),
		"POST /api/refresh":          requireJSON(s.apiRefresh),
		"POST /api/open":             requireJSON(s.apiOpen),
		"POST /api/link":             requireJSON(s.apiLink),
		"POST /api/probe":            requireJSON(s.apiProbe),
		"GET /api/ffmpeg":            s.apiFFmpeg,
		"GET /api/text":              s.apiText,
		"POST /api/passkeys":         requireJSON(s.apiPasskeys),
		"POST /api/players/add":      requireJSON(s.apiAddPlayer),
		"POST /api/players/remove":   requireJSON(s.apiRemovePlayer),
		"GET /api/thumb":             s.apiThumb,
		"POST /api/tries":            requireJSON(s.apiTries),
		"POST /api/overview":         requireJSON(s.apiOverview),
		"POST /api/overview/picture": requireJSON(s.apiOverviewPicture),
		"POST /api/lengths":          requireJSON(s.apiLengths),
		"POST /api/position":         requireJSON(s.apiPosition),
		"GET /api/continue":          s.apiContinue,
		"POST /api/continue/hide":    requireJSON(s.apiContinueHide),
		"POST /api/continue/clear":   requireJSON(s.apiContinueClear),
	} {
		mux.HandleFunc(pattern, rm.needAccount(false, h))
	}
	// Administrators: also change files (they see everything).
	for pattern, h := range map[string]http.HandlerFunc{
		"POST /api/files/mkdir":       requireJSON(s.apiMkdir),
		"POST /api/files/rename":      requireJSON(s.apiRename),
		"POST /api/files/names/list":  requireJSON(s.apiCleanList),
		"POST /api/files/names/look":  requireJSON(s.apiCleanNames),
		"POST /api/files/names/apply": requireJSON(s.apiCleanApply),
		"POST /api/doubles":           requireJSON(s.apiDoubles),
		"POST /api/doubles/look":      requireJSON(s.apiDoublesLook),
		"POST /api/files/transfer":    requireJSON(s.apiTransfer),
		"POST /api/files/trash":       requireJSON(s.apiTrash),
		"POST /api/files/delete":      requireJSON(s.apiDelete),
		"POST /api/files/zip":         requireJSON(s.apiZip),
		"POST /api/files/info":        requireJSON(s.apiInfo),
		"POST /api/files/sizes":       requireJSON(s.apiSizes),
		"POST /api/files/mp4":         requireJSON(s.apiMP4),
		"POST /api/mp4/look":          requireJSON(s.apiMP4Look),
		"POST /api/mp4/start":         requireJSON(s.apiMP4Start),
		"POST /api/files/cut":         requireJSON(s.apiCut),
		"POST /api/files/cut/keys":    requireJSON(s.apiCutKeys),
		"POST /api/thumbs/clear":      requireJSON(s.apiThumbsClear),
		"POST /api/thumbs/pick":       requireJSON(s.apiThumbPick),
		"GET /api/overview/settings":  s.apiOverviewSettings,
		"POST /api/overview/settings": requireJSON(s.apiSetOverviewSettings),
		"POST /api/overview/preview":  requireJSON(s.apiOverviewPreview),
		"POST /api/overview/start":    requireJSON(s.apiOverviewStart),
		"POST /api/overview/save":     requireJSON(s.apiOverviewSave),
		"POST /api/ffmpeg/install":    requireJSON(s.apiFFmpegInstall),
		"GET /api/shrink/settings":    s.apiShrinkSettings,
		"POST /api/shrink/settings":   requireJSON(s.apiSetShrinkSettings), // 0.36.1, the user's wish
		"POST /api/shrink/look":       requireJSON(s.apiShrinkLook),
		"POST /api/shrink/start":      requireJSON(s.apiShrinkStart),
		"POST /api/repair/look":       requireJSON(s.apiRepairLook),
		"POST /api/repair/start":      requireJSON(s.apiRepairStart),
		"POST /api/files/fetch":       requireJSON(s.apiFetch),
		"POST /api/files/fetch/look":  requireJSON(s.apiFetchLook),
		"POST /api/files/fetch/check": requireJSON(s.apiFetchCheck),
		"GET /api/ytdlp":              s.apiYtDlp,
		"GET /api/logins":             s.apiLogins, // 0.50, the user's wish, as the word list and the uploads of /api/space
		"POST /api/logins":            requireJSON(s.apiSaveLogins),
		"POST /api/logins/delete":     requireJSON(s.apiDeleteLogin),
		"GET /api/files/names/words":  s.apiNameWords,
		"POST /api/files/names/words": requireJSON(s.apiSetNameWords),
		"PUT /api/upload":             s.apiUpload,
		"GET /api/upload/part":        s.apiPartState,
		"PUT /api/upload/part":        s.apiPartPut,
		"POST /api/upload/finish":     requireJSON(s.apiPartFinish),
		"POST /api/upload/forget":     requireJSON(s.apiPartForget),
		"GET /api/jobs":               s.apiJobs,
		"GET /api/space":              rm.apiSpace,
		"GET /api/disks":              s.apiDisks, // 0.60, the user's choice
		"GET /api/disks/search":       s.apiDiskSearch,
		"POST /api/disks/check":       requireJSON(s.apiCheckDisks),
		"POST /api/vaults/count":      requireJSON(rm.apiCount),
		"POST /api/vaults/count/stop": requireJSON(rm.apiCountStop),
		"POST /api/jobs/cancel":       requireJSON(s.apiCancelJob),
		"POST /api/jobs/finish":       requireJSON(s.apiFinishJob),
		"POST /api/jobs/pause":        requireJSON(s.apiPauseJob),
		"POST /api/jobs/clear":        requireJSON(s.apiClearJobs),
	} {
		mux.HandleFunc(pattern, rm.needAccount(true, h))
	}
	return renewCookies(rm.wrap(securityHeaders(mux)), rm.secure)
}

// wrap checks the host and the origin of every request.
func (rm *remote) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !rm.hostOK(r.Host) {
			http.Error(w, "Forbidden: unknown host name.", http.StatusForbidden)
			return
		}
		// WebDAV (players, file apps) checks its requests itself (dav.go).
		dav := r.URL.Path == davPrefix || strings.HasPrefix(r.URL.Path, davPrefix+"/")
		if !dav && r.Method != http.MethodGet && r.Method != http.MethodHead && !rm.sameOrigin(r) {
			http.Error(w, "Forbidden: not sent by this page.", http.StatusForbidden)
			return
		}
		if rm.ownerHere(r) && !dav {
			rm.owner.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), farKey{}, true)))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// needAccount lets a request through with a signed-in account, and with
// admin only an administrator's. An account that must have a second step
// and has none yet gets nothing.
func (rm *remote) needAccount(admin bool, next http.HandlerFunc) http.HandlerFunc {
	return rm.signedIn(func(w http.ResponseWriter, r *http.Request) {
		acc := whoOf(r).account
		if acc.Must && !acc.Step.On() {
			rm.s.fail(w, r, userr.New(http.StatusForbidden, "This account needs a second step (2FA) first.", "Reload the page and set it up."))
			return
		}
		if admin && !acc.Admin {
			rm.s.fail(w, r, userr.New(http.StatusForbidden, "Only administrators may change files.", ""))
			return
		}
		next(w, r)
	})
}

// signedIn lets a request through with the session of an account.
func (rm *remote) signedIn(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !rm.s.app.Unlocked() {
			rm.s.fail(w, r, userr.New(http.StatusServiceUnavailable, "The program is locked on its computer.", "Ask its owner to unlock it."))
			return
		}
		acc, ok := rm.sessions.find(r, rm.s.app.Account)
		if !ok {
			rm.s.fail(w, r, userr.New(http.StatusUnauthorized, "Please sign in.", ""))
			return
		}
		next(w, withWho(r, who{account: acc}))
	}
}

func (rm *remote) apiState(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"version": rm.s.opt.Version, "remote": true, "running": rm.s.app.Unlocked(), "signedIn": false,
		"owner": rm.opt.Owner && rm.secure(r)}
	if rm.s.app.Unlocked() {
		if acc, ok := rm.sessions.find(r, rm.s.app.Account); ok {
			out["signedIn"], out["name"], out["admin"] = true, acc.Name, acc.Admin
			out["mustStep"] = acc.Must && !acc.Step.On()
		}
		if host := rm.passkeyHost(r); host != "" {
			out["passkeys"] = rm.s.app.AnyPasskey(host, rm.opt.Owner)
		}
	}
	writeJSON(w, out)
}

func (rm *remote) apiSignIn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		Password string `json:"password"`
		stepAnswer
	}
	if err := readJSON(r, &req); err != nil {
		rm.s.fail(w, r, err)
		return
	}
	if !rm.s.app.Unlocked() {
		rm.s.fail(w, r, userr.New(http.StatusServiceUnavailable, "The program is locked on its computer.", "Ask its owner to unlock it."))
		return
	}
	id, have := rm.s.app.AccountID(req.Name)
	line := rm.line(r, id, have)
	pass, wait := rm.s.gate.Enter(line, accountTries(req.Name))
	if wait > 0 {
		rm.s.fail(w, r, errTooMany(wait))
		return
	}
	var acc access.Account
	err := tryOn(r, pass, func() error {
		var ok bool
		if acc, ok = rm.s.app.SignIn(req.Name, req.Password); !ok {
			return userr.New(http.StatusUnauthorized, "Wrong name or password.", "")
		}
		return nil
	})
	if err != nil {
		if userr.Status(err) == http.StatusUnauthorized {
			rm.s.tally.Wrong(line, id)
			rm.s.log.Warn("wrong name or password from another device", "client", rm.client(r))
		}
		rm.s.fail(w, r, err)
		return
	}
	if !rm.secondStep(w, r, acc.ID, req.stepAnswer, pass) {
		return
	}
	pass.Right()
	rm.s.tally.Right(line, acc.ID, false)
	if err := rm.startAccount(w, r, acc); err != nil {
		rm.s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The sign-in could not be finished.", "Try again."))
		return
	}
	rm.s.log.Info("signed in from another device", "account", acc.ID, "client", rm.client(r))
	writeJSON(w, map[string]any{"ok": true, "name": acc.Name, "admin": acc.Admin})
}

// startAccount signs this device in.
func (rm *remote) startAccount(w http.ResponseWriter, r *http.Request, acc access.Account) error {
	err := rm.sessions.start(w, acc, rm.secure(r))
	if err == nil {
		rm.s.setKnown(w, acc.ID, rm.secure(r))
	}
	return err
}

func (rm *remote) apiSignOut(w http.ResponseWriter, r *http.Request) {
	rm.sessions.end(w, r, rm.secure(r))
	writeJSON(w, map[string]bool{"ok": true})
}

// RemoteVault is what an account learns about a vault: its name, and
// whether it is a folder without encryption (where deleted files go).
type RemoteVault struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Plain bool   `json:"plain,omitempty"`
	Trash bool   `json:"trash,omitempty"`
}

// apiSpace gives an administrator how full every vault it reaches is and
// the space of its cloud or disk (0.29.12): the same figures the owner
// sees on the vault cards, and since 0.50 (the user's wish) the files on
// their way into it: whoever uploads sees when they are safe. Nothing of
// where a vault lies, its settings or what is watched from it.
func (rm *remote) apiSpace(w http.ResponseWriter, r *http.Request) {
	who := whoOf(r)
	out := []map[string]any{}
	for _, v := range rm.s.app.Status().Vaults {
		if !who.reaches(v.ID, "") {
			continue
		}
		out = append(out, map[string]any{"id": v.ID, "space": v.Space, "size": v.Size, "counting": v.Counting,
			"uploads": v.Uploads, "transfers": v.Transfers})
	}
	writeJSON(w, map[string]any{"vaults": out})
}

// apiCount lets an administrator count the size of a vault it reaches
// (0.33, the user's wish: the figures on the cards were the owner's last
// count). The count is the owner's: the whole vault, kept with it; an
// administrator saw that total before too. A count already running is
// not started twice (App.CountSize).
func (rm *remote) apiCount(w http.ResponseWriter, r *http.Request) {
	id, ok := rm.countVault(w, r)
	if !ok {
		return
	}
	if err := rm.s.app.CountSize(id); err != nil {
		rm.s.fail(w, r, err)
		return
	}
	rm.s.log.Info("size of a vault: count asked by an account", "vault", id, "account", whoOf(r).account.Name)
	writeJSON(w, map[string]bool{"ok": true})
}

func (rm *remote) apiCountStop(w http.ResponseWriter, r *http.Request) {
	id, ok := rm.countVault(w, r)
	if !ok {
		return
	}
	rm.s.app.CancelCount(id)
	writeJSON(w, map[string]bool{"ok": true})
}

// countVault reads the vault of a count request and checks that the
// sender reaches it.
func (rm *remote) countVault(w http.ResponseWriter, r *http.Request) (string, bool) {
	var req idRequest
	if err := readJSON(r, &req); err != nil {
		rm.s.fail(w, r, err)
		return "", false
	}
	if req.ID == "" || !whoOf(r).reaches(req.ID, "") {
		rm.s.fail(w, r, errNotShared())
		return "", false
	}
	return req.ID, true
}

func (rm *remote) apiVaults(w http.ResponseWriter, r *http.Request) {
	list, err := rm.s.app.Vaults()
	if err != nil {
		rm.s.fail(w, r, err)
		return
	}
	who := whoOf(r)
	out := []RemoteVault{}
	for _, v := range list {
		if who.reaches(v.ID, "") {
			out = append(out, RemoteVault{ID: v.ID, Name: v.Name, Plain: v.Plain, Trash: v.Trash})
		}
	}
	writeJSON(w, map[string]any{"vaults": out})
}
