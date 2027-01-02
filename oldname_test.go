// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"os"
	"os/user"
	"path/filepath"
	"testing"

	"github.com/burnersen/CryptCentral/internal/oldname"
)

// A server whose setup has not moved it yet: the program works with the old
// folders and touches nothing; only its own user counts.
func TestServerNotMovedYet(t *testing.T) {
	home := t.TempDir()
	for _, k := range []string{"HOME", "APPDATA", "LOCALAPPDATA", "USERPROFILE"} {
		t.Setenv(k, home)
	}
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", homeEnv, oldname.Env, "CREDENTIALS_DIRECTORY"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	now, err := defaultPaths()
	must(t, err)
	old, err := pathsNamed(oldname.Name, oldname.ID)
	must(t, err)
	must(t, os.MkdirAll(old.DataDir, 0o700))
	must(t, os.WriteFile(filepath.Join(old.DataDir, "keyring.json"), []byte("{}"), 0o600))
	u, err := user.Current()
	must(t, err)

	settings := filepath.Join(t.TempDir(), "settings")
	before := oldSetupSettings
	oldSetupSettings = settings
	t.Cleanup(func() { oldSetupSettings = before })
	must(t, os.WriteFile(settings, []byte("CB2_USER='"+u.Username+"'\nCB2_HOST=vault.example.org\n"), 0o600))
	got, notes, again, err := takeOverOldName(now)
	if err != nil || again != "" || len(notes) != 1 || got.DataDir != old.DataDir {
		t.Fatalf("%+v %q %q %v", got, notes, again, err)
	}
	if _, err := os.Stat(filepath.Join(old.DataDir, "keyring.json")); err != nil {
		t.Fatal(err)
	}
	if must(t, os.WriteFile(settings, []byte("CB2_USER=somebody-else\n"), 0o600)); oldServerOf(settings) {
		t.Fatal("the server of another user")
	}
}

func TestAskForTheMoveOnce(t *testing.T) {
	data, before := t.TempDir(), oldSetupRequests
	oldSetupRequests = t.TempDir()
	t.Cleanup(func() { oldSetupRequests = before })
	request := filepath.Join(oldSetupRequests, "update")
	askForTheMove(data)
	if _, err := os.Stat(request); err != nil {
		t.Fatal(err)
	}
	must(t, os.Remove(request))
	askForTheMove(data)
	if _, err := os.Stat(request); err == nil {
		t.Fatal("asked twice")
	}
}
