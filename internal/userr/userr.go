// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package userr is the error the user can act on, for every package below
// internal/. It is the counterpart of UserError in the main package: the
// page shows Msg in bold and Hint below it (13, G5), the technical cause
// only goes to the log.
//
// Msg and Hint are English source texts. The page translates them with its
// own table (internal/web/assets/i18n.js), so every Msg and Hint must be a
// literal string in a call of New or Wrap: TestEveryMessageIsTranslated
// finds them there. Values that change go into Args and are written into
// the text as {name} by the page.
package userr

import (
	"errors"
	"net/http"
)

// Error is an error with a message and a hint for the user.
type Error struct {
	Status int               // HTTP status the page gets
	Msg    string            // what happened, in plain words
	Hint   string            // what the user can do about it
	Args   map[string]string // values for {name} in Msg and Hint
	Err    error             // technical cause: log only
}

func (e *Error) Error() string {
	if e.Err == nil {
		return e.Msg
	}
	return e.Msg + ": " + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// With adds a value for {name} and returns the same error.
func (e *Error) With(name, value string) *Error {
	if e.Args == nil {
		e.Args = map[string]string{}
	}
	e.Args[name] = value
	return e
}

// New makes an error without a technical cause.
func New(status int, msg, hint string) *Error {
	return &Error{Status: status, Msg: msg, Hint: hint}
}

// Wrap makes an error that keeps err as its cause.
func Wrap(err error, status int, msg, hint string) *Error {
	return &Error{Status: status, Msg: msg, Hint: hint, Err: err}
}

// As finds an *Error in err.
func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// Status is the HTTP status for err: its own for an *Error, else 500.
func Status(err error) int {
	if e, ok := As(err); ok && e.Status != 0 {
		return e.Status
	}
	return http.StatusInternalServerError
}
