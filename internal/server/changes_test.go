// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"
)

// An open page waits on /api/changes and hears of a change made through
// the program at once, from any page (0.29.12).
func TestPageHearsOfChangesAtOnce(t *testing.T) {
	p, id := vaultPage(t)
	changes := func(since string) (int, map[string]any) {
		resp, err := p.client.Get(p.base + "/api/changes?vault=" + id + "&path=&since=" + since)
		if err != nil {
			return 0, nil
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(body, &out) // ignore: a bad answer fails below
		return resp.StatusCode, out
	}
	code, first := changes("")
	if code != http.StatusOK || first["gen"] == nil || first["reports"] != false {
		t.Fatalf("without since: %d %v", code, first)
	}

	type answer struct {
		code int
		out  map[string]any
		took time.Duration
	}
	got := make(chan answer, 1)
	go func() {
		start := time.Now()
		code, out := changes(first["gen"].(string))
		got <- answer{code, out, time.Since(start)}
	}()
	select {
	case a := <-got:
		t.Fatalf("answered before any change: %v", a)
	case <-time.After(300 * time.Millisecond):
	}
	p.mustPost("/api/files/mkdir", map[string]string{"vault": id, "dir": "", "name": "New"})
	select {
	case a := <-got:
		if a.code != http.StatusOK || a.out["gen"] == first["gen"] {
			t.Fatalf("after a change: %v", a)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting page did not hear of the change")
	}

	// Without a change the answer comes after changesWait, with the same number.
	old := changesWait
	changesWait = 100 * time.Millisecond
	t.Cleanup(func() { changesWait = old })
	_, now := changes("")
	if code, out := changes(now["gen"].(string)); code != http.StatusOK || out["gen"] != now["gen"] {
		t.Fatalf("quiet: %d %v", code, out)
	}
	if code, _ := changes("x"); code != http.StatusOK {
		t.Fatalf("a bad since answers at once: %d", code)
	}
}
