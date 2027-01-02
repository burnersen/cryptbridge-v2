// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// davClient is a video player or a file app with a name and password.
type davClient struct {
	t          *testing.T
	base       string
	name, pass string
}

func (c davClient) do(method, path string, body string, header map[string]string) (int, string) {
	c.t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	if c.name != "" {
		req.SetBasicAuth(c.name, c.pass)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

// listing returns the hrefs of a PROPFIND with depth 1.
func (c davClient) listing(path string) (int, string) {
	c.t.Helper()
	code, body := c.do("PROPFIND", path, "", map[string]string{"Depth": "1"})
	var hrefs []string
	for _, part := range strings.Split(body, "<D:href>")[1:] {
		hrefs = append(hrefs, part[:strings.Index(part, "</D:href>")])
	}
	return code, strings.Join(hrefs, " ")
}

func TestWebDAVWithAccounts(t *testing.T) {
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
	ts := httptest.NewServer(p.srv.RemoteHandler(RemoteOptions{}))
	t.Cleanup(ts.Close)

	nobody := davClient{t: t, base: ts.URL}
	if code, _ := nobody.do("PROPFIND", "/dav/", "", map[string]string{"Depth": "1"}); code != http.StatusUnauthorized {
		t.Fatalf("without sign-in: %d", code)
	}
	wrong := davClient{t: t, base: ts.URL, name: "Anna", pass: "wrong words!!"}
	if code, _ := wrong.listing("/dav/"); code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", code)
	}

	// Anna sees the vault, Films and A.mp4, nothing else.
	a := davClient{t: t, base: ts.URL, name: "anna", pass: "four short easy words"}
	if code, got := a.listing("/dav/"); code != http.StatusMultiStatus || got != "/dav/ /dav/Films/" {
		t.Fatalf("root: %d %q", code, got)
	}
	if _, got := a.listing("/dav/Films/"); got != "/dav/Films/ /dav/Films/Films/" {
		t.Fatalf("vault: %q", got)
	}
	if _, got := a.listing("/dav/Films/Films/"); got != "/dav/Films/Films/ /dav/Films/Films/A.mp4" {
		t.Fatalf("Films: %q", got)
	}
	for _, path := range []string{"/dav/Films/Private/C.txt", "/dav/Films/Films/Horror/B.mp4", "/dav/Films/.cryptbridge-vault"} {
		if code, _ := a.do(http.MethodGet, path, "", nil); code != http.StatusNotFound {
			t.Fatalf("%s: %d", path, code)
		}
	}
	if code, body := a.do(http.MethodGet, "/dav/Films/Films/A.mp4", "", nil); code != http.StatusOK || body != "content of Films/A.mp4" {
		t.Fatalf("read: %d %q", code, body)
	}
	// A piece of the film, as a player asks for it.
	if code, body := a.do(http.MethodGet, "/dav/Films/Films/A.mp4", "", map[string]string{"Range": "bytes=11-15"}); code != http.StatusPartialContent || body != "Films" {
		t.Fatalf("range: %d %q", code, body)
	}
	// Watching only: no changes.
	for _, m := range []string{http.MethodPut, http.MethodDelete, "MKCOL", "MOVE", "LOCK"} {
		if code, _ := a.do(m, "/dav/Films/Films/A.mp4", "x", nil); code != http.StatusForbidden {
			t.Fatalf("%s by a user: %d", m, code)
		}
	}
	// Another web page in a browser that knows the password gets nothing.
	if code, _ := a.do(http.MethodGet, "/dav/Films/Films/A.mp4", "", map[string]string{"Origin": "http://evil.example.org"}); code != http.StatusForbidden {
		t.Fatalf("other origin: %d", code)
	}

	// The administrator changes files.
	ad := davClient{t: t, base: ts.URL, name: "Admin", pass: "the admin password"}
	steps := []struct {
		method, path, body string
		header             map[string]string
		want               int
	}{
		{"MKCOL", "/dav/Films/New", "", nil, http.StatusCreated},
		{"MKCOL", "/dav/Films/New", "", nil, http.StatusMethodNotAllowed},
		{"MKCOL", "/dav/Films/No/Deeper", "", nil, http.StatusConflict},
		{http.MethodPut, "/dav/Films/New/D.txt", "new file", nil, http.StatusCreated},
		{http.MethodPut, "/dav/Films/New/D.txt", "newer file", nil, http.StatusNoContent},
		{"MOVE", "/dav/Films/New/D.txt", "", map[string]string{"Destination": ts.URL + "/dav/Films/New/E.txt"}, http.StatusCreated},
		{"COPY", "/dav/Films/New/E.txt", "", map[string]string{"Destination": "/dav/Films/Private/F.txt"}, http.StatusCreated},
		{"COPY", "/dav/Films/New/E.txt", "", map[string]string{"Destination": "/dav/Films/Private/F.txt", "Overwrite": "F"}, http.StatusPreconditionFailed},
		{"MOVE", "/dav/Films/New", "", map[string]string{"Destination": "/dav/Films/New/Inside"}, http.StatusForbidden},
		{http.MethodDelete, "/dav/Films/New/E.txt", "", nil, http.StatusNoContent},
		{http.MethodDelete, "/dav/Films/", "", nil, http.StatusForbidden},
		{http.MethodPut, "/dav/Films/.trash/x", "x", nil, http.StatusNotFound},
		{"MOVE", "/dav/Films/Private/F.txt", "", map[string]string{"Destination": "http://elsewhere.example.org/dav/Films/G.txt"}, http.StatusBadGateway},
	}
	for _, s := range steps {
		if code, body := ad.do(s.method, s.path, s.body, s.header); code != s.want {
			t.Fatalf("%s %s: %d, want %d (%s)", s.method, s.path, code, s.want, body)
		}
	}
	// Finder and Windows lock a new name before they write it.
	lock := `<?xml version="1.0" encoding="utf-8"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockinfo>`
	if code, body := ad.do("LOCK", "/dav/Films/Private/Locked.txt", lock, map[string]string{"Timeout": "Second-60"}); code != http.StatusCreated {
		t.Fatalf("lock of a new name: %d %s", code, body)
	}
	if code, _ := ad.do(http.MethodDelete, "/dav/Films/Private/Locked.txt", "", nil); code != http.StatusNoContent {
		t.Fatalf("delete of the locked name: %d", code)
	}
	if _, got := ad.listing("/dav/Films/Private/"); got != "/dav/Films/Private/ /dav/Films/Private/C.txt /dav/Films/Private/F.txt" {
		t.Fatalf("Private: %q", got)
	}
	if code, body := ad.do(http.MethodGet, "/dav/Films/Private/F.txt", "", nil); code != http.StatusOK || body != "newer file" {
		t.Fatalf("copied: %d %q", code, body)
	}
	if _, got := ad.listing("/dav/Films/New/"); got != "/dav/Films/New/" {
		t.Fatalf("New after delete: %q", got)
	}
	// Deleted means gone for good, as from the page: nothing in the trash.
	if d, err := p.app.Drive(id); err != nil {
		t.Fatal(err)
	} else if list, err := d.TrashList(context.Background()); err != nil || len(list) != 0 {
		t.Fatalf("trash: %v %v", list, err)
	}

	// A new password ends the sign-in kept in memory at once.
	if err := p.app.SetAccountPassword(anna.ID, "another four words"); err != nil {
		t.Fatal(err)
	}
	if code, _ := a.listing("/dav/"); code != http.StatusUnauthorized {
		t.Fatalf("old password after the change: %d", code)
	}
}

// A video player over WebDAV asks in pieces as Safari does: after a piece
// the read ahead goes on, and the film's length is read for it (0.38.4).
func TestWebDAVReadsAhead(t *testing.T) {
	p, id := vaultPage(t)
	if code, out := p.upload(id, "Films/A.mp4", strings.Repeat("x", 4096), ""); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, out)
	}
	acc, err := p.app.AddAccount("Infuse", "a password for the player", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.app.Tick(acc.ID, id, "Films", true); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(p.srv.RemoteHandler(RemoteOptions{}))
	t.Cleanup(ts.Close)
	c := davClient{t: t, base: ts.URL, name: "Infuse", pass: "a password for the player"}
	if code, _ := c.do(http.MethodGet, "/dav/Films/Films/A.mp4", "", map[string]string{"Range": "bytes=0-99"}); code != http.StatusPartialContent {
		t.Fatalf("range: %d", code)
	}
	for range 100 {
		p.srv.prefetch.mu.Lock()
		n := 0
		for k := range p.srv.prefetch.lengths {
			if k.vault == id && k.path == "Films/A.mp4" && k.size == 4096 {
				n++
			}
		}
		running := len(p.srv.prefetch.runs)
		p.srv.prefetch.mu.Unlock()
		if n == 1 && running == 0 { // the read ahead is done before the vault goes
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the piece did not reach the read ahead")
}
