// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

// The trash of a vault, in the same form as CryptBridge's web player made
// it, so both understand each other's trash:
//
//	.trash/20261206-144800-a1b2c3/NAME        the file or folder
//	.trash/20261206-144800-a1b2c3.json        {"from": "/VAULT/old/path", "at": 1765028880}
//
// "from" starts with the name of the vault, then the path inside it. The
// trash lives inside the vault, so it is encrypted like everything else.
// Entries older than TrashDays are deleted for good.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/operations"
)

const (
	// TrashDir is the folder of the trash at the top of a vault.
	TrashDir = ".trash"
	// TrashDays is how long the trash keeps an entry.
	TrashDays = 30
	// maxNote is the most a trash note may hold.
	maxNote = 16 << 10
)

// ErrBadSlot: a trash entry that does not exist or is damaged.
var ErrBadSlot = errors.New("invalid trash entry")

type trashNote struct {
	From string `json:"from"`
	At   int64  `json:"at"`
}

// TrashEntry is one entry of the trash, as the page sees it.
type TrashEntry struct {
	Slot    string    `json:"slot"`
	Name    string    `json:"name"`
	From    string    `json:"from"` // the old folder, inside the vault
	Dir     bool      `json:"dir"`
	Size    int64     `json:"size"`
	Deleted time.Time `json:"deleted"`
	Purge   time.Time `json:"purge"` // when it goes for good
}

