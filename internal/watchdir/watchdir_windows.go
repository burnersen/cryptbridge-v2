// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package watchdir

import (
	"context"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// bufferSize is what Windows keeps for one report: about a thousand changes.
// More than 64 KB a network drive would refuse.
const bufferSize = 64 << 10

const watched = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
	windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE | windows.FILE_NOTIFY_CHANGE_ATTRIBUTES

// Watcher is a watched folder.
type Watcher struct {
	dir  windows.Handle
	ov   *windows.Overlapped
	bufs [2][]uint32 // in turn: one is filled while the other one is read
	now  int
}

// Open begins to watch root: what changes from now on is reported by Run,
// which has to follow.
func Open(root string) (*Watcher, error) {
	name, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return nil, err
	}
	// Everybody else may go on doing what they like with the folder.
	dir, err := windows.CreateFile(name, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, err
	}
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(dir)
		return nil, err
	}
	w := &Watcher{dir: dir, ov: &windows.Overlapped{HEvent: event}}
	for i := range w.bufs {
		w.bufs[i] = make([]uint32, bufferSize/4)
	}
	if err := w.ask(); err != nil {
		w.close()
		return nil, err
	}
	return w, nil
}

func (w *Watcher) close() {
	windows.CloseHandle(w.dir)
	windows.CloseHandle(w.ov.HEvent)
}

// ask gives Windows the buffer for the next report.
func (w *Watcher) ask() error {
	if err := windows.ResetEvent(w.ov.HEvent); err != nil {
		return err
	}
	err := windows.ReadDirectoryChanges(w.dir, (*byte)(unsafe.Pointer(&w.bufs[w.now][0])), bufferSize, true, watched, nil, w.ov, 0)
	if errors.Is(err, windows.ERROR_IO_PENDING) {
		return nil
	}
	return err
}

// Run hands the changes to fn until ctx ends or the folder is gone. lost:
// there were too many, and some are not among them.
func (w *Watcher) Run(ctx context.Context, fn func(changes []Change, lost bool)) error {
	defer w.close()
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(stop)
	ended := context.AfterFunc(ctx, func() { windows.SetEvent(stop) })
	defer ended()
	for {
		at, err := windows.WaitForMultipleObjects([]windows.Handle{w.ov.HEvent, stop}, false, windows.INFINITE)
		var n uint32
		if err != nil || at != windows.WAIT_OBJECT_0 {
			// The buffer is Windows' until the question is taken back.
			windows.CancelIoEx(w.dir, w.ov)
			windows.GetOverlappedResult(w.dir, w.ov, &n, true)
			if err == nil {
				err = ctx.Err()
			}
			return err
		}
		err = windows.GetOverlappedResult(w.dir, w.ov, &n, false)
		lost := n == 0 || err != nil // both is how Windows says "too many"
		if err != nil && !errors.Is(err, windows.ERROR_NOTIFY_ENUM_DIR) {
			return err // the drive is gone
		}
		full := w.bufs[w.now]
		w.now = 1 - w.now
		if err := w.ask(); err != nil {
			return err
		}
		fn(parse(full, n), lost)
	}
}

// parse reads the n bytes of a report.
func parse(buf []uint32, n uint32) []Change {
	var out []Change
	for at := uint32(0); at+12 <= n; {
		i := (*windows.FileNotifyInformation)(unsafe.Pointer(&buf[at/4]))
		if at+12+i.FileNameLength > n {
			break
		}
		name := windows.UTF16ToString(unsafe.Slice(&i.FileName, i.FileNameLength/2))
		out = append(out, Change{Path: name, Came: i.Action == windows.FILE_ACTION_ADDED || i.Action == windows.FILE_ACTION_RENAMED_NEW_NAME})
		if i.NextEntryOffset == 0 {
			break
		}
		at += i.NextEntryOffset
	}
	return out
}
