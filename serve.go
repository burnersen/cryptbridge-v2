// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/lib/atexit"

	// The kinds of storage a vault can be in. local is a folder on this
	// computer (also of a cloud app); the others are clouds rclone talks to
	// directly. Each import makes the program bigger, so only common ones.
	_ "github.com/rclone/rclone/backend/b2"
	_ "github.com/rclone/rclone/backend/box"
	_ "github.com/rclone/rclone/backend/crypt"
	_ "github.com/rclone/rclone/backend/drive"
	_ "github.com/rclone/rclone/backend/dropbox"
	_ "github.com/rclone/rclone/backend/ftp"
	_ "github.com/rclone/rclone/backend/koofr"
	_ "github.com/rclone/rclone/backend/local"
	_ "github.com/rclone/rclone/backend/mega"
	_ "github.com/rclone/rclone/backend/onedrive"
	_ "github.com/rclone/rclone/backend/pcloud"
	_ "github.com/rclone/rclone/backend/s3"
	_ "github.com/rclone/rclone/backend/sftp"
	_ "github.com/rclone/rclone/backend/smb"
	_ "github.com/rclone/rclone/backend/webdav"

	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/control"
	"github.com/burnersen/CryptCentral/internal/openwith"
	"github.com/burnersen/CryptCentral/internal/server"
)

// endLimit is how long ending may take, below the 90 seconds systemd
// gives the service (linux/setup.sh, TimeoutStopSec).
const endLimit = 75 * time.Second

// errAlreadyRunning: another copy serves the page; it was opened instead.
var errAlreadyRunning = errors.New("already running")

// serve runs the local web page until ctx ends or the page says quit.
func serve(ctx context.Context, cfg config, paths appPaths, out *output, logger *slog.Logger, opts options, started func(running)) error {
	ctx, quit := context.WithCancel(ctx)
	defer quit()

	// rclone writes its own lines (retries, cache, errors of a cloud) into
	// the log file, notices and worse only, unless -debug.
	min := slog.Level(fs.SlogLevelNotice)
	if opts.debug {
		min = slog.LevelDebug
	}
	fs.SetLogger(minLevel{min: min, h: logger.With("from", "rclone").Handler()})

	// rclone's lib/atexit catches Ctrl+C and SIGTERM itself as soon as
	// anything registers a clean-up (the first copy does) and then ends the
	// program with os.Exit, past a.Close: drives would stay behind as dead
	// FUSE folders, uploads would be cut. The program ends through ctx
	// instead, and runs rclone's clean-ups itself, after a.Close.
	atexit.IgnoreSignals()
	defer atexit.Run()

	a := app.New(ctx, app.Options{DataDir: paths.DataDir, CacheMax: int64(cfg.CacheMaxGB) << 30, MountDir: paths.MountDir, IndexDisks: true}, logger)
	defer a.Close()
	service := unlockUnattended(a, logger, out)
	// The access from other devices (remote.go of the server) opens and
	// closes while the program runs: from the settings file or the switch
	// on the page.
	remote := &remoteListener{ctx: ctx, log: logger}
	defer remote.close()
	opt := server.Options{Port: cfg.Port, DataDir: paths.DataDir, Version: version, Quit: quit,
		RemoteAddress: cfg.RemoteAddress, SetRemote: remote.set, Service: service, LogFile: paths.LogFile}
	if !service {
		// The path is asked for now: once the update has renamed the running
		// file, Linux names the renamed one (NAME.bak) as the program's own.
		exe := ownFile(logger)
		opt.Exe, opt.Restart = exe, func() error { return restartSelf(exe) }
	}
	if autostartCtl != nil && !service {
		opt.Autostart = autostartCtl
	}
	if openWith.Exe != "" && openwith.Supported && !service {
		opt.OpenWith = openWith
	}
	srv, err := server.New(opt, a, logger)
	if err != nil {
		return userError(err, "The page cannot be prepared", "Check that the program may write to "+paths.DataDir+".")
	}

	ln, err := net.Listen("tcp", server.ListenAddr(cfg.Port))
	if err != nil {
		if ours(cfg.Port, filepath.Join(paths.DataDir, "page.key"), "cc_") {
			out.Info("The program runs already. Its page opens in the browser.")
			if cfg.OpenBrowser {
				openBrowser(pageAt(srv.Address(), opts.open), srv.Browser(), logger)
			} else {
				out.Info("Address: " + srv.Address())
			}
			return errAlreadyRunning
		}
		return userError(err, fmt.Sprintf("Port %d is used by another program", cfg.Port),
			"Choose another port in "+paths.ConfigFile+" (setting port).")
	}
	hs := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	served := make(chan error, 1)
	go func() { served <- hs.Serve(ln) }()

	// The door for the menu in the terminal and the tray of a server's
	// desktop (other processes of the same user).
	if control.Supported() {
		if stop, err := serveControl(ctx, control.SocketPath(paths.DataDir), srv.ControlHandler()); err != nil {
			logger.Warn("no control socket: the menu in the terminal cannot reach the program", "err", err)
		} else {
			defer stop()
		}
	}

	remote.handler = srv.RemoteHandler(server.RemoteOptions{Hosts: cfg.RemoteHosts, TrustProxy: cfg.TrustProxy, Owner: cfg.OwnerRemote})
	if addr, err := srv.StartRemote(); err != nil {
		if cfg.RemoteAddress != "" {
			_ = hs.Close() // ignore: the program ends anyway
			return userError(err, "The address for other devices ("+cfg.RemoteAddress+") cannot be used",
				"Another program may use its port. Choose another one in "+paths.ConfigFile+" (setting remoteAddress).")
		}
		logger.Warn("access from other devices could not start", "address", addr, "err", err)
		out.Warn("Other devices cannot get in: the port of " + addr + " is used by another program. Choose another one in Menu > Accounts for other devices.")
	} else if addr != "" {
		logger.Info("access from other devices ready", "address", addr, "hosts", len(cfg.RemoteHosts), "proxy", cfg.TrustProxy)
		out.Info("Other devices sign in with an account at port " + addr[strings.LastIndex(addr, ":")+1:] + " (Menu > Accounts for other devices); video players use WebDAV at /dav/")
	}

	logger.Info("page ready", "port", cfg.Port)
	if service {
		// The journal of a service is read by others too: no key in it.
		out.OK("CryptCentral runs as a service. The page on this computer: http://" + server.ListenAddr(cfg.Port) + "/ (asks for the master password)")
	} else {
		out.OK("CryptCentral runs. The page: " + srv.Address())
		out.Info("Any browser on this computer opens http://" + server.ListenAddr(cfg.Port) + "/ (a new one asks for the master password once)")
		out.Info("Keep this window open while you use the page. Closing it, or Ctrl+C, ends the program.")
	}
	if cfg.OpenBrowser {
		openBrowser(pageAt(srv.Address(), opts.open), srv.Browser(), logger)
	}
	if service {
		go watch(ctx, func() []string {
			list := []string{server.ListenAddr(cfg.Port)}
			if a := remote.address(); a != "" {
				list = append(list, a)
			}
			return list
		}, paths.DataDir, paths.LogFile, time.Now(), logger, quit)
	}
	if started != nil {
		started(running{Page: srv.Address, Browser: srv.Browser, Lock: srv.LockAll, Quit: srv.RequestQuit, Status: srv.Status})
	}

	select {
	case <-ctx.Done():
	case err := <-served:
		if !errors.Is(err, http.ErrServerClosed) {
			return userError(err, "The page stopped", "Start the program again.")
		}
	}
	out.Info("Ending: open vaults are closed.")
	// Ending has waits of its own (jobs, writes, a cloud); when one of them
	// never comes back, the program still ends, and a restart of the
	// service does not hang until systemd kills it.
	go func() {
		time.Sleep(endLimit)
		logger.Error("ending took too long: stopped hard", "after", endLimit.String())
		lastResort()
	}()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hs.Shutdown(shutdown); err != nil {
		// A film that still plays keeps its connection, and with it its
		// file in the vault open: cut it, or the vault cannot close.
		logger.Warn("shutdown", "err", err)
		_ = hs.Close() // ignore: the program ends
	}
	srv.Close()
	return nil
}

