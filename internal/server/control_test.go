// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rclone/rclone/fs/config/obscure"

	"github.com/burnersen/CryptCentral/internal/control"
	"github.com/burnersen/CryptCentral/internal/mount"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// door serves the control door of p on a Unix socket, as serve.go does.
func door(t *testing.T, p *page) *control.Client {
	t.Helper()
	if !control.Supported() {
		t.Skip("no control door on this system")
	}
	// A short folder: a socket path holds at most 107 bytes.
	dir, err := os.MkdirTemp("", "cc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, control.SocketName)
	ln, err := control.Listen(socket)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(socket); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket rights: %v %v", fi.Mode(), err)
	}
	hs := &http.Server{Handler: p.srv.ControlHandler(), ReadHeaderTimeout: 5 * time.Second}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	return control.Dial(socket)
}

func TestControlDoorShowsAndSwitches(t *testing.T) {
	p, id := vaultPage(t)
	c := door(t, p)
	ctx := context.Background()

	st, err := c.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Unlocked || st.Setup || len(st.Vaults) != 1 || st.Vaults[0].ID != id || st.Vaults[0].Name != "Films" ||
		st.URL != p.base+"/" || st.Remote.Set {
		t.Fatalf("status: %+v", st)
	}
	if line := strings.Join([]string{st.Vaults[0].Where}, ""); line == "" {
		t.Fatal("no place of the vault")
	}

	// Streaming: nothing to switch without an address.
	if err := c.SetRemote(ctx, false); userr.Status(err) != http.StatusConflict {
		t.Fatalf("no address: %v", err)
	}
	// A server: the address of the settings file; off stays off after a
	// restart, on opens it again.
	var got []string
	p.srv.opt.SetRemote = func(addr string) error { got = append(got, addr); return nil }
	p.srv.opt.RemoteAddress = "127.0.0.1:47831"
	if addr, err := p.srv.StartRemote(); err != nil || addr != "127.0.0.1:47831" {
		t.Fatalf("start: %q %v", addr, err)
	}
	if err := c.SetRemote(ctx, false); err != nil {
		t.Fatal(err)
	}
	if st, _ := c.Status(ctx); st.Remote.On || !st.Remote.Paused || !st.Remote.Set || got[len(got)-1] != "" {
		t.Fatalf("off: %+v %v", st.Remote, got)
	}
	if addr, err := p.srv.StartRemote(); err != nil || addr != "" {
		t.Fatalf("after a restart it must stay off: %q %v", addr, err)
	}
	if err := c.SetRemote(ctx, true); err != nil {
		t.Fatal(err)
	}
	if st, _ := c.Status(ctx); !st.Remote.On || st.Remote.Paused || got[len(got)-1] != "127.0.0.1:47831" {
		t.Fatalf("on: %+v %v", st.Remote, got)
	}

	// A drive on and off, where FUSE is there.
	if mount.Check().OK {
		if err := c.SetVault(ctx, id, true); err != nil {
			t.Fatal(err)
		}
		if st, _ := c.Status(ctx); st.Vaults[0].Drive == "" || !st.Vaults[0].AutoConnect {
			t.Fatalf("on: %+v", st.Vaults[0])
		}
		if err := c.SetVault(ctx, id, false); err != nil {
			t.Fatal(err)
		}
		if st, _ := c.Status(ctx); st.Vaults[0].Drive != "" || st.Vaults[0].AutoConnect {
			t.Fatalf("off: %+v", st.Vaults[0])
		}
	}

	// Removing: an unknown vault is refused, the known one goes.
	if err := c.Remove(ctx, "nope", false); userr.Status(err) != http.StatusNotFound {
		t.Fatalf("unknown vault: %v", err)
	}
	if err := c.Remove(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if st, _ := c.Status(ctx); len(st.Vaults) != 0 {
		t.Fatalf("still there: %+v", st.Vaults)
	}
}

func TestControlDoorWhileLocked(t *testing.T) {
	p := start(t)
	c := door(t, p)
	st, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Unlocked || !st.Setup || len(st.Vaults) != 0 {
		t.Fatalf("status: %+v", st)
	}
	if err := c.SetVault(context.Background(), "x", true); err == nil {
		t.Fatal("switched while locked")
	}
}

func TestControlSocketPath(t *testing.T) {
	if err := control.CheckPath("/" + strings.Repeat("x", 120)); err == nil {
		t.Fatal("a path too long for a socket was taken")
	}
	// Nobody at the door: the client says so.
	_, err := control.Dial(filepath.Join(t.TempDir(), "none.sock")).Status(context.Background())
	if err == nil || !strings.Contains(err.Error(), control.ErrNotRunning.Error()) {
		t.Fatalf("err %v", err)
	}
}

// The setup takes over the vaults of the first CryptBridge through the
// door: the keys are checked, wrong ones are refused.
func TestControlDoorImports(t *testing.T) {
	p, id := vaultPage(t)
	c := door(t, p)
	ctx := context.Background()
	st, err := c.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	where := st.Vaults[0].Where
	if err := c.Remove(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	conf := func(password string) string {
		return "[Old films]\ntype = crypt\nremote = " + where +
			"\nfilename_encryption = standard\ndirectory_name_encryption = true\npassword = " + obscure.MustObscure(password) +
			"\npassword2 = " + obscure.MustObscure("vault salt") + "\n"
	}
	// The takeover refuses an empty folder: the vault moved.
	empty := strings.Replace(conf("vault password"), where, filepath.Join(t.TempDir(), "gone"), 1)
	res, err := c.Import(ctx, empty, true)
	if err != nil || len(res.Vaults) != 0 || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0].Reason, "empty or missing") {
		t.Fatalf("empty: %+v %v", res, err)
	}
	res, err = c.Import(ctx, conf("wrong password"), true)
	if err != nil || len(res.Vaults) != 0 || len(res.Skipped) != 1 || res.Skipped[0].Reason != "Its keys do not fit the folder." {
		t.Fatalf("wrong keys: %+v %v", res, err)
	}
	res, err = c.Import(ctx, conf("vault password"), true)
	if err != nil || len(res.Vaults) != 1 || res.Vaults[0].Name != "Old films" || len(res.Skipped) != 0 {
		t.Fatalf("import: %+v %v", res, err)
	}
	if _, err := c.Import(ctx, "no configuration", true); userr.Status(err) != http.StatusBadRequest {
		t.Fatalf("no configuration: %v", err)
	}
}
