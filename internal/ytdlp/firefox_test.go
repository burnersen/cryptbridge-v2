// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ytdlp

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// As in VideoCatcher-v2 (browserlogin_test.go), whose rules these are.

// testWAL is a log as SQLite writes it: every change is a list of pages, the
// last page of a change says how many pages the database has then.
type testWAL struct {
	b      []byte
	s0, s1 uint32
}

func (w *testWAL) sum(b []byte) {
	for i := 0; i < len(b); i += 8 {
		w.s0 += binary.LittleEndian.Uint32(b[i:]) + w.s1
		w.s1 += binary.LittleEndian.Uint32(b[i+4:]) + w.s0
	}
}

func newTestWAL(page int) *testWAL {
	w := &testWAL{}
	for _, v := range []uint32{0x377f0682, 3007000, uint32(page), 0, 11, 22} {
		w.b = binary.BigEndian.AppendUint32(w.b, v)
	}
	w.sum(w.b)
	w.b = binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(w.b, w.s0), w.s1)
	return w
}

func (w *testWAL) frame(number, size int, data []byte) {
	head := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, uint32(number)), uint32(size))
	w.sum(head)
	w.sum(data)
	for _, v := range []uint32{11, 22, w.s0, w.s1} {
		head = binary.BigEndian.AppendUint32(head, v)
	}
	w.b = append(append(w.b, head...), data...)
}

func TestWithWAL(t *testing.T) {
	const page = 512
	fill := func(c byte) []byte { return bytes.Repeat([]byte{c}, page) }
	first := append([]byte("SQLite format 3\x00"), fill('a')[16:]...)
	db := func() []byte { return append(bytes.Clone(first), fill('b')...) }
	look := func(b []byte) string {
		s := ""
		for i := page - 1; i < len(b); i += page {
			s += string(b[i])
		}
		return s
	}
	w := newTestWAL(page)
	w.frame(2, 0, fill('c'))
	w.frame(3, 3, fill('d'))
	whole := bytes.Clone(w.b)
	w.frame(2, 0, fill('x')) // a change that is not finished
	open := bytes.Clone(w.b)
	w.frame(3, 3, fill('y'))
	broken := bytes.Clone(w.b)
	broken[len(broken)-1] = 'z'
	for _, c := range []struct {
		name string
		wal  []byte
		want string
	}{
		{"no log", nil, "ab"}, {"an empty log", make([]byte, 32), "ab"}, {"a finished change", whole, "acd"},
		{"an unfinished one behind it", open, "acd"}, {"a damaged one behind it", broken, "acd"},
		{"cut off in the middle", w.b[:len(w.b)-7], "acd"}, {"two finished changes", w.b, "axy"},
	} {
		got, err := withWAL(db(), c.wal)
		if err != nil || look(got) != c.want || got[18] != 1 || got[19] != 1 {
			t.Errorf("%s: %q, want %q (%v)", c.name, look(got), c.want, err)
		}
	}
	if _, err := withWAL([]byte("<html>"), nil); err == nil {
		t.Error("something else is taken for a database")
	}
}

func mozLz4(size int, block string) []byte {
	return append(binary.LittleEndian.AppendUint32([]byte("mozLz40\x00"), uint32(size)), block...)
}

func TestUnpackMozLz4(t *testing.T) {
	// "ab", then 6 bytes from 2 back (into itself), then "!".
	if got, err := unpackMozLz4(mozLz4(9, "\x22ab\x02\x00\x10!")); err != nil || string(got) != "abababab!" {
		t.Errorf("%q %v", got, err)
	}
	long := strings.Repeat("k", 300)
	if got, err := unpackMozLz4(mozLz4(300, "\xf0\xff\x1e"+long)); err != nil || string(got) != long {
		t.Errorf("a long piece: %d bytes, %v", len(got), err)
	}
	for _, bad := range [][]byte{nil, []byte("{}"), mozLz4(9, "\x22ab\x03\x00\x10!"), mozLz4(9, "\x22ab\x00\x00"), mozLz4(9, "\x22ab\x02"),
		mozLz4(9, "\xf0"), mozLz4(9, "\x90ab"), mozLz4(8, "\x20ab"), mozLz4(3, "\x2fab\x02\x00\xff\xff\xff\x00"), mozLz4(1<<31, "\x10a")} {
		if got, err := unpackMozLz4(bad); err == nil {
			t.Errorf("%q was taken: %q", bad, got)
		}
	}
}

// fakeFirefox makes the folder of Firefox as Ubuntu's Snap has it.
func fakeFirefox(t *testing.T) (profile string) {
	home := t.TempDir()
	root := filepath.Join(home, "snap", "firefox", "common", ".mozilla", "firefox")
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", home)
		t.Setenv("LOCALAPPDATA", home)
		root = filepath.Join(home, "Mozilla", "Firefox", "Profiles")
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	write := func(p, s string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	db := "SQLite format 3\x00" + strings.Repeat("\x02", 496)
	old, profile := filepath.Join(root, "old.default"), filepath.Join(root, "now.default-release")
	// The one in use has the older file, but a log that is newer.
	write(filepath.Join(old, "cookies.sqlite"), db)
	write(filepath.Join(profile, "cookies.sqlite"), db)
	write(filepath.Join(profile, "cookies.sqlite-wal"), "")
	for p, ago := range map[string]time.Duration{filepath.Join(old, "cookies.sqlite"): time.Hour, filepath.Join(profile, "cookies.sqlite"): 2 * time.Hour} {
		if at := time.Now().Add(-ago); os.Chtimes(p, at, at) != nil {
			t.Fatal("no times")
		}
	}
	state := `{"windows":[],"cookies":[{"host":".site.example","path":"/","name":"sid","value":"s1","secure":true,"originAttributes":{"userContextId":0}},` +
		`{"host":"site.example","path":"/","name":"box","value":"other container","originAttributes":{"userContextId":2}},` +
		`{"host":"site.example","path":"/","name":"bad","value":"a\tb"}]}`
	block := "\xf0" // one piece without copies
	n := len(state) - 15
	for ; n >= 255; n -= 255 {
		block += "\xff"
	}
	write(filepath.Join(profile, "sessionstore-backups", "recovery.jsonlz4"), string(mozLz4(len(state), block+string([]byte{byte(n)})+state)))
	return profile
}

func TestFirefoxLoginIsCopied(t *testing.T) {
	profile, dir := fakeFirefox(t), filepath.Join(t.TempDir(), "firefox")
	if got := newestFirefoxProfile(firefoxRoots()); got != profile || !HasFirefox() {
		t.Fatalf("profile %q, want %q", got, profile)
	}
	l, err := FirefoxLogin(dir)
	if err != nil || l.Browser != "firefox:"+dir {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cookies.sqlite")); err != nil {
		t.Error(err)
	}
	if got, want := content(t, l.Cookies), cookieHeader+".site.example\tTRUE\t/\tTRUE\t0\tsid\ts1\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	// A file that cannot be copied: yt-dlp looks itself.
	os.WriteFile(filepath.Join(profile, "cookies.sqlite"), []byte("damaged"), 0o600)
	if l, err := FirefoxLogin(filepath.Join(t.TempDir(), "x")); err != nil || l != (Login{Browser: "firefox"}) {
		t.Errorf("damaged: %+v %v", l, err)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	if _, err := FirefoxLogin(t.TempDir()); err == nil || HasFirefox() {
		t.Error("a Firefox where there is none")
	}
}
