// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// device is a browser on another device, at the access for other devices.
type device struct {
	t      *testing.T
	base   string
	host   string
	client *http.Client
}

func newDevice(t *testing.T, p *page, opt RemoteOptions) *device {
	t.Helper()
	ts := httptest.NewServer(p.srv.RemoteHandler(opt))
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return &device{t: t, base: ts.URL, host: strings.TrimPrefix(ts.URL, "http://"), client: &http.Client{Jar: jar}}
}

func (d *device) do(method, path string, v any, header map[string]string) (int, []byte) {
	d.t.Helper()
	var body io.Reader
	if v != nil {
		raw, _ := json.Marshal(v)
		body = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, d.base+path, body)
	if v != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", d.base)
	}
	for k, x := range header {
		if k == "Host" {
			req.Host = x
			continue
		}
		req.Header.Set(k, x)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		d.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

func (d *device) get(path string) (int, []byte) { return d.do(http.MethodGet, path, nil, nil) }
func (d *device) post(path string, v any) (int, []byte) {
	return d.do(http.MethodPost, path, v, nil)
}

func names(t *testing.T, body []byte) string {
	t.Helper()
	var res struct{ Entries []struct{ Name string } }
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("%s", body)
	}
	var out []string
	for _, e := range res.Entries {
		out = append(out, e.Name)
	}
	return strings.Join(out, ",")
}

