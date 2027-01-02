// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package update is the update on request (kit 08-security.md S5, S13),
// from the kit's building block "update". Only on the button "Look for
// updates", never by itself:
//
//  1. Newest asks GitHub for SHA256SUMS.txt of the newest release (the
//     address of the answer names its tag; no drafts, no pre-releases).
//  2. Decide: no downgrade, "you have the newest" as information.
//  3. Fetch loads the program of this kind of computer next to the running
//     one, checks it against the list and starts it once with -version.
//  4. Swap: the running file becomes NAME.bak (Windows allows renaming a
//     running exe, not overwriting it), the new one takes its name. If that
//     fails, the old file goes back at once. Restore swaps back.
//  5. The caller starts the new file with --after-update=PID; it waits for
//     the old process (WaitForExit) before it takes the port.
package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Releases is where the releases are; a test puts its own server here.
const Releases = "https://github.com/burnersen/CryptCentral/releases"

// SumsName is the checksum list of every release.
const SumsName = "SHA256SUMS.txt"

// maxProgram is more than any build of the program will ever have.
const maxProgram = 400 << 20

// ErrChecksum: the loaded file is not the one the list of the release names.
var ErrChecksum = errors.New("the download does not match its checksum")

// AssetName is the file of a release for a kind of computer; "" when the
// releases have none for it.
func AssetName(goos, goarch string) string {
	switch goos + "/" + goarch {
	case "windows/amd64":
		return "cryptcentral.exe"
	case "windows/arm64":
		return "cryptcentral-arm64.exe"
	case "linux/amd64":
		return "cryptcentral-linux-x86_64"
	case "linux/arm64":
		return "cryptcentral-linux-aarch64"
	}
	return ""
}

// Release is the newest release: its tag and its checksum list.
type Release struct {
	Tag  string            // e.g. v1.2.3
	Sums map[string]string // file name -> SHA-256 (lower case hex)
	base string            // where its files are
}

// Version is the tag without its "v".
func (r Release) Version() string { return strings.TrimPrefix(r.Tag, "v") }

// Newest asks for the newest release. releases is Releases; the client must
// have time limits.
func Newest(ctx context.Context, client *http.Client, releases string) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releases+"/latest/download/"+SumsName, nil)
	if err != nil {
		return Release{}, err
	}
	// GitHub answers with two redirects: to .../releases/download/TAG/NAME,
	// then to where the file is kept, whose address names no tag. So the
	// tag is read on the way.
	tag := ""
	c := *client
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if t := tagOf(next.URL.Path); t != "" && tag == "" {
			tag = t
		}
		return nil
	}
	resp, err := c.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("ask for the newest release: %w", err)
	}
	defer resp.Body.Close() // ignore: read-only body
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("ask for the newest release: %s", resp.Status)
	}
	if tag == "" {
		return Release{}, errors.New("the newest release did not name its tag")
	}
	text, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Release{}, fmt.Errorf("read the checksum list: %w", err)
	}
	return Release{Tag: tag, Sums: parseSums(string(text)), base: releases + "/download/" + tag + "/"}, nil
}

// tagOf finds TAG in .../download/TAG/SHA256SUMS.txt; "" when the path is
// another one.
func tagOf(p string) string {
	parts := strings.Split(p, "/")
	if n := len(parts); n >= 3 && parts[n-3] == "download" && parts[n-1] == SumsName {
		return parts[n-2]
	}
	return ""
}

// What Decide found.
const (
	NoVersion = "noversion" // this build or the release has no version number
	IsNewest  = "newest"
	Available = "available"
)

// Decide says whether the release with latestTag should replace the running
// version. Never a downgrade.
func Decide(running, latestTag string) string {
	c, ok := compareVersions(strings.TrimPrefix(latestTag, "v"), running)
	switch {
	case !ok:
		return NoVersion
	case c <= 0:
		return IsNewest
	}
	return Available
}

type semver struct {
	nums [3]int
	pre  string // "" for a release; 1.2.0-rc1 comes before 1.2.0
}

func parseVersion(s string) (semver, bool) {
	var v semver
	core, pre, _ := strings.Cut(strings.TrimPrefix(s, "v"), "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v.nums[i] = n
	}
	v.pre = pre
	return v, true
}

// compareVersions is -1, 0 or 1 like strings.Compare; ok is false when one
// of them is no version. Pre-releases are compared as text (rc1 < rc2).
func compareVersions(a, b string) (int, bool) {
	va, okA := parseVersion(a)
	vb, okB := parseVersion(b)
	if !okA || !okB {
		return 0, false
	}
	for i := range va.nums {
		if va.nums[i] != vb.nums[i] {
			if va.nums[i] < vb.nums[i] {
				return -1, true
			}
			return 1, true
		}
	}
	switch {
	case va.pre == vb.pre:
		return 0, true
	case va.pre == "":
		return 1, true
	case vb.pre == "":
		return -1, true
	}
	return strings.Compare(va.pre, vb.pre), true
}

