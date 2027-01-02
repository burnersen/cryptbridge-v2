// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package rcloneconf

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/rclone/rclone/lib/oauthutil"
)

// A browser sign-in (Google Drive, pCloud, Dropbox, OneDrive) from another
// computer: rclone waits on 127.0.0.1:53682 of the machine the program
// runs on and opens the browser there. A server has none, so the page
// takes over: it gets the address of the sign-in page of the cloud, the
// user signs in on their own computer, whose browser then fails to load
// the address it is sent back to (127.0.0.1:53682 of that computer), and
// the user pastes that address into the page, which hands it to rclone
// here.

const authPort = "53682"

var (
	linkMu sync.Mutex
	link   string // rclone's local start address of the running sign-in
)

func init() {
	open := oauthutil.OpenURL
	oauthutil.OpenURL = func(u string) error {
		linkMu.Lock()
		link = u
		linkMu.Unlock()
		return open(u)
	}
}

// local does not follow redirects: their target is what is wanted.
var local = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// ErrNoSignIn: no browser sign-in waits right now.
var ErrNoSignIn = errors.New("no sign-in is waiting")

// SignInLink returns the address of the cloud's sign-in page of the
// sign-in that waits now.
func SignInLink(ctx context.Context) (string, error) {
	linkMu.Lock()
	u := link
	linkMu.Unlock()
	if u == "" {
		return "", ErrNoSignIn
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	resp, err := local.Do(req)
	if err != nil {
		return "", ErrNoSignIn // rclone ended that sign-in
	}
	resp.Body.Close() // only the Location counts
	target := resp.Header.Get("Location")
	if resp.StatusCode/100 != 3 || !strings.HasPrefix(target, "https://") {
		return "", ErrNoSignIn
	}
	return target, nil
}

// ErrNotReturn: the pasted address is not the one the cloud sends back.
var ErrNotReturn = errors.New("not the address the cloud sends back")

// FinishSignIn hands the address the browser was sent back to (pasted by
// the user) to rclone's waiting sign-in. Only that address is accepted:
// http, 127.0.0.1 or localhost, port 53682, path /, with state.
func FinishSignIn(ctx context.Context, pasted string) error {
	u, err := url.Parse(strings.TrimSpace(pasted))
	if err != nil || u.Scheme != "http" || u.Port() != authPort || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") ||
		(u.Path != "/" && u.Path != "") || u.Query().Get("state") == "" {
		return ErrNotReturn
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+authPort+"/?"+u.RawQuery, nil)
	if err != nil {
		return err
	}
	resp, err := local.Do(req)
	if err != nil {
		return ErrNoSignIn
	}
	resp.Body.Close() // rclone's page for the browser; the sign-in goes on in rclone
	if resp.StatusCode != http.StatusOK {
		return ErrNotReturn // a wrong state, or the cloud said no
	}
	return nil
}
