// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/object"

	"github.com/burnersen/CryptCentral/internal/tuning"
)

// keepingCloud is a cloud such as pCloud: it keeps what arrived when the
// caller has gone, and answers nobody whose context is over. late: only a
// moment after the caller got its error.
type keepingCloud struct {
	fs.Fs
	arrived chan string
	late    bool
}

func (c *keepingCloud) Put(ctx context.Context, in io.Reader, src fs.ObjectInfo, options ...fs.OpenOption) (fs.Object, error) {
	data, err := io.ReadAll(in)
	if err != nil {
		return nil, err
	}
	info := object.NewStaticObjectInfo(src.Remote(), src.ModTime(ctx), int64(len(data)), true, nil, c.Fs)
	keep := func() (fs.Object, error) {
		return c.Fs.Put(context.Background(), strings.NewReader(string(data)), info)
	}
	if !c.late {
		if o, err := keep(); err != nil {
			return o, err
		}
	}
	c.arrived <- src.Remote()
	select {
	case <-ctx.Done():
		if c.late {
			time.AfterFunc(50*time.Millisecond, func() { _, _ = keep() }) // ignore: the test looks for the file
		}
		return nil, ctx.Err()
	case <-time.After(500 * time.Millisecond):
	}
	if c.late {
		return keep()
	}
	return c.Fs.NewObject(ctx, src.Remote())
}

func (c *keepingCloud) NewObject(ctx context.Context, remote string) (fs.Object, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return c.Fs.NewObject(ctx, remote)
}

// A program writes a film into the drive and renames, changes or deletes it
// while it is uploaded: nothing of the stopped upload stays in the vault.
func TestStoppedUploadLeavesNothing(t *testing.T) {
	write := func(t *testing.T, d *Drive, size int) {
		h, err := d.VFS().OpenFile("film.mp4", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Write(make([]byte, size)); err != nil {
			t.Fatal(err)
		}
		if err := h.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, want string
		late       bool
		do         func(t *testing.T, d *Drive) error
	}{
		{"renamed", "film tidy.mp4", false, func(_ *testing.T, d *Drive) error { return d.VFS().Rename("film.mp4", "film tidy.mp4") }},
		{"renamed, kept late", "film tidy.mp4", true, func(_ *testing.T, d *Drive) error { return d.VFS().Rename("film.mp4", "film tidy.mp4") }},
		{"changed", "film.mp4", false, func(t *testing.T, d *Drive) error { write(t, d, 2000); return nil }},
		{"deleted", "", false, func(_ *testing.T, d *Drive) error { return d.VFS().Remove("film.mp4") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, dir := context.Background(), t.TempDir()
			f, err := fs.NewFs(ctx, dir)
			if err != nil {
				t.Fatal(err)
			}
			cloud := &keepingCloud{Fs: f, arrived: make(chan string, 20), late: c.late}
			opt := tuning.Of(tuning.Films, nil).VFS(true, false, 1<<30)
			opt.WriteBack = fs.Duration(100 * time.Millisecond)
			d, err := Open(ctx, cloud, opt)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(d.Close)
			d.f.(noTrash).half.again = []time.Duration{200 * time.Millisecond}
			write(t, d, 1000)
			if name := <-cloud.arrived; !partialName.MatchString(name) {
				t.Fatalf("uploaded as %q: rclone names half files another way now", name)
			}
			if entries, err := d.Fs().List(ctx, ""); err != nil || len(entries) > 0 {
				t.Fatalf("a file on its way is shown: %v %v", entries, err)
			}
			if err := c.do(t, d); err != nil {
				t.Fatal(err)
			}
			names := func() string {
				entries, err := os.ReadDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				var out []string
				for _, e := range entries {
					out = append(out, e.Name())
				}
				return strings.Join(out, ", ")
			}
			for end := time.Now().Add(10 * time.Second); d.Waiting() > 0 || names() != c.want; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatalf("in the cloud: %s, want %s", names(), c.want)
				}
			}
			time.Sleep(400 * time.Millisecond) // what the cloud keeps late
			if got := names(); got != c.want {
				t.Fatalf("in the cloud: %s, want %s", got, c.want)
			}
			if c.name == "changed" {
				if st, err := os.Stat(filepath.Join(dir, c.want)); err != nil || st.Size() != 2000 {
					t.Fatalf("not the new film: %v %v", st, err)
				}
			}
		})
	}
}
