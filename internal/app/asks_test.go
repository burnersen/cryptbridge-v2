// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/burnersen/CryptCentral/internal/rcloneconf"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// A half made connection waits hidden for the user's answer and is gone
// when the user cancels.
func TestAQuestionWaitsForTheUser(t *testing.T) {
	a, _, _, _ := testApp(t)
	ctx := context.Background()
	conf := a.confNow()
	conf.SetValue("od", "type", "webdav")
	conf.SetValue("od", "url", "http://127.0.0.1:1/")

	finished := false
	q := rcloneconf.Question{Name: "config_driveid", Choices: []rcloneconf.Choice{{Value: "d1"}, {Value: "d2"}}}
	asked, err := a.afterRclone(ctx, "od", &rcloneconf.AskError{Question: q},
		func(context.Context) error { finished = true; return nil }, func(err error) error { return err })
	if err != nil || asked == nil || asked.Ticket == "" || len(asked.Question.Choices) != 2 || finished {
		t.Fatalf("asked %+v, err %v, finished %v", asked, err, finished)
	}
	list, err := a.Remotes()
	if err != nil || len(list) != 0 {
		t.Fatalf("a half made connection is listed: %+v %v", list, err)
	}

	a.CancelAsk(asked.Ticket)
	if conf.HasSection("od") {
		t.Fatal("the half made connection must go when the user cancels")
	}
	_, err = a.Answer(ctx, asked.Ticket, "d1")
	var ue *userr.Error
	if !errors.As(err, &ue) || ue.Status != http.StatusGone {
		t.Fatalf("answer after cancel: %v", err)
	}

	// Without a question, a made connection goes straight to finish.
	if asked, err := a.afterRclone(ctx, "x", nil, func(context.Context) error { finished = true; return nil }, nil); asked != nil || err != nil || !finished {
		t.Fatalf("done: %+v %v %v", asked, err, finished)
	}
}