func validSlot(s string) bool {
	if s == "" || len(s) > 64 || strings.HasPrefix(s, ".") {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func newSlot(now time.Time) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b) // never fails (Go 1.24 and newer)
	return now.Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// Trash moves files and folders into the trash. label is the name of the
// vault, for the note. A failure leaves nothing half done in the trash.
func (d *Drive) Trash(ctx context.Context, paths []string, label string, prog *Progress) error {
	f := d.Fs()
	label = strings.ReplaceAll(strings.TrimSpace(label), "/", "-")
	if label == "" {
		label = "vault"
	}
	for _, raw := range paths {
		p, err := Clean(raw)
		if err != nil {
			return err
		}
		if protected(p) {
			return ErrProtected
		}
		obj, isDir, err := stat(ctx, f, p)
		if err != nil {
			return err
		}
		if !isDir {
			prog.add(1, obj.Size())
		}
		slot := newSlot(time.Now())
		folder := TrashDir + "/" + slot
		note, _ := json.Marshal(trashNote{From: "/" + label + "/" + p, At: time.Now().Unix()})
		if err := f.Mkdir(ctx, folder); err != nil {
			return err
		}
		if _, err := operations.RcatSize(ctx, f, folder+".json", io.NopCloser(bytes.NewReader(note)), int64(len(note)), time.Now(), nil); err != nil {
			_ = operations.Rmdirs(context.WithoutCancel(ctx), f, folder, false) // ignore: only an empty folder
			return err
		}
		err = move(ctx, f, p, obj, isDir, f, folder+"/"+path.Base(p), prog)
		d.forget(parentOf(p), true)
		if isDir {
			d.forget(p, true)
		}
		if err != nil {
			d.dropEmptySlot(context.WithoutCancel(ctx), slot)
			return err
		}
	}
	d.forget(TrashDir, true)
	return nil
}

// dropEmptySlot removes a trash entry into which nothing arrived.
func (d *Drive) dropEmptySlot(ctx context.Context, slot string) {
	f := d.Fs()
	folder := TrashDir + "/" + slot
	if entries, err := f.List(ctx, folder); err == nil && len(entries) > 0 {
		return // something arrived: it stays restorable
	}
	_ = operations.Rmdirs(ctx, f, folder, false) // ignore: best effort
	if obj, err := f.NewObject(ctx, folder+".json"); err == nil {
		_ = obj.Remove(ctx) // ignore: best effort
	}
}

// readNote reads the note of a trash entry.
func readNote(ctx context.Context, f fs.Fs, slot string) (trashNote, error) {
	var n trashNote
	obj, err := f.NewObject(ctx, TrashDir+"/"+slot+".json")
	if err != nil {
		return n, err
	}
	if obj.Size() > maxNote {
		return n, ErrBadSlot
	}
	r, err := obj.Open(ctx)
	if err != nil {
		return n, err
	}
	defer r.Close() // read only
	raw, err := io.ReadAll(io.LimitReader(r, maxNote))
	if err != nil {
		return n, err
	}
	if err := json.Unmarshal(raw, &n); err != nil {
		return n, ErrBadSlot
	}
	return n, nil
}

// fromPath turns "from" of a note into a path inside the vault: without
// the name of the vault in front.
func fromPath(from string) (string, error) {
	from = strings.TrimPrefix(from, "/")
	_, rest, ok := strings.Cut(from, "/")
	if !ok {
		return "", ErrBadSlot
	}
	p, err := Clean(rest)
	if err != nil || p == "" || protected(p) {
		return "", ErrBadSlot
	}
	return p, nil
}

// slotItem is the one file or folder inside a trash entry.
func slotItem(ctx context.Context, f fs.Fs, slot string) (fs.DirEntry, error) {
	entries, err := f.List(ctx, TrashDir+"/"+slot)
	if err != nil {
		return nil, err
	}
	if len(entries) != 1 {
		return nil, ErrBadSlot
	}
	return entries[0], nil
}

// TrashList returns what is in the trash, newest first. Damaged entries
// are left out.
func (d *Drive) TrashList(ctx context.Context) ([]TrashEntry, error) {
	f := d.Fs()
	entries, err := f.List(ctx, TrashDir)
	if errors.Is(err, fs.ErrorDirNotFound) {
		return []TrashEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []TrashEntry{}
	for _, e := range entries {
		name := path.Base(e.Remote())
		if _, ok := e.(fs.Object); !ok || !strings.HasSuffix(name, ".json") {
			continue
		}
		slot := strings.TrimSuffix(name, ".json")
		if !validSlot(slot) {
			continue
		}
		note, err := readNote(ctx, f, slot)
		if err != nil {
			continue
		}
		item, err := slotItem(ctx, f, slot)
		if err != nil {
			continue
		}
		at := time.Unix(note.At, 0)
		te := TrashEntry{Slot: slot, Name: path.Base(item.Remote()), Deleted: at, Purge: at.Add(TrashDays * 24 * time.Hour)}
		if p, err := fromPath(note.From); err == nil {
			te.From = parentOf(p)
		}
		if o, ok := item.(fs.Object); ok {
			te.Size = o.Size()
		} else {
			te.Dir = true
		}
		out = append(out, te)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Deleted.After(out[j].Deleted) })
	return out, nil
}

// Restore puts trash entries back to their old place; a name that is
// taken there meanwhile gets a free one. A folder that is gone is made
// again.
func (d *Drive) Restore(ctx context.Context, slots []string, prog *Progress) error {
	f := d.Fs()
	for _, slot := range slots {
		if !validSlot(slot) {
			return ErrBadSlot
		}
		note, err := readNote(ctx, f, slot)
		if err != nil {
			return ErrBadSlot
		}
		p, err := fromPath(note.From)
		if err != nil {
			return err
		}
		item, err := slotItem(ctx, f, slot)
		if err != nil {
			return ErrBadSlot
		}
		obj, isFile := item.(fs.Object)
		isDir := !isFile
		if isFile {
			prog.add(1, obj.Size())
		}
		dir := parentOf(p)
		if dir != "" {
			if err := f.Mkdir(ctx, dir); err != nil {
				return err
			}
		}
		taken, err := namesIn(ctx, f, dir)
		if err != nil {
			return err
		}
		to := path.Join(dir, freeName(path.Base(p), taken, isDir))
		err = move(ctx, f, item.Remote(), obj, isDir, f, to, prog)
		d.forget(dir, true)
		d.forget(TrashDir, true)
		if err != nil {
			return err
		}
		if err := d.dropSlot(ctx, slot); err != nil {
			return err
		}
	}
	return nil
}

// dropSlot deletes a trash entry with all it holds, and its note.
func (d *Drive) dropSlot(ctx context.Context, slot string) error {
	f := d.Fs()
	folder := TrashDir + "/" + slot
	if err := operations.Purge(ctx, f, folder); err != nil && !errors.Is(err, fs.ErrorDirNotFound) {
		return err
	}
	if obj, err := f.NewObject(ctx, folder+".json"); err == nil {
		if err := obj.Remove(ctx); err != nil {
			return err
		}
	}
	d.forget(TrashDir, true)
	return nil
}

// DeleteFromTrash deletes trash entries for good.
func (d *Drive) DeleteFromTrash(ctx context.Context, slots []string, prog *Progress) error {
	prog.add(int64(len(slots)), 0)
	for _, slot := range slots {
		if !validSlot(slot) {
			return ErrBadSlot
		}
		if err := d.dropSlot(ctx, slot); err != nil {
			return err
		}
		prog.step()
	}
	return nil
}

// EmptyTrash deletes everything in the trash for good.
func (d *Drive) EmptyTrash(ctx context.Context) error {
	err := operations.Purge(ctx, d.Fs(), TrashDir)
	d.forget(TrashDir, true)
	if errors.Is(err, fs.ErrorDirNotFound) {
		return nil
	}
	return err
}

// PurgeTrash deletes entries older than TrashDays and returns how many.
// An entry that can not be read stays.
func (d *Drive) PurgeTrash(ctx context.Context, now time.Time) (int, error) {
	f := d.Fs()
	entries, err := f.List(ctx, TrashDir)
	if errors.Is(err, fs.ErrorDirNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	gone := 0
	for _, e := range entries {
		name := path.Base(e.Remote())
		if _, ok := e.(fs.Object); !ok || !strings.HasSuffix(name, ".json") {
			continue
		}
		slot := strings.TrimSuffix(name, ".json")
		if !validSlot(slot) {
			continue
		}
		note, err := readNote(ctx, f, slot)
		if err != nil || now.Sub(time.Unix(note.At, 0)) < TrashDays*24*time.Hour {
			continue
		}
		if err := d.dropSlot(ctx, slot); err != nil {
			return gone, err
		}
		gone++
	}
	return gone, nil
}
