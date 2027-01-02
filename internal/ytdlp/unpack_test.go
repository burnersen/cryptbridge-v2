// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ytdlp

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestActsAsYtDlp is no test: the copy of this program the test below
// starts in the place of yt-dlp. It unpacks itself and never ends.
func TestActsAsYtDlp(t *testing.T) {
	if os.Getenv("UNPACK_TEST") == "" {
		t.Skip("only for TestStoppedYtDlpLeavesNothing")
	}
	dir, err := os.MkdirTemp("", "_MEI")
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "lib"), make([]byte, 1<<20), 0o600)
	}
	fmt.Println("unpacked", dir, err)
	time.Sleep(time.Minute)
}

// stopAt ends the run as soon as yt-dlp says where it unpacked itself.
type stopAt struct {
	bytes.Buffer
	stop func()
}

func (s *stopAt) Write(b []byte) (int, error) {
	n, err := s.Buffer.Write(b)
	if strings.Contains(s.String(), "unpacked ") && strings.HasSuffix(s.String(), "\n") {
		s.stop()
	}
	return n, err
}

// The user's server, 01.01.2027: 2.9 GB of stopped yt-dlp in /tmp, and no
// download started any more.
func TestStoppedYtDlpLeavesNothing(t *testing.T) {
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "yt-dlp")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if err := os.WriteFile(exe, self, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("UNPACK_TEST", "1")
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	out := &stopAt{stop: stop}
	err = Page{Exe: exe}.run(ctx, out, 0, nil, t.TempDir(), []string{"-test.run=^TestActsAsYtDlp$", "-test.v"})
	_, where, _ := strings.Cut(out.String(), "unpacked ")
	if err == nil || where == "" {
		t.Fatalf("it did not run until it was stopped: %v, %q", err, out.String())
	}
	if !strings.HasPrefix(where, unpackRoot(exe)) {
		t.Errorf("unpacked into %s, not into a folder of its own", where)
	}
	if left, err := os.ReadDir(unpackRoot(exe)); err != nil || len(left) > 0 {
		t.Errorf("left behind: %v, %v", left, err)
	}
}

func TestSweepUnpacked(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "yt-dlp")
	old, fresh := filepath.Join(unpackRoot(exe), "1"), filepath.Join(unpackRoot(exe), "2")
	for _, d := range []string{old, fresh} {
		if err := os.MkdirAll(filepath.Join(d, "_MEI1"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	before := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(old, before, before); err != nil {
		t.Fatal(err)
	}
	New(dir, nil)
	if left, err := os.ReadDir(unpackRoot(exe)); err != nil || len(left) != 1 || left[0].Name() != "2" {
		t.Errorf("there is %v, %v", left, err)
	}
}

func TestNoRoomToUnpack(t *testing.T) {
	for said, want := range map[string]string{
		"[PYI-1216:ERROR] Failed to extract curl_cffi/_wrapper.abi3.so: decompression resulted in return code -1!": "yt-dlp could not start: there is no room to unpack it.",
		"ERROR: unable to write data: [Errno 122] Disk quota exceeded":                                             "The disk of this computer is full.",
		"ERROR: [youtube] abc: Failed to extract any player response":                                              "yt-dlp could not load this video.",
	} {
		if got := msg(explain(said)); got != want {
			t.Errorf("%s: %s", said, got)
		}
	}
}
