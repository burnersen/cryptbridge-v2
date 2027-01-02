// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"context"
	"sync"
	"time"

	"github.com/rclone/rclone/fs"
)

// A cloud that reports changes (pCloud, Google Drive, Dropbox, OneDrive)
// tells the VFS the path of what changed, and the VFS reads only that
// folder afresh. That misses a move made on another computer: pCloud, for
// one, reports only where the file went, never the folder it left, so the
// old folder kept showing the file for as long as the listing was kept.
//
// So the drive listens to the same reports itself and forgets every
// listing (Refresh) shortly after a change: the next listing of any folder
// reads it from the cloud. The reports come in bursts (an upload of many
// files), so one refresh waits settle after the first report and follows
// the one before by at least gap. Forgetting costs nothing until a folder
// is shown again.
//
// Every refresh and every change made through this program counts up the
// drive's news (Changes, WaitChange): an open page waits on it
// (/api/changes) and shows its folder again at once.
var (
	settle = time.Second
	gap    = 10 * time.Second
)

// follower listens to the cloud's reports of changes for one drive.
type follower struct {
	cancel context.CancelFunc
	every  chan time.Duration
	once   sync.Once

	mu      sync.Mutex
	pending bool      // a refresh is due
	last    time.Time // when the last refresh ran
}

// follow starts listening when the cloud reports changes and the VFS asks
// for them (PollInterval). It is the cloud's own way of reporting: a long
// poll of pCloud and Dropbox, the change lists of Drive and OneDrive.
func (d *Drive) follow(ctx context.Context, f fs.Fs, every time.Duration) {
	notify := f.Features().ChangeNotify
	if notify == nil || every <= 0 {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	fl := &follower{cancel: cancel, every: make(chan time.Duration, 1)}
	fl.every <- every
	d.follower = fl
	notify(ctx, func(string, fs.EntryType) { fl.changed(ctx, d.Refresh) }, fl.every)
}

// changed plans one refresh for a burst of reports.
func (fl *follower) changed(ctx context.Context, refresh func()) {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	if fl.pending {
		return
	}
	fl.pending = true
	wait := settle
	if next := time.Until(fl.last.Add(gap)); next > wait {
		wait = next
	}
	time.AfterFunc(wait, func() {
		fl.mu.Lock()
		fl.pending = false // a report during the refresh plans the next one
		fl.last = time.Now()
		fl.mu.Unlock()
		if ctx.Err() == nil {
			refresh()
		}
	})
}

// stop ends the listening (closing the channel ends rclone's poll loop).
func (fl *follower) stop() {
	if fl == nil {
		return
	}
	fl.once.Do(func() {
		fl.cancel()
		close(fl.every)
	})
}

// news counts the changes of a drive, for the pages that wait on them.
type news struct {
	mu  sync.Mutex
	gen uint64
	ch  chan struct{} // closed and replaced at every change
}

// bump counts one change and wakes everyone waiting.
func (n *news) bump() {
	n.mu.Lock()
	n.gen++
	if n.ch != nil {
		close(n.ch)
		n.ch = nil
	}
	n.mu.Unlock()
}

// Announce lets the open pages read their folder again: something they show
// of its files is new, the files are not.
func (d *Drive) Announce() { d.news.bump() }

// Changes is the number of changes seen so far (it only grows).
func (d *Drive) Changes() uint64 {
	d.news.mu.Lock()
	defer d.news.mu.Unlock()
	return d.news.gen
}

// WaitChange waits until the number of changes is no longer since, or ctx
// ends, and gives the number then.
func (d *Drive) WaitChange(ctx context.Context, since uint64) uint64 {
	n := &d.news
	n.mu.Lock()
	if n.gen != since {
		defer n.mu.Unlock()
		return n.gen
	}
	if n.ch == nil {
		n.ch = make(chan struct{})
	}
	ch := n.ch
	n.mu.Unlock()
	select {
	case <-ch:
	case <-ctx.Done():
	}
	return d.Changes()
}

// Reports tells whether the cloud of the vault reports changes made
// elsewhere. Without reports a page looks again now and then itself.
func (d *Drive) Reports() bool { return d.follower != nil }
