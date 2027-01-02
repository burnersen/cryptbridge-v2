// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/jobs"
)

// Who sees, stops and clears whose jobs: the owner all, an administrator
// the own ones and those of accounts that only watch, everyone else the
// own ones.
func TestEveryoneSeesTheirOwnJobs(t *testing.T) {
	p, id := vaultPage(t)
	p.upload(id, "Films/a.mp4", "film", "")
	ids := map[string]string{"owner": ""}
	devices := map[string]*device{}
	for name, admin := range map[string]bool{"Ann": true, "Bob": true, "Eve": false} {
		acc, err := p.app.AddAccount(name, "four short easy words", admin)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = acc.ID
		d := newDevice(t, p, RemoteOptions{})
		if code, body := d.post("/api/account/signin", map[string]string{"name": name, "password": "four short easy words"}); code != http.StatusOK {
			t.Fatalf("sign in %s: %d %s", name, code, body)
		}
		devices[name] = d
	}
	running := map[string]string{}
	for name, acc := range ids {
		running[name] = p.srv.jobs.Start(jobs.Job{Kind: "shrink", Vault: id, Title: "of " + name, Owner: acc, By: strings.TrimPrefix(name, "owner")},
			func(ctx context.Context, _ *drive.Progress) error { <-ctx.Done(); return ctx.Err() })
	}
	see := func(body []byte) string {
		var res struct{ Jobs []struct{ Title, By string } }
		if err := json.Unmarshal(body, &res); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, j := range res.Jobs {
			out = append(out, j.Title+"/"+j.By)
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	_, body := p.get("/api/jobs")
	if got := see(body); got != "of Ann/Ann of Bob/Bob of Eve/Eve of owner/" {
		t.Errorf("the owner sees %q", got)
	}
	for name, want := range map[string]string{"Ann": "of Ann/ of Eve/Eve", "Bob": "of Bob/ of Eve/Eve"} {
		_, body := devices[name].get("/api/jobs")
		if got := see(body); got != want {
			t.Errorf("%s sees %q, want %q", name, got, want)
		}
	}
	// An account that only watches has no jobs to look at yet; the rule holds all the same.
	eve, _ := p.app.Account(ids["Eve"])
	for name, want := range map[string]bool{"owner": false, "Ann": false, "Eve": true} {
		if j, _ := p.srv.jobs.Get(running[name]); p.srv.mayJob(who{account: eve}, j) != want {
			t.Errorf("Eve and the job of %s: not %v", name, want)
		}
	}
	if j, _ := p.srv.jobs.Get(running["owner"]); p.srv.mayJob(who{}, j) {
		t.Error("nobody may see a job")
	}

	// Stopping: someone else's job is as good as not there.
	for _, c := range []struct {
		who, job string
		want     bool
	}{{"Ann", "owner", false}, {"Ann", "Bob", false}, {"Ann", "Eve", true}, {"Ann", "Ann", true}} {
		_, body := devices[c.who].post("/api/jobs/cancel", map[string]string{"id": running[c.job]})
		if got := strings.Contains(string(body), "true"); got != c.want {
			t.Errorf("%s stops the job of %s: %v", c.who, c.job, got)
		}
	}
	if out := p.mustPost("/api/jobs/cancel", map[string]string{"id": running["Bob"]}); out["cancelled"] != true {
		t.Error("the owner could not stop a job")
	}
	// Clearing takes only what one sees: Bob's and Eve's go, Ann's stays.
	devices["Bob"].post("/api/jobs/clear", map[string]any{})
	_, body = p.get("/api/jobs")
	if got := see(body); got != "of Ann/Ann of owner/" {
		t.Errorf("after Bob cleared: %q", got)
	}

	// A job started on the page carries its account.
	_, body = devices["Ann"].post("/api/files/delete", map[string]any{"vault": id, "paths": []string{"Films/a.mp4"}})
	var res struct{ Job string }
	json.Unmarshal(body, &res)
	if j, ok := p.srv.jobs.Get(res.Job); !ok || j.Owner != ids["Ann"] || j.By != "Ann" {
		t.Errorf("owner of the job: %+v", j)
	}
}

// A copied link opens in any program of this computer, without the key;
// nothing else does. While other devices may come in, it carries an
// address they reach too.
func TestCopiedLinkNeedsNoKey(t *testing.T) {
	p, id := vaultPage(t)
	p.upload(id, "a.mp4", "hello film", "")
	plain := func(path string) (int, string) {
		resp, err := http.Get(p.base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	file := map[string]any{"vault": id, "path": "a.mp4"}
	out := p.mustPost("/api/link", file)
	if out["here"] != true {
		t.Fatalf("link of this computer: %v", out)
	}
	if code, body := plain(out["url"].(string)); code != http.StatusOK || body != "hello film" {
		t.Fatalf("link in another program: %d %q", code, body)
	}
	zip := p.mustPost("/api/files/zip", map[string]any{"vault": id, "paths": []string{"a.mp4"}, "link": true})
	if code, body := plain(zip["url"].(string)); code != http.StatusOK || !strings.HasPrefix(body, "PK") {
		t.Fatalf("ZIP link in another program: %d", code)
	}
	stream := p.mustPost("/api/open", file)["url"].(string)
	for _, path := range []string{stream, "/stream/nonsense/a.mp4", "/", "/api/state", out["url"].(string) + "/../../../api/state"} {
		if code, body := plain(path); code != http.StatusForbidden || strings.Contains(body, "hello film") {
			t.Errorf("%s without the key: %d", path, code)
		}
	}
	resp, err := http.Post(p.base+out["url"].(string), "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("POST to a link: %d", resp.StatusCode)
	}

	// With the access from other devices: the address of the card that leads out.
	oldAddrs, oldIP := interfaceAddrs, outwardIP
	defer func() { interfaceAddrs, outwardIP = oldAddrs, oldIP }()
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("172.20.0.1"), Mask: net.CIDRMask(20, 32)},
			&net.IPNet{IP: net.ParseIP("192.168.1.20"), Mask: net.CIDRMask(24, 32)}}, nil
	}
	outwardIP = func() string { return "192.168.1.20" }
	d := newDevice(t, p, RemoteOptions{})
	p.srv.liveRemote = ":47824"
	out = p.mustPost("/api/link", file)
	url := out["url"].(string)
	if !strings.HasPrefix(url, "http://192.168.1.20:47824/stream/") || out["here"] != nil {
		t.Fatalf("link of the home network: %v", out)
	}
	if code, body := d.get(strings.TrimPrefix(url, "http://192.168.1.20:47824")); code != http.StatusOK || string(body) != "hello film" {
		t.Fatalf("on another device: %d %q", code, body)
	}
	outwardIP = func() string { return "10.8.0.2" } // a VPN: not an address of the list
	if url := p.mustPost("/api/link", file)["url"].(string); !strings.HasPrefix(url, "http://172.20.0.1:47824/") {
		t.Errorf("without a match the first address: %s", url)
	}
	// Behind Caddy: the name of the server.
	newDevice(t, p, RemoteOptions{Hosts: []string{"vault.example.org"}, TrustProxy: true})
	p.srv.liveRemote = "127.0.0.1:47824"
	if url := p.mustPost("/api/link", file)["url"].(string); !strings.HasPrefix(url, "https://vault.example.org/stream/") {
		t.Errorf("behind a proxy: %s", url)
	}
}

// The address shown carries the key only until there is a master password.
func TestShownAddressHidesTheKey(t *testing.T) {
	p := start(t)
	if !strings.Contains(p.srv.Address(), "?t=") {
		t.Errorf("before the first master password: %s", p.srv.Address())
	}
	p.enter()
	p.mustPost("/api/setup", map[string]string{"password": master})
	if got := p.srv.Address(); got != p.base+"/" {
		t.Errorf("afterwards: %s", got)
	}
}
