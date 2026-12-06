// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

// vault-player-go opens rclone crypt vaults wherever they are (a folder on
// this computer, a folder of a cloud app such as pCloud Drive or MEGA, a
// network drive, or a cloud through rclone) and shows them in the browser:
// play films and music, look at pictures, search, continue watching. The
// keys of all vaults are kept in one keyring behind a master password.
//
// Where things are:
//
//	main.go              start, flags, exit codes; the only place that calls os.Exit
//	serve.go             starts the local web page, a second start opens the running one
//	browser_*.go         opens the browser
//	errors.go            UserError: what the user sees, what only goes to the log
//	output.go            console output: [OK] [INFO] [WARN] [ERROR]
//	logging.go           log file with rotation; rclone's lines go there too
//	paths.go             where settings, log and data live
//	config.go            settings file (INI): defaults, checks, missing keys
//	files.go             atomic writes, backups
//	console_*.go         Windows console: colours, window stays open on an error
//	internal/vault       rclone crypt vaults: open, check keys, create safely, find
//	internal/keyring     master password, keys of the vaults, cloud connections
//	internal/rcloneconf  rclone's configuration kept in the keyring, import, new connections
//	internal/tuning      read and cache values per kind of use (CryptBridge's profiles)
//	internal/drive       an opened vault: rclone's VFS, listing, search, seeking reads
//	internal/library     positions for "continue watching", encrypted
//	internal/app         holds it all together
//	internal/server      the local web page: guard, sessions, JSON actions, streams
//	internal/web         the page itself (HTML, CSS, JS, icons), built into the program
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// version is set by the release build with
//
//	go build -ldflags "-X main.version=1.2.3"
//
// Local builds say "dev". Never edit it by hand: the tag is the only source.
var version = "dev"

const (
	appName = "vault-player-go" // shown to users, file names on Windows
	appID   = "vault-player-go" // lower case: Linux paths, log file name
)

// Exit codes. They are part of the interface: scripts rely on them, the help
// text and the README list them. Program specific codes start at 10.
const (
	exitOK        = 0  // ended normally (from the page, Ctrl+C or the window closed)
	exitError     = 1  // something failed; the message says what to do
	exitUsage     = 2  // wrong call: unknown flag, extra argument
	exitCancelled = 3  // stopped by the user before the page was running
	exitRunning   = 10 // another copy runs already; its page was opened
)

func main() {
	code := run(os.Args[1:], os.Stdout, os.Stderr)
	// Started by double-click, the console window would close at once and
	// take an error message with it. The wait ends by itself after a minute.
	if code != exitOK && code != exitRunning && launchedByDoubleClick() {
		waitForEnter(os.Stdin, os.Stdout, time.Minute)
	}
	os.Exit(code)
}

type options struct {
	showVersion bool
	debug       bool
	noBrowser   bool
}

// run is main without os.Exit: deferred cleanup always runs, and tests can
// call it with their own arguments and writers.
func run(args []string, stdout, stderr io.Writer) (code int) {
	return runWith(context.Background(), args, stdout, stderr, nil)
}

// runWith also takes a context that ends the program and a function that
// is told the address of the page once it runs (tests).
func runWith(parent context.Context, args []string, stdout, stderr io.Writer, started func(url string)) (code int) {
	out := newOutput(stdout, stderr)
	logger := slog.New(slog.DiscardHandler)
	// First defer: a panic anywhere below ends here, with a message instead
	// of a stack trace and an exit code instead of a crash.
	defer catchCrash(out, &logger, &code)

	opts, err := parseFlags(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	if err != nil {
		return finish(out, logger, "", err)
	}
	if opts.showVersion {
		fmt.Fprintf(stdout, "%s %s\n", appName, version)
		return exitOK
	}

	paths, err := defaultPaths()
	if err != nil {
		return finish(out, logger, "", err)
	}
	level := slog.LevelInfo
	if opts.debug {
		level = slog.LevelDebug
	}
	l, closeLog, err := openLog(paths.LogFile, level)
	if err != nil {
		// Without a log the program still works; the user hears about it once.
		out.Warn("No log file (" + err.Error() + "). The program continues without one.")
	} else {
		logger = l
		defer closeLog()
	}
	logger.Info("start", "version", version, "args", args)

	loaded, err := loadConfig(paths.ConfigFile)
	if err != nil {
		return finish(out, logger, paths.LogFile, err)
	}
	reportConfig(out, logger, paths.ConfigFile, loaded)
	cfg := loaded.Config
	if opts.noBrowser {
		cfg.OpenBrowser = false
	}

	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()

	err = serve(ctx, cfg, paths, out, logger, opts.debug, started)
	if errors.Is(err, errAlreadyRunning) {
		return exitRunning
	}
	return finish(out, logger, paths.LogFile, err)
}

func parseFlags(args []string, stderr io.Writer) (options, error) {
	var opts options
	fs := flag.NewFlagSet(appName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&opts.showVersion, "version", false, "print the version and exit")
	fs.BoolVar(&opts.debug, "debug", false, "write more details to the log file, rclone's too")
	fs.BoolVar(&opts.noBrowser, "no-browser", false, "do not open the browser (the address is shown)")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "%s %s\n\nUsage:\n  %s [flags]\n\nStarts the page in the browser. Close the window or press Ctrl+C to end.\n\nFlags:\n", appName, version, appName)
		fs.PrintDefaults()
		fmt.Fprint(stderr, "\nExit codes:\n  0 ended normally\n  1 something failed (the message says what to do)\n  2 wrong call\n  3 stopped before the page was running\n  10 the program runs already; its page was opened\n")
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return opts, err
		}
		// The flag package has already printed the problem and the usage.
		return opts, usageError("")
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return opts, usageError("unexpected argument: " + fs.Arg(0))
	}
	return opts, nil
}

func reportConfig(out *output, logger *slog.Logger, path string, l configLoad) {
	if l.Created {
		out.Info("Settings file created with default values: " + path)
		logger.Info("config created", "path", path)
	}
	for _, key := range l.Added {
		out.Info("New setting added to " + path + ": " + key + " (a copy of the old file is next to it, ending in .bak)")
		logger.Info("config key added", "key", key)
	}
	for _, w := range l.Warnings {
		out.Warn(w)
		logger.Warn("config", "problem", w)
	}
}
