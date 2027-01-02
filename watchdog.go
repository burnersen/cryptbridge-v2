// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

// The watchdog of a service (0.29, from the server of the user: the page
// did not answer from outside while the drives still worked, and only a
// restart over remote desktop helped). Every half minute the program asks
// its own page and its access for other devices for an answer, as Caddy
// would. When three asks in a row get none, it writes what every part of
// the program waits for into hang-report.txt in the data folder, says so
// in the log, and ends; systemd starts it again (Restart=always), and the
// service opens the vaults by itself. Only a service: on a desktop a
// restart would ask for the master password again.

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/burnersen/CryptCentral/internal/report"
)

const (
	watchEvery  = 30 * time.Second
	watchWait   = 20 * time.Second // one ask
	watchMisses = 3
)

// watch runs until ctx ends; addrs gives the addresses to ask now (the
// access for other devices opens and closes while the program runs).
func watch(ctx context.Context, addrs func() []string, dataDir, logFile string, started time.Time, logger *slog.Logger, restart func()) {
	client := &http.Client{Timeout: watchWait, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	misses := 0
	t := time.NewTicker(watchEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		bad := ""
		for _, a := range addrs() {
			if !answers(ctx, client, a) {
				bad = a
				break
			}
		}
		if ctx.Err() != nil {
			return
		}
		if bad == "" {
			if misses > 0 {
				logger.Info("watchdog: the page answers again", "after", misses)
			}
			misses = 0
			continue
		}
		misses++
		logger.Warn("watchdog: the page does not answer", "address", bad, "times", misses)
		if misses < watchMisses {
			continue
		}
		file := filepath.Join(dataDir, "hang-report.txt")
		if f, err := os.OpenFile(file, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600); err == nil {
			_ = report.Write(f, report.Info{Version: version, Service: true, Started: started, LogFile: logFile, Dump: true}, time.Now()) // ignore: best effort
			_ = f.Close()                                                                                                                 // ignore: same
		}
		logger.Error("watchdog: the page has not answered for a while: the program starts again", "report", "hang-report.txt")
		restart()
		return
	}
}

// answers reports whether an HTTP server answers at addr (any answer: the
// page of a locked program or a refusal is still an answer).
func answers(ctx context.Context, client *http.Client, addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return true // not an address to ask
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+"/", nil)
	if err != nil {
		return true
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close() // ignore: only the answer counts
	return true
}
