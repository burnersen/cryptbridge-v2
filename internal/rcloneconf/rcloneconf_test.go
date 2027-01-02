// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package rcloneconf

import (
	"errors"
	"testing"

	"github.com/rclone/rclone/fs/config/obscure"
)

func TestParseSplitAndFormat(t *testing.T) {
	text := "\ufeff# comment\n[pcloud]\ntype = pcloud\ntoken = {\"access_token\":\"x\"}\n\n[films]\ntype = crypt\nremote = pcloud:Films\npassword = " +
		obscure.MustObscure("pw") + "\npassword2 = " + obscure.MustObscure("salt") + "\nfilename_encoding = base64\n"
	s, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	clouds, vaults, err := SplitCrypt(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(clouds) != 1 || clouds["pcloud"]["token"] != `{"access_token":"x"}` {
		t.Fatalf("clouds: %+v", clouds)
	}
	if len(vaults) != 1 {
		t.Fatalf("vaults: %+v", vaults)
	}
	v := vaults[0]
	if v.Password != "pw" || v.Salt != "salt" || v.Remote != "pcloud:Films" || v.FilenameEncoding != "base64" ||
		v.FilenameEncryption != "standard" || !v.DirectoryNameEncryption || v.Suffix != ".bin" {
		t.Fatalf("vault: %+v", v)
	}
	again, err := Parse(Format(s))
	if err != nil || len(again) != 2 || again["pcloud"]["token"] != s["pcloud"]["token"] {
		t.Fatalf("format round trip: %+v %v", again, err)
	}
}

func TestParseRefusesEncryptedAndBroken(t *testing.T) {
	if _, err := Parse("# Encrypted rclone configuration File\n\nRCLONE_ENCRYPT_V0:\nabc"); !errors.Is(err, ErrEncryptedConfig) {
		t.Fatalf("encrypted: %v", err)
	}
	for _, bad := range []string{"key = value", "[x]\nnovalue", "[x]\nfoo = bar"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestSplitRemotePath(t *testing.T) {
	for in, want := range map[string][2]string{
		"pcloud:Films/Vault": {"pcloud", "Films/Vault"},
		`C:\Vault`:           {"", `C:\Vault`},
		"/mnt/x:y":           {"", "/mnt/x:y"},
		"onedrive:":          {"onedrive", ""},
	} {
		r, p := SplitRemotePath(in)
		if r != want[0] || p != want[1] {
			t.Errorf("SplitRemotePath(%q) = %q, %q", in, r, p)
		}
	}
}

func TestStoreSavesThroughCallback(t *testing.T) {
	var saved Sections
	s := New(Sections{"a": {"type": "webdav"}}, func(x Sections) error { saved = x; return nil })
	s.SetValue("a", "url", "https://example.org")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if saved["a"]["url"] != "https://example.org" {
		t.Fatalf("saved: %+v", saved)
	}
	saved["a"]["url"] = "changed"
	if v, _ := s.GetValue("a", "url"); v != "https://example.org" {
		t.Fatal("the store must hand out copies")
	}
	if l := s.List(); len(l) != 1 || l[0].Type != "webdav" {
		t.Fatalf("list: %+v", l)
	}
}
