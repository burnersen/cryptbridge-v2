// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/http"
	"sync"
	"time"
)

// Sessions of the page. After the master password the page gets a session
// cookie; without one, or after the page was not used for the lock time,
// the page shows the lock screen again. Locking ends only the session: the
// keyring stays open, films keep playing (their stream addresses do not
// need a session, see stream.go).
//
// Sessions are kept as SHA-256 only (kit S14) and only in memory: a
// restart of the program always asks for the master password.

const sessionCookie = "cb2_session"

type sessions struct {
	mu       sync.Mutex
	byHash   map[string]time.Time // last use
	lockTime func() time.Duration // 0: never lock by itself
	now      func() time.Time
}

func newSessions(lockTime func() time.Duration) *sessions {
	return &sessions{byHash: map[string]time.Time{}, lockTime: lockTime, now: time.Now}
}

func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// start makes a session and sets its cookie.
func (s *sessions) start(w http.ResponseWriter, secure bool) error {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	token := hex.EncodeToString(b)
	s.mu.Lock()
	s.byHash[hashToken(token)] = s.now()
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
	return nil
}

// valid reports whether the request has a live session and, with touch,
// counts it as use.
func (s *sessions) valid(r *http.Request, touch bool) bool {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	h := hashToken(c.Value)
	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.byHash[h]
	if !ok {
		return false
	}
	if lt := s.lockTime(); lt > 0 && s.now().Sub(last) > lt {
		delete(s.byHash, h)
		return false
	}
	if touch {
		s.byHash[h] = s.now()
	}
	return true
}

// end locks: the session of the request is gone.
func (s *sessions) end(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.mu.Lock()
		delete(s.byHash, hashToken(c.Value))
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

// endAll locks every page, for example after the master password changed.
func (s *sessions) endAll() {
	s.mu.Lock()
	s.byHash = map[string]time.Time{}
	s.mu.Unlock()
}

// brake slows down guessing of the master password: from the fifth wrong
// try on, every try waits twice as long as the one before, up to 5
// minutes. Only this program can reach the page, so one counter is enough.
type brake struct {
	mu     sync.Mutex
	fails  int
	until  time.Time
	now    func() time.Time
	free   int           // wrong tries without waiting
	maxGap time.Duration // longest wait
}

func newBrake() *brake {
	return &brake{now: time.Now, free: 4, maxGap: 5 * time.Minute}
}

// wait returns how long the next try must wait, 0 if it may go ahead.
func (b *brake) wait() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	if d := b.until.Sub(b.now()); d > 0 {
		return d
	}
	return 0
}

func (b *brake) failed() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fails++
	if b.fails > b.free {
		gap := time.Duration(math.Pow(2, float64(b.fails-b.free))) * time.Second
		if gap > b.maxGap {
			gap = b.maxGap
		}
		b.until = b.now().Add(gap)
	}
}

func (b *brake) succeeded() {
	b.mu.Lock()
	b.fails, b.until = 0, time.Time{}
	b.mu.Unlock()
}