// serveControl serves h on the Unix socket of the control door; stop ends
// it and removes the socket.
func serveControl(ctx context.Context, socket string, h http.Handler) (stop func(), err error) {
	ln, err := control.Listen(socket)
	if err != nil {
		return nil, err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() { _ = srv.Serve(ln) }() // ignore: ends with stop
	return func() {
		_ = srv.Close()       // ignore: the program ends
		_ = os.Remove(socket) // ignore: the next start removes a left socket
	}, nil
}

// ours reports whether the program on port is another copy of this one:
// it answers /api/state with the key of this data folder. cookie is the
// front of the name of its cookies.
func ours(port int, keyFile, cookie string) bool {
	key, err := os.ReadFile(keyFile)
	if err != nil {
		return false
	}
	req, err := http.NewRequest(http.MethodGet, "http://"+server.ListenAddr(port)+"/api/state", nil)
	if err != nil {
		return false
	}
	req.AddCookie(&http.Cookie{Name: fmt.Sprintf("%s%d", cookie, port), Value: strings.TrimSpace(string(key))})
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close() // read only
	return resp.StatusCode == http.StatusOK && strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json")
}

// minLevel lets only lines of at least min through to h.
type minLevel struct {
	min slog.Level
	h   slog.Handler
}

func (m minLevel) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= m.min && m.h.Enabled(ctx, l)
}
func (m minLevel) Handle(ctx context.Context, r slog.Record) error { return m.h.Handle(ctx, r) }
func (m minLevel) WithAttrs(a []slog.Attr) slog.Handler {
	return minLevel{min: m.min, h: m.h.WithAttrs(a)}
}
func (m minLevel) WithGroup(n string) slog.Handler { return minLevel{min: m.min, h: m.h.WithGroup(n)} }

// remoteListener is the access from other devices: it listens while it is
// switched on, at the address it was given.
type remoteListener struct {
	ctx     context.Context
	log     *slog.Logger
	handler http.Handler

	mu   sync.Mutex
	srv  *http.Server
	addr string
}

// set listens at addr, or nowhere with "". A new address closes the old
// one first.
func (l *remoteListener) set(addr string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if addr == l.addr {
		return nil
	}
	l.stop()
	if addr == "" {
		return nil
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           l.handler,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return l.ctx },
	}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			l.log.Warn("access from other devices stopped", "err", err)
		}
	}()
	l.srv, l.addr = srv, addr
	return nil
}

// stop closes the listener; l.mu is held.
func (l *remoteListener) stop() {
	if l.srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := l.srv.Shutdown(ctx); err != nil {
		// A film that still plays keeps its connection: cut it, the
		// access is meant to be closed.
		l.log.Warn("shutdown of the access from other devices", "err", err)
		_ = l.srv.Close() // ignore: closing anyway
	}
	l.srv, l.addr = nil, ""
}

// address is where it listens now ("" when closed).
func (l *remoteListener) address() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.addr
}

func (l *remoteListener) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stop()
}
