// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"rsc.io/qr"

	"github.com/burnersen/CryptCentral/internal/access"
)

const annaWords = "four short easy words"

type logText struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *logText) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logText) count(pattern string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(regexp.MustCompile(pattern).FindAllString(l.b.String(), -1))
}

// refused counts the lines the fail2ban rule of 0.64 and before counted: a
// server whose setup was not run again must not shut anybody out with it.
func (l *logText) refused() int {
	return l.count(`level=WARN msg="(?:WebDAV sign-in|sign-in from another device|owner sign-in from another device) refused" client=\S+(?:\s|$)`)
}

// wrongCodes counts what the owner can read about wrong codes.
func (l *logText) wrongCodes() int {
	return l.count(`level=WARN msg="wrong code from another device, after the right password" client=\S+`)
}

func listen(p *page) *logText {
	l := &logText{}
	p.srv.log = slog.New(slog.NewTextHandler(l, nil))
	return l
}

func (d *device) answer(code int, body []byte) map[string]any {
	d.t.Helper()
	out := map[string]any{}
	if err := json.Unmarshal(body, &out); err != nil {
		d.t.Fatalf("%d %s", code, body)
	}
	return out
}

// want posts v and expects the status; header may be nil.
func (d *device) want(status int, path string, v any, header map[string]string) map[string]any {
	d.t.Helper()
	code, body := d.do(http.MethodPost, path, v, header)
	if code != status {
		d.t.Fatalf("%s %v: %d %s, want %d", path, v, code, body, status)
	}
	return d.answer(code, body)
}

func (d *device) fresh() *device {
	jar, _ := cookiejar.New(nil)
	return &device{t: d.t, base: d.base, host: d.host, client: &http.Client{Jar: jar}}
}