func TestOtherDevicesSeeOnlyWhatIsTicked(t *testing.T) {
	p, id := vaultPage(t)
	for _, f := range []string{"Films/A.mp4", "Films/Horror/B.mp4", "Private/C.txt"} {
		if code, out := p.upload(id, f, "content of "+f, ""); code != http.StatusOK {
			t.Fatalf("upload %s: %d %v", f, code, out)
		}
	}
	anna, err := p.app.AddAccount("Anna", "four short easy words", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.app.AddAccount("Admin", "the admin password", true); err != nil {
		t.Fatal(err)
	}
	if err := p.app.Tick(anna.ID, id, "Films", true); err != nil {
		t.Fatal(err)
	}
	if err := p.app.Tick(anna.ID, id, "Films/Horror", false); err != nil {
		t.Fatal(err)
	}

	d := newDevice(t, p, RemoteOptions{Hosts: []string{"vault.example.org"}})
	if code, _ := d.get("/api/vaults"); code != http.StatusUnauthorized {
		t.Fatalf("without sign-in: %d", code)
	}
	if code, _ := d.post("/api/account/signin", map[string]string{"name": "Anna", "password": "wrong words!"}); code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", code)
	}
	// The master password is no account.
	if code, _ := d.post("/api/account/signin", map[string]string{"name": "owner", "password": master}); code != http.StatusUnauthorized {
		t.Fatalf("master password: %d", code)
	}
	// A POST from another site is refused before anything else.
	if code, _ := d.do(http.MethodPost, "/api/account/signin", map[string]string{"name": "Anna", "password": "four short easy words"},
		map[string]string{"Origin": "http://evil.example.org"}); code != http.StatusForbidden {
		t.Fatalf("other origin: %d", code)
	}
	if code, body := d.post("/api/account/signin", map[string]string{"name": "anna", "password": "four short easy words"}); code != http.StatusOK {
		t.Fatalf("sign in: %d %s", code, body)
	}
	_, body := d.get("/api/state")
	if !strings.Contains(string(body), `"signedIn":true`) || !strings.Contains(string(body), `"admin":false`) {
		t.Fatalf("state: %s", body)
	}

	// The switcher to other servers: an account reads the list, only the owner changes it.
	if code, body := d.get("/api/servers"); code != http.StatusOK || !strings.Contains(string(body), `"servers"`) {
		t.Fatalf("servers: %d %s", code, body)
	}
	if code, _ := d.post("/api/servers", map[string]any{"servers": []any{}}); code == http.StatusOK {
		t.Fatal("an account changed the list of servers")
	}
	// The look: an account keeps its own, apart from the owner's.
	if code, body := d.post("/api/look", map[string]any{"look": map[string]string{"accent": "#6d3fc4"}}); code != http.StatusOK {
		t.Fatalf("look of an account: %d %s", code, body)
	}
	if _, body := d.get("/api/look"); !strings.Contains(string(body), `"accent":"#6d3fc4"`) {
		t.Fatalf("look of an account kept: %s", body)
	}
	if _, body := p.get("/api/look"); strings.Contains(string(body), "#6d3fc4") {
		t.Fatalf("the owner got the look of an account: %s", body)
	}
	if code, _ := d.post("/api/logins", map[string]string{"text": "x"}); code == http.StatusOK {
		t.Fatal("an account saved portal logins")
	}

	_, body = d.get("/api/vaults")
	if !strings.Contains(string(body), `"name":"Films"`) || strings.Contains(string(body), "location") || strings.Contains(string(body), "crypt") {
		t.Fatalf("vaults: %s", body)
	}
	q := func(p string) string { return "?vault=" + id + "&path=" + url.QueryEscape(p) }
	if _, body = d.get("/api/list" + q("")); names(t, body) != "Films" {
		t.Fatalf("top: %s", body)
	}
	if _, body = d.get("/api/list" + q("Films")); names(t, body) != "A.mp4" {
		t.Fatalf("Films: %s", body)
	}
	for _, path := range []string{"Private", "Films/Horror"} {
		if code, _ := d.get("/api/list" + q(path)); code != http.StatusNotFound {
			t.Fatalf("%s listed: %d", path, code)
		}
	}
	// The news of changes (0.29.12): for the folders the account reaches.
	if code, body := d.get("/api/changes" + q("Films")); code != http.StatusOK || !strings.Contains(string(body), `"gen"`) {
		t.Fatalf("changes of Films: %d %s", code, body)
	}
	if code, _ := d.get("/api/changes" + q("Private")); code != http.StatusNotFound {
		t.Fatalf("changes of a hidden folder: %d", code)
	}
	if code, body := d.post("/api/open", map[string]string{"vault": id, "path": "Films/A.mp4"}); code != http.StatusOK || !strings.Contains(string(body), "/stream/") {
		t.Fatalf("open: %d %s", code, body)
	}
	if code, _ := d.post("/api/open", map[string]string{"vault": id, "path": "Private/C.txt"}); code != http.StatusNotFound {
		t.Fatalf("open hidden: %d", code)
	}
	downloadLink(t, p, d, id)
	if code, _ := d.get("/api/text" + q("Private/C.txt")); code != http.StatusNotFound {
		t.Fatalf("text hidden: %d", code)
	}
	if _, body = d.get("/api/search" + q("") + "&q=mp4&deep=1"); strings.Contains(string(body), "B.mp4") || !strings.Contains(string(body), "A.mp4") {
		t.Fatalf("search: %s", body)
	}
	// Positions are the account's own.
	if code, _ := d.post("/api/position", map[string]any{"vault": id, "path": "Films/A.mp4", "position": 42, "duration": 100}); code != http.StatusOK {
		t.Fatal("position")
	}
	if _, body = d.get("/api/continue"); !strings.Contains(string(body), "A.mp4") {
		t.Fatalf("continue of the account: %s", body)
	}
	if _, body = p.get("/api/continue"); strings.Contains(string(body), "A.mp4") {
		t.Fatalf("the owner sees the account's position: %s", body)
	}
	if _, body = d.get("/api/list" + q("Films")); !strings.Contains(string(body), `"watched":{"position":42`) {
		t.Fatalf("the account's mark: %s", body)
	}
	if _, body = p.get("/api/list?vault=" + id + "&path=Films"); strings.Contains(string(body), `"watched"`) {
		t.Fatalf("the owner sees the account's mark: %s", body)
	}
	if code, _ := d.post("/api/continue/clear", map[string]any{}); code != http.StatusOK {
		t.Fatalf("clear as user: %d", code)
	}
	if _, body = d.get("/api/continue"); strings.Contains(string(body), "A.mp4") {
		t.Fatalf("continue of the account after clear: %s", body)
	}

	// A user changes nothing, and what only the owner may do is not there.
	if code, _ := d.post("/api/files/mkdir", map[string]string{"vault": id, "dir": "Films", "name": "New"}); code != http.StatusForbidden {
		t.Fatalf("mkdir as user: %d", code)
	}
	for _, path := range []string{"/api/settings", "/api/remotes", "/api/drives", "/api/accounts"} {
		if code, _ := d.get(path); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
			t.Fatalf("%s on the access for other devices: %d", path, code)
		}
	}
	for _, path := range []string{"/api/unlock", "/api/vaults/remove", "/api/master/change", "/api/quit"} {
		if code, _ := d.post(path, map[string]string{}); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
			t.Fatalf("%s on the access for other devices: %d", path, code)
		}
	}

	// Host names: IP addresses and the configured names only.
	if code, _ := d.do(http.MethodGet, "/api/state", nil, map[string]string{"Host": "evil.example.org"}); code != http.StatusForbidden {
		t.Fatalf("unknown host: %d", code)
	}

	// An administrator changes files and sees everything.
	a := newDevice(t, p, RemoteOptions{})
	if code, _ := a.post("/api/account/signin", map[string]string{"name": "Admin", "password": "the admin password"}); code != http.StatusOK {
		t.Fatal("admin sign in")
	}
	if code, body := a.post("/api/files/mkdir", map[string]string{"vault": id, "dir": "Films", "name": "New"}); code != http.StatusOK {
		t.Fatalf("mkdir as admin: %d %s", code, body)
	}
	if _, body = a.get("/api/list" + q("")); names(t, body) != "Films,Private" {
		t.Fatalf("admin top: %s", body)
	}
	// How full the vaults are (0.29.12) and what is on its way into them
	// (0.50): administrators, not users; and nothing of where a vault lies
	// or what is watched from it.
	if code, body := a.get("/api/space"); code != http.StatusOK || !strings.Contains(string(body), `"id":"`+id+`"`) || strings.Contains(string(body), "location") || strings.Contains(string(body), "downloads") ||
		!strings.Contains(string(body), `"uploads":{"writing":0,"waiting":0,"failed":0,"cacheFull":false}`) || !strings.Contains(string(body), `"transfers":[]`) {
		t.Fatalf("space as admin: %d %s", code, body)
	}
	if code, _ := d.get("/api/space"); code != http.StatusForbidden {
		t.Fatalf("space as user: %d", code)
	}
	// Counting the size of a vault (0.33): administrators of a vault they
	// reach, not users, not a vault they do not reach.
	if code, _ := d.post("/api/vaults/count", map[string]string{"id": id}); code != http.StatusForbidden {
		t.Fatalf("count as user: %d", code)
	}
	if code, _ := a.post("/api/vaults/count", map[string]string{"id": "no-such-vault"}); code != http.StatusNotFound {
		t.Fatalf("count of another vault: %d", code)
	}
	if code, body := a.post("/api/vaults/count", map[string]string{"id": id}); code != http.StatusOK {
		t.Fatalf("count as admin: %d %s", code, body)
	}
	for start := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		_, body := a.get("/api/space")
		if strings.Contains(string(body), `"size":{`) && !strings.Contains(string(body), `"counting":{`) {
			break
		}
		if time.Since(start) > 10*time.Second {
			t.Fatalf("the count of the admin never came: %s", body)
		}
	}
	if code, _ := a.post("/api/vaults/count/stop", map[string]string{"id": id}); code != http.StatusOK {
		t.Fatalf("stop as admin: %d", code)
	}

	// A new password ends the sessions of the account.
	if err := p.app.SetAccountPassword(anna.ID, "another set of words"); err != nil {
		t.Fatal(err)
	}
	if code, _ := d.get("/api/vaults"); code != http.StatusUnauthorized {
		t.Fatalf("after a new password: %d", code)
	}
}

