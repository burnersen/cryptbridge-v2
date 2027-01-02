// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package ytdlp loads videos from the internet: a video file straight
// away, the page of a video portal with yt-dlp.
//
// yt-dlp has to be new: sites change, and an old yt-dlp simply stops
// working for them. So it is not pinned like FFmpeg; the program takes the
// newest stable release. That is the one exception to the kit's rule S4
// (never download and run "latest"), made safe as in VideoCatcher:
//
//  1. The newest release tag comes from the redirect of /releases/latest.
//  2. SHA2-256SUMS and SHA2-256SUMS.sig of exactly that release are fetched.
//  3. The signature must be valid and made by the yt-dlp release key, which
//     is built into the program (signing-key.asc) and checked against the
//     fingerprint below. No valid signature, no update.
//  4. The program file must match its line in the signed list.
//  5. Only then it replaces the old one, which stays as a fallback (.old).
//
// When yt-dlp's own release cannot be had, the spare copy in the releases of
// this program steps in, by the same steps 3 to 5 (1.0.3, the user's wish:
// should yt-dlp ever end, its last version stays; mirror-ytdlp.yml).
//
// yt-dlp's own "yt-dlp -U" is never used: it would replace the program
// without this check.
package ytdlp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed signing-key.asc
var ytdlpKeyArmored []byte

// ytdlpKeyFingerprint is the yt-dlp release key, as published in yt-dlp's
// README and public.key (checked with gpg on 2026-11-07 against the
// signature of release 2026.10.26).
const ytdlpKeyFingerprint = "AC0CBBE6848D6A873464AF4E57CF65933B5A7581"

// Size limits for what is read from a release (the real files: checksum
// list 1.6 KB, signature 0.6 KB, the program 18 to 40 MB).
const (
	tagLimit  = 64
	sumsLimit = 64 << 10
	sigLimit  = 16 << 10
	exeLimit  = 300 << 20
)

// checkEvery: how often the newest release is asked for, at most.
const checkEvery = 12 * time.Hour

// spareLasts: how long the spare copy counts before yt-dlp itself is asked again.
const spareLasts = time.Hour

// yt-dlp tags are dates, optionally with a number: 2026.10.26 or 2026.10.26.1
var tagPattern = regexp.MustCompile(`^[0-9]{4}\.[0-9]{2}\.[0-9]{2}(\.[0-9]+)?$`)

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ErrSignature: the newest release is not signed by the yt-dlp key.
var ErrSignature = errors.New("the signature of the yt-dlp release is not valid")

func ytdlpSigningKey() (pgpKey, error) {
	key, err := parseArmoredKey(ytdlpKeyArmored)
	if err != nil {
		return pgpKey{}, fmt.Errorf("built-in yt-dlp key: %w", err)
	}
	if key.Fingerprint != ytdlpKeyFingerprint {
		return pgpKey{}, fmt.Errorf("built-in yt-dlp key has fingerprint %s, expected %s", key.Fingerprint, ytdlpKeyFingerprint)
	}
	return key, nil
}

// asset is the name of the release file for a computer; "" when yt-dlp
// has no ready-made program for it.
func asset(goos, goarch string) string {
	switch goos + "/" + goarch {
	case "windows/amd64":
		return "yt-dlp.exe"
	case "windows/arm64":
		return "yt-dlp_arm64.exe"
	case "linux/amd64":
		return "yt-dlp_linux"
	case "linux/arm64":
		return "yt-dlp_linux_aarch64"
	}
	return ""
}

// Tool is the yt-dlp of this program, in a folder of its own.
type Tool struct {
	dir   string
	fixed string // tests: a program in yt-dlp's place
	asset string
	repo  string
	spare string // the folder of the spare copy; "" for none
	key   func() (pgpKey, error)
	http  *http.Client
	log   *slog.Logger

	mu      sync.Mutex
	checked time.Time
}

// New is the yt-dlp kept in dir.
func New(dir string, log *slog.Logger) *Tool {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	sweepUnpacked(filepath.Join(dir, "yt-dlp"))
	return &Tool{dir: dir, asset: asset(runtime.GOOS, runtime.GOARCH), repo: "https://github.com/yt-dlp/yt-dlp",
		spare: "https://github.com/burnersen/CryptCentral/releases/download/yt-dlp/",
		key:   ytdlpSigningKey, http: &http.Client{Timeout: 0}, log: log}
}

// Fixed is a program in yt-dlp's place, for tests.
func Fixed(exe string) *Tool { return &Tool{fixed: exe, asset: "fixed"} }