func codeAt(t *testing.T, secret string, in time.Duration) string {
	t.Helper()
	c, err := access.CodeAt(secret, time.Now().Add(in))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

type m = map[string]any

const ownKey = "JBSWY3DPEHPK3PXP" // the one of every example, no secret

// setUp switches the second step of a signed-in device on.
func (d *device) setUp(password string, header map[string]string) (secret string, spare []string) {
	d.t.Helper()
	a := d.want(http.StatusOK, "/api/second", m{"what": "begin", "password": password}, header)
	secret = a["secret"].(string)
	if !strings.HasPrefix(a["link"].(string), "otpauth://totp/CryptCentral:") || !strings.HasPrefix(a["picture"].(string), "<svg") {
		d.t.Fatalf("begin: %v", a)
	}
	for _, c := range d.want(http.StatusOK, "/api/second", m{"what": "on", "code": codeAt(d.t, secret, 0)}, header)["codes"].([]any) {
		spare = append(spare, c.(string))
	}
	return secret, spare
}

func (d *device) signedIn() bool { code, _ := d.get("/api/vaults"); return code == http.StatusOK }

func TestSecondStepOfAnAccount(t *testing.T) {
	p, _ := vaultPage(t)
	log := listen(p)
	if _, err := p.app.AddAccount("Anna", annaWords, false); err != nil {
		t.Fatal(err)
	}
	d := newDevice(t, p, RemoteOptions{})
	in := func(more m) m {
		out := m{"name": "Anna", "password": annaWords}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	other := d.fresh()
	for _, x := range []*device{d, other} {
		x.want(http.StatusOK, "/api/account/signin", in(nil), nil)
	}
	// Setting it up: the password again, then the first code.
	d.want(http.StatusConflict, "/api/second", m{"what": "on", "code": "123456"}, nil)
	d.want(http.StatusForbidden, "/api/second", m{"what": "begin", "password": "wrong words here"}, nil)
	d.want(http.StatusOK, "/api/second", m{"what": "begin", "password": annaWords}, nil)
	d.want(http.StatusForbidden, "/api/second", m{"what": "on", "code": "12345"}, nil)
	if !other.signedIn() {
		t.Fatal("not switched on yet, and another device is out")
	}
	// The user's own in place of the one that is offered: as a text or as a
	// picture of its QR code; a wrong one changes nothing.
	was := d.want(http.StatusOK, "/api/second", m{"what": "begin", "password": annaWords}, nil)["secret"]
	c, err := qr.Encode("otpauth://totp/Other:me?secret="+ownKey+"&issuer=Other", qr.M)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []m{{"secret": "123456", "was": was}, {"picture": []byte("no picture"), "was": was}} {
		bad["what"] = "own"
		d.want(http.StatusBadRequest, "/api/second", bad, nil)
	}
	for _, was := range []any{"", "JBSWY3DPEHPK3PXQ"} {
		d.want(http.StatusConflict, "/api/second", m{"what": "own", "secret": ownKey, "was": was}, nil)
	}
	for _, own := range []m{{"secret": "jbsw y3dp ehpk 3pxp"}, {"picture": c.PNG()}} {
		a := d.want(http.StatusOK, "/api/second", m{"what": "own", "was": was, "secret": own["secret"], "picture": own["picture"]}, nil)
		if a["secret"] != ownKey || !strings.Contains(a["link"].(string), ownKey) {
			t.Fatalf("own key: %v", a)
		}
		// And back to one the program makes.
		if was = d.want(http.StatusOK, "/api/second", m{"what": "own", "was": ownKey}, nil)["secret"]; was == ownKey || len(was.(string)) != 32 {
			t.Fatalf("a new one instead: %v", was)
		}
	}
	secret, spare := d.setUp(annaWords, nil)
	if !d.signedIn() || other.signedIn() {
		t.Fatal("this device stays, every other one is signed out")
	}
	if _, body := d.get("/api/second"); strings.Contains(string(body), secret) || !strings.Contains(string(body), `"spare":8`) {
		t.Fatalf("state: %s", body)
	}

	// The password alone is not enough, and says so only when it is right.
	if a := other.want(http.StatusOK, "/api/account/signin", in(nil), nil); a["needsCode"] != true || a["ok"] != nil || other.signedIn() {
		t.Fatalf("without a code: %v", a)
	}
	other.want(http.StatusUnauthorized, "/api/account/signin", in(m{"password": "wrong words here", "code": spare[0]}), nil)
	before := log.wrongCodes()
	other.want(http.StatusUnauthorized, "/api/account/signin", in(m{"code": "000000000"}), nil)
	if log.wrongCodes() != before+1 {
		t.Fatal("a wrong code is not in the log")
	}
	other.want(http.StatusUnauthorized, "/api/account/signin", in(m{"code": codeAt(t, secret, 0)}), nil) // used up by switching on
	other.want(http.StatusOK, "/api/account/signin", in(m{"code": codeAt(t, secret, 30*time.Second)}), nil)
	if !other.signedIn() {
		t.Fatal("the right code")
	}

	// A remembered device needs the password only; the cookie of one account
	// is worth nothing for another password or device.
	tv := d.fresh()
	tv.want(http.StatusOK, "/api/account/signin", in(m{"code": spare[0], "trust": true}), nil)
	d.want(http.StatusUnauthorized, "/api/account/signin", in(m{"code": spare[0]}), nil)
	tv.want(http.StatusOK, "/api/account/signout", m{}, nil)
	tv.want(http.StatusUnauthorized, "/api/account/signin", in(m{"password": "wrong words here"}), nil)
	if a := tv.want(http.StatusOK, "/api/account/signin", in(nil), nil); a["ok"] != true {
		t.Fatalf("remembered: %v", a)
	}
	// Also after a restart of the program.
	list, _ := p.app.Accounts()
	if st, err := p.app.StepInfo(list[0].ID); err != nil || st.Remembered != 1 || st.Spare != 7 {
		t.Fatalf("%+v %v", st, err)
	}
	tv.want(http.StatusOK, "/api/second", m{"what": "forget"}, nil)
	if a := tv.want(http.StatusOK, "/api/account/signin", in(nil), nil); a["needsCode"] != true {
		t.Fatalf("forgotten: %v", a)
	}

	// New spare codes and switching off: password and code.
	d.want(http.StatusOK, "/api/account/signin", in(m{"code": spare[1]}), nil)
	d.want(http.StatusBadRequest, "/api/second", m{"what": "off", "password": annaWords}, nil)
	fresh := d.want(http.StatusOK, "/api/second", m{"what": "spare", "password": annaWords, "code": spare[2]}, nil)["codes"].([]any)
	d.want(http.StatusForbidden, "/api/second", m{"what": "off", "password": annaWords, "code": spare[3]}, nil)
	d.want(http.StatusOK, "/api/second", m{"what": "off", "password": annaWords, "code": fresh[0]}, nil)
	if !d.signedIn() {
		t.Fatal("switching off signed this device out")
	}
	if a := tv.want(http.StatusOK, "/api/account/signin", in(nil), nil); a["ok"] != true {
		t.Fatalf("switched off: %v", a)
	}
}

func TestWrongCodesAreSlowedDown(t *testing.T) {
	p, _ := vaultPage(t)
	acc, err := p.app.AddAccount("Anna", annaWords, false)
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := access.NewSecret()
	if _, err := p.app.StartStep(acc.ID, secret, codeAt(t, secret, 0)); err != nil {
		t.Fatal(err)
	}
	d := newDevice(t, p, RemoteOptions{})
	// Many at the same moment, each with the right password.
	var wg sync.WaitGroup
	var mu sync.Mutex
	got := map[int]int{}
	for range 24 {
		wg.Go(func() {
			code, _ := d.fresh().post("/api/account/signin", m{"name": "Anna", "password": annaWords, "code": "000000000"})
			mu.Lock()
			got[code]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if got[http.StatusUnauthorized] > 6 || got[http.StatusTooManyRequests] < 18 {
		t.Fatalf("%v", got)
	}
}

func TestSecondStepOfTheOwner(t *testing.T) {
	p, _ := vaultPage(t)
	log := listen(p)
	far := map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-For": "203.0.113.7", "Host": "vault.example.org", "Origin": "https://vault.example.org"}
	d := newDevice(t, p, RemoteOptions{Hosts: []string{"vault.example.org"}, TrustProxy: true, Owner: true})
	// The cookies are Secure and the test talks http: carried by hand.
	kept := map[string]string{}
	d.client.Jar = nil
	d.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		for k, v := range kept {
			r.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		resp, err := http.DefaultTransport.RoundTrip(r)
		if err == nil {
			for _, c := range resp.Cookies() {
				if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
					t.Errorf("cookie %s: %+v", c.Name, c)
				}
				kept[c.Name] = c.Value
			}
		}
		return resp, err
	})
	open := func() bool {
		code, body := d.do(http.MethodGet, "/api/settings", nil, far)
		return code == http.StatusOK && len(body) > 0
	}
	d.want(http.StatusOK, "/api/owner/unlock", m{"password": master}, far)
	if !open() {
		t.Fatal("without a second step the password is enough")
	}
	_, spare := d.setUp(master, far)
	if !open() {
		t.Fatal("this device stays signed in")
	}
	if code, _ := p.get("/api/vaults"); code != http.StatusUnauthorized {
		t.Fatalf("every other page is locked: %d", code)
	}
	kept = map[string]string{}
	if a := d.want(http.StatusOK, "/api/owner/unlock", m{"password": master}, far); a["needsCode"] != true || open() {
		t.Fatalf("without a code: %v", a)
	}
	before := log.wrongCodes()
	d.want(http.StatusUnauthorized, "/api/owner/unlock", m{"password": master, "code": "000000000"}, far)
	if log.wrongCodes() != before+1 {
		t.Fatal("a wrong code is not in the log")
	}
	d.want(http.StatusOK, "/api/owner/unlock", m{"password": master, "code": spare[0], "trust": true}, far)
	if !open() {
		t.Fatal("with a code")
	}
	d.want(http.StatusBadRequest, "/api/second", m{"what": "off", "password": master}, far)
	// Remembered: the password alone, until the master password changes.
	delete(kept, sessionCookie)
	if a := d.want(http.StatusOK, "/api/owner/unlock", m{"password": master}, far); a["ok"] != true {
		t.Fatalf("remembered: %v", a)
	}

	// At the computer itself: no code, and the way back without the phone.
	p.mustPost("/api/unlock", m{"password": master})
	p.mustPost("/api/master/change", m{"old": master, "new": master + "!"})
	if a := d.want(http.StatusOK, "/api/owner/unlock", m{"password": master + "!"}, far); a["needsCode"] != true {
		t.Fatalf("after a new master password: %v", a)
	}
	p.mustPost("/api/second", m{"what": "off", "password": master + "!"})
	if a := d.want(http.StatusOK, "/api/owner/unlock", m{"password": master + "!"}, far); a["ok"] != true {
		t.Fatalf("switched off at the computer: %v", a)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSecondStepAsADuty(t *testing.T) {
	p, id := vaultPage(t)
	acc, err := p.app.AddAccount("Admin", annaWords, true)
	if err != nil {
		t.Fatal(err)
	}
	d := newDevice(t, p, RemoteOptions{})
	sign := m{"name": "Admin", "password": annaWords}
	d.want(http.StatusOK, "/api/account/signin", sign, nil)
	p.mustPost("/api/accounts/change", m{"id": acc.ID, "what": "must", "must": true})
	// Signed in before or now: nothing but setting it up.
	for range 2 {
		for _, path := range []string{"/api/vaults", "/api/list?vault=" + id, "/api/jobs", "/api/look"} {
			if code, _ := d.get(path); code != http.StatusForbidden {
				t.Fatalf("%s: %d", path, code)
			}
		}
		d.want(http.StatusForbidden, "/api/players/add", m{"name": "TV"}, nil)
		if _, body := d.get("/api/state"); !strings.Contains(string(body), `"mustStep":true`) {
			t.Fatalf("state: %s", body)
		}
		d.want(http.StatusOK, "/api/account/signin", sign, nil)
	}
	player := davClient{t: t, base: d.base, name: "Admin", pass: annaWords}
	if code, _ := player.listing("/dav/"); code != http.StatusUnauthorized {
		t.Fatalf("a player with the password: %d", code)
	}
	_, spare := d.setUp(annaWords, nil)
	if !d.signedIn() {
		t.Fatal("set up, and still shut out")
	}
	d.want(http.StatusForbidden, "/api/second", m{"what": "off", "password": annaWords, "code": spare[0]}, nil)
	// The phone is gone: the owner switches it off, it has to be set up anew.
	p.mustPost("/api/accounts/change", m{"id": acc.ID, "what": "stepoff"})
	if d.signedIn() {
		t.Fatal("its devices stay signed in")
	}
	d.want(http.StatusOK, "/api/account/signin", sign, nil)
	if d.signedIn() {
		t.Fatal("the duty is gone")
	}
}

func TestStreamingPasswordOnlyReads(t *testing.T) {
	p, id := vaultPage(t)
	log := listen(p)
	// No film: its read ahead would still run when the next test starts.
	if code, out := p.upload(id, "Films/A.txt", "content of a film", ""); code != http.StatusOK {
		t.Fatalf("%d %v", code, out)
	}
	acc, err := p.app.AddAccount("Admin", annaWords, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.app.AddAccount("Anna", annaWords, false); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(p.srv.RemoteHandler(RemoteOptions{}))
	t.Cleanup(ts.Close)
	d := (&device{t: t, base: ts.URL}).fresh()
	d.want(http.StatusOK, "/api/account/signin", m{"name": "Admin", "password": annaWords}, nil)
	pw := d.want(http.StatusOK, "/api/players/add", m{"name": "Apple TV"}, nil)["password"].(string)

	tv := davClient{t: t, base: ts.URL, name: "admin", pass: pw}
	reads := func(what string) {
		t.Helper()
		if code, body := tv.do("GET", "/dav/Films/Films/A.txt", "", map[string]string{"Range": "bytes=0-6"}); code != http.StatusPartialContent || body != "content" {
			t.Fatalf("%s: %d %q", what, code, body)
		}
	}
	reads("a film")
	if code, list := tv.listing("/dav/Films/"); code != http.StatusMultiStatus || !strings.Contains(list, "/dav/Films/Films/") {
		t.Fatalf("list: %d %s", code, list)
	}
	lock := `<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockinfo>`
	for _, x := range [][3]string{{"PUT", "/dav/Films/New.txt", "x"}, {"PUT", "/dav/Films/Films/A.txt", "x"}, {"DELETE", "/dav/Films/Films/A.txt", ""},
		{"MKCOL", "/dav/Films/New", ""}, {"MOVE", "/dav/Films/Films/A.txt", ""}, {"COPY", "/dav/Films/Films/A.txt", ""}, {"LOCK", "/dav/Films/New.txt", lock},
		{"PROPPATCH", "/dav/Films/Films/A.txt", ""}, {"POST", "/dav/Films/Films/A.txt", "x"}} {
		if code, _ := tv.do(x[0], x[1], x[2], map[string]string{"Destination": ts.URL + "/dav/Films/B.mp4"}); code != http.StatusForbidden {
			t.Errorf("%s %s: %d", x[0], x[1], code)
		}
	}
	reads("still there")
	// Not on the page, not for another account, not the master.
	other := d.fresh()
	other.want(http.StatusUnauthorized, "/api/account/signin", m{"name": "Admin", "password": pw}, nil)
	if code, _ := (davClient{t: t, base: ts.URL, name: "Anna", pass: pw}).listing("/dav/"); code != http.StatusUnauthorized {
		t.Fatalf("another account: %d", code)
	}
	// Without a second step the password of the account goes on as before.
	old := davClient{t: t, base: ts.URL, name: "Admin", pass: annaWords}
	if code, _ := old.do("PUT", "/dav/Films/Mine.txt", "x", nil); code != http.StatusCreated {
		t.Fatalf("the account's own password: %d", code)
	}

	// With one it is out at once, although it was checked a moment ago. The
	// old player that goes on asking is no guess and slows nothing down.
	d.setUp(annaWords, nil)
	before := log.refused()
	for range 12 {
		if code, body := old.do("PROPFIND", "/dav/", "", map[string]string{"Depth": "0"}); code != http.StatusUnauthorized || !strings.Contains(body, "streaming password") {
			t.Fatalf("the account's own password: %d %s", code, body)
		}
	}
	reads("beside the old player")
	// Taken back: out at once, and no guess either.
	_, body := d.get("/api/second")
	var st struct{ Players []struct{ ID, Name string } }
	if err := json.Unmarshal(body, &st); err != nil || len(st.Players) != 1 || st.Players[0].Name != "Apple TV" || strings.Contains(string(body), "hash") {
		t.Fatalf("%s", body)
	}
	d.want(http.StatusOK, "/api/players/remove", m{"id": st.Players[0].ID}, nil)
	for range 12 {
		if code, _ := tv.do("GET", "/dav/Films/Films/A.txt", "", nil); code != http.StatusUnauthorized {
			t.Fatalf("taken back: %d", code)
		}
	}
	if log.refused() != before {
		t.Fatal("fail2ban would shut out the home of the owner")
	}
	// The owner makes one for an account too, an account never for another.
	if a := p.mustPost("/api/players/add", m{"account": acc.ID, "name": "Kodi", "days": 7}); len(a["password"].(string)) != 19 {
		t.Fatalf("%v", a)
	}
	list, _ := p.app.Accounts()
	d.want(http.StatusOK, "/api/players/add", m{"account": list[1].ID, "name": "Mine"}, nil)
	list, _ = p.app.Accounts()
	if len(list[0].Players) != 2 || list[0].Players[0].Expires == 0 || len(list[1].Players) != 0 {
		t.Fatalf("%+v", list)
	}
	// Switched off again: the password of the account works as before.
	p.mustPost("/api/accounts/change", m{"id": acc.ID, "what": "stepoff"})
	if code, _ := old.listing("/dav/"); code != http.StatusMultiStatus {
		t.Fatalf("switched off: %d", code)
	}
}

func TestSecondStepAtTheControlDoor(t *testing.T) {
	p, _ := vaultPage(t)
	c := door(t, p)
	acc, err := p.app.AddAccount("Anna", annaWords, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", acc.ID} {
		secret, _ := access.NewSecret()
		if _, err := p.app.StartStep(id, secret, codeAt(t, secret, 0)); err != nil {
			t.Fatal(err)
		}
	}
	s, err := c.Second(t.Context())
	if err != nil || !s.Owner || len(s.Accounts) != 1 || !s.Accounts[0].On {
		t.Fatalf("%+v %v", s, err)
	}
	if err := c.SecondOff(t.Context(), false, "Nobody"); err == nil {
		t.Fatal("an account that does not exist")
	}
	if err := c.SecondOff(t.Context(), false, "anna"); err != nil {
		t.Fatal(err)
	}
	if s, _ := c.Second(t.Context()); !s.Owner || s.Accounts[0].On {
		t.Fatalf("%+v", s)
	}
	if err := c.SecondOff(t.Context(), true, "master"); err != nil {
		t.Fatal(err)
	}
	if s, _ := c.Second(t.Context()); s.Owner {
		t.Fatalf("%+v", s)
	}
}