func TestRemoteHostsAndBrake(t *testing.T) {
	rm := &remote{opt: RemoteOptions{Hosts: []string{"vault.example.org"}}}
	for host, want := range map[string]bool{
		"192.168.1.20:47824": true, "[fe80::1]:47824": true, "vault.example.org": true, "VAULT.example.org:443": true,
		"evil.example.org": false, "localhost:47824": false, "vault.example.org.evil.org": false,
	} {
		if rm.hostOK(host) != want {
			t.Errorf("%s: want %v", host, want)
		}
	}

	p, _ := vaultPage(t)
	if _, err := p.app.AddAccount("Anna", "four short easy words", false); err != nil {
		t.Fatal(err)
	}
	d := newDevice(t, p, RemoteOptions{})
	for i := 0; i < 5; i++ {
		d.post("/api/account/signin", map[string]string{"name": "Anna", "password": "wrong words!"})
	}
	if code, _ := d.post("/api/account/signin", map[string]string{"name": "Anna", "password": "four short easy words"}); code != http.StatusTooManyRequests {
		t.Fatalf("after five wrong tries: %d", code)
	}
}

// The owner manages the accounts and their ticks on this computer.
func TestOwnerManagesAccounts(t *testing.T) {
	p, id := vaultPage(t)
	p.upload(id, "Films/A.mp4", "a", "")
	p.upload(id, "Music/B.mp3", "b", "")
	out := p.mustPost("/api/accounts/add", map[string]any{"name": "Kids", "password": "four short easy words"})
	acc := out["account"].(map[string]any)["id"].(string)
	if code, _ := p.post("/api/accounts/add", map[string]any{"name": "kids", "password": "four short easy words"}); code != http.StatusConflict {
		t.Fatal("same name twice")
	}
	_, body := p.get("/api/accounts")
	if strings.Contains(string(body), "argon2") || !strings.Contains(string(body), `"name":"Kids"`) {
		t.Fatalf("accounts: %s", body)
	}
	p.mustPost("/api/accounts/tick", map[string]any{"account": acc, "vault": id, "path": "Films", "allow": true})
	code, body := p.get("/api/accounts/ticks?account=" + acc + "&vault=" + id + "&path=")
	if code != http.StatusOK || !strings.Contains(string(body), `"name":"Films"`) || !strings.Contains(string(body), `"state":"shared"`) ||
		!strings.Contains(string(body), `"state":"hidden"`) || !strings.Contains(string(body), `"state":"partly"`) {
		t.Fatalf("ticks: %d %s", code, body)
	}
	p.mustPost("/api/accounts/change", map[string]any{"id": acc, "what": "admin", "admin": true})
	p.mustPost("/api/accounts/change", map[string]any{"id": acc, "what": "name", "name": "Family"})
	if code, _ := p.post("/api/accounts/change", map[string]any{"id": acc, "what": "password", "password": "short"}); code != http.StatusBadRequest {
		t.Fatal("short password")
	}
	p.mustPost("/api/accounts/remove", map[string]string{"id": acc})
	if _, body = p.get("/api/accounts"); strings.Contains(string(body), "Family") {
		t.Fatalf("removed: %s", body)
	}
}