// Info says what the page needs to know.
type Info struct {
	Available bool   `json:"available"` // yt-dlp has a program for this computer
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
}

type state struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

func (t *Tool) exe() string {
	name := "yt-dlp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(t.dir, name)
}

func (t *Tool) stateFile() string { return filepath.Join(t.dir, "installed.json") }

func (t *Tool) readState() state {
	var st state
	if b, err := os.ReadFile(t.stateFile()); err == nil {
		if json.Unmarshal(b, &st) != nil { // a damaged file counts as nothing installed
			return state{}
		}
	}
	return st
}

// intact: the program file is the one that was checked when it came.
func (t *Tool) intact(st state) bool {
	if st.Version == "" || !sha256Hex.MatchString(st.SHA256) {
		return false
	}
	sum, err := fileSHA256(t.exe())
	return err == nil && sum == st.SHA256
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close() // read only
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Info reads the state; it downloads nothing.
func (t *Tool) Info() Info {
	if t.fixed != "" {
		return Info{Available: true, Installed: true, Version: "fixed"}
	}
	if t.asset == "" {
		return Info{}
	}
	st := t.readState()
	if _, err := os.Stat(t.exe()); err != nil || st.Version == "" {
		return Info{Available: true}
	}
	return Info{Available: true, Installed: true, Version: st.Version}
}

// Ready gives the program file of a checked yt-dlp: it installs the
// newest release when none is there, and replaces an older one (asked at
// most every twelve hours). When the newest cannot be had (no network, a
// signature that is not valid), the spare copy takes its place if nothing
// intact is installed or the copy is newer; otherwise the installed one goes
// on working. The reason goes to the log.
func (t *Tool) Ready(ctx context.Context, progress func(done, total int64)) (string, error) {
	if t.fixed != "" {
		return t.fixed, nil
	}
	if t.asset == "" {
		return "", errors.New("no yt-dlp build for " + runtime.GOOS + "/" + runtime.GOARCH)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.readState()
	ok := t.intact(st)
	if ok && time.Since(t.checked) < checkEvery {
		return t.exe(), nil
	}
	version, err := t.update(ctx, st, ok, progress)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		tag, serr := t.fromSpare(ctx, st, ok, progress)
		if serr == nil {
			t.checked = time.Now().Add(spareLasts - checkEvery)
			t.log.Warn("yt-dlp: its own release could not be had, the spare copy was asked", "version", tag, "installed", st.Version, "err", err)
			return t.exe(), nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if !ok {
			return "", fmt.Errorf("%w (spare copy: %v)", err, serr)
		}
		t.log.Warn("yt-dlp: the newest version could not be had, the installed one goes on", "installed", st.Version, "err", err)
		return t.exe(), nil
	}
	t.checked = time.Now()
	if version != st.Version {
		t.log.Info("yt-dlp installed", "version", version, "previous", st.Version)
	}
	return t.exe(), nil
}

// update installs the newest release unless it is there already.
func (t *Tool) update(ctx context.Context, st state, intact bool, progress func(done, total int64)) (string, error) {
	tag, err := t.latestTag(ctx)
	if err != nil {
		return "", err
	}
	if st.Version == tag && intact {
		return tag, nil
	}
	return tag, t.install(ctx, t.repo+"/releases/download/"+tag+"/", tag, progress)
}

// fromSpare takes the spare copy, never an older one than what is installed
// and intact. The signature says that a file is yt-dlp's, not which version
// it is: that is in the file VERSION beside it.
func (t *Tool) fromSpare(ctx context.Context, st state, intact bool, progress func(done, total int64)) (string, error) {
	if t.spare == "" {
		return "", errors.New("there is none")
	}
	// Without a network nobody waits long for this.
	short, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	b, err := t.fetchSmall(short, t.spare+"VERSION", tagLimit)
	if err != nil {
		return "", err
	}
	tag := strings.TrimSpace(string(b))
	if !tagPattern.MatchString(tag) {
		return "", fmt.Errorf("its version is not known (%q)", tag)
	}
	if intact && st.Version >= tag { // dates, so the order of the letters is the order of the versions
		return st.Version, nil
	}
	return tag, t.install(ctx, t.spare, tag, progress)
}

// install puts the release in the folder base in place, once its list is
// signed by yt-dlp and the program matches the list.
func (t *Tool) install(ctx context.Context, base, tag string, progress func(done, total int64)) error {
	key, err := t.key()
	if err != nil {
		return err // a build mistake, the tests catch it
	}
	sums, err := t.fetchSmall(ctx, base+"SHA2-256SUMS", sumsLimit)
	if err != nil {
		return err
	}
	sig, err := t.fetchSmall(ctx, base+"SHA2-256SUMS.sig", sigLimit)
	if err != nil {
		return err
	}
	if err := verifyDetached(key, sums, sig); err != nil {
		return fmt.Errorf("%w: yt-dlp %s: %v", ErrSignature, tag, err)
	}
	sum, err := parseSums(sums, t.asset)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(t.dir, 0o700); err != nil {
		return err
	}
	fresh := t.exe() + ".new"
	defer os.Remove(fresh) // ignore: gone already when it was put in place
	if err := t.fetchChecked(ctx, base+t.asset, fresh, sum, progress); err != nil {
		return err
	}
	if err := os.Chmod(fresh, 0o700); err != nil {
		return err
	}
	if err := replaceKeepingOld(t.exe(), fresh); err != nil {
		return err
	}
	b, err := json.Marshal(state{Version: tag, SHA256: sum})
	if err != nil {
		return err
	}
	if err := os.WriteFile(t.stateFile(), b, 0o600); err != nil {
		return err
	}
	return nil
}

// latestTag reads the tag of the newest release from the redirect of
// /releases/latest instead of the API: no rate limit, no JSON. Where that
// page is not let through (some proxies), the redirect of the newest
// checksum list names the tag as well.
func (t *Tool) latestTag(ctx context.Context) (string, error) {
	noFollow := *t.http
	noFollow.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var last error
	for _, way := range [][2]string{{"/releases/latest", "/releases/tag/"}, {"/releases/latest/download/SHA2-256SUMS", "/releases/download/"}} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.repo+way[0], nil)
		if err != nil {
			return "", err
		}
		resp, err := noFollow.Do(req)
		if err != nil {
			last = err
			continue
		}
		_ = resp.Body.Close() // ignore: only the header counts
		_, rest, found := strings.Cut(resp.Header.Get("Location"), way[1])
		tag, _, _ := strings.Cut(rest, "/")
		if resp.StatusCode/100 == 3 && found && tagPattern.MatchString(tag) {
			return tag, nil
		}
		last = fmt.Errorf("the newest yt-dlp release is not known (HTTP %d, tag %q)", resp.StatusCode, tag)
	}
	return "", last
}