// parseSums reads SHA256SUMS.txt ("<hex>  <name>" or "<hex> *<name>").
func parseSums(text string) map[string]string {
	sums := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		hash, name, ok := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		if !ok || len(hash) != 64 {
			continue
		}
		if _, err := hex.DecodeString(hash); err != nil {
			continue
		}
		sums[strings.TrimPrefix(strings.TrimSpace(name), "*")] = strings.ToLower(hash)
	}
	return sums
}

// Fetch loads the file asset of the release to exe.new, checks it against
// the list of the release and starts it once. It returns the path of the
// checked file; on any failure nothing is left.
func Fetch(ctx context.Context, client *http.Client, rel Release, asset, exe string, progress func(done, total int64)) (fresh string, err error) {
	want := rel.Sums[asset]
	if want == "" {
		return "", fmt.Errorf("release %s has no checksum for %s", rel.Tag, asset)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.base+asset, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("load %s: %w", asset, err)
	}
	defer resp.Body.Close() // ignore: read-only body
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("load %s: %s", asset, resp.Status)
	}
	path := exe + ".new" // not the result: a return with "" must not hide it from the clean-up
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(path) // ignore: nothing half done stays; the first error counts
		}
	}()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), &counter{r: io.LimitReader(resp.Body, maxProgram+1), total: resp.ContentLength, tell: progress})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", fmt.Errorf("load %s: %w", asset, err)
	}
	if n > maxProgram {
		return "", fmt.Errorf("%s is larger than %d MB", asset, maxProgram>>20)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return "", fmt.Errorf("%w: %s, expected %s, received %s", ErrChecksum, asset, want, got)
	}
	if err := checkStarts(ctx, path, rel.Version()); err != nil {
		return "", err
	}
	return path, nil
}

type counter struct {
	r           io.Reader
	done, total int64
	tell        func(done, total int64)
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.done += int64(n)
	if c.tell != nil {
		c.tell(c.done, c.total)
	}
	return n, err
}

// checkStartsArgs are the arguments for the test start (a test changes them).
var checkStartsArgs = []string{"-version"}

// checkStarts runs the new file once with -version: it must start and name
// the version it claims to be.
func checkStarts(ctx context.Context, path, wantVersion string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, checkStartsArgs...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("the new file does not start (%w): %s", err, strings.TrimSpace(string(out)))
	}
	if !strings.Contains(string(out), wantVersion) {
		return fmt.Errorf("the new file says %q, expected version %s", strings.TrimSpace(string(out)), wantVersion)
	}
	return nil
}

// Swap puts fresh in the place of current and keeps current as current.bak.
// If the second step fails, the old file goes back at once: a half done
// swap must never leave the user without a program.
func Swap(current, fresh string) error {
	bak := current + ".bak"
	if err := os.Remove(bak); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the old backup %s: %w", bak, err)
	}
	if err := os.Rename(current, bak); err != nil {
		return fmt.Errorf("keep %s as a backup: %w", current, err)
	}
	if err := os.Rename(fresh, current); err != nil {
		if back := os.Rename(bak, current); back != nil {
			return fmt.Errorf("put the new file in place: %w; and putting the old one back failed too: %v (it is %s now)", err, back, bak)
		}
		return fmt.Errorf("put the new file in place (the old one is back): %w", err)
	}
	return nil
}

// HasBackup says whether Restore has something to bring back.
func HasBackup(current string) bool {
	st, err := os.Stat(current + ".bak")
	return err == nil && st.Mode().IsRegular()
}

// Restore swaps current and current.bak, so "bring back the old version"
// can be undone the same way.
func Restore(current string) error {
	bak, tmp := current+".bak", current+".swap"
	if _, err := os.Stat(bak); err != nil {
		return fmt.Errorf("no backup to bring back: %w", err)
	}
	if err := os.Rename(current, tmp); err != nil {
		return fmt.Errorf("move %s aside: %w", current, err)
	}
	if err := os.Rename(bak, current); err != nil {
		if back := os.Rename(tmp, current); back != nil {
			return fmt.Errorf("bring back the backup: %w; and putting the current one back failed too: %v (it is %s now)", err, back, tmp)
		}
		return fmt.Errorf("bring back the backup: %w", err)
	}
	return os.Rename(tmp, bak)
}

// Writable says whether the program may replace its own file: it tries to
// make a file next to it. A program installed by root (the server) may not.
func Writable(exe string) bool {
	probe := exe + ".probe"
	f, err := os.OpenFile(probe, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()        // ignore: an empty file made only to see that it can be made
	_ = os.Remove(probe) // ignore: same; a leftover is an empty file
	return true
}
