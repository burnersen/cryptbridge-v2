// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package mount

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// WinFsp, as in CryptBridge: the tested stable release, never a beta. The
// installer counts only with exactly this SHA-256, whichever server it came
// from (kit S4).
const (
	WinFspTag       = "v2.2"
	WinFspInstaller = "winfsp-2.2.26323.msi"
	winFspSHA256    = "36ce01f9eedbbe6842b7fb4bedc79d7d4f71983e8aceb6877b46a07b331c7e19"
	winFspMaxSize   = 64 << 20
)

// winFspSources: WinFsp's own release on GitHub, then the unchanged copy in
// the own mirror (.github/workflows/mirror-winfsp.yml; until 1.0.1 it was the
// one in a release of the first CryptBridge).
var winFspSources = []string{
	"https://github.com/winfsp/winfsp/releases/download/" + WinFspTag + "/" + WinFspInstaller,
	"https://github.com/burnersen/CryptCentral/releases/download/winfsp-2.2/" + WinFspInstaller,
}

// ErrWinFspCancelled: the user closed the installer or said no to Windows.
var ErrWinFspCancelled = errors.New("the WinFsp installation was cancelled")

// DownloadWinFsp fetches the installer into dir and returns its path. A
// file that does not have the pinned checksum is never kept.
func DownloadWinFsp(ctx context.Context, dir string) (string, error) {
	return download(ctx, dir, WinFspInstaller, winFspSHA256, winFspSources)
}

func download(ctx context.Context, dir, name, want string, urls []string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	target := filepath.Join(dir, name)
	if sum, err := fileSHA256(target); err == nil && sum == want {
		return target, nil // left from an earlier try, and intact
	}
	part := target + ".part"
	defer os.Remove(part)
	var problems []string
	for _, url := range urls {
		got, err := fetch(ctx, url, part)
		if err == nil && got != want {
			err = errors.New("the file does not have the checksum built into the program")
		}
		if err == nil {
			_ = os.Remove(target) // ignore: a damaged file of an earlier try; Rename says if it is in the way
			if err := os.Rename(part, target); err != nil {
				return "", err
			}
			return target, nil
		}
		problems = append(problems, url+": "+err.Error())
		if ctx.Err() != nil {
			break
		}
	}
	return "", fmt.Errorf("download of %s failed: %s", name, strings.Join(problems, "; "))
}

func fetch(ctx context.Context, url, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, winFspMaxSize+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > winFspMaxSize {
		err = errors.New("the file is too large")
	}
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
