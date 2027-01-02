// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "github.com/rclone/rclone/backend/crypt"
	_ "github.com/rclone/rclone/backend/drive"
	_ "github.com/rclone/rclone/backend/local"
	_ "github.com/rclone/rclone/backend/onedrive"
	_ "github.com/rclone/rclone/backend/pcloud"
	_ "github.com/rclone/rclone/backend/webdav"
	"github.com/rclone/rclone/fs/operations"

	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/vault"
)

const master = "a long master password"

// page is a running server and a browser with cookies.
type page struct {
	t      *testing.T
	srv    *Server
	app    *app.App
	dir    string
	base   string
	client *http.Client
}

// fakeAutostart stands in for the entry of the operating system.
type fakeAutostart struct{ on bool }

func (f *fakeAutostart) Enabled() (bool, error) { return f.on, nil }
func (f *fakeAutostart) Set(on bool) error      { f.on = on; return nil }

// indexDisks: the pages made now read their disk for the search.
var indexDisks bool

func start(t *testing.T) *page { return startWith(t, nil) }

func startWith(t *testing.T, auto Autostart) *page { return startIn(t, t.TempDir(), auto) }

// startIn starts the program on the data folder dir; with the folder of an
// earlier one it is a restart.
func startIn(t *testing.T, dir string, auto Autostart) *page {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	log := slog.New(slog.DiscardHandler)
	ctx, cancel := context.WithCancel(context.Background())
	// The disk of the tests is the folder of this one test.
	a := app.New(ctx, app.Options{DataDir: dir, CacheMax: 1 << 30, MountDir: filepath.Join(dir, "drives"), DiskRoot: filepath.Dir(t.TempDir()), IndexDisks: indexDisks}, log)
	s, err := New(Options{Port: port, DataDir: dir, Version: "test", Autostart: auto}, a, log)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go hs.Serve(l)
	t.Cleanup(func() {
		hs.Close()
		a.Close()
		cancel()
	})
	jar, _ := cookiejar.New(nil)
	return &page{t: t, srv: s, app: a, dir: dir, base: "http://127.0.0.1:" + strconv.Itoa(port), client: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
}

// enter opens the address with the key, as the browser does on start.
func (p *page) enter() {
	p.t.Helper()
	if code, _ := p.get(strings.TrimPrefix(p.srv.guard.URL(), p.base)); code != http.StatusOK {
		p.t.Fatalf("entering with the key: %d", code)
	}
}

func (p *page) get(path string) (int, []byte) {
	p.t.Helper()
	resp, err := p.client.Get(p.base + path)
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, body
}

func (p *page) post(path string, v any) (int, map[string]any) {
	p.t.Helper()
	raw, _ := json.Marshal(v)
	resp, err := p.client.Post(p.base+path, "application/json", bytes.NewReader(raw))
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (p *page) mustPost(path string, v any) map[string]any {
	p.t.Helper()
	code, out := p.post(path, v)
	if code != http.StatusOK {
		p.t.Fatalf("%s: %d %v", path, code, out)
	}
	return out
}

func (p *page) state() map[string]any {
	p.t.Helper()
	code, body := p.get("/api/state")
	var s map[string]any
	if code != http.StatusOK || json.Unmarshal(body, &s) != nil {
		p.t.Fatalf("state: %d %s", code, body)
	}
	return s
}

func TestGuardWantsKeyAndHost(t *testing.T) {
	p := start(t)
	if code, _ := p.get("/api/state"); code != http.StatusForbidden {
		t.Fatalf("without key: %d", code)
	}
	if code, body := p.get("/"); code != http.StatusForbidden || !strings.Contains(string(body), "CryptCentral") {
		t.Fatalf("page without key: %d", code)
	}
	p.enter()
	if s := p.state(); s["setup"] != true || s["unlocked"] != false {
		t.Fatalf("state %v", s)
	}
	// Another host name (DNS rebinding) is refused even with the cookie.
	req, _ := http.NewRequest("GET", p.base+"/api/state", nil)
	req.Host = "evil.example:" + strings.TrimPrefix(p.base, "http://127.0.0.1:")
	resp, err := p.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign host: %d", resp.StatusCode)
	}
	// Changing actions want JSON (a form of another site cannot send it).
	resp, err = p.client.Post(p.base+"/api/setup", "text/plain", strings.NewReader(`{"password":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("form post: %d", resp.StatusCode)
	}
}

func TestPageHasStrictHeadersAndAssets(t *testing.T) {
	p := start(t)
	p.enter()
	resp, err := p.client.Get(p.base + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe-inline") {
		t.Fatalf("CSP %q", csp)
	}
	if strings.Contains(string(body), "{{version}}") || !strings.Contains(string(body), "CryptCentral test") {
		t.Fatal("version not filled in")
	}
	for _, a := range []string{"/assets/app.js", "/assets/i18n.js", "/assets/style.css", "/manifest.webmanifest", "/sw.js", "/assets/icon-192.png"} {
		if code, _ := p.get(a); code != http.StatusOK {
			t.Errorf("%s: %d", a, code)
		}
	}
	if code, _ := p.get("/assets/nope.js"); code != http.StatusNotFound {
		t.Errorf("unknown asset: %d", code)
	}
}

// The whole way: master password, new vault, a film in it, list, play,
// remember the position, lock. Locking stops the page, never the film.
func TestVaultFlowAndLockKeepsStreams(t *testing.T) {
	p := start(t)
	p.enter()
	if code, out := p.post("/api/setup", map[string]string{"password": "short"}); code != http.StatusBadRequest {
		t.Fatalf("short master password: %d %v", code, out)
	}
	p.mustPost("/api/setup", map[string]string{"password": master})
	if s := p.state(); s["unlocked"] != true || s["setup"] != false {
		t.Fatalf("after setup: %v", s)
	}

	dir := filepath.Join(t.TempDir(), "Vault")
	keys := vault.Keys{Password: "vault password", Salt: "vault salt"}
	out := p.mustPost("/api/vaults/create", map[string]any{
		"name": "Films", "location": vault.Location{Path: dir}, "crypt": vault.DefaultCrypt(), "keys": keys, "profile": "films",
	})
	id := out["vault"].(map[string]any)["id"].(string)

	// Creating again in the same folder must be refused: it holds a vault now.
	if code, _ := p.post("/api/vaults/create", map[string]any{
		"name": "Again", "location": vault.Location{Path: dir}, "crypt": vault.DefaultCrypt(), "keys": keys, "profile": "films",
	}); code == http.StatusOK {
		t.Fatal("a second vault was created in a folder with a vault")
	}

	ctx := context.Background()
	f, err := vault.Open(ctx, "t", vault.Location{Path: dir}, vault.DefaultCrypt(), keys)
	if err != nil {
		t.Fatal(err)
	}
	film := strings.Repeat("0123456789", 5000)
	if _, err := operations.Rcat(ctx, f, "Films/Holiday.mp4", io.NopCloser(strings.NewReader(film)), time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	p.mustPost("/api/refresh", map[string]string{"id": id})

	code, body := p.get("/api/list?vault=" + id + "&path=Films")
	if code != http.StatusOK || !strings.Contains(string(body), `"Holiday.mp4"`) || !strings.Contains(string(body), `"kind":"video"`) {
		t.Fatalf("list: %d %s", code, body)
	}
	if code, body := p.get("/api/search?vault=" + id + "&path=&q=holi&deep=1"); code != http.StatusOK || !strings.Contains(string(body), "Films/Holiday.mp4") {
		t.Fatalf("search: %d %s", code, body)
	}
	if code, _ := p.get("/api/list?vault=" + id + "&path=../.."); code != http.StatusBadRequest {
		t.Fatalf("path out of the vault: %d", code)
	}

	stream := p.mustPost("/api/open", map[string]string{"vault": id, "path": "Films/Holiday.mp4"})["url"].(string)
	if code, got := p.get(stream); code != http.StatusOK || string(got) != film {
		t.Fatalf("stream: %d, %d bytes", code, len(got))
	}
	req, _ := http.NewRequest("GET", p.base+stream, nil)
	req.Header.Set("Range", "bytes=10-19")
	resp, err := p.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	part, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(part) != "0123456789" {
		t.Fatalf("range: %d %q", resp.StatusCode, part)
	}

	p.mustPost("/api/position", map[string]any{"vault": id, "path": "Films/Holiday.mp4", "position": 120, "duration": 3600})
	if code, body := p.get("/api/continue"); code != http.StatusOK || !strings.Contains(string(body), "Holiday.mp4") {
		t.Fatalf("continue: %d %s", code, body)
	}
	if pos := p.mustPost("/api/open", map[string]string{"vault": id, "path": "Films/Holiday.mp4"})["position"].(float64); pos != 120 {
		t.Fatalf("position %v, want 120", pos)
	}
	// The row of the film shows how far it was watched (0.29.14).
	if code, body := p.get("/api/list?vault=" + id + "&path=Films"); code != http.StatusOK || !strings.Contains(string(body), `"watched":{"position":120,"duration":3600,"seen":false}`) {
		t.Fatalf("list with the position: %d %s", code, body)
	}
	// Clearing "continue watching" keeps the position (0.29.14).
	p.mustPost("/api/continue/clear", map[string]any{})
	if code, body := p.get("/api/continue"); code != http.StatusOK || strings.Contains(string(body), "Holiday.mp4") {
		t.Fatalf("continue after clear: %d %s", code, body)
	}
	if pos := p.mustPost("/api/open", map[string]string{"vault": id, "path": "Films/Holiday.mp4"})["position"].(float64); pos != 120 {
		t.Fatalf("position after clear %v, want 120", pos)
	}
	if _, body := p.get("/api/list?vault=" + id + "&path=Films"); !strings.Contains(string(body), `"watched"`) {
		t.Fatalf("the mark went with the list: %s", body)
	}

	// Keys of a vault only with the master password again.
	if code, _ := p.post("/api/vaults/sheet", map[string]string{"id": id, "password": "wrong"}); code != http.StatusUnauthorized {
		t.Fatalf("sheet with wrong password: %d", code)
	}
	sheet := p.mustPost("/api/vaults/sheet", map[string]string{"id": id, "password": master})
	if sheet["keys"].(map[string]any)["salt"] != "vault salt" {
		t.Fatalf("sheet %v", sheet)
	}
	if code, body := p.get("/api/vaults"); code != http.StatusOK || strings.Contains(string(body), "vault password") {
		t.Fatalf("the list of vaults must not carry keys: %s", body)
	}

	// Lock: the page is locked, the film plays on.
	p.mustPost("/api/lock", map[string]any{})
	if code, _ := p.get("/api/vaults"); code != http.StatusUnauthorized {
		t.Fatalf("after lock: %d", code)
	}
	if code, got := p.get(stream); code != http.StatusOK || len(got) != len(film) {
		t.Fatalf("stream after lock: %d", code)
	}
	if code, _ := p.post("/api/unlock", map[string]string{"password": "wrong one"}); code != http.StatusUnauthorized {
		t.Fatalf("wrong unlock: %d", code)
	}
	p.mustPost("/api/unlock", map[string]string{"password": master})
	if code, _ := p.get("/api/vaults"); code != http.StatusOK {
		t.Fatalf("after unlock: %d", code)
	}

	// Idle: after the lock time the session is gone by itself.
	p.srv.sessions.mu.Lock()
	p.srv.sessions.now = func() time.Time { return time.Now().Add(time.Hour) }
	p.srv.sessions.mu.Unlock()
	if code, _ := p.get("/api/vaults"); code != http.StatusUnauthorized {
		t.Fatalf("idle: %d", code)
	}
	if code, got := p.get(stream); code != http.StatusOK || len(got) != len(film) {
		t.Fatalf("stream after idle lock: %d", code)
	}
	if code, _ := p.get("/stream/nonsense/Holiday.mp4"); code != http.StatusNotFound {
		t.Fatalf("unknown stream token: %d", code)
	}
}

func TestBrakeSlowsDownGuessing(t *testing.T) {
	p := start(t)
	p.enter()
	p.mustPost("/api/setup", map[string]string{"password": master})
	p.mustPost("/api/lock", map[string]any{})
	got429 := false
	for i := 0; i < 8 && !got429; i++ {
		code, _ := p.post("/api/unlock", map[string]string{"password": "guess " + strconv.Itoa(i)})
		got429 = code == http.StatusTooManyRequests
	}
	if !got429 {
		t.Fatal("eight wrong tries in a row were never slowed down")
	}
}

func TestSettingsAreChecked(t *testing.T) {
	p := start(t)
	p.enter()
	p.mustPost("/api/setup", map[string]string{"password": master})
	if code, _ := p.post("/api/settings", map[string]int{"lockMinutes": 5000}); code != http.StatusBadRequest {
		t.Fatalf("lock time too long: %d", code)
	}
	if code, _ := p.post("/api/settings", map[string]any{"lockMinutes": 5, "extra": 1}); code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d", code)
	}
	p.mustPost("/api/settings", map[string]int{"lockMinutes": 5})
	if code, body := p.get("/api/settings"); code != http.StatusOK || !strings.Contains(string(body), `"lockMinutes":5`) {
		t.Fatalf("settings: %s", body)
	}
}

func TestAutostartAndLockFromTheTray(t *testing.T) {
	fake := &fakeAutostart{}
	p := startWith(t, fake)
	p.enter()
	if s := p.state(); s["autostart"] != true {
		t.Fatalf("state %v", s)
	}
	if code, _ := p.post("/api/autostart", map[string]bool{"enabled": true}); code != http.StatusUnauthorized {
		t.Fatalf("autostart without session: %d", code)
	}
	p.mustPost("/api/setup", map[string]string{"password": master})
	p.mustPost("/api/autostart", map[string]bool{"enabled": true})
	if !fake.on {
		t.Fatal("not switched on")
	}
	if code, body := p.get("/api/autostart"); code != http.StatusOK || !strings.Contains(string(body), `"enabled":true`) {
		t.Fatalf("autostart: %s", body)
	}
	p.srv.LockAll()
	if code, _ := p.get("/api/vaults"); code != http.StatusUnauthorized {
		t.Fatalf("after LockAll: %d", code)
	}

	none := start(t)
	none.enter()
	none.mustPost("/api/setup", map[string]string{"password": master})
	if code, body := none.get("/api/autostart"); code != http.StatusOK || !strings.Contains(string(body), `"supported":false`) {
		t.Fatalf("without autostart: %s", body)
	}
}

// Own apps of cloud connections: kept from an import, checked when saved,
// never sent to the page with their secret. Nothing here reaches a cloud.
func TestOwnAppsOfCloudConnections(t *testing.T) {
	p := start(t)
	p.enter()
	p.mustPost("/api/setup", map[string]string{"password": master})
	conf := "[gd]\ntype = drive\nclient_id = 123-abc.apps.googleusercontent.com\nclient_secret = GOCSPX-topsecret\ntoken = {\"access_token\":\"x\"}\n\n" +
		"[pc]\ntype = pcloud\ntoken = {\"access_token\":\"y\"}\n\n[od]\ntype = onedrive\ntoken = {\"access_token\":\"z\"}\n\n[dav]\ntype = webdav\nurl = https://example.org\n"
	p.mustPost("/api/remotes/import", map[string]string{"text": conf})

	remotes := func() map[string]map[string]any {
		t.Helper()
		code, body := p.get("/api/remotes")
		if code != http.StatusOK || strings.Contains(string(body), "topsecret") || strings.Contains(string(body), "access_token") {
			t.Fatalf("remotes: %d %s", code, body)
		}
		var res struct{ Remotes []map[string]any }
		json.Unmarshal(body, &res)
		out := map[string]map[string]any{}
		for _, r := range res.Remotes {
			out[r["name"].(string)] = r
		}
		return out
	}
	r := remotes()
	if gd := r["gd"]; gd["app"] != "required" || gd["ownApp"] != true || gd["signedInWithOwnApp"] != true || gd["clientId"] != "123-abc.apps.googleusercontent.com" || gd["title"] != "Google Drive" {
		t.Fatalf("gd: %v", gd)
	}
	if pc := r["pc"]; pc["app"] != "optional" || pc["ownApp"] != false || pc["oauth"] != true || pc["redirectUrl"] != "http://localhost:53682/" {
		t.Fatalf("pc: %v", pc)
	}

	for _, bad := range []map[string]string{
		{"name": "pc", "clientId": "my app", "clientSecret": "s3cr3tValue"},
		{"name": "pc", "clientId": "AbCd1234", "clientSecret": ""},
		{"name": "gd", "clientId": "", "clientSecret": ""},
		{"name": "gd", "clientId": "AbCd1234", "clientSecret": "s3cr3tValue"},
		{"name": "od", "clientId": "AbCd1234", "clientSecret": "s3cr3tValue"},
		{"name": "nothere", "clientId": "AbCd1234", "clientSecret": "s3cr3tValue"},
	} {
		if code, out := p.post("/api/remotes/app", bad); code == http.StatusOK {
			t.Errorf("%v accepted: %v", bad, out)
		}
	}
	p.mustPost("/api/remotes/app", map[string]string{"name": "pc", "clientId": " AbCd1234 ", "clientSecret": "s3cr3tValue"})
	if pc := remotes()["pc"]; pc["ownApp"] != true || pc["clientId"] != "AbCd1234" || pc["signedInWithOwnApp"] != false {
		t.Fatalf("pc after saving the app: %v", pc)
	}
	p.mustPost("/api/remotes/app", map[string]string{"name": "pc", "clientId": "", "clientSecret": ""})
	if pc := remotes()["pc"]; pc["ownApp"] != false {
		t.Fatalf("pc after removing the app: %v", pc)
	}

	// Google Drive is refused without an own app before the browser opens.
	code, out := p.post("/api/remotes/create", map[string]any{"name": "gd2", "type": "drive"})
	if code != http.StatusBadRequest || !strings.Contains(out["error"].(map[string]any)["msg"].(string), "needs your own app") {
		t.Fatalf("drive without app: %d %v", code, out)
	}
	if code, _ := p.post("/api/remotes/signin", map[string]string{"name": "dav"}); code != http.StatusBadRequest {
		t.Fatalf("sign-in of webdav: %d", code)
	}
	if code, _ := p.post("/api/remotes/signin", map[string]string{"name": "nothere"}); code != http.StatusNotFound {
		t.Fatalf("sign-in of a missing connection: %d", code)
	}

	// Removing a connection forgets its app: imported again without one,
	// it has none.
	p.mustPost("/api/remotes/remove", map[string]string{"name": "gd"})
	p.mustPost("/api/remotes/import", map[string]string{"text": "[gd]\ntype = drive\ntoken = {\"access_token\":\"x\"}\n"})
	if gd := remotes()["gd"]; gd["ownApp"] != false {
		t.Fatalf("gd after remove and import: %v", gd)
	}
}

// A connection gets a name of the user's own and tells the space of its
// account; a MEGA connection shows its e-mail address and no password.
func TestConnectionNameSpaceAndMega(t *testing.T) {
	p := start(t)
	p.enter()
	p.mustPost("/api/setup", map[string]string{"password": master})
	conf := "[disk]\ntype = local\n\n[mg]\ntype = mega\nuser = me@example.org (session 0a1b2c3d)\nsession_id = S\nmaster_key = AQID\n\n" +
		"[old]\ntype = mega\nuser = old@example.org\npass = obscuredsecret\nsession_id = S2\nmaster_key = AQID\n"
	p.mustPost("/api/remotes/import", map[string]string{"text": conf})

	code, body := p.get("/api/remotes")
	if code != http.StatusOK || strings.Contains(string(body), "obscuredsecret") || strings.Contains(string(body), "session_id") {
		t.Fatalf("remotes: %d %s", code, body)
	}
	var res struct {
		Remotes []struct {
			Name, Label, User string
			Password          bool
		}
	}
	json.Unmarshal(body, &res)
	byName := map[string]int{}
	for i, r := range res.Remotes {
		byName[r.Name] = i
	}
	if mg := res.Remotes[byName["mg"]]; !mg.Password || mg.User != "me@example.org" {
		t.Fatalf("mega: %+v", mg)
	}

	p.mustPost("/api/remotes/label", map[string]string{"name": "disk", "label": "  The   family disk "})
	if code, out := p.post("/api/remotes/label", map[string]string{"name": "disk", "label": strings.Repeat("x", 61)}); code != http.StatusBadRequest {
		t.Fatalf("too long: %d %v", code, out)
	}
	if code, _ := p.post("/api/remotes/label", map[string]string{"name": "nothere", "label": "x"}); code != http.StatusNotFound {
		t.Fatalf("unknown connection: %d", code)
	}
	_, body = p.get("/api/remotes")
	if !strings.Contains(string(body), `"label":"The family disk"`) {
		t.Fatalf("label: %s", body)
	}

	code, body = p.get("/api/remotes/space?name=disk")
	var sp struct{ Total, Used, Free int64 }
	if json.Unmarshal(body, &sp); code != http.StatusOK || sp.Total <= 0 || sp.Free <= 0 {
		t.Fatalf("space: %d %s", code, body)
	}
	p.mustPost("/api/remotes/remove", map[string]string{"name": "disk"})
	if _, body = p.get("/api/remotes"); strings.Contains(string(body), "family") {
		t.Fatalf("the label outlived its connection: %s", body)
	}
}
