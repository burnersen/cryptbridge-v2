// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rclone/rclone/fs"
)

// status reads /api/status.
func (p *page) status() (st struct {
	Status struct {
		State   string `json:"state"`
		Uploads struct {
			Writing int `json:"writing"`
			Waiting int `json:"waiting"`
		} `json:"uploads"`
		Vaults []struct {
			ID    string `json:"id"`
			Space *struct {
				Total int64 `json:"total"`
				Free  int64 `json:"free"`
			} `json:"space"`
			Size *struct {
				Bytes int64 `json:"bytes"`
				Files int64 `json:"files"`
			} `json:"size"`
			Counting any `json:"counting"`
		} `json:"vaults"`
	} `json:"status"`
	Quitting  bool `json:"quitting"`
	QuitAsked bool `json:"quitAsked"`
}) {
	p.t.Helper()
	code, body := p.get("/api/status")
	if code != http.StatusOK {
		p.t.Fatalf("status: %d %s", code, body)
	}
	if err := json.Unmarshal(body, &st); err != nil {
		p.t.Fatal(err)
	}
	return st
}

// A file written into the vault's VFS waits for its upload: the status
// counts it, ending asks first, and "end when they are done" ends once it
// is in the vault. The size count leaves the trash out.
func TestStatusUploadsAndQuit(t *testing.T) {
	p, id := vaultPage(t)
	var quits atomic.Int32
	p.srv.opt.Quit = func() { quits.Add(1) }
	if code, body := p.upload(id, "a.bin", strings.Repeat("x", 1000), ""); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, body)
	}
	st := p.status()
	if st.Status.State != "off" || len(st.Status.Vaults) != 1 {
		t.Fatalf("status at the start: %+v", st)
	}

	// A file through the VFS (as a drive writes it) waits a few seconds
	// (the profile's write back) before it goes into the vault.
	d, err := p.app.Drive(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.VFS().WriteFile("b.bin", []byte("from the drive"), 0o600); err != nil {
		t.Fatal(err)
	}
	st = p.status()
	if st.Status.Uploads.Writing+st.Status.Uploads.Waiting != 1 || st.Status.State != "busy" {
		t.Fatalf("a waiting upload is not shown: %+v", st.Status)
	}
	code, out := p.post("/api/quit", map[string]string{})
	if code != http.StatusConflict || !strings.Contains(out["error"].(map[string]any)["msg"].(string), "on its way") {
		t.Fatalf("ending with a waiting upload: %d %v", code, out)
	}
	if quits.Load() != 0 {
		t.Fatal("ended although asked first")
	}
	// The tray's End asks the page.
	if !p.srv.RequestQuit() || !p.status().QuitAsked {
		t.Fatal("the tray's End must ask the page while files wait")
	}
	p.mustPost("/api/quit", map[string]string{"mode": "whenDone"})
	if st := p.status(); !st.Quitting || st.QuitAsked {
		t.Fatalf("after whenDone: %+v", st)
	}
	deadline := time.Now().Add(30 * time.Second)
	for quits.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("did not end after the upload; pending %d", p.app.PendingUploads())
		}
		time.Sleep(100 * time.Millisecond)
	}

	// The size: two files, the trash and the check file left out.
	p.job("/api/files/trash", map[string]any{"vault": id, "paths": []string{"a.bin"}})
	p.mustPost("/api/vaults/count", map[string]string{"id": id})
	deadline = time.Now().Add(20 * time.Second)
	for {
		st := p.status()
		v := st.Status.Vaults[0]
		if v.Size != nil && v.Counting == nil {
			if v.Size.Files != 1 || v.Size.Bytes != int64(len("from the drive")) {
				t.Fatalf("size %+v", *v.Size)
			}
			if v.Space == nil || v.Space.Free <= 0 {
				t.Errorf("space of a local vault: %+v", v.Space)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no size: %+v", v)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// The upload limits are checked, kept and handed to rclone; a page that
// sends only the lock time keeps them.
func TestUploadLimits(t *testing.T) {
	p := start(t)
	p.enter()
	p.mustPost("/api/setup", map[string]string{"password": master})
	if code, _ := p.post("/api/settings", map[string]any{"uploadsParallel": 40}); code != http.StatusBadRequest {
		t.Fatalf("40 uploads at once: %d", code)
	}
	if code, _ := p.post("/api/settings", map[string]any{"uploadMaxMBps": 0.01}); code != http.StatusBadRequest {
		t.Fatalf("0.01 MB/s: %d", code)
	}
	p.mustPost("/api/settings", map[string]any{"uploadsParallel": 2, "uploadMaxMBps": 1.5})
	if got := fs.GetConfig(nil).Transfers; got != 2 {
		t.Fatalf("rclone's transfers: %d", got)
	}
	p.mustPost("/api/settings", map[string]any{"lockMinutes": 30})
	_, body := p.get("/api/settings")
	var prefs prefs
	if err := json.Unmarshal(body, &prefs); err != nil || prefs.UploadsParallel != 2 || prefs.UploadMaxMBps != 1.5 || prefs.LockMinutes != 30 {
		t.Fatalf("settings %s", body)
	}
	p.mustPost("/api/settings", map[string]any{"uploadsParallel": 4, "uploadMaxMBps": 0})
	// An invalid value in the file falls back to its default alone.
	if err := os.WriteFile(p.srv.prefsPath(), []byte(`{"lockMinutes": 30, "uploadsParallel": 99, "uploadMaxMBps": 2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := p.srv.loadPrefs(); got.LockMinutes != 30 || got.UploadsParallel != 4 || got.UploadMaxMBps != 2 {
		t.Fatalf("loaded %+v", got)
	}
}
