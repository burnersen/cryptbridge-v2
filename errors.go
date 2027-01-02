// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"runtime/debug"
)

// UserError is an error the user can act on.
//
//	Msg  what happened, in plain words ("Cannot read photo.jpg")
//	Hint what the user can do about it ("Check that the file exists.")
//	Err  the technical cause: goes to the log and stays reachable for
//	     errors.Is and errors.As, but is never the headline on screen
type UserError struct {
	Msg  string
	Hint string
	Err  error
}

func (e *UserError) Error() string {
	if e.Err == nil {
		return e.Msg
	}
	return e.Msg + ": " + e.Err.Error()
}

func (e *UserError) Unwrap() error { return e.Err }

// userError wraps err with a message and a hint for the user.
func userError(err error, msg, hint string) error {
	return &UserError{Msg: msg, Hint: hint, Err: err}
}

// usageError marks a wrong call (exit code 2). The text may be empty when the
// flag package has already explained the problem.
type usageError string

func (e usageError) Error() string { return string(e) }

// fileError explains the usual file problems in words a user can act on.
// Everything else keeps its technical text, but still gets a hint.
func fileError(err error, action, path string) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return userError(err, fmt.Sprintf("Cannot %s %s: it does not exist", action, path),
			"Check the name and the folder. Paths with spaces need quotes.")
	case errors.Is(err, fs.ErrPermission):
		return userError(err, fmt.Sprintf("Cannot %s %s: no permission", action, path),
			"Check that you may access it, or that no other program has it open.")
	default:
		return userError(err, fmt.Sprintf("Cannot %s %s", action, path),
			"Try again. If it keeps failing, the log file has the details.")
	}
}

// finish turns the result of a run into the exit code and tells the user
// what happened. It is the one place where errors are shown: below it,
// errors are only returned (with context), never printed and returned.
func finish(out *output, logger *slog.Logger, logFile string, err error) int {
	if err == nil {
		logger.Info("done")
		return exitOK
	}

	var usage usageError
	if errors.As(err, &usage) {
		if usage != "" {
			out.Error(string(usage))
		}
		return exitUsage
	}

	if errors.Is(err, context.Canceled) {
		out.Info("Stopped. Files already finished are complete, nothing half done was left behind.")
		logger.Info("cancelled by user")
		return exitCancelled
	}

	var ue *UserError
	if errors.As(err, &ue) {
		out.Error(ue.Msg)
		if ue.Hint != "" {
			out.Hint(ue.Hint)
		}
		logger.Error(ue.Msg, causeAttr(ue.Err)...)
		return exitError
	}

	// Not explained yet: show it anyway (never stay silent), point to the log.
	out.Error("Something went wrong: " + err.Error())
	if logFile != "" {
		out.Hint("Details are in the log file: " + logFile)
	}
	logger.Error("unexpected error", "err", err)
	return exitError
}

// causeAttr is the technical cause as a log attribute, or nothing.
func causeAttr(err error) []any {
	if err == nil {
		return nil
	}
	return []any{"cause", err.Error()}
}

// catchCrash turns a panic into a message and exit code 1. It must be the
// first deferred call in run, so it runs last and sees every panic.
func catchCrash(out *output, logger **slog.Logger, code *int) {
	r := recover()
	if r == nil {
		return
	}
	(*logger).Error("crash", "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
	out.Error(fmt.Sprintf("%s stopped because of an internal error: %v", appName, r))
	out.Hint("Please report this at https://github.com/burnersen/" + appName + "/issues with the log file attached.")
	*code = exitError
}
