// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package report

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCleanTakesOutWhatIsPrivate(t *testing.T) {
	line := `time=2026-12-07T15:08:01.123+01:00 level=WARN msg="stream open" vault=v1 path="Films/Secret Film.mkv" remote=pcloud-anna err="open /home/anna/.cache/x/Holiday/Secret Film.mkv: no such file" client=192.168.1.20 from=[fd00::12]:443 note="mail anna@example.org, see https://cloud.example.org/x?token=1"`
	got := Clean(line)
	for _, private := range []string{"Secret", "Film", "Holiday", "anna", "192.168", "fd00", "cloud.example", "token"} {
		if strings.Contains(got, private) {
			t.Errorf("%q is still in %s", private, got)
		}
	}
	for _, kept := range []string{"time=2026-12-07T15:08:01.123+01:00", "level=WARN", `msg="stream open"`, "no such file"} {
		if !strings.Contains(got, kept) {
			t.Errorf("%q went missing: %s", kept, got)
		}
	}
}

func TestReportHasLogAndDump(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "x.log")
	if err := os.WriteFile(log+".1", []byte("level=INFO msg=older\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, []byte("level=INFO msg=\"page ready\" path=/srv/Private\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := Write(&b, Info{Version: "1.2.3", LogFile: log, Dump: true, Started: time.Now().Add(-time.Hour)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"version:  1.2.3", "msg=older", `msg="page ready"`, "TestReportHasLogAndDump", "report_test.go:"} {
		if !strings.Contains(out, want) {
			t.Errorf("the report lacks %q", want)
		}
	}
	if strings.Contains(out, "Private") || strings.Contains(out, "/home/") {
		t.Error("a path is in the report")
	}
}