func TestRemoteLinks(t *testing.T) {
	cards := func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)},
			&net.IPNet{IP: net.ParseIP("192.168.1.20"), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("169.254.3.4"), Mask: net.CIDRMask(16, 32)},
			&net.IPNet{IP: net.ParseIP("fd00::1"), Mask: net.CIDRMask(64, 128)},
		}, nil
	}
	for _, c := range []struct {
		listen string
		opt    RemoteOptions
		want   string
	}{
		{"0.0.0.0:47824", RemoteOptions{}, "http://192.168.1.20:47824/"},
		{":47824", RemoteOptions{Hosts: []string{"vault.example.org"}}, "http://vault.example.org:47824/ http://192.168.1.20:47824/"},
		{"127.0.0.1:47824", RemoteOptions{Hosts: []string{"vault.example.org"}, TrustProxy: true}, "https://vault.example.org/"},
		{"192.168.1.20:47824", RemoteOptions{}, "http://192.168.1.20:47824/"},
		{"bad", RemoteOptions{}, ""},
	} {
		if got := strings.Join(remoteLinks(c.listen, c.opt, cards), " "); got != c.want {
			t.Errorf("%s: got %q, want %q", c.listen, got, c.want)
		}
	}
}

func TestHomeNetworkSwitch(t *testing.T) {
	p, _ := vaultPage(t)
	var got []string
	p.srv.opt.SetRemote = func(addr string) error {
		if addr == ":47999" {
			return errors.New("address already in use")
		}
		got = append(got, addr)
		return nil
	}
	_, body := p.get("/api/accounts")
	if !strings.Contains(string(body), `"offered":true`) || !strings.Contains(string(body), `"remote":false`) || !strings.Contains(string(body), `"port":47824`) {
		t.Fatalf("off: %s", body)
	}
	out := p.mustPost("/api/network", map[string]any{"on": true, "port": 47830})
	if out["remote"] != true || out["address"] != ":47830" || strings.Join(got, " ") != ":47830" {
		t.Fatalf("on: %v %v", out, got)
	}
	if code, _ := p.post("/api/network", map[string]any{"on": true, "port": 80}); code != http.StatusBadRequest {
		t.Fatalf("port 80: %d", code)
	}
	if code, _ := p.post("/api/network", map[string]any{"on": true, "port": 47999}); code != http.StatusConflict {
		t.Fatalf("taken port: %d", code)
	}
	if pr := p.srv.loadPrefs(); !pr.HomeNetwork || pr.HomePort != 47830 {
		t.Fatalf("saved: %+v", pr)
	}
	// After a restart it opens by itself.
	got = nil
	p.srv.liveRemote = ""
	if addr, err := p.srv.StartRemote(); err != nil || addr != ":47830" || strings.Join(got, " ") != ":47830" {
		t.Fatalf("start: %q %v %v", addr, err, got)
	}
	out = p.mustPost("/api/network", map[string]any{"on": false, "port": 47830})
	if out["remote"] != false || got[len(got)-1] != "" {
		t.Fatalf("off: %v %v", out, got)
	}
	// Set in the settings file, the switch is not offered.
	p.srv.opt.RemoteAddress = "127.0.0.1:47831"
	if code, _ := p.post("/api/network", map[string]any{"on": true, "port": 47830}); code != http.StatusConflict {
		t.Fatalf("fixed: %d", code)
	}
}

