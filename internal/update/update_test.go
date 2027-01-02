// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// release serves a release as GitHub does: /latest/download/NAME answers
// with a redirect to /download/TAG/NAME.
func release(t *testing.T, tag string, files map[string]string) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/download/"+tag+"/"+filepath.Base(r.URL.Path), http.StatusFound)
	})
	mux.HandleFunc("/download/"+tag+"/", func(w http.ResponseWriter, r *http.Request) {
		// As GitHub: on to where the file is kept, an address without the tag.
		http.Redirect(w, r, "/kept/"+filepath.Base(r.URL.Path), http.StatusFound)
	})
	mux.HandleFunc("/kept/", func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[filepath.Base(r.URL.Path)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body)) // ignore: a test server
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// script is a "program" that says its version, as the real one with -version.
func script(version string) string {
	return "#!/bin/sh\necho CryptCentral " + version + "\n"
}

func TestAnOlderReleaseIsNotInstalled(t *testing.T) {
	for _, c := range []struct{ running, latest, want string }{
		{"1.2.3", "v1.2.4", Available},
		{"1.2.3", "v1.10.0", Available},
		{"1.2.3", "v1.2.3", IsNewest},
		{"1.2.3", "v1.2.2", IsNewest},
		{"1.2.3", "v0.99.0", IsNewest},
		{"1.2.3-rc1", "v1.2.3", Available},
		{"1.2.3", "v1.2.4-rc1", Available},
		{"1.2.4", "v1.2.4-rc1", IsNewest},
		{"dev", "v1.2.3", NoVersion},
		{"1.2.3", "nightly", NoVersion},
	} {
		if got := Decide(c.running, c.latest); got != c.want {
			t.Errorf("running %s, newest %s: %s, want %s", c.running, c.latest, got, c.want)
		}
	}
}

func TestNewestReadsTagAndSums(t *testing.T) {
	url := release(t, "v1.4.0", map[string]string{SumsName: sum("a") + "  cryptcentral.exe\n" + sum("b") + " *cryptcentral-linux-x86_64\nnot a line\n"})
	rel, err := Newest(context.Background(), http.DefaultClient, url)
	if err != nil {
		t.Fatal(err)
	}
	if rel.Tag != "v1.4.0" || rel.Version() != "1.4.0" || len(rel.Sums) != 2 || rel.Sums["cryptcentral-linux-x86_64"] != sum("b") {
		t.Fatalf("%+v", rel)
	}
}

func TestFetchChecksAndSwapKeepsTheOld(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in program is a shell script")
	}
	asset := "cryptcentral-linux-x86_64"
	exe := filepath.Join(t.TempDir(), "cryptcentral")
	if err := os.WriteFile(exe, []byte(script("1.0.0")), 0o755); err != nil {
		t.Fatal(err)
	}
	fresh := script("1.4.0")
	url := release(t, "v1.4.0", map[string]string{SumsName: sum(fresh) + "  " + asset + "\n", asset: fresh})
	rel, err := Newest(context.Background(), http.DefaultClient, url)
	if err != nil {
		t.Fatal(err)
	}
	var told int64
	path, err := Fetch(context.Background(), http.DefaultClient, rel, asset, exe, func(done, _ int64) { told = done })
	if err != nil {
		t.Fatal(err)
	}
	if told != int64(len(fresh)) {
		t.Errorf("progress told %d of %d", told, len(fresh))
	}
	if err := Swap(exe, path); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != fresh {
		t.Fatal("the new file is not in place")
	}
	if !HasBackup(exe) {
		t.Fatal("no backup")
	}
	// Back to the old one, and the same way forward again.
	if err := Restore(exe); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != script("1.0.0") {
		t.Fatal("the old file is not back")
	}
	if err := Restore(exe); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != fresh {
		t.Fatal("the new file is not back")
	}
}

func TestFetchRefuses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in program is a shell script")
	}
	asset := "cryptcentral-linux-x86_64"
	for name, c := range map[string]struct {
		files    map[string]string
		checksum bool
	}{
		"changed file":    {map[string]string{SumsName: sum(script("1.4.0")) + "  " + asset + "\n", asset: script("1.4.0") + "# more\n"}, true},
		"not in the list": {map[string]string{SumsName: sum("x") + "  other\n", asset: script("1.4.0")}, false},
		"another version": {map[string]string{SumsName: sum(script("1.3.0")) + "  " + asset + "\n", asset: script("1.3.0")}, false},
		"does not start":  {map[string]string{SumsName: sum("#!/bin/sh\nexit 3\n") + "  " + asset + "\n", asset: "#!/bin/sh\nexit 3\n"}, false},
		"file not there":  {map[string]string{SumsName: sum("x") + "  " + asset + "\n"}, false},
	} {
		exe := filepath.Join(t.TempDir(), "cryptcentral")
		if err := os.WriteFile(exe, []byte(script("1.0.0")), 0o755); err != nil {
			t.Fatal(err)
		}
		rel, err := Newest(context.Background(), http.DefaultClient, release(t, "v1.4.0", c.files))
		if err != nil {
			t.Fatal(err)
		}
		_, err = Fetch(context.Background(), http.DefaultClient, rel, asset, exe, nil)
		if err == nil || errors.Is(err, ErrChecksum) != c.checksum {
			t.Errorf("%s: %v", name, err)
		}
		if _, statErr := os.Stat(exe + ".new"); statErr == nil {
			t.Errorf("%s: the refused file stayed", name)
		}
		if got, _ := os.ReadFile(exe); string(got) != script("1.0.0") {
			t.Errorf("%s: the running program was touched", name)
		}
	}
}

func TestWaitForExitOfAProcessThatIsGone(t *testing.T) {
	if err := WaitForExit(1<<22-7, 0); err != nil { // no such process
		t.Fatal(err)
	}
}

func TestAssetNames(t *testing.T) {
	if AssetName("windows", "amd64") != "cryptcentral.exe" || AssetName("linux", "arm64") != "cryptcentral-linux-aarch64" || AssetName("darwin", "arm64") != "" {
		t.Fatal("wrong asset names")
	}
}
