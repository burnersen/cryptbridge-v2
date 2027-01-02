// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"context"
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
	return "http://" + ln.Addr().String() + "/" + token + "/film", func() { stopServing(srv) }, nil
}

// stopGrace: how long stop waits for a request that still runs.
const stopGrace = 5 * time.Second

// stopServing closes the address and waits, at most stopGrace, until every
// request has ended and closed its handle of the film (0.35): a handle
// closed later counts in rclone's stats while the program may change
// them, and the next job may want the film whole.
func stopServing(srv *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), stopGrace)
	defer cancel()
	_ = srv.Shutdown(ctx) // ignore: after the grace the rest is closed below
	_ = srv.Close()       // ignore: closing the listener and what is left
}

// Serve is serve for the rest of the program: the size probe of a
// conversion (internal/server/shrink.go) lets ffprobe read the headers of
// a film of a vault through it.
func Serve(open Opener, modTime time.Time) (addr string, stop func(), err error) {
	return serve(open, modTime)
}