func TestOwnerOverHTTPSOnly(t *testing.T) {
	p, id := vaultPage(t)
	ts := httptest.NewServer(p.srv.RemoteHandler(RemoteOptions{Hosts: []string{"vault.example.org"}, TrustProxy: true, Owner: true}))
	t.Cleanup(ts.Close)
	send := func(method, path string, body any, https bool, cookie string) (*http.Response, string) {
		t.Helper()
		var r io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			r = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, ts.URL+path, r)
		req.Host = "vault.example.org"
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if https {
			// Caddy on the same machine says the device spoke HTTPS.
			req.Header.Set("X-Forwarded-Proto", "https")
			req.Header.Set("X-Forwarded-For", "203.0.113.7")
			req.Header.Set("Origin", "https://vault.example.org")
		} else {
			req.Header.Set("Origin", "http://vault.example.org")
		}
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp, string(out)
	}
	if _, body := send(http.MethodGet, "/api/state", nil, true, ""); !strings.Contains(body, `"owner":true`) {
		t.Fatalf("state over https: %s", body)
	}
	if _, body := send(http.MethodGet, "/api/state", nil, false, ""); !strings.Contains(body, `"owner":false`) {
		t.Fatalf("state over http: %s", body)
	}
	if resp, _ := send(http.MethodPost, "/api/owner/unlock", map[string]string{"password": master}, false, ""); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("over http: %d", resp.StatusCode)
	}
	if resp, _ := send(http.MethodPost, "/api/owner/unlock", map[string]string{"password": "not the master"}, true, ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", resp.StatusCode)
	}
	resp, body := send(http.MethodPost, "/api/owner/unlock", map[string]string{"password": master}, true, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unlock: %d %s", resp.StatusCode, body)
	}
	var cookie string
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookie {
			if !c.Secure || !c.HttpOnly {
				t.Fatalf("cookie not Secure and HttpOnly: %+v", c)
			}
			cookie = c.Name + "=" + c.Value
		}
	}
	// The owner gets the whole page: vaults with their places, settings.
	if resp, body := send(http.MethodGet, "/api/vaults", nil, true, cookie); resp.StatusCode != http.StatusOK || !strings.Contains(body, `"location"`) {
		t.Fatalf("owner vaults: %d %s", resp.StatusCode, body)
	}
	if resp, _ := send(http.MethodGet, "/api/settings", nil, true, cookie); resp.StatusCode != http.StatusOK {
		t.Fatalf("settings: %d", resp.StatusCode)
	}
	// The same cookie over plain HTTP, or from another site, is nothing.
	if resp, _ := send(http.MethodGet, "/api/settings", nil, false, cookie); resp.StatusCode == http.StatusOK {
		t.Fatal("owner page over http")
	}
	if resp, _ := send(http.MethodPost, "/api/files/mkdir", map[string]string{"vault": id, "dir": "", "name": "X"}, true, cookie); resp.StatusCode != http.StatusOK {
		t.Fatalf("mkdir by the owner: %d", resp.StatusCode)
	}
	// Without the setting nobody signs in as the owner.
	plain := httptest.NewServer(p.srv.RemoteHandler(RemoteOptions{TrustProxy: true}))
	t.Cleanup(plain.Close)
	req, _ := http.NewRequest(http.MethodPost, plain.URL+"/api/owner/unlock", strings.NewReader(`{"password":"`+master+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("Origin", "https://"+strings.TrimPrefix(plain.URL, "http://"))
	r2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	if r2.StatusCode == http.StatusOK {
		t.Fatal("owner sign-in without the setting")
	}
}

// downloadLink: the link the home screen app of an iPhone hands to Safari
// opens one ticked file without the session, as a download, for 30
// minutes; the player's address of the same file lives on.
func downloadLink(t *testing.T, p *page, d *device, id string) {
	t.Helper()
	code, body := d.post("/api/link", map[string]string{"vault": id, "path": "Films/A.mp4"})
	var link struct {
		URL     string `json:"url"`
		Minutes int    `json:"minutes"`
	}
	if code != http.StatusOK || json.Unmarshal(body, &link) != nil || !strings.HasPrefix(link.URL, "/stream/") || link.Minutes != 30 {
		t.Fatalf("link: %d %s", code, body)
	}
	if code, _ := d.post("/api/link", map[string]string{"vault": id, "path": "Films/Horror/B.mp4"}); code != http.StatusNotFound {
		t.Fatalf("link of an unticked file: %d", code)
	}
	_, opened := d.post("/api/open", map[string]string{"vault": id, "path": "Films/A.mp4"})
	var player struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(opened, &player); err != nil {
		t.Fatal(err)
	}

	// Safari: no cookie of the app.
	safari := func(u string) *http.Response {
		t.Helper()
		resp, err := http.Get(d.base + u)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resp := safari(link.URL)
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(got) != "content of Films/A.mp4" {
		t.Fatalf("link in Safari: %d %q", resp.StatusCode, got)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") || !strings.Contains(cd, "A.mp4") {
		t.Fatalf("link is no download: %q", cd)
	}
	if resp.Header.Get("Cache-Control") != "no-store" || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("link headers: %v", resp.Header)
	}

	p.srv.streams.mu.Lock()
	p.srv.streams.now = func() time.Time { return time.Now().Add(linkUsedLife + time.Minute) } // it was used just now
	p.srv.streams.mu.Unlock()
	defer func() {
		p.srv.streams.mu.Lock()
		p.srv.streams.now = time.Now
		p.srv.streams.mu.Unlock()
	}()
	resp = safari(link.URL)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("link long after its last use: %d", resp.StatusCode)
	}
	resp = safari(player.URL)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("the player's address after 31 minutes: %d", resp.StatusCode)
	}
}
