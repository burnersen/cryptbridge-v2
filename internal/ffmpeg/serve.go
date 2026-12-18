// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package ffmpeg

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"time"
)

// Opener opens the film afresh: FFmpeg may ask for several parts of it at
// once (an MP4 keeps its index at the end), each gets its own handle.
type Opener func() (io.ReadSeekCloser, error)

// serve makes one film readable for FFmpeg at an address of its own, on
// 127.0.0.1 and a free port, with a random token in the path, until stop
// is called. It is not the page's server: no key cookie, no session, and
// nothing else to reach.
func serve(open Opener, modTime time.Time) (addr string, stop func(), err error) {
	b := make([]byte, 24)
	_, _ = rand.Read(b) // never fails (Go 1.24 and newer)
	token := hex.EncodeToString(b)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /"+token+"/film", func(w http.ResponseWriter, r *http.Request) {
		f, err := open()
		if err != nil {
			http.Error(w, "not readable", http.StatusNotFound)
			return
		}
		defer f.Close() // read only
		http.ServeContent(w, r, "", modTime, f)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			_ = ln.Close() // ignore: FFmpeg then reports that it cannot read
		}
	}()
	return "http://" + ln.Addr().String() + "/" + token + "/film", func() { _ = srv.Close() }, nil // ignore: closing the listener only
}

// Serve is serve for the rest of the program: the size probe of a
// conversion (internal/server/shrink.go) lets ffprobe read the headers of
// a film of a vault through it.
func Serve(open Opener, modTime time.Time) (addr string, stop func(), err error) {
	return serve(open, modTime)
}
