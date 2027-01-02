// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rclone/rclone/fs/operations"

	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/mount"
	"github.com/burnersen/CryptCentral/internal/vault"
)

func needFuse(t *testing.T) {
	t.Helper()
	if !mount.Check().OK {
		t.Skip("fusermount is missing")
	}
	f, err := os.OpenFile("/dev/fuse", os.O_RDWR, 0)
	if err != nil {
		t.Skip("no FUSE here:", err)
	}
	f.Close()
}

// vaultInfo reads one vault of /api/vaults.
func (p *page) vaultInfo(id string) app.VaultInfo {
	p.t.Helper()
	code, body := p.get("/api/vaults")
	var out struct{ Vaults []app.VaultInfo }
	if code != http.StatusOK || json.Unmarshal(body, &out) != nil {
		p.t.Fatalf("vaults: %d %s", code, body)
	}
	for _, v := range out.Vaults {
		if v.ID == id {
			return v
		}
	}
	p.t.Fatalf("vault %s missing", id)
	return app.VaultInfo{}
}

// eventually waits until ok, for drives that connect in the background.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out: " + what)
}

// Programs other than the test process use the drive: the process serves
// it, and Go's poller could wait on its own answer.
func shell(t *testing.T, script string, args ...string) string {
	t.Helper()
	out, err := exec.Command("sh", append([]string{"-c", script, "sh"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v: %s", script, err, out)
	}
	return string(out)
}

func TestVaultAsDrive(t *testing.T) {
	needFuse(t)
	p := start(t)
	p.enter()
	p.mustPost("/api/setup", map[string]string{"password": master})
	dir := filepath.Join(t.TempDir(), "Vault")
	keys := vault.Keys{Password: "vault password", Salt: "vault salt"}
	out := p.mustPost("/api/vaults/create", map[string]any{
		"name": "My Films", "location": vault.Location{Path: dir}, "crypt": vault.DefaultCrypt(), "keys": keys, "profile": "films",
	})
	id := out["vault"].(map[string]any)["id"].(string)
	ctx := context.Background()
	f, err := vault.Open(ctx, "drivetest", vault.Location{Path: dir}, vault.DefaultCrypt(), keys)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := operations.Rcat(ctx, f, "Films/Holiday.mp4", io.NopCloser(strings.NewReader("frames")), time.Now(), nil); err != nil {
		t.Fatal(err)
	}

	code, body := p.get("/api/drives")
	if code != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("drives: %d %s", code, body)
	}
	want := filepath.Join(p.dir, "drives", "My Films")
	if v := p.vaultInfo(id); v.Mount != want || v.Drive != "" {
		t.Fatalf("suggested place: %+v", v)
	}

	point := p.mustPost("/api/drives/connect", map[string]string{"id": id, "point": ""})["point"].(string)
	if point != want {
		t.Fatalf("connected at %s", point)
	}
	if got := shell(t, `cat "$1/Films/Holiday.mp4"`, point); got != "frames" {
		t.Fatalf("read through the drive: %q", got)
	}
	if got := shell(t, `ls -A "$1"`, point); strings.Contains(got, ".cryptbridge-vault") || !strings.Contains(got, "Films") {
		t.Fatalf("the drive shows: %q", got)
	}
	shell(t, `printf note > "$1/Films/note.txt"`, point)
	// The kernel tells the drive about the closed file only after close()
	// returned; rclone 1.76 reads the file's size there outside its lock
	// (vfscache Item._actualClose), so the list waits until the file is
	// queued for its upload or in the vault, or -race sees rclone's race.
	eventually(t, "note.txt handed to the upload", func() bool {
		d, err := p.app.Drive(id)
		if err != nil {
			return false
		}
		if d.Waiting() > 0 {
			return true
		}
		_, err = f.NewObject(ctx, "Films/note.txt")
		return err == nil
	})
	if code, body := p.get("/api/list?vault=" + id + "&path=Films"); code != http.StatusOK || !strings.Contains(string(body), `"note.txt"`) {
		t.Fatalf("the page must see what the drive wrote: %d %s", code, body)
	}
	if v := p.vaultInfo(id); v.Drive != point {
		t.Fatalf("drive in the list: %+v", v)
	}

	// Another profile opens the vault anew: the drive comes back by itself.
	p.mustPost("/api/vaults/update", map[string]any{"id": id, "name": "My Films", "profile": "documents"})
	eventually(t, "drive back after the profile change", func() bool { return p.vaultInfo(id).Drive == point })
	if got := shell(t, `cat "$1/Films/note.txt"`, point); got != "note" {
		t.Fatalf("after the profile change: %q", got)
	}

	// A second connect is not an error; a full folder is refused.
	p.mustPost("/api/drives/connect", map[string]string{"id": id, "point": ""})
	p.mustPost("/api/drives/disconnect", map[string]string{"id": id})
	full := t.TempDir()
	if err := os.WriteFile(filepath.Join(full, "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := p.post("/api/drives/connect", map[string]string{"id": id, "point": full}); code != http.StatusConflict ||
		!strings.Contains(out["error"].(map[string]any)["msg"].(string), "not empty") {
		t.Fatalf("full folder: %d %v", code, out)
	}
	if _, err := os.Stat(point); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the folder of the drive must go with it: %v", err)
	}
	if code, _ := p.get("/api/list?vault=" + id + "&path=Films"); code != http.StatusOK {
		t.Fatal("the page must go on after the drive is gone")
	}

	// Connect on start: a new program on the same keyring.
	p.mustPost("/api/drives/auto", map[string]any{"id": id, "on": true})
	p.app.Close()
	a2 := app.New(ctx, app.Options{DataDir: p.dir, CacheMax: 1 << 30, MountDir: filepath.Join(p.dir, "drives"), DiskRoot: filepath.Dir(p.dir)}, slog.New(slog.DiscardHandler))
	t.Cleanup(a2.Close)
	if err := a2.Unlock(master); err != nil {
		t.Fatal(err)
	}
	eventually(t, "drive connected on start", func() bool {
		vs, err := a2.Vaults()
		return err == nil && len(vs) == 1 && vs[0].Drive == point
	})
	if got := shell(t, `cat "$1/Films/Holiday.mp4"`, point); got != "frames" {
		t.Fatalf("read after connect on start: %q", got)
	}
	a2.Close()
	if _, err := os.Stat(point); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Close must remove the drive: %v", err)
	}
}

// The watcher (app/watch.go): a stick that goes and comes, and a drive
// that ends from outside.
func TestDriveComesBackByItself(t *testing.T) {
	needFuse(t)
	p := start(t)
	p.enter()
	p.mustPost("/api/setup", map[string]string{"password": master})
	dir := filepath.Join(t.TempDir(), "Stick", "Vault")
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	out := p.mustPost("/api/vaults/create", map[string]any{
		"name": "Stick", "location": vault.Location{Path: dir}, "crypt": vault.DefaultCrypt(),
		"keys": vault.Keys{Password: "vault password", Salt: "vault salt"}, "profile": "films",
	})
	id := out["vault"].(map[string]any)["id"].(string)
	point := p.mustPost("/api/drives/connect", map[string]string{"id": id, "point": ""})["point"].(string)
	shell(t, `printf one > "$1/a.txt"`, point)

	// The drive ends from outside, as after a crash of FUSE: back by itself.
	shell(t, `fusermount3 -u "$1" || fusermount -u "$1"`, point)
	eventually(t, "the drive noticed its end", func() bool { return p.vaultInfo(id).Drive == "" || !fuseAt(point) })
	eventually(t, "drive back after it ended from outside", func() bool {
		v := p.vaultInfo(id)
		return fuseAt(point) && v.Drive == point && v.DriveState == app.DriveConnected
	})
	if got := shell(t, `cat "$1/a.txt"`, point); got != "one" {
		t.Fatalf("after reconnecting: %q", got)
	}

	// The stick is pulled: the drive closes and waits. (Pulled while a file
	// waits for its upload, rclone would make the folder anew: on Windows the
	// new folder is told apart, on Linux a stick's mount folder belongs to
	// root. Here the file is in the vault first.)
	eventually(t, "a.txt in the vault", func() bool { e, _ := os.ReadDir(dir); return len(e) >= 2 })
	if err := os.Rename(dir, dir+"-away"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "drive closed when its folder went", func() bool {
		v := p.vaultInfo(id)
		return !fuseAt(point) && v.Drive == "" && v.DriveState == app.DriveWaiting && v.DriveWaiting == dir
	})
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("nothing may be made where the folder was")
	}
	// Plugged in again: connected again.
	if err := os.Rename(dir+"-away", dir); err != nil {
		t.Fatal(err)
	}
	eventually(t, "drive back when its folder came", func() bool { return fuseAt(point) && p.vaultInfo(id).Drive == point })
	if got := shell(t, `cat "$1/a.txt"`, point); got != "one" {
		t.Fatalf("after the stick came back: %q", got)
	}

	// Disconnecting stops the watcher for this drive; a connect without the
	// folder waits for it.
	p.mustPost("/api/drives/disconnect", map[string]string{"id": id})
	os.Rename(dir, dir+"-away")
	if pt := p.mustPost("/api/drives/connect", map[string]string{"id": id, "point": ""})["point"]; pt != "" {
		t.Fatalf("connect without the folder: %v", pt)
	}
	if v := p.vaultInfo(id); v.DriveState != app.DriveWaiting {
		t.Fatalf("state: %+v", v)
	}
	p.mustPost("/api/drives/disconnect", map[string]string{"id": id})
	if v := p.vaultInfo(id); v.DriveState != app.DriveOff {
		t.Fatalf("after Stop waiting: %+v", v)
	}
}

// fuseAt reports whether a drive of the program is mounted at point.
func fuseAt(point string) bool {
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Fields(line)
		if len(f) > 4 && f[4] == point && strings.Contains(line, "fuse") {
			return true
		}
	}
	return false
}
