// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type memFile struct{ *bytes.Reader }

func (memFile) Close() error { return nil }

// A ranged request notes where it stopped, so the read ahead starts there.
func TestTrackedFileNotesTheEnd(t *testing.T) {
	data := bytes.Repeat([]byte("x"), 10000)
	tf := &trackedFile{File: memFile{bytes.NewReader(data)}}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Range", "bytes=2000-4999")
	w := httptest.NewRecorder()
	http.ServeContent(w, r, "", time.Time{}, tf)
	if w.Code != http.StatusPartialContent || w.Body.Len() != 3000 || tf.pos != 5000 {
		t.Fatalf("code %d, %d bytes, pos %d", w.Code, w.Body.Len(), tf.pos)
	}
	_, _ = io.Copy(io.Discard, tf) // ignore: only the position counts
	if tf.pos != 10000 {
		t.Fatalf("pos %d", tf.pos)
	}
}
