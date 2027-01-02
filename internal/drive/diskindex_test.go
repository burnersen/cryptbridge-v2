// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/disks"
	"github.com/burnersen/CryptCentral/internal/tuning"
)

// diskOf opens the folder dir as a disk of "This computer".
func diskOf(t *testing.T, dir string, g *Guard) *Drive {
	t.Helper()
	none := func() []string { return nil }
	for _, f := range []*func() []string{&g.Mounts, &g.Closed, &g.Keep} {
		if *f == nil {
			*f = none
		}
	}
	f, err := Disk(context.Background(), dir, g)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Open(context.Background(), f, tuning.Of(tuning.Films, nil).VFS(false, false, 1<<30))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

func write(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// hide marks an entry as the system does.
func hide(t *testing.T, full string) {
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("attrib", "+h", full).CombinedOutput(); err != nil {
			t.Fatalf("attrib: %v %s", err, out)
		}
	}
}

func indexReady(t *testing.T, d *Drive) {
	t.Helper()
	for range 500 {
		if !d.DiskIndex().State().Reading {
			return
		}
		d.WarmSearch()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the disk is not read")
}

// diskHits asks the index until it finds want: what other programs do is
// reported a moment later.
func diskHits(t *testing.T, d *Drive, q string, how SearchHow, want ...string) SearchResult {
	t.Helper()
	how.Deep, how.Mixed = true, true
	var got []string
	for range 300 {
		res, ok := d.DiskIndex().search(context.Background(), "", ParseQuery(q), how)
		if !ok {
			t.Fatal("the index does not know the top")
		}
		got = nil
		for _, e := range res.Hits {
			got = append(got, e.Path)
		}
		if slices.Equal(got, want) {
			return res
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s: %q, wanted %q", q, got, want)
	return SearchResult{}
}

// The index knows what a walk through the folders finds, without what the
// program keeps to itself, and follows what other programs do.
func TestDiskIndex(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "A/one.mp4", "A/In/two.mp4", "A/.conf/three.mp4", "Vault/four.mp4", "Own/five.mp4", "Drive/six.mp4", "System/seven.mp4", "Ünï/eight.mp4")
	hide(t, filepath.Join(dir, "A", ".conf"))
	if err := os.MkdirAll(filepath.Join(dir, "Empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	at := func(name string) func() []string {
		return func() []string { return []string{filepath.Join(real(dir), name)} }
	}
	d := diskOf(t, dir, &Guard{Mounts: at("Drive"), Closed: at("Own"), Keep: at("Vault")})
	d.KeepDiskIndex(NewDiskIndex(context.Background(), d, DiskIndexOptions{Watch: true, Leave: at("System")}))
	indexReady(t, d)
	all := SearchHow{}
	res := diskHits(t, d, "type:video", all, "A/In/two.mp4", "A/one.mp4", "Ünï/eight.mp4")
	if !res.LeftOut || res.Checked == 0 || res.Files != 11 || res.Hits[1].Size != 9 || res.Hits[1].Kind != "video" || res.Hits[1].Modified.IsZero() {
		t.Errorf("%+v", res)
	}
	diskHits(t, d, "type:video", SearchHow{Hidden: true}, "A/.conf/three.mp4", "A/In/two.mp4", "A/one.mp4", "Ünï/eight.mp4")
	diskHits(t, d, "type:folder vault|system|own|drive", all, "System", "Vault") // themselves, not what is in them
	diskHits(t, d, "type:empty", all, "Empty")
	diskHits(t, d, "folder:uni eight", all, "Ünï/eight.mp4")
	diskHits(t, d, `"T.MP"`, all, "Ünï/eight.mp4")
	diskHits(t, d, "mp4 -one size<13", all, "A/In/two.mp4")

	// Other programs.
	write(t, dir, "A/In/new.mp4", "Fresh/Deep/er/nine.mp4")
	diskHits(t, d, "new|nine", all, "A/In/new.mp4", "Fresh/Deep/er/nine.mp4")
	if err := os.Rename(filepath.Join(dir, "Fresh"), filepath.Join(dir, "A", "Moved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "A", "one.mp4")); err != nil {
		t.Fatal(err)
	}
	diskHits(t, d, "one|nine", all, "A/Moved/Deep/er/nine.mp4")
	// A folder in the place of another one with its name.
	write(t, dir, "Other/Deep/ten.mp4")
	if err := os.Rename(filepath.Join(dir, "A", "Moved"), filepath.Join(dir, "Gone")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "Other"), filepath.Join(dir, "A", "Moved")); err != nil {
		t.Fatal(err)
	}
	diskHits(t, d, "ten|nine", all, "A/Moved/Deep/ten.mp4", "Gone/Deep/er/nine.mp4")

	// The program itself: the next answer knows it.
	if _, err := d.Rename(context.Background(), "Gone/Deep", "Renamed"); err != nil {
		t.Fatal(err)
	}
	got, err := d.Search(context.Background(), "Gone", "nine", SearchHow{Deep: true})
	if err != nil || len(got.Hits) != 1 || got.Hits[0].Path != "Gone/Renamed/er/nine.mp4" {
		t.Fatalf("%+v %v", got, err)
	}
	// What the index leaves out is still found where one asks for it.
	got, err = d.Search(context.Background(), "System", "seven", SearchHow{Deep: true})
	if err != nil || len(got.Hits) != 1 {
		t.Fatalf("%+v %v", got, err)
	}

	// Only the size changes: on Windows it is reported, elsewhere found by the next pass.
	if err := os.WriteFile(filepath.Join(dir, "A", "In", "new.mp4"), make([]byte, 5000), 0o600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		d.DiskIndex().Check()
		indexReady(t, d)
	}
	diskHits(t, d, "size>4kb", all, "A/In/new.mp4")
	counted := 0
	ix := d.DiskIndex()
	ix.mu.Lock()
	var count func(n *node)
	count = func(n *node) {
		counted += len(n.items)
		for _, s := range n.subs {
			if s.up != n || s.gone {
				t.Errorf("%s is not in its folder", s.name)
			}
			count(s)
		}
	}
	count(ix.top)
	if counted != ix.count {
		t.Errorf("%d entries counted, %d there", ix.count, counted)
	}
	ix.mu.Unlock()
}

// After a restart one finds at once what was known, and the pass brings what
// changed meanwhile. Another disk at the same place does not get it.
func TestDiskIndexIsKept(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "A/one.mp4", "B/two.mp4")
	kept := make(chan []byte, 9)
	d := diskOf(t, dir, &Guard{})
	d.KeepDiskIndex(NewDiskIndex(context.Background(), d, DiskIndexOptions{Mark: "stick 1", Store: IndexStore{Save: func(b []byte) error { kept <- b; return nil }}}))
	indexReady(t, d)
	data := <-kept
	write(t, dir, "B/three.mp4")
	if err := os.Remove(filepath.Join(dir, "A", "one.mp4")); err != nil {
		t.Fatal(err)
	}

	top, count, _, at, err := readDiskIndex(data, "stick 1")
	if err != nil || count != 4 || at.IsZero() || top.subs[1].names != "two.mp4" || top.subs[1].folds != "two mp4\n" {
		t.Fatalf("%+v %d %v %v", top, count, at, err)
	}
	next := diskOf(t, dir, &Guard{})
	next.KeepDiskIndex(NewDiskIndex(context.Background(), next, DiskIndexOptions{Mark: "stick 1", Store: IndexStore{Load: func() ([]byte, error) { return data, nil }}}))
	indexReady(t, next)
	diskHits(t, next, "type:video", SearchHow{}, "B/three.mp4", "B/two.mp4")

	if _, _, _, _, err := readDiskIndex(data, "stick 2"); err == nil {
		t.Error("the index of another disk is taken")
	}
	for range 200 { // damaged ones are refused, never more
		bad := slices.Clone(data)
		bad[rand.Intn(len(bad))] ^= byte(1 + rand.Intn(255))
		_, _, _, _, _ = readDiskIndex(bad[:rand.Intn(len(bad))], "stick 1") // ignore: it must only end
	}
}

// Nothing that reads the disk goes on after the end.
func TestDiskIndexEnds(t *testing.T) {
	dir := t.TempDir()
	for i := range 300 {
		write(t, dir, fmt.Sprintf("%d/%d/a.txt", i%20, i))
	}
	d := diskOf(t, dir, &Guard{})
	ix := NewDiskIndex(context.Background(), d, DiskIndexOptions{Watch: true, Busy: func() bool { return true }})
	d.KeepDiskIndex(ix)
	began := time.Now()
	d.KeepDiskIndex(nil)
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("the end took %v", took)
	}
	if _, ok := ix.search(context.Background(), "1", ParseQuery("a"), SearchHow{}); ok {
		t.Error("it answers after the end")
	}
	if res, err := d.Search(context.Background(), "", "a", SearchHow{Deep: true, All: true}); err != nil || res.Found != 300 {
		t.Errorf("without an index: %d %v", res.Found, err)
	}
}

// fold takes a short way for plain letters: both must say the same.
func TestFoldBothWays(t *testing.T) {
	for range 20000 {
		b := make([]byte, rand.Intn(12))
		for i := range b {
			b[i] = byte(rand.Intn(128))
			if rand.Intn(2) == 0 {
				b[i] = " ._-aB"[rand.Intn(6)]
			}
		}
		if s := string(b); fold(s) != foldAll(s) {
			t.Fatalf("%q: %q and %q", s, fold(s), foldAll(s))
		}
	}
}

// However many hits there are, the first ones in the order of the page are
// kept, and all are counted.
func TestBestKeepsTheFirst(t *testing.T) {
	for _, sort := range []string{"", "name", "name-desc", "size-desc", "date", "type"} {
		for _, mixed := range []bool{false, true} {
			how := SearchHow{Sort: sort, Mixed: mixed}
			var all []Entry
			for i := range 3000 {
				name := fmt.Sprintf("%c%d.%s", 'a'+rand.Intn(26), i, []string{"mp4", "txt"}[i%2])
				all = append(all, Entry{Name: name, Path: "x/" + name, Dir: i%5 == 0, Size: int64(rand.Intn(50)), Kind: KindOf(name), Modified: time.Unix(int64(rand.Intn(99)), 0)})
			}
			b := newBest(how)
			want := newBest(SearchHow{Sort: sort, Mixed: mixed, All: true}) // keeps them all
			for _, e := range all {
				b.add(e)
				want.add(e)
			}
			var few, every SearchResult
			b.into(&few)
			want.into(&every)
			if few.Found != 3000 || !few.Truncated || every.Truncated || !slices.Equal(few.Hits, every.Hits[:SearchFirstHits]) {
				t.Fatalf("%s %v: found %d", sort, mixed, few.Found)
			}
			if sort == "size-desc" && mixed && (few.Hits[0].Size != 49 || strings.Compare(few.Hits[0].Path, few.Hits[1].Path) >= 0) {
				t.Fatalf("%+v", few.Hits[:2])
			}
		}
	}
}

// A disk mounted at a folder is searched with the disk it is mounted in, once
// and never in circles. Links stand in for mounted disks here; the real thing
// is TestMountedDisk.
func TestDiskIndexMounts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a right there")
	}
	dir, other, cloud := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, dir, "own film.txt")
	write(t, other, "Deep/disk film.txt")
	write(t, cloud, "cloud film.txt")
	places := map[string]disks.Place{dir: {Root: "own"}}
	link := func(to, at, root string, slow bool) {
		t.Helper()
		full := filepath.Join(dir, at)
		if err := os.Symlink(to, full); err != nil {
			t.Fatal(err)
		}
		places[full] = disks.Place{Root: root, Name: map[string]string{"third": "E:"}[root], Slow: slow}
	}
	link(other, "Disk3", "third", false)
	link(other, "Disk3 again", "third", false)
	link(cloud, "Cloud", "cloud", true)
	if err := os.Symlink(dir, filepath.Join(dir, "circle")); err != nil {
		t.Fatal(err)
	}
	places[filepath.Join(dir, "circle")] = disks.Place{Root: "own"}
	if err := os.Symlink(cloud, filepath.Join(dir, "only a link")); err != nil {
		t.Fatal(err)
	}
	mounted := func(full string) (disks.Place, bool) { p, ok := places[full]; return p, ok }
	d := diskOf(t, dir, &Guard{})
	make := func(slow bool) {
		d.KeepDiskIndex(NewDiskIndex(t.Context(), d, DiskIndexOptions{Mounted: mounted, Slow: slow}))
		indexReady(t, d)
	}
	make(false)
	names := func(how SearchHow) (out []string) {
		t.Helper()
		how.Deep = true
		res, err := d.Search(t.Context(), "", "film", how)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range res.Hits {
			out = append(out, e.Path)
		}
		slices.Sort(out)
		return out
	}
	got := names(SearchHow{})
	if len(got) != 2 || !strings.HasPrefix(got[0], "Disk3") || !strings.HasSuffix(got[0], "/Deep/disk film.txt") || got[1] != "own film.txt" {
		t.Fatalf("%q", got)
	}
	if got := names(SearchHow{Once: true}); !slices.Equal(got, []string{"own film.txt"}) {
		t.Fatalf("its letter is searched beside it: %q", got)
	}
	make(true)
	if got := names(SearchHow{}); len(got) != 3 || got[0] != "Cloud/cloud film.txt" {
		t.Fatalf("with the slow ones: %q", got)
	}
}
