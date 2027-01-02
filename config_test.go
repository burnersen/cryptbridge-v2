// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDefaultsAreValid(t *testing.T) {
	for _, s := range settings {
		var c config
		if err := s.apply(&c, s.def); err != nil {
			t.Errorf("default of %s is invalid: %v", s.key, err)
		}
		if strings.Contains(s.comment, "\n") {
			t.Errorf("comment of %s has a line break", s.key)
		}
	}
}

func TestMissingFileIsCreated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "x.ini")
	res, err := loadConfig(path)
	if err != nil || !res.Created {
		t.Fatalf("created %v, err %v", res.Created, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range settings {
		if !strings.Contains(string(data), s.key+"="+s.def) {
			t.Errorf("new file lacks %s", s.key)
		}
	}
	// Reading the new file again gives no warnings and adds nothing.
	again, err := loadConfig(path)
	if err != nil || again.Created || len(again.Added) > 0 || len(again.Warnings) > 0 {
		t.Fatalf("second read: %+v, %v", again, err)
	}
}

func TestInvalidValueWarnsAndUsesDefault(t *testing.T) {
	path := writeConfig(t, "port=47823\nopenBrowser=maybe\ncacheMaxGB=-5\n")
	res, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Config.OpenBrowser || res.Config.CacheMaxGB != 10 {
		t.Fatalf("defaults not used: %+v", res.Config)
	}
	if len(res.Warnings) != 2 || !strings.Contains(res.Warnings[0], "line 2") {
		t.Fatalf("warnings: %q", res.Warnings)
	}
	// The user's lines stay exactly as they were.
	if data, _ := os.ReadFile(path); !strings.HasPrefix(string(data), "port=47823\nopenBrowser=maybe\ncacheMaxGB=-5\n") {
		t.Fatalf("user lines changed: %q", data)
	}
}

func TestUnknownKeyWarns(t *testing.T) {
	path := writeConfig(t, "port=50000\nopenBrowser=false\ncacheMaxGB=5\ncolour=blue\n")
	res, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if res.Config.Port != 50000 || res.Config.OpenBrowser || res.Config.CacheMaxGB != 5 {
		t.Fatalf("values not read: %+v", res.Config)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "colour") {
		t.Fatalf("warnings: %q", res.Warnings)
	}
}

func TestMissingKeysGoToTheirPlaceWithBackup(t *testing.T) {
	rest := "remoteAddress=\r\nremoteHosts=\r\ntrustProxy=false\r\nownerFromOtherDevices=false\r\n"
	// openBrowser comes before cacheMaxGB in the table, so it must land above
	// the comment of cacheMaxGB, not at the end. Everything else stays.
	old := "\ufeff# mine\r\nport=50000\r\n\r\n# my note on the size\r\ncacheMaxGB=5\r\n" + rest
	path := writeConfig(t, old)
	res, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Added) != 1 || res.Added[0] != "openBrowser" {
		t.Fatalf("added: %q", res.Added)
	}
	if res.Config.CacheMaxGB != 5 {
		t.Fatalf("cacheMaxGB = %d", res.Config.CacheMaxGB)
	}
	backup, err := os.ReadFile(path + ".bak")
	if err != nil || string(backup) != old {
		t.Fatalf("backup %q, %v", backup, err)
	}
	data, _ := os.ReadFile(path)
	want := "\ufeff# mine\r\nport=50000\r\n\r\n# Open the page in the browser when the program starts (true or false).\r\nopenBrowser=true\r\n\r\n# my note on the size\r\ncacheMaxGB=5\r\n" + rest
	if string(data) != want {
		t.Fatalf("file after adding:\n got %q\nwant %q", data, want)
	}
}

func TestBOMDoesNotBreakTheFirstKey(t *testing.T) {
	res, err := loadConfig(writeConfig(t, "\ufeffopenBrowser=false\nport=47823\ncacheMaxGB=1\n"))
	if err != nil || res.Config.OpenBrowser || len(res.Warnings) > 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestWithMissingKeepsTheOrderOfTheTable(t *testing.T) {
	table := []setting{
		{key: "a", def: "1", comment: "A"},
		{key: "b", def: "2", comment: "B"},
		{key: "c", def: "3", comment: "C"},
		{key: "d", def: "4", comment: "D"},
	}
	pick := func(keys ...string) []setting {
		var list []setting
		for _, s := range table {
			if slices.Contains(keys, s.key) {
				list = append(list, s)
			}
		}
		return list
	}
	cases := []struct {
		name, in, want string
		missing        []string
	}{
		{"after the key before it", "# A\na=0\n\n# C\nc=0\n", "# A\na=0\n\n# B\nb=2\n\n# C\nc=0\n\n# D\nd=4\n", []string{"b", "d"}},
		{"above the comment of the key after it", "# head\n\n# B\nB=0\n", "# head\n\n# A\na=1\n\n# B\nB=0\n", []string{"a"}},
		{"no known key: at the end", "# head\nx=1", "# head\nx=1\n\n# A\na=1\n", []string{"a"}},
		{"empty file", "", "\n# A\na=1\n", []string{"a"}},
		{"CRLF stays CRLF", "a=0\r\n", "a=0\r\n\r\n# B\r\nb=2\r\n", []string{"b"}},
		{"a commented out key does not count", "# A\n#b=9\na=0\n", "# A\n#b=9\na=0\n\n# B\nb=2\n", []string{"b"}},
	}
	for _, c := range cases {
		if got := withMissing(c.in, table, pick(c.missing...)); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x.ini")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}
