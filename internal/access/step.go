// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package access

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // what RFC 6238 and every app use; safe within HMAC
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The second step of the sign-in (0.55, the user's wish), off until someone
// switches it on: a code of six digits from an app on the phone (TOTP,
// RFC 6238), or one of eight spare codes that each work once. The same as in
// VideoCatcher-v2 (totp.go). The owner has one too (keyring.Data.OwnerStep).
// It lies in the keyring, encrypted like everything there.

const (
	totpStep   = 30 // seconds a code is valid
	spareCodes = 8
	// TrustTime is how long a device that was told to be remembered is not
	// asked for a code. The password it is asked for always.
	TrustTime  = 30 * 24 * time.Hour
	maxTrusted = 20
	minSecret  = 10 // bytes, 16 characters: what many programs give out
)

// Why a code is not enough.
var (
	ErrNeedsCode = errors.New("the second step is on: a code is needed")
	ErrWrongCode = errors.New("the code is wrong or was used already")
	ErrBadSecret = errors.New("this is no key for codes of six digits every 30 seconds")
	totpSecrets  = base32.StdEncoding.WithPadding(base32.NoPadding)
)

// SecondStep is the second step of one account or the owner.
type SecondStep struct {
	Secret  string   `json:"secret,omitempty"`  // of the app; "": the second step is off
	Last    int64    `json:"last,omitempty"`    // the time step of the last code: each works once
	Spare   []string `json:"spare,omitempty"`   // SHA-256 of the spare codes that are left
	Trusted []Trust  `json:"trusted,omitempty"` // devices that are not asked for a code
}

// Trust is a remembered device: the SHA-256 of the token in its cookie.
type Trust struct {
	Hash  string `json:"hash"`
	Until int64  `json:"until"`
}

// On reports whether a code is asked for.
func (s SecondStep) On() bool { return s.Secret != "" }

// Clone returns a deep copy.
func (s SecondStep) Clone() SecondStep {
	s.Spare, s.Trusted = slices.Clone(s.Spare), slices.Clone(s.Trusted)
	return s
}

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// totpCode is the code of one step of 30 seconds.
func totpCode(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	mac.Write(binary.BigEndian.AppendUint64(nil, uint64(step))) // a hash never fails
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 15
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[at:])&0x7fffffff%1000000)
}

// CodeAt is the code the app shows at the time now.
func CodeAt(secret string, now time.Time) (string, error) {
	raw, err := totpSecrets.DecodeString(secret)
	if err != nil {
		return "", fmt.Errorf("the secret is damaged: %w", err)
	}
	return totpCode(raw, now.Unix()/totpStep), nil
}

