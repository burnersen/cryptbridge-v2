// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package rcloneconf

import (
	"errors"
	"testing"

	_ "github.com/rclone/rclone/backend/box"
	_ "github.com/rclone/rclone/backend/drive"
	_ "github.com/rclone/rclone/backend/dropbox"
	_ "github.com/rclone/rclone/backend/onedrive"
	_ "github.com/rclone/rclone/backend/pcloud"
	_ "github.com/rclone/rclone/backend/webdav"
)

// The rules of the old CryptBridge: Google needs an own app, pCloud and
// Dropbox may have one, OneDrive and MEGA cannot.
func TestNewAppFollowsTheServices(t *testing.T) {
	drive, pcloud, onedrive := ServiceOf("drive"), ServiceOf("pcloud"), ServiceOf("onedrive")
	for _, c := range []struct {
		svc         Service
		id, secret  string
		want        error
		wantSet     bool
		description string
	}{
		{drive, "", "", ErrAppNeeded, false, "google without app"},
		{drive, " 123-abc.apps.googleusercontent.com ", " GOCSPX-secret1 ", nil, true, "google with app, spaces around"},
		{drive, "my-project", "GOCSPX-secret1", ErrAppClientID, false, "google project name as client id"},
		{drive, "123-abc.apps.googleusercontent.com", "", ErrAppHalf, false, "google without secret"},
		{pcloud, "", "", nil, false, "pcloud with rclone's app"},
		{pcloud, "AbCd1234", "s3cr3tValue", nil, true, "pcloud with app"},
		{pcloud, "-rf", "s3cr3tValue", ErrAppClientID, false, "leading dash"},
		{pcloud, "AbCd1234", "bad secret", ErrAppSecret, false, "secret with a space"},
		{onedrive, "AbCd1234", "s3cr3tValue", ErrAppNotOffered, false, "onedrive"},
		{ServiceOf("box"), "AbCd1234", "s3cr3tValue", ErrAppNotOffered, false, "generic backend"},
	} {
		app, err := NewApp(c.svc, c.id, c.secret)
		if !errors.Is(err, c.want) || app.IsSet() != c.wantSet {
			t.Errorf("%s: %+v %v", c.description, app, err)
		}
	}
	app, _ := NewApp(drive, " 123-abc.apps.googleusercontent.com ", " GOCSPX-secret1 ")
	if app.ClientID != "123-abc.apps.googleusercontent.com" || app.ClientSecret != "GOCSPX-secret1" {
		t.Errorf("not trimmed: %+v", app)
	}
}

func TestServiceTable(t *testing.T) {
	if s := ServiceOf("webdav"); s.App != AppGeneric || s.Title != "webdav" {
		t.Errorf("webdav: %+v", s)
	}
	if v, ok := ServiceOf("drive").Answer("config_change_team_drive", nil); !ok || v != "false" {
		t.Errorf("shared drive question: %q %v", v, ok)
	}
	if _, ok := ServiceOf("onedrive").Answer("config_driveid", []string{"a", "b"}); ok {
		t.Error("with two drives the program must not choose")
	}
	if v, ok := ServiceOf("onedrive").Answer("config_driveid", []string{"a"}); !ok || v != "a" {
		t.Errorf("one drive: %q %v", v, ok)
	}
	for _, typ := range []string{"pcloud", "box"} {
		if v, ok := ServiceOf(typ).Answer("config_is_local", nil); !ok || v != "true" {
			t.Errorf("%s: the browser is on this computer: %q %v", typ, v, ok)
		}
	}
	if _, ok := ServiceOf("drive").Answer("config_shared_client_id", nil); ok {
		t.Error("rclone's retired Google app must not be chosen")
	}
	if ServiceOf("dropbox").Fixed()["batch_mode"] != "off" {
		t.Error("dropbox must upload without the batcher")
	}
}

func TestBackendsShowTheOwnAppWhereItIsOffered(t *testing.T) {
	byType := map[string]Backend{}
	for _, b := range Backends() {
		byType[b.Type] = b
	}
	has := func(b Backend, name string) bool {
		for _, o := range b.Options {
			if o.Name == name {
				return true
			}
		}
		return false
	}
	for typ, want := range map[string]AppRule{"drive": AppRequired, "pcloud": AppOptional, "dropbox": AppOptional, "onedrive": AppNone, "box": AppGeneric} {
		b, ok := byType[typ]
		if !ok || b.App != want || !b.OAuth {
			t.Errorf("%s: %+v", typ, b)
			continue
		}
		if has(b, "client_id") != (want == AppGeneric) || has(b, "client_secret") != (want == AppGeneric) || has(b, "token") {
			t.Errorf("%s: options %+v", typ, b.Options)
		}
	}
	if byType["pcloud"].RedirectURL != "http://localhost:53682/" || byType["drive"].RedirectURL != "http://127.0.0.1:53682/" {
		t.Errorf("redirect addresses: %q %q", byType["pcloud"].RedirectURL, byType["drive"].RedirectURL)
	}
	if has(byType["dropbox"], "batch_mode") {
		t.Error("a fixed setting must not be offered")
	}
	for _, o := range byType["box"].Options {
		if o.Name == "client_id" && o.Secret {
			t.Error("the client ID is no secret")
		}
		if o.Name == "client_secret" && !o.Secret {
			t.Error("the client secret is a secret")
		}
	}
	if byType["webdav"].OAuth || HasOAuth("webdav") || !HasOAuth("pcloud") {
		t.Error("webdav has no sign-in in the browser, pCloud has")
	}
}

func TestMoveSection(t *testing.T) {
	s := New(Sections{"a": {"type": "pcloud", "token": "old"}, "a-signin": {"type": "pcloud", "token": "new"}}, nil)
	s.MoveSection("a-signin", "a")
	snap := s.Snapshot()
	if len(snap) != 1 || snap["a"]["token"] != "new" {
		t.Fatalf("after move: %+v", snap)
	}
	s.MoveSection("missing", "a")
	if v, _ := s.GetValue("a", "token"); v != "new" {
		t.Fatal("moving a missing section must change nothing")
	}
}

func TestFixedSettingsReachOldConnections(t *testing.T) {
	s := New(Sections{"db": {"type": "dropbox", "token": "t"}, "pc": {"type": "pcloud"}}, nil)
	if v, _ := s.GetValue("db", "batch_mode"); v != "off" {
		t.Fatalf("dropbox batch_mode %q", v)
	}
	if _, ok := s.GetValue("pc", "batch_mode"); ok {
		t.Fatal("pcloud has no fixed settings")
	}
	if ApplyFixed(s.Snapshot()) {
		t.Fatal("applied twice")
	}
}
