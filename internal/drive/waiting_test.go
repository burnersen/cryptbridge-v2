package drive

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/cryptbridge-v2/internal/tuning"
	"github.com/burnersen/cryptbridge-v2/internal/vault"
	"github.com/rclone/rclone/fs"
)

// waitingDrive is a drive with a cloud's full cache whose file
// Films/late.txt waits for its upload (an hour), as on a server where an
// upload hangs: rclone then keeps virtual entries in Films and the top.
func waitingDrive(t *testing.T) *Drive {
	t.Helper()
	ctx := context.Background()
	loc := vault.Location{Path: filepath.Join(t.TempDir(), "V")}
	keys := vault.Keys{Password: "pw", Salt: "salt"}
	if err := vault.Create(ctx, loc, vault.DefaultCrypt(), keys); err != nil {
		t.Fatal(err)
	}
	f, err := vault.Open(ctx, fmt.Sprintf("t%d", testVaults.Add(1)), loc, vault.DefaultCrypt(), keys)
	if err != nil {
		t.Fatal(err)
	}
	opt := tuning.Of(tuning.Films, nil).VFS(true, false, 1<<30)
	opt.WriteBack = fs.Duration(time.Hour)
	d, err := Open(ctx, f, opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	if _, err := d.Mkdir(ctx, "", "Films"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Upload(ctx, "Films/old.mp4", strings.NewReader("old"), 3, time.Now(), UploadRefuse); err != nil {
		t.Fatal(err)
	}
	h, err := d.VFS().OpenFile("Films/late.txt", os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	h.Write([]byte("not uploaded yet"))
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	if n := d.Waiting(); n != 1 {
		t.Fatalf("waiting: %d", n)
	}
	listNames(t, d, "")
	listNames(t, d, "Films")
	return d
}

// Every change made on the page shows in the listing at once, also while
// a file of the vault waits for its upload (0.29.14: a folder made,
// deleted and made again stayed hidden on a server).
func TestChangesShowWhileAnUploadWaits(t *testing.T) {
	ctx := context.Background()
	d := waitingDrive(t)
	want := func(dir, names string) {
		t.Helper()
		if got := listNames(t, d, dir); got != names {
			t.Fatalf("%q: got %s, want %s", dir, got, names)
		}
	}
	for _, dir := range []string{"", "Films"} {
		base := listNames(t, d, dir)
		for i := 0; i < 3; i++ {
			p, err := d.Mkdir(ctx, dir, "test")
			if err != nil {
				t.Fatalf("%q mkdir %d: %v", dir, i, err)
			}
			if !strings.Contains(" "+listNames(t, d, dir)+" ", " test ") {
				t.Fatalf("%q mkdir %d: test not listed: %s", dir, i, listNames(t, d, dir))
			}
			if err := d.Delete(ctx, []string{p}, nil); err != nil {
				t.Fatal(err)
			}
			want(dir, base)
		}
	}
	// rename, upload, copy, move and delete in Films, beside the waiting file
	if _, err := d.Rename(ctx, "Films/old.mp4", "new.mp4"); err != nil {
		t.Fatal(err)
	}
	want("Films", "late.txt new.mp4")
	if _, err := d.Upload(ctx, "Films/up.txt", bytes.NewReader([]byte("u")), 1, time.Now(), UploadRefuse); err != nil {
		t.Fatal(err)
	}
	want("Films", "late.txt new.mp4 up.txt")
	if _, err := d.Mkdir(ctx, "", "Other"); err != nil {
		t.Fatal(err)
	}
	want("", "Films Other")
	if err := d.Transfer(ctx, []string{"Films/up.txt"}, d, "Other", false, nil, nil); err != nil {
		t.Fatal(err)
	}
	want("Other", "up.txt")
	want("Films", "late.txt new.mp4 up.txt")
	if err := d.Transfer(ctx, []string{"Films/new.mp4"}, d, "Other", true, nil, nil); err != nil {
		t.Fatal(err)
	}
	want("Other", "new.mp4 up.txt")
	want("Films", "late.txt up.txt")
	if err := d.Delete(ctx, []string{"Films/up.txt"}, nil); err != nil {
		t.Fatal(err)
	}
	want("Films", "late.txt")
	if err := d.Transfer(ctx, []string{"Other"}, d, "Films", true, nil, nil); err != nil {
		t.Fatal(err)
	}
	want("", "Films")
	want("Films", "Other late.txt")
	want("Films/Other", "new.mp4 up.txt")
}

// A name that is on its way to the cloud is taken too: the cloud does not
// list it yet.
func TestMoveLeavesANameThatIsOnItsWay(t *testing.T) {
	ctx := context.Background()
	d := waitingDrive(t)
	for _, dir := range []string{"Other", "Other/Films"} {
		if _, err := d.Mkdir(ctx, parentOf(dir), filepath.Base(dir)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Upload(ctx, "Other/late.txt", bytes.NewReader([]byte("o")), 1, time.Now(), UploadRefuse); err != nil {
		t.Fatal(err)
	}
	var left []string
	stay := func(p string) { left = append(left, p) }
	if err := d.Move(ctx, []string{"Other/late.txt"}, d, "Films", nil, nil, stay); err != nil {
		t.Fatal(err)
	}
	if err := d.Move(ctx, []string{"Other/Films"}, d, "", nil, nil, stay); err != nil {
		t.Fatal(err)
	}
	if strings.Join(left, " ") != "Other/late.txt Other/Films" {
		t.Fatalf("left: %v", left)
	}
}

// A change made elsewhere (another computer, the cloud's own page) shows
// after a refresh, also while a file of the vault waits for its upload:
// rclone's FlushDirCache alone keeps every folder above it as it was.
func TestRefreshWhileAnUploadWaits(t *testing.T) {
	ctx := context.Background()
	d := waitingDrive(t)
	f := d.Fs()
	if err := f.Mkdir(ctx, "Elsewhere"); err != nil {
		t.Fatal(err)
	}
	if err := f.Mkdir(ctx, "Films/Elsewhere"); err != nil {
		t.Fatal(err)
	}
	d.Refresh()
	if got := listNames(t, d, ""); got != "Elsewhere Films" {
		t.Fatalf("top: %s", got)
	}
	if got := listNames(t, d, "Films"); got != "Elsewhere late.txt old.mp4" {
		t.Fatalf("Films: %s", got)
	}
	if d.Waiting() != 1 {
		t.Fatal("the waiting upload is gone")
	}
}
