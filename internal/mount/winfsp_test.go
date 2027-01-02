// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package mount

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadKeepsOnlyThePinnedFile(t *testing.T) {
	good := []byte("the real installer")
	sum := sha256.Sum256(good)
	want := hex.EncodeToString(sum[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad":
			_, _ = w.Write([]byte("something else"))
		case "/good":
			_, _ = w.Write(good)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	ctx := context.Background()

	if _, err := download(ctx, dir, "x.msi", want, []string{srv.URL + "/bad", srv.URL + "/missing"}); err == nil {
		t.Fatal("a file with another checksum must be refused")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("nothing may stay after a failed download: %v", left)
	}

	// The first source sends something else, the second the right file.
	path, err := download(ctx, dir, "x.msi", want, []string{srv.URL + "/bad", srv.URL + "/good"})
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "x.msi") {
		t.Fatalf("path %s", path)
	}
	if got, _ := fileSHA256(path); got != want {
		t.Fatal("the kept file must have the pinned checksum")
	}
	// An intact file from before is used again without a download.
	if _, err := download(ctx, dir, "x.msi", want, nil); err != nil {
		t.Fatalf("an intact earlier download must be used: %v", err)
	}
}
