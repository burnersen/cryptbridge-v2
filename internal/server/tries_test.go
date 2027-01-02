// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/access"
)

// gateClock is the time of both gates, moved by the test.
type gateClock struct {
	mu  sync.Mutex
	now time.Time
}

func withClock(p *page) *gateClock {
	c := &gateClock{now: time.Now()}
	now := func() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
	p.srv.gate, p.srv.davGate = access.NewGate(now), access.NewGate(now)
	p.srv.tally = access.NewTally(now, nil, func([]byte) {})
	return c
}

func (c *gateClock) move(d time.Duration) { c.mu.Lock(); c.now = c.now.Add(d); c.mu.Unlock() }

func farFrom(addr string) map[string]string {
	h := farAway(passkeyName)
	h["X-Forwarded-For"] = addr
	return h
}

// try signs in and waits as the page does; waited is how long in all.
func (c *gateClock) try(t *testing.T, d *device, path string, body m, from string) (code int, waited time.Duration) {
	t.Helper()
	for {
		code, raw := d.do(http.MethodPost, path, body, farFrom(from))
		if code != http.StatusTooManyRequests {
			return code, waited
		}
		var a struct {
			Error struct{ Args map[string]string }
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			t.Fatal(err)
		}
		n, err := strconv.Atoi(a.Error.Args["seconds"])
		if err != nil || n < 1 || n > 30 {
			t.Fatalf("wait %q", a.Error.Args["seconds"])
		}
		waited += time.Duration(n) * time.Second
		c.move(time.Duration(n) * time.Second)
	}
}

// What the user asked for (0.65): the right login gets in, however often a
// wrong one was typed before, and nobody else can shut them out.
func TestRightLoginAlwaysGetsIn(t *testing.T) {
	p, _ := vaultPage(t)
	log, clock := listen(p), withClock(p)
	if _, err := p.app.AddAccount("Anna", annaWords, false); err != nil {
		t.Fatal(err)
	}
	server := farServer(t, p, true)
	const home, away, mobile = "203.0.113.7", "198.51.100.20", "192.0.2.44"
	type way struct {
		path        string
		right, lies m
	}
	ways := []way{
		{"/api/account/signin", m{"name": "Anna", "password": annaWords}, m{"name": "Anna", "password": "wrong words here"}},
		{"/api/owner/unlock", m{"password": master}, m{"password": "wrong words here"}},
	}
	known := map[string]*device{}
	for _, w := range ways {
		d, kept := farDevice(server)
		if code, _ := clock.try(t, d, w.path, w.right, home); code != http.StatusOK {
			t.Fatalf("%s: %d", w.path, code)
		}
		delete(kept, sessionCookie) // signed out, only known
		delete(kept, accountCookie)
		known[w.path] = d
	}
	// A hundred wrong ones from the home of the user, by somebody there.
	for i, w := range ways {
		for range []int{70, 30}[i] {
			d, _ := farDevice(server)
			if code, _ := clock.try(t, d, w.path, w.lies, home); code != http.StatusUnauthorized {
				t.Fatalf("%s wrong: %d", w.path, code)
			}
		}
	}
	for _, w := range ways {
		// From elsewhere, and on a device signed in before: at once.
		for what, d := range map[string]*device{"elsewhere": nil, "known": known[w.path]} {
			from := home
			if d == nil {
				d, _ = farDevice(server)
				from = mobile
			}
			if code, waited := clock.try(t, d, w.path, w.right, from); code != http.StatusOK || waited != 0 {
				t.Errorf("%s %s: %d after %v", w.path, what, code, waited)
			}
		}
		// On a new device at home: after half a minute at most.
		d, _ := farDevice(server)
		if code, waited := clock.try(t, d, w.path, w.right, home); code != http.StatusOK || waited > 30*time.Second {
			t.Errorf("%s at home: %d after %v", w.path, code, waited)
		}
	}
	// The own computer waits for nobody far away.
	p.mustPost("/api/unlock", m{"password": master})
	// A known device is one for its own account only, and not after a new password.
	for range 5 {
		clock.try(t, known[ways[0].path], ways[1].path, ways[1].lies, away)
	}
	if code, _ := known[ways[0].path].do(http.MethodPost, ways[1].path, ways[1].right, farFrom(away)); code != http.StatusTooManyRequests {
		t.Errorf("Anna's device is no known one of the owner: %d", code)
	}
	if n := log.refused(); n != 0 {
		t.Errorf("fail2ban of an older setup would count %d lines", n)
	}
	if n := log.count(`msg="wrong name or password from another device" client=203\.0\.113\.7`); n != 70 {
		t.Errorf("%d lines about wrong passwords", n)
	}
}