// stepOf is the time step the code belongs to, one early or late allowed
// for a clock that is not exact; only steps after last count.
func stepOf(secret, code string, now time.Time, last int64) (int64, bool) {
	raw, err := totpSecrets.DecodeString(secret)
	if err != nil || len(raw) < minSecret {
		return 0, false
	}
	for step := now.Unix()/totpStep - 1; step <= now.Unix()/totpStep+1; step++ {
		if step > last && subtle.ConstantTimeCompare([]byte(totpCode(raw, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// Digits lets people type a code with the gaps it is shown with.
func Digits(code string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, code)
}

// Check takes a code of the app or a spare one; nil when the second step is
// off. A right code is used up, so s must be saved afterwards.
func (s *SecondStep) Check(code string, now time.Time) error {
	if !s.On() {
		return nil
	}
	if code = Digits(code); code == "" {
		return ErrNeedsCode
	}
	if step, ok := stepOf(s.Secret, code, now, s.Last); ok {
		s.Last = step
		return nil
	}
	for i, h := range s.Spare {
		if subtle.ConstantTimeCompare([]byte(h), []byte(hashOf(code))) == 1 {
			s.Spare = append(s.Spare[:i:i], s.Spare[i+1:]...)
			return nil
		}
	}
	return ErrWrongCode
}

// NewSecret makes the secret of a second step that is being set up.
func NewSecret() (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("make a secret: %w", err)
	}
	return totpSecrets.EncodeToString(raw), nil
}

// OwnSecret reads a key the user brings along (0.56, the user's wish: one
// entry in the app for several programs): typed with gaps and in small
// letters, or the whole otpauth link another program gave.
func OwnSecret(typed string) (string, error) {
	typed = strings.TrimSpace(typed)
	if u, err := url.Parse(typed); err == nil && strings.EqualFold(u.Scheme, "otpauth") {
		q := u.Query()
		is := func(key, want string) bool { v := q.Get(key); return v == "" || strings.EqualFold(v, want) }
		if !strings.EqualFold(u.Host, "totp") || !is("algorithm", "SHA1") || !is("digits", "6") || !is("period", strconv.Itoa(totpStep)) {
			return "", ErrBadSecret
		}
		typed = q.Get("secret")
	}
	secret := strings.TrimRight(strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "\u00a0", "").Replace(typed)), "=")
	raw, err := totpSecrets.DecodeString(secret)
	cut := strings.Contains("136", strconv.Itoa(len(secret)%8)) // no whole bytes: a character is missing or too many
	if err != nil || cut || len(raw) < minSecret || len(secret) > 128 || strings.ContainsAny(secret, "\r\n") {
		return "", ErrBadSecret
	}
	return secret, nil
}

// StartStep switches a second step on once the app shows the right code for
// its secret, and gives the spare codes, which are shown only now.
func StartStep(secret, code string, now time.Time) (SecondStep, []string, error) {
	step, ok := stepOf(secret, Digits(code), now, 0)
	if !ok {
		return SecondStep{}, nil, ErrWrongCode
	}
	s := SecondStep{Secret: secret, Last: step}
	codes, err := s.NewSpare()
	return s, codes, err
}

// NewSpare replaces the spare codes.
func (s *SecondStep) NewSpare() ([]string, error) {
	var codes, hashes []string
	for range spareCodes {
		n, err := rand.Int(rand.Reader, big.NewInt(1e12))
		if err != nil {
			return nil, fmt.Errorf("make spare codes: %w", err)
		}
		c := fmt.Sprintf("%012d", n)
		codes, hashes = append(codes, c[:4]+" "+c[4:8]+" "+c[8:]), append(hashes, hashOf(c))
	}
	s.Spare = hashes
	return codes, nil
}

// StepLink is what the picture for the app says; a phone opens it itself.
func StepLink(secret, program, name string) string {
	return "otpauth://totp/" + url.PathEscape(program+":"+name) + "?" +
		strings.ReplaceAll(url.Values{"secret": {secret}, "issuer": {program}}.Encode(), "+", "%20")
}

// Trust remembers the device with this token.
func (s *SecondStep) Trust(token string, now time.Time) {
	s.Trusted = slices.DeleteFunc(s.Trusted, func(t Trust) bool { return t.Until <= now.Unix() })
	if len(s.Trusted) >= maxTrusted {
		s.Trusted = s.Trusted[len(s.Trusted)-maxTrusted+1:] // the oldest go
	}
	s.Trusted = append(s.Trusted, Trust{Hash: hashOf(token), Until: now.Add(TrustTime).Unix()})
}

// Knows reports whether the device with this token is remembered.
func (s SecondStep) Knows(token string, now time.Time) bool {
	if token == "" {
		return false
	}
	h := hashOf(token)
	for _, t := range s.Trusted {
		if t.Until > now.Unix() && subtle.ConstantTimeCompare([]byte(t.Hash), []byte(h)) == 1 {
			return true
		}
	}
	return false
}

// Remembered counts the devices that are not asked for a code now.
func (s SecondStep) Remembered(now time.Time) int {
	n := 0
	for _, t := range s.Trusted {
		if t.Until > now.Unix() {
			n++
		}
	}
	return n
}
