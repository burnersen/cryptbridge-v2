// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package rcloneconf

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/rclone/rclone/fs/fshttp"
	mega "github.com/t3rm1n4l/go-mega"
)

// MEGA signs in with e-mail address, password and, for accounts with
// two-factor authentication, the current code, as in the old CryptBridge
// (windows/internal/cloud/password.go). The program signs in itself with
// go-mega, the library of rclone's backend, and keeps only the session and
// the master key: rclone's backend opens the account with them and never
// needs the password or a code again (backend/mega NewFs, rclone 1.75.2).

const (
	megaUser      = "user"
	megaPassword  = "pass"
	megaCode      = "2fa"
	megaSessionID = "session_id"
	megaMasterKey = "master_key"
	// sessionMark starts the mark of the session behind the e-mail
	// address. rclone keeps each signed-in MEGA account by this name while
	// the program runs and never signs in again for the same name; with
	// the mark, a new session (after MEGA ended the old one) is used at
	// once.
	sessionMark = " (session "
	// maxUserLength is the longest possible e-mail address (RFC 5321).
	maxUserLength = 254
)

// codePattern: two-factor codes of authenticator apps have six digits.
var codePattern = regexp.MustCompile(`^[0-9]{6}$`)

// Credentials are what the user types to sign in to MEGA. They serve one
// sign-in and are never stored.
type Credentials struct {
	User     string `json:"user"`
	Password string `json:"password"` // a secret
	Code     string `json:"code"`     // "" without two-factor authentication
}

// Why a sign-in to MEGA did not work; the caller turns them into words.
var (
	ErrMegaMissing   = errors.New("e-mail address or password missing")
	ErrMegaUser      = errors.New("the e-mail address does not look right")
	ErrMegaCodeForm  = errors.New("the two-factor code has six digits")
	ErrMegaWrong     = errors.New("wrong e-mail address or password")
	ErrMegaNeedsCode = errors.New("the account has two-factor authentication")
	ErrMegaCode      = errors.New("MEGA did not accept the two-factor code")
	ErrMegaBlocked   = errors.New("MEGA has blocked the account")
	ErrMegaWait      = errors.New("MEGA asks to wait")
	ErrMegaNoSession = errors.New("MEGA kept no session")
)

// NewCredentials checks what the user typed. Spaces around the e-mail
// address and inside the code are ignored (pasted text, codes shown as
// "123 456"); the password is kept exactly as typed.
func NewCredentials(user, password, code string) (Credentials, error) {
	c := Credentials{User: strings.TrimSpace(user), Password: password, Code: strings.Join(strings.Fields(code), "")}
	switch {
	case c.User == "" || c.Password == "":
		return Credentials{}, ErrMegaMissing
	case len(c.User) > maxUserLength || !strings.Contains(c.User, "@") || strings.ContainsFunc(c.User, unicode.IsSpace):
		return Credentials{}, ErrMegaUser
	case c.Code != "" && !codePattern.MatchString(c.Code):
		return Credentials{}, ErrMegaCodeForm
	}
	return c, nil
}

// megaLogin signs in and returns the session and the master key; tests
// replace it.
var megaLogin = func(ctx context.Context, c Credentials) (string, []byte, error) {
	srv := mega.New().SetClient(fshttp.NewClient(ctx)).SetLogger(nil)
	done := make(chan error, 1)
	go func() { done <- srv.MultiFactorLogin(c.User, c.Password, c.Code) }()
	select {
	case <-ctx.Done():
		return "", nil, ctx.Err()
	case err := <-done:
		if err != nil {
			return "", nil, err
		}
	}
	return srv.GetSessionID(), srv.GetMasterKey(), nil
}

// MegaSession signs in to MEGA and returns the settings of a remote that
// opens the account with the session: no password and no code among them.
func MegaSession(ctx context.Context, c Credentials) (map[string]string, error) {
	sid, key, err := megaLogin(ctx, c)
	if err != nil {
		return nil, classifyMega(err)
	}
	if sid == "" || len(key) == 0 {
		return nil, ErrMegaNoSession
	}
	mark := sha256.Sum256([]byte(sid))
	return map[string]string{
		megaUser:      fmt.Sprintf("%s%s%x)", c.User, sessionMark, mark[:4]),
		megaSessionID: sid,
		megaMasterKey: base64.StdEncoding.EncodeToString(key),
	}, nil
}

// MegaUser returns the e-mail address a MEGA remote was signed in with.
func MegaUser(section map[string]string) string {
	user, _, _ := strings.Cut(section[megaUser], sessionMark)
	return user
}

// classifyMega names the reason of a failed sign-in where it is known.
// rclone passes on the texts of go-mega (errors.go), which name MEGA's
// numbered errors.
func classifyMega(err error) error {
	m := err.Error()
	switch {
	case strings.Contains(m, "Object (typically, node or user) not found"): // -9
		return fmt.Errorf("%w: %v", ErrMegaWrong, err)
	case strings.Contains(m, "Multi-factor authentication required"): // -26
		return fmt.Errorf("%w: %v", ErrMegaNeedsCode, err)
	case strings.Contains(m, "The upload failed"): // -5, which go-mega words for uploads only
		return fmt.Errorf("%w: %v", ErrMegaCode, err)
	case strings.Contains(m, "User blocked"): // -16
		return fmt.Errorf("%w: %v", ErrMegaBlocked, err)
	case strings.Contains(m, "Rate limit reached"), strings.Contains(m, "Try again"),
		strings.Contains(m, "Resource temporarily not available"): // -4, -3, -18
		return fmt.Errorf("%w: %v", ErrMegaWait, err)
	}
	return err
}

// forgetMegaPasswords removes password and code from MEGA remotes that
// have a session: connections made before the program signed in itself,
// and imported ones once rclone signed in with their password. It reports
// whether it changed anything.
func forgetMegaPasswords(sections Sections) bool {
	changed := false
	for _, kv := range sections {
		if kv["type"] != "mega" || kv[megaSessionID] == "" || kv[megaMasterKey] == "" {
			continue
		}
		for _, k := range []string{megaPassword, megaCode} {
			if _, ok := kv[k]; ok {
				delete(kv, k)
				changed = true
			}
		}
	}
	return changed
}
