// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/drive"
)

func wait(t *testing.T, r *Runner, id string) Job {
	t.Helper()
	for i := 0; i < 500; i++ {
		if j, ok := r.Get(id); ok && j.State != Running {
			return j
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job %s did not end", id)
	return Job{}
}

func TestJobsEndFailAndStop(t *testing.T) {
	r := New(context.Background())
	ok := r.Start(Job{Kind: "copy"}, func(ctx context.Context, p *drive.Progress) error { return nil })
	bad := r.Start(Job{Kind: "move"}, func(ctx context.Context, p *drive.Progress) error { return errors.New("broken") })
	slow := r.Start(Job{Kind: "trash"}, func(ctx context.Context, p *drive.Progress) error {
		<-ctx.Done()
		return ctx.Err()
	})
	if j := wait(t, r, ok); j.State != Done {
		t.Fatalf("ok: %+v", j)
	}
	if j := wait(t, r, bad); j.State != Failed || j.Error == nil {
		t.Fatalf("bad: %+v", j)
	}
	if !r.Busy() || !r.Cancel(slow) {
		t.Fatal("the slow job should run and stop")
	}
	if j := wait(t, r, slow); j.State != Cancelled || j.Error != nil {
		t.Fatalf("stopped: %+v", j)
	}
	if r.Cancel(slow) {
		t.Fatal("a finished job can not be stopped")
	}
	r.Clear()
	if len(r.List()) != 0 {
		t.Fatalf("cleared: %+v", r.List())
	}
}
