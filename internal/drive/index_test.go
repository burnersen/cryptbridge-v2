// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rclone/rclone/fs/operations"
	"github.com/rclone/rclone/vfs/vfscommon"
)

// found is what a search finds, and that the index is up to date then.
func found(t *testing.T, d *Drive, q string) string {
	t.Helper()
	for range 100 {
		res, err := d.Search(context.Background(), "", q, SearchHow{Deep: true, Mixed: true})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Updating {
			var names []string
			for _, e := range res.Hits {
				names = append(names, e.Path)
			}
			return strings.Join(names, " ")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the index does not get ready")
	return ""
}

func cloudLike(o *vfscommon.Options) {
	o.CacheMode = vfscommon.CacheModeFull
	o.WriteBack = 0
}

// The index follows what the program and the drive letter do, without
// reading the vault again.
func TestIndexFollowsChanges(t *testing.T) {
	d := testDriveWith(t, map[string][]byte{"A/one.mp4": []byte("1"), "A/In/two.mp4": []byte("2"), "B/three.mp4": []byte("3")}, cloudLike)
	ctx := context.Background()
	want := func(q, names string) {
		t.Helper()
		if got := found(t, d, q); got != names {
			t.Errorf("%s: %q, wanted %q", q, got, names)
		}
	}
	want("type:video", "A/In/two.mp4 A/one.mp4 B/three.mp4")
	want("typ:leer", "")
	read := d.index.at

	if _, err := d.Mkdir(ctx, "B", "New"); err != nil {
		t.Fatal(err)
	}
	want("typ:leer", "B/New")
	if _, err := d.Rename(ctx, "A/one.mp4", "uno.mp4"); err != nil {
		t.Fatal(err)
	}
	want("one|uno", "A/uno.mp4")
	if err := d.Move(ctx, []string{"A/In"}, d, "B/New", &Progress{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	want("two", "B/New/In/two.mp4")
	want("typ:leer", "")
	if err := d.Delete(ctx, []string{"B/New"}, &Progress{}); err != nil {
		t.Fatal(err)
	}
	want("two|in|new", "")

	// On the drive letter.
	h, err := d.VFS().OpenFile("B/four.mp4", os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(h, "44")
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; found(t, d, "four") == "" && i < 200; i++ { // it is on its way
		time.Sleep(20 * time.Millisecond)
	}
	want("four", "B/four.mp4")
	if err := d.VFS().Rename("B/four.mp4", "A/quattro.mp4"); err != nil {
		t.Fatal(err)
	}
	want("four|quattro", "A/quattro.mp4")
	if err := d.VFS().Remove("A/quattro.mp4"); err != nil {
		t.Fatal(err)
	}
	want("type:video", "A/uno.mp4 B/three.mp4")
	if d.index.at != read {
		t.Error("the whole vault was read again")
	}
	if d.index.count != 4 {
		t.Errorf("%d entries counted", d.index.count)
	}
}

// What changes past the program is found after a report, and what was read is
// there after a restart, sealed by whoever keeps it.
func TestIndexReadsAgainAndIsKept(t *testing.T) {
	old := indexGap
	indexGap = 0
	defer func() { indexGap = old }()
	d := testDriveWith(t, map[string][]byte{"A/one.mp4": []byte("1")}, cloudLike)
	kept := make(chan []byte, 9)
	d.KeepIndex(IndexStore{Load: func() ([]byte, error) { return nil, os.ErrNotExist }, Save: func(b []byte) error { kept <- b; return nil }})
	if got := found(t, d, "one|two"); got != "A/one.mp4" {
		t.Fatal(got)
	}
	data := <-kept
	if _, err := operations.Rcat(context.Background(), d.f, "A/Far/two.mp4", io.NopCloser(strings.NewReader("2")), time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if got := found(t, d, "one|two"); got != "A/one.mp4" {
		t.Errorf("before a report: %s", got)
	}
	d.Refresh()
	if got := found(t, d, "one|two"); got != "A/Far/two.mp4 A/one.mp4" {
		t.Errorf("after a report: %s", got)
	}

	next, err := Open(context.Background(), d.f, d.vfs.Opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(next.Close)
	next.KeepIndex(IndexStore{Load: func() ([]byte, error) { return data, nil }})
	// Reading again takes as long as we want: with the few files here it was
	// now and then done before the first answer.
	ix := next.index
	ix.loaded.Do(ix.load)
	ix.mu.Lock()
	ix.reading = make(chan struct{})
	ix.mu.Unlock()
	res, err := next.Search(context.Background(), "", "one|two", SearchHow{Deep: true})
	if err != nil || !res.Updating || len(res.Hits) != 1 || res.Hits[0].Path != "A/one.mp4" || res.Hits[0].Size != 1 || res.Hits[0].Kind != "video" {
		t.Fatalf("at once from the disk: %+v %v", res, err)
	}
	ix.mu.Lock()
	ix.reading = nil
	ix.mu.Unlock()
	if got := found(t, next, "one|two"); got != "A/Far/two.mp4 A/one.mp4" {
		t.Errorf("and then as it is now: %s", got)
	}
}

// More than the page shows: the first in the order it wants, and how many
// there are; what somebody may not see does not count.
func TestSearchCutsAndSorts(t *testing.T) {
	files := map[string][]byte{"Secret/clip 999.mp4": make([]byte, 5000)}
	for i := range SearchFirstHits + 20 {
		files[fmt.Sprintf("Clips/clip %03d.mp4", i)] = make([]byte, i)
	}
	d := testDrive(t, files)
	res, err := d.Search(context.Background(), "", "clip type:video", SearchHow{Deep: true, Sort: "size-desc", May: func(p string) bool { return !strings.HasPrefix(p, "Secret") }})
	for res.Updating && err == nil {
		res, err = d.Search(context.Background(), "", "clip type:video", SearchHow{Deep: true, Sort: "size-desc", May: func(p string) bool { return !strings.HasPrefix(p, "Secret") }})
	}
	if err != nil || res.Found != SearchFirstHits+20 || len(res.Hits) != SearchFirstHits || !res.Truncated || res.Hits[0].Name != "clip 519.mp4" {
		t.Fatalf("%d of %d, first %+v, %v", len(res.Hits), res.Found, res.Hits[:1], err)
	}
	// All of them, when the page asks for the rest.
	res, err = d.Search(context.Background(), "", "clip type:video", SearchHow{Deep: true, All: true, Sort: "size-desc", May: func(p string) bool { return !strings.HasPrefix(p, "Secret") }})
	if err != nil || res.Found != SearchFirstHits+20 || len(res.Hits) != SearchFirstHits+20 || res.Truncated {
		t.Fatalf("all: %d of %d, %v", len(res.Hits), res.Found, err)
	}
	if _, err := d.Search(context.Background(), "Not there", "clip", SearchHow{Deep: true}); err == nil {
		t.Error("a folder that is not there")
	}
}