func (t *Tool) fetchSmall(ctx context.Context, u string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := t.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() // read only
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", filepath.Base(u), resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s is larger than expected", filepath.Base(u))
	}
	return b, nil
}

// fetchChecked downloads u to file; the file stays only with the SHA-256 sum.
func (t *Tool) fetchChecked(ctx context.Context, u, file, sum string, progress func(done, total int64)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stall := time.AfterFunc(time.Minute, cancel)
	defer stall.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := t.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() // read only
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", filepath.Base(u), resp.StatusCode)
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	var done int64
	buf := make([]byte, 256<<10)
	for err == nil {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			stall.Reset(time.Minute)
			done += int64(n)
			if done > exeLimit {
				err = errors.New("the yt-dlp program is larger than expected")
				break
			}
			if _, err = f.Write(buf[:n]); err != nil {
				break
			}
			h.Write(buf[:n])
			if progress != nil && resp.ContentLength > 0 {
				progress(done, resp.ContentLength)
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			err = rerr
		}
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != sum {
		err = errors.New("the yt-dlp program does not match its signed checksum")
	}
	if err != nil {
		_ = os.Remove(file) // ignore: nothing unchecked stays
	}
	return err
}

// parseSums finds the checksum of one file in a GNU style checksum list
// ("<64 hex>  <name>" per line, a "*" before the name means binary mode).
func parseSums(list []byte, name string) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(list))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			sum := strings.ToLower(fields[0])
			if !sha256Hex.MatchString(sum) {
				return "", fmt.Errorf("checksum of %s is not SHA-256: %q", name, fields[0])
			}
			return sum, nil
		}
	}
	return "", fmt.Errorf("%s is not in the checksum list", name)
}

// replaceKeepingOld puts fresh in place of target. The old target stays as
// target.old, the fallback. Windows allows renaming a program that is
// running, but not overwriting it.
func replaceKeepingOld(target, fresh string) error {
	old := target + ".old"
	if err := os.Remove(old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", old, err)
	}
	if err := os.Rename(target, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("keep the old version: %w", err)
	}
	if err := os.Rename(fresh, target); err != nil {
		_ = os.Rename(old, target) // ignore: best effort to undo; the error below says what failed
		return fmt.Errorf("put the new version in place: %w", err)
	}
	return nil
}
