// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

// vault-player-go prints size and SHA-256 of files. Replace this sentence with one
// that says what the tool does; the structure stays.
//
// Where things are (template go-cli of dev-starterkit):
//
//	main.go      start, flags, exit codes; the only place that calls os.Exit
//	work.go      what the tool actually does
//	errors.go    UserError: what the user sees, what only goes to the log
//	output.go    console output: [OK] [INFO] [WARN] [ERROR]
//	logging.go   log file with rotation
//	paths.go     where settings and log live
//	config.go    settings file (INI): defaults, checks, missing keys
//	download.go  downloads pinned by size and SHA-256
//	files.go     atomic writes, backups
//	console_*.go Windows console: colours, window stays open on double-click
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
	exitOK        = 0 // everything done
	exitError     = 1 // at least one thing failed; the message says what to do
	exitUsage     = 2 // wrong call: unknown flag, missing argument
	exitCancelled = 3 // stopped by the user (Ctrl+C); nothing half done was left
)

func main() {
	code := run(os.Args[1:], os.Stdout, os.Stderr)
	// Started by double-click, the console window would close at once and
	// take every message with it. The wait ends by itself after a minute,
	// so a scheduled task that starts the program the same way never hangs.
	if launchedByDoubleClick() {
		waitForEnter(os.Stdin, os.Stdout, time.Minute)
	}
	os.Exit(code)
}

type options struct {
	showVersion bool
	debug       bool
	files       []string
}

// run is main without os.Exit: deferred cleanup always runs, and tests can
// call it with their own arguments and writers.
func run(args []string, stdout, stderr io.Writer) (code int) {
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
		// Without a log the tool still works; the user hears about it once.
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err = work(ctx, loaded.Config, opts.files, out, logger)
	return finish(out, logger, paths.LogFile, err)
}

func parseFlags(args []string, stderr io.Writer) (options, error) {
	var opts options
	fs := flag.NewFlagSet(appName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&opts.showVersion, "version", false, "print the version and exit")
	fs.BoolVar(&opts.debug, "debug", false, "write more details to the log file")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "%s %s\n\nUsage:\n  %s [flags] FILE...\n\nFlags:\n", appName, version, appName)
		fs.PrintDefaults()
		fmt.Fprint(stderr, "\nExit codes:\n  0 everything done\n  1 something failed (the message says what to do)\n  2 wrong call\n  3 stopped by the user\n")
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return opts, err
		}
		// The flag package has already printed the problem and the usage.
		return opts, usageError("")
	}
	opts.files = fs.Args()
	if !opts.showVersion && len(opts.files) == 0 {
		fs.Usage()
		return opts, usageError("no file given")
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
