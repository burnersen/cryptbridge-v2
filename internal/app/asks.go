// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/burnersen/CryptCentral/internal/rcloneconf"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// A question of rclone the user answers on the page, such as which of
// several OneDrive drives to use (old CryptBridge: cloud.Register with
// AskFunc). The half made remote waits for the answer; it is removed when
// nobody answers in time.

// askWait is how long a half made remote waits for the user's answer.
const askWait = 10 * time.Minute

// Asked is a question the page shows. The ticket names it in the answer.
type Asked struct {
	Ticket   string              `json:"ticket"`
	Question rcloneconf.Question `json:"question"`
}

// pendingAsk is a remote that waits for the answer to its question.
type pendingAsk struct {
	q      rcloneconf.Question
	remote string
	finish func(ctx context.Context) error // when rclone is done
	fail   func(err error) error           // turns rclone's error into words
	timer  *time.Timer
}

// afterRclone goes on after rclone made or failed to make remote: a
// question is parked for the page, an error goes through fail, and a made
// remote through finish.
func (a *App) afterRclone(ctx context.Context, remote string, err error, finish func(context.Context) error, fail func(error) error) (*Asked, error) {
	var ask *rcloneconf.AskError
	if errors.As(err, &ask) {
		ticket := newID()
		p := &pendingAsk{q: ask.Question, remote: remote, finish: finish, fail: fail}
		p.timer = time.AfterFunc(askWait, func() {
			if a.takeAsk(ticket) != nil {
				rcloneconf.Abandon(remote)
				a.log.Info("question not answered, connection dropped", "question", ask.Question.Name)
			}
		})
		a.mu.Lock()
		if a.asks == nil {
			a.asks = map[string]*pendingAsk{}
		}
		a.asks[ticket] = p
		a.mu.Unlock()
		return &Asked{Ticket: ticket, Question: ask.Question}, nil
	}
	if err != nil {
		return nil, fail(err)
	}
	return nil, finish(ctx)
}

func (a *App) takeAsk(ticket string) *pendingAsk {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.asks[ticket]
	delete(a.asks, ticket)
	if p != nil {
		p.timer.Stop()
	}
	return p
}

// asking reports whether remote is half made and waits for an answer.
func (a *App) asking(remote string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range a.asks {
		if p.remote == remote {
			return true
		}
	}
	return false
}

// Answer goes on with the connection that asked: reply is one of the
// question's choices. Another question may follow.
func (a *App) Answer(ctx context.Context, ticket, reply string) (*Asked, error) {
	if _, err := a.keyringOrErr(); err != nil {
		return nil, err
	}
	p := a.takeAsk(ticket)
	if p == nil {
		return nil, userr.New(http.StatusGone, "The question has expired.", "Start again.")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	err := rcloneconf.Continue(ctx, p.remote, p.q, reply)
	return a.afterRclone(ctx, p.remote, err, p.finish, p.fail)
}

// CancelAsk drops a connection that waits for an answer.
func (a *App) CancelAsk(ticket string) {
	if p := a.takeAsk(ticket); p != nil {
		rcloneconf.Abandon(p.remote)
	}
}
