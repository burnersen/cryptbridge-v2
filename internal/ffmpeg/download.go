// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// stallAfter ends a download that brings no byte for this long; a slow
// line may take as long as it needs otherwise.
const stallAfter = time.Minute

// ErrChecksum: a file that is not the pinned one.
var ErrChecksum = errors.New("the file does not have the size and checksum built into the program")

// client is the one for downloads; tests change it.
var client = http.DefaultClient

// download fetches b into dir and returns its path. Each address in turn;
// a file counts only with the pinned size and SHA-256, whichever address it
// came from. It is written to NAME.part and renamed once checked.
func download(ctx context.Context, dir string, b Build, progress func(done, total int64)) (string, error) {
	target := filepath.Join(dir, b.File)
	part := target + ".part"
	defer os.Remove(part) // ignore the error: renamed or not wanted
	var problems []string
	for _, u := range b.URLs {
		sum, err := fetch(ctx, u, part, b.Size, progress)
		if err == nil && sum != b.SHA256 {
			err = ErrChecksum
		}
		if err == nil {
			_ = os.Remove(target) // ignore: a damaged file of an earlier try; Rename says if it is in the way
			if err := os.Rename(part, target); err != nil {
				return "", err
			}
			return target, nil
		}
		problems = append(problems, short(u)+": "+err.Error())
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return "", fmt.Errorf("download of %s failed: %s", b.File, strings.Join(problems, "; "))
}

// Download is download for another pinned helper program (yt-dlp's Deno).
func Download(ctx context.Context, dir string, b Build, progress func(done, total int64)) (string, error) {
	return download(ctx, dir, b, progress)
}

// short is an address for the log: host and path, no query.
func short(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return "?"
	}
	return p.Host + p.Path
}

func fetch(ctx context.Context, u, part string, size int64, progress func(done, total int64)) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stall := time.AfterFunc(stallAfter, cancel)
	defer stall.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close() // read only
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != size {
		return "", ErrChecksum
	}
	f, err := os.Create(part)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	var done int64
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			stall.Reset(stallAfter)
			done += int64(n)
			if done > size {
				err = ErrChecksum
				break
			}
			if _, err = f.Write(buf[:n]); err != nil {
				break
			}
			h.Write(buf[:n])
			if progress != nil {
				progress(done, size)
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			err = rerr
			break
		}
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && done != size {
		err = ErrChecksum
	}
	if err != nil {
		if ctx.Err() != nil && !errors.Is(err, ErrChecksum) {
			err = fmt.Errorf("the download stopped: %w", err)
		}
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
