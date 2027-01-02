// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func (p *page) partState(q url.Values) (int, map[string]any) {
	p.t.Helper()
	code, body := p.get("/api/upload/part?" + q.Encode())
	var out map[string]any
	json.Unmarshal(body, &out)
	return code, out
}

func (p *page) putPart(q url.Values, offset int, body string) (int, map[string]any) {
	p.t.Helper()
	q2 := url.Values{}
	for k, v := range q {
		q2[k] = v
	}
	q2.Set("offset", strconv.Itoa(offset))
	req, _ := http.NewRequest(http.MethodPut, p.base+"/api/upload/part?"+q2.Encode(), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := p.client.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// A file in pieces: the server says how much it has, refuses a piece that
// does not start there, and puts the whole file into the vault only when
// every piece is here. A name that is taken waits for a choice, the parts
// stay until then.
func TestUploadInParts(t *testing.T) {
	p, id := vaultPage(t)
	content := "first piece|second piece|last"
	q := url.Values{"vault": {id}, "path": {"Films/big.mkv"}, "size": {strconv.Itoa(len(content))}, "modified": {"1700000000000"}}
	key := map[string]any{"vault": id, "path": "Films/big.mkv", "size": len(content), "modified": 1700000000000}

	if code, out := p.partState(q); code != http.StatusOK || out["have"] != 0.0 || out["exists"] != false {
		t.Fatalf("state at the start: %d %v", code, out)
	}
	if code, out := p.putPart(q, 0, content[:12]); code != http.StatusOK || out["have"] != 12.0 {
		t.Fatalf("first piece: %d %v", code, out)
	}
	// A piece sent again (the page did not hear the answer) is refused, the parts stay as they are.
	if code, _ := p.putPart(q, 0, content[:12]); code != http.StatusConflict {
		t.Fatalf("piece at a wrong place: %d", code)
	}
	if code, _ := p.post("/api/upload/finish", key); code != http.StatusConflict {
		t.Fatalf("finishing before the end: %d", code)
	}
	// After a reload the page asks and goes on.
	_, out := p.partState(q)
	have := int(out["have"].(float64))
	if code, _ := p.putPart(q, have, content[have:]+"too much"); code != http.StatusBadRequest {
		t.Fatalf("a piece longer than the file: %d", code)
	}
	if code, out := p.putPart(q, have, content[have:]); code != http.StatusOK || out["have"] != float64(len(content)) {
		t.Fatalf("last piece: %d %v", code, out)
	}
	p.job("/api/upload/finish", key)
	if got := p.list(id, "Films"); got != "big.mkv" {
		t.Fatalf("in the vault: %q", got)
	}
	d, err := p.app.Drive(id)
	if err != nil {
		t.Fatal(err)
	}
	f, _, err := d.OpenFile("Films/big.mkv")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(f)
	f.Close()
	if string(got) != content {
		t.Fatalf("content in the vault: %q", got)
	}
	if left, _ := os.ReadDir(filepath.Join(p.dir, partsFolder)); len(left) != 0 {
		t.Fatalf("parts left after the finish: %v", left)
	}

	// The same name again: the state says it is taken; finishing without a
	// choice is refused and keeps the parts, with "keep both" it gets a free name.
	if _, out := p.partState(q); out["exists"] != true {
		t.Fatalf("taken name not seen: %v", out)
	}
	p.putPart(q, 0, content)
	if code, _ := p.post("/api/upload/finish", key); code != http.StatusConflict {
		t.Fatalf("finish over a taken name: %d", code)
	}
	if _, out := p.partState(q); out["have"] != float64(len(content)) {
		t.Fatalf("parts gone after the refusal: %v", out)
	}
	key["mode"] = "keep"
	p.job("/api/upload/finish", key)
	if got := p.list(id, "Films"); got != "big (2).mkv big.mkv" {
		t.Fatalf("keep both: %q", got)
	}

	// Stopped: the parts are dropped.
	p.putPart(q, 0, content[:5])
	delete(key, "mode")
	p.mustPost("/api/upload/forget", key)
	if _, out := p.partState(q); out["have"] != 0.0 {
		t.Fatalf("parts kept after forget: %v", out)
	}

	// Nothing outside the vault: a path that climbs out, a size of nothing.
	for _, bad := range []url.Values{
		{"vault": {id}, "path": {"../x"}, "size": {"3"}, "modified": {"1"}},
		{"vault": {id}, "path": {"x"}, "size": {"0"}, "modified": {"1"}},
		{"vault": {"nope"}, "path": {"x"}, "size": {"3"}, "modified": {"1"}},
	} {
		if code, _ := p.putPart(bad, 0, "abc"); code == http.StatusOK {
			t.Errorf("piece for %v taken", bad)
		}
	}
}

// Parts nobody went on with for a week are removed at the start.
func TestOldPartsAreSwept(t *testing.T) {
	dir := t.TempDir()
	ps := newParts(dir)
	os.MkdirAll(ps.dir, 0o700)
	old, fresh := filepath.Join(ps.dir, "old.part"), filepath.Join(ps.dir, "fresh.part")
	os.WriteFile(old, []byte("x"), 0o600)
	os.WriteFile(fresh, []byte("x"), 0o600)
	week := time.Now().Add(-8 * 24 * time.Hour)
	os.Chtimes(old, week, week)
	ps.sweep(time.Now())
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("old parts kept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("fresh parts removed")
	}
}

// The whole file goes into the vault as a job: the page that sent it may be
// closed. Until its turn comes it counts as an upload on its way, and the
// same file chosen again is told to be on its way. Stopped, its parts go;
// when the program ends, they stay.
func TestHandedOverFileNeedsNoPage(t *testing.T) {
	p, id := vaultPage(t)
	content := "0123456789"
	q := url.Values{"vault": {id}, "path": {"Films/a.mkv"}, "size": {strconv.Itoa(len(content))}, "modified": {"1"}}
	key := map[string]any{"vault": id, "path": "Films/a.mkv", "size": len(content), "modified": 1}

	p.srv.partSlot <- struct{}{} // another file goes first
	p.putPart(q, 0, content)
	job := p.mustPost("/api/upload/finish", key)["job"].(string) // answers at once
	if n := p.app.PendingUploads(); n != 1 {
		t.Fatalf("pending while it waits: %d", n)
	}
	if _, out := p.partState(q); out["saving"] != true || out["wait"] != nil {
		t.Fatalf("state while it waits: %v", out)
	}
	if code, _ := p.post("/api/upload/finish", key); code != http.StatusConflict {
		t.Fatalf("handed over twice: %d", code)
	}
	<-p.srv.partSlot
	if j := p.waitJob(job); j["state"] != "done" || j["kind"] != "upload" || j["title"] != "a.mkv" {
		t.Fatalf("job: %v", j)
	}
	if got := p.list(id, "Films"); got != "a.mkv" {
		t.Fatalf("in the vault: %q", got)
	}

	// Stopped while it waits.
	key["mode"] = "keep"
	p.srv.partSlot <- struct{}{}
	p.putPart(q, 0, content)
	job = p.mustPost("/api/upload/finish", key)["job"].(string)
	p.mustPost("/api/jobs/cancel", map[string]string{"id": job})
	p.srv.jobs.Wait()
	if _, out := p.partState(q); out["have"] != 0.0 || out["saving"] != nil {
		t.Fatalf("stopped: %v", out)
	}

	// The program ends while it waits.
	p.putPart(q, 0, content)
	p.mustPost("/api/upload/finish", key)
	p.srv.Close()
	if _, out := p.partState(q); out["have"] != float64(len(content)) || out["saving"] != nil {
		t.Fatalf("after the end of the program: %v", out)
	}
	if n := p.app.PendingUploads(); n != 0 {
		t.Fatalf("pending at the end: %d", n)
	}
}

// Files that do not fit wait only while others make room.
func TestPartsFit(t *testing.T) {
	ps := newParts(t.TempDir())
	if !ps.fits(1) || ps.fits(1<<60) {
		t.Fatal("room for a byte and none for an exabyte expected")
	}
}

// A file whose pieces are coming counts as an upload on its way (the tray
// turns orange from the first piece), until it is finished or dropped, or
// no piece came for a while (the page was closed).
func TestArrivingPiecesCountAsUploads(t *testing.T) {
	p, id := vaultPage(t)
	content := "0123456789"
	q := url.Values{"vault": {id}, "path": {"a.mkv"}, "size": {strconv.Itoa(len(content))}, "modified": {"1"}}
	key := map[string]any{"vault": id, "path": "a.mkv", "size": len(content), "modified": 1}
	if n := p.app.PendingUploads(); n != 0 {
		t.Fatalf("pending at the start: %d", n)
	}
	p.putPart(q, 0, content[:4])
	if n := p.app.PendingUploads(); n != 1 {
		t.Fatalf("pending while pieces come: %d", n)
	}
	if st := p.app.Status(); st.Uploads.Writing != 1 || st.State != "busy" {
		t.Fatalf("status while pieces come: %+v", st.Uploads)
	}
	p.putPart(q, 4, content[4:])
	p.job("/api/upload/finish", key)
	if n := p.app.PendingUploads(); n != 0 {
		t.Fatalf("pending after the finish: %d", n)
	}

	// A file nobody goes on with stops counting.
	ps := newParts(t.TempDir())
	at := time.Unix(1000, 0)
	ps.now = func() time.Time { return at }
	ps.arrive("x", "v1")
	ps.arrive("y", "v1")
	if got := ps.Arriving(); got["v1"] != 2 {
		t.Fatalf("arriving: %v", got)
	}
	ps.gone("y")
	at = at.Add(arrivingIdle + time.Second)
	if got := ps.Arriving(); len(got) != 0 {
		t.Fatalf("arriving after a pause: %v", got)
	}
}