// A new password makes the devices of before strangers.
func TestKnownDeviceEndsWithThePassword(t *testing.T) {
	p, _ := vaultPage(t)
	withClock(p)
	acc, err := p.app.AddAccount("Anna", annaWords, false)
	if err != nil {
		t.Fatal(err)
	}
	server := farServer(t, p, true)
	d, kept := farDevice(server)
	d.want(http.StatusOK, "/api/account/signin", m{"name": "anna ", "password": annaWords}, farFrom("203.0.113.7"))
	d.want(http.StatusOK, "/api/owner/unlock", m{"password": master}, farFrom("203.0.113.7"))
	knows := func(id string) bool {
		cookie := kept[knownCookieName(id)]
		mac := p.app.KnownMac(id)
		_, ok := access.KnownLine(cookie, id, time.Now(), mac)
		return ok
	}
	if !knows(acc.ID) || !knows("") {
		t.Fatalf("not known: %v", kept)
	}
	if _, ok := access.KnownLine(kept[knownCookieName(acc.ID)], "", time.Now(), p.app.KnownMac("")); ok {
		t.Error("the cookie of an account counts for the owner")
	}
	p.mustPost("/api/accounts/change", m{"id": acc.ID, "what": "password", "password": annaWords + " more"})
	if knows(acc.ID) || !knows("") {
		t.Error("the new password of the account")
	}
	p.mustPost("/api/master/change", m{"old": master, "new": master + "!"})
	if knows("") {
		t.Error("the new master password")
	}
}

// A player that asks again and again with an old password slows nobody down,
// and streaming passwords wait for nothing.
func TestPlayersWaitForNobody(t *testing.T) {
	p, _ := vaultPage(t)
	log, clock := listen(p), withClock(p)
	acc, err := p.app.AddAccount("Anna", annaWords, true)
	if err != nil {
		t.Fatal(err)
	}
	pw := p.mustPost("/api/players/add", m{"account": acc.ID, "name": "TV", "days": 0})["password"].(string)
	d := newDevice(t, p, RemoteOptions{})
	player := func(pass string) davClient { return davClient{t: t, base: d.base, name: "Anna", pass: pass} }
	root := func(c davClient) int {
		code, _ := c.do("PROPFIND", "/dav/", "", map[string]string{"Depth": "0"})
		return code
	}
	for range 50 {
		if code := root(player("the old password")); code != http.StatusUnauthorized {
			t.Fatalf("old password: %d", code)
		}
	}
	if n := log.count(`msg="WebDAV: wrong name or password"`); n != 1 {
		t.Errorf("looked at %d times", n)
	}
	// A player begins with many requests at once, none may fail.
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if code := root(player(annaWords)); code != http.StatusMultiStatus {
				t.Errorf("right password, many at once: %d", code)
			}
		})
	}
	wg.Wait()
	// Somebody in the same home guesses.
	for i := 0; root(player(fmt.Sprint("guess ", i))) != http.StatusTooManyRequests; i++ {
		if i > 9 {
			t.Fatal("nothing slows guesses down")
		}
	}
	if code := root(player(pw)); code != http.StatusMultiStatus {
		t.Errorf("streaming password: %d", code)
	}
	// The password that was right before, after the program forgot the quick
	// answer, has a line of its own.
	p.srv.remote.davAuth.now = func() time.Time { return time.Now().Add(2 * davAuthKeep) }
	if code := root(player(annaWords)); code != http.StatusMultiStatus {
		t.Errorf("the right password of before: %d", code)
	}
	// The page does not wait for WebDAV.
	d.want(http.StatusOK, "/api/account/signin", m{"name": "Anna", "password": annaWords}, nil)
	// An old password that becomes the right one counts at once.
	p.mustPost("/api/accounts/change", m{"id": acc.ID, "what": "password", "password": "the old password"})
	clock.move(time.Minute)
	if code := root(player("the old password")); code != http.StatusMultiStatus {
		t.Errorf("right now: %d", code)
	}
	if n := log.refused(); n != 0 {
		t.Errorf("fail2ban of an older setup would count %d lines", n)
	}
}

// The logins for yt-dlp go into memory, and nothing of them stays.
func TestLoginsForYtDlpInMemory(t *testing.T) {
	ram, err := os.MkdirTemp("/dev/shm", "cc-test-")
	if err != nil {
		t.Skip("no folder in memory here: ", err)
	}
	defer os.RemoveAll(ram)
	t.Setenv("RUNTIME_DIRECTORY", ram)
	p, _ := vaultPage(t)
	p.mustPost("/api/logins", m{"text": "# Netscape HTTP Cookie File\n.video.example\tTRUE\t/\tTRUE\t4102444800\tsession\tsecret\n"})
	work, err := p.srv.newWork("fetch-")
	if err != nil {
		t.Fatal(err)
	}
	list, err := p.srv.loginsFor(work, "www.video.example")
	if err != nil || len(list) != 1 || !strings.HasPrefix(list[0].Cookies, ram+"/") {
		t.Fatalf("%+v %v", list, err)
	}
	if raw, err := os.ReadFile(list[0].Cookies); err != nil || !strings.Contains(string(raw), "secret") {
		t.Fatalf("%s %v", raw, err)
	}
	if left, err := os.ReadDir(work); err != nil || len(left) != 0 {
		t.Errorf("on the disk: %v %v", left, err)
	}
	// Memory full: the work folder, as before.
	if err := os.Remove(list[0].Cookies); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(list[0].Cookies, 0o700); err != nil {
		t.Fatal(err)
	}
	if list, err = p.srv.loginsFor(work, "www.video.example"); err != nil || list[0].Cookies != filepath.Join(work, "cookies.txt") {
		t.Errorf("%+v %v", list, err)
	}
	p.srv.dropWork(work)
	if left, err := filepath.Glob(ram + "/*/*"); err != nil || len(left) != 0 {
		t.Errorf("left in memory: %v %v", left, err)
	}
	if _, err := os.Stat(work); !os.IsNotExist(err) {
		t.Errorf("work folder: %v", err)
	}
}
