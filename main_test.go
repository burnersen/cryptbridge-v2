// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// runTool runs the program like a user would, with its files below a
// temporary folder, and returns exit code, stdout and stderr.
func runTool(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv(homeEnv, t.TempDir())
	t.Setenv("NO_COLOR", "1")
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestVersion(t *testing.T) {
	code, out, _ := runTool(t, "-version")
	if code != exitOK || !strings.Contains(out, "CryptCentral dev") {
		t.Fatalf("code %d, output %q", code, out)
	}
}

func TestUnknownFlagIsUsageError(t *testing.T) {
	code, _, errOut := runTool(t, "-nonsense")
	if code != exitUsage {
		t.Fatalf("code %d, want %d", code, exitUsage)
	}
	if !strings.Contains(errOut, "Usage:") || !strings.Contains(errOut, "Exit codes:") {
		t.Fatalf("usage not shown: %q", errOut)
	}
}

func TestExtraArgumentIsUsageError(t *testing.T) {
	if code, _, _ := runTool(t, "film.mkv"); code != exitUsage {
		t.Fatalf("code %d, want %d", code, exitUsage)
	}
}

// freePort returns a port nobody listens on right now.
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// The program serves its page until the context ends, then ends with 0.
// A second copy finds the first one and ends with exitRunning.
func TestServesThePageAndASecondCopyStepsBack(t *testing.T) {
	home := t.TempDir()
	t.Setenv(homeEnv, home)
	port := freePort(t)
	ini := "port=" + strconv.Itoa(port) + "\nopenBrowser=false\ncacheMaxGB=1\n"
	if err := os.WriteFile(filepath.Join(home, appName+".ini"), []byte(ini), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	urls := make(chan string, 1)
	done := make(chan int, 1)
	go func() {
		done <- runWith(ctx, []string{"-no-browser"}, io.Discard, io.Discard, func(r running) { urls <- r.Page() })
	}()
	var url string
	select {
	case url = <-urls:
	case code := <-done:
		t.Fatalf("ended early with %d", code)
	case <-time.After(30 * time.Second):
		t.Fatal("the page did not start")
	}
	if !strings.Contains(url, "127.0.0.1:"+strconv.Itoa(port)) || !strings.Contains(url, "?t=") {
		t.Fatalf("address %q", url)
	}

	jar := &cookieJar{}
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "CryptCentral") {
		t.Fatalf("page: %d %q", resp.StatusCode, body)
	}

	var out bytes.Buffer
	if code := runWith(context.Background(), []string{"-no-browser"}, &out, &out, nil); code != exitRunning {
		t.Fatalf("second copy: code %d, output %q", code, out.String())
	}

	cancel()
	select {
	case code := <-done:
		if code != exitOK {
			t.Fatalf("end: code %d", code)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the program did not end")
	}
}

// cookieJar keeps cookies for one host; enough for the test.
type cookieJar struct{ cookies []*http.Cookie }

func (j *cookieJar) SetCookies(_ *url.URL, c []*http.Cookie) { j.cookies = append(j.cookies, c...) }
func (j *cookieJar) Cookies(_ *url.URL) []*http.Cookie       { return j.cookies }

func TestFinishMapsErrors(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	cases := []struct {
		name string
		err  error
		code int
		want string
	}{
		{"nil", nil, exitOK, ""},
		{"cancelled", context.Canceled, exitCancelled, "Stopped"},
		{"usage", usageError("unexpected argument"), exitUsage, "unexpected argument"},
		{"user", userError(errors.New("EACCES"), "Cannot read x", "Do y"), exitError, "Do y"},
		{"other", errors.New("boom"), exitError, "Details are in the log file"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := finish(newOutput(&stdout, &stderr), logger, "x.log", c.err)
			if code != c.code {
				t.Fatalf("code %d, want %d", code, c.code)
			}
			if !strings.Contains(stdout.String()+stderr.String(), c.want) {
				t.Fatalf("output lacks %q: %q %q", c.want, stdout.String(), stderr.String())
			}
		})
	}
}

// The technical cause must stay reachable for errors.Is, but must not be
// the headline the user reads.
func TestUserErrorKeepsCause(t *testing.T) {
	cause := os.ErrNotExist
	err := userError(cause, "Cannot open x", "Check the name")
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cause lost")
	}
	var stdout, stderr bytes.Buffer
	finish(newOutput(&stdout, &stderr), slog.New(slog.DiscardHandler), "", err)
	if strings.Contains(stderr.String(), "file does not exist") {
		t.Fatalf("technical text shown as headline: %q", stderr.String())
	}
}

func TestCrashBecomesExitCode(t *testing.T) {
	var stdout, stderr bytes.Buffer
	out := newOutput(&stdout, &stderr)
	logger := slog.New(slog.DiscardHandler)
	code := func() (code int) {
		defer catchCrash(out, &logger, &code)
		panic("test")
	}()
	if code != exitError || !strings.Contains(stderr.String(), "internal error") {
		t.Fatalf("code %d, stderr %q", code, stderr.String())
	}
}

// The Explorer opens a file with the program (0.70): the path goes behind
// the # of the address and stays out of the log.
func TestPageForAPath(t *testing.T) {
	opts, err := parseFlags([]string{`-open=D:\My Films\50% & more #1.mkv`}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	at := pageAt("http://127.0.0.1:1/", opts.open)
	u, err := url.Parse(at)
	if err != nil {
		t.Fatal(err)
	}
	q, err := url.ParseQuery(u.EscapedFragment())
	if err != nil || q.Get("open") != opts.open || u.RawQuery != "" {
		t.Fatalf("%s: %v %v", at, q, err)
	}
	if got := pageAt("x", ""); got != "x" {
		t.Fatal(got)
	}
	if got := withoutPaths([]string{"-debug", "-open=secret"}); strings.Join(got, " ") != "-debug -open=..." {
		t.Fatal(got)
	}
	if !wantsTray([]string{"-open=/a b"}) {
		t.Fatal("no tray for a start from the Explorer")
	}
}
