// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package rcloneconf

import (
	"errors"
	"regexp"
	"strings"
)

// The services CryptBridge knows better than rclone's generic form, after
// the table of the old CryptBridge (windows/internal/cloud/service.go):
// whether the user brings an own app, the redirect address that app must
// allow, the follow-up questions rclone asks and fixed settings. Every
// other backend goes through the generic form; client_id and client_secret
// are ordinary options there.

// AppRule tells whether the user can or must bring an own app (client ID
// and client secret) for signing in.
type AppRule string

const (
	// AppNone: only rclone's own app is used. Personal Microsoft accounts
	// can no longer register apps (rclone forum, February 2026); MEGA has
	// no apps for others at all.
	AppNone AppRule = "none"
	// AppOptional: rclone's shared app works; an own one keeps the account
	// independent of its blocks and shared limits.
	AppOptional AppRule = "optional"
	// AppRequired: rclone's shared app is being retired. Google wants to
	// charge for rclone's shared Google Drive app during 2026 (rclone
	// forum, July 2026).
	AppRequired AppRule = "required"
	// AppGeneric: a backend outside the table; its client_id and
	// client_secret are shown as ordinary options.
	AppGeneric AppRule = "generic"
)

// Service is what the program knows about one cloud service.
type Service struct {
	Type  string
	Title string
	App   AppRule
	// RedirectURL is the address an own app must allow, as rclone uses it
	// for the service (lib/oauthutil, rclone 1.75.2).
	RedirectURL string
	// clientIDSuffix is how every client ID of the service ends; it catches
	// a project name or secret pasted into the wrong field.
	clientIDSuffix string
	// answers decide rclone's follow-up questions, by question name.
	answers map[string]answer
	// fixed are rclone settings the program always sets for the service.
	fixed map[string]string
	// asks are the questions the user answers on the page.
	asks map[string]bool
	// keeps names the setting that holds the answer to a question, so that
	// a new sign-in keeps it.
	keeps map[string]string
}

// answer returns the reply to a question of rclone, from its examples;
// ok is false when the program cannot decide.
type answer func(examples []string) (string, bool)

func always(v string) answer { return func([]string) (string, bool) { return v, true } }

// onlyChoice takes the single example; with several, the user would have
// to choose, which the form cannot ask.
func onlyChoice(examples []string) (string, bool) {
	if len(examples) == 1 {
		return examples[0], true
	}
	return "", false
}

var services = []Service{
	{Type: "pcloud", Title: "pCloud", App: AppOptional, RedirectURL: "http://localhost:53682/"},
	{
		Type: "drive", Title: "Google Drive", App: AppRequired, RedirectURL: "http://127.0.0.1:53682/",
		clientIDSuffix: ".apps.googleusercontent.com",
		answers: map[string]answer{
			"config_change_team_drive": always("false"), // the user's own drive, not a shared one
		},
	},
	{
		Type: "onedrive", Title: "OneDrive", App: AppNone,
		answers: map[string]answer{
			"config_type":     always("onedrive"), // the account's own OneDrive (personal or business)
			"config_driveid":  onlyChoice,
			"config_drive_ok": always("true"),
		},
		// With several drives (business accounts, SharePoint) the user
		// chooses, as in the old CryptBridge; a new sign-in keeps it.
		asks:  map[string]bool{"config_driveid": true},
		keeps: map[string]string{"config_driveid": "drive_id"},
	},
	{
		Type: "dropbox", Title: "Dropbox", App: AppOptional, RedirectURL: "http://localhost:53682/",
		fixed: map[string]string{
			// rclone's Dropbox backend collects uploads in a "batcher" that
			// ends when rclone drops a vault built on the same folder from
			// its cache; every later upload then fails with "batcher is
			// shutting down" (old CryptBridge, 2026-10-12, rclone 1.75.1).
			// Without batching small files go up one by one.
			"batch_mode": "off",
		},
	},
	{Type: "mega", Title: "MEGA", App: AppNone},
}

// ServiceOf returns the service of an rclone backend; a backend outside
// the table gets AppGeneric and its own name as the title.
func ServiceOf(typ string) Service {
	for _, s := range services {
		if s.Type == typ {
			return s
		}
	}
	return Service{Type: typ, Title: typ, App: AppGeneric}
}

// Fixed returns the settings the program always sets for the service.
func (s Service) Fixed() map[string]string {
	out := make(map[string]string, len(s.fixed))
	for k, v := range s.fixed {
		out[k] = v
	}
	return out
}

// oauthAnswers decide the questions of rclone's browser sign-in
// (lib/oauthutil) for every service: the browser is on this computer, and
// a new sign-in replaces an old token.
var oauthAnswers = map[string]answer{
	"config_is_local":      always("true"),
	"config_refresh_token": always("true"),
}

// Answer decides a follow-up question of rclone, if the table knows it.
func (s Service) Answer(question string, examples []string) (string, bool) {
	a, ok := s.answers[question]
	if !ok {
		a, ok = oauthAnswers[question]
	}
	if !ok {
		return "", false
	}
	return a(examples)
}

// kept answers a question with the value the remote has already, when it
// is among the choices.
func (s Service) kept(question string, examples []string, given map[string]string) (string, bool) {
	key, ok := s.keeps[question]
	if !ok || given[key] == "" {
		return "", false
	}
	for _, e := range examples {
		if e == given[key] {
			return e, true
		}
	}
	return "", false
}

// App is the user's own app at a cloud service: the client ID and client
// secret rclone signs in with instead of its built-in ones.
type App struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"` // a secret: never sent to the page
}

// IsSet reports whether an own app is configured.
func (a App) IsSet() bool { return a.ClientID != "" }

// Why NewApp refused the codes; the caller turns them into words.
var (
	ErrAppNeeded     = errors.New("the service needs an own app")
	ErrAppNotOffered = errors.New("the service works with rclone's app only")
	ErrAppHalf       = errors.New("only one of client ID and client secret")
	ErrAppClientID   = errors.New("the client ID does not look right")
	ErrAppSecret     = errors.New("the client secret does not look right")
)

// appCodePattern: letters, digits, ".", "_" and "-" (Google: "123-abc.apps.
// googleusercontent.com" and "GOCSPX-…"; pCloud and Dropbox: letters and
// digits). Never a leading "-".
var appCodePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{3,127}$`)

// NewApp checks the codes of an own app for the service, ignoring spaces
// around pasted text. Two empty codes mean "use rclone's app" where that
// is allowed.
func NewApp(s Service, clientID, clientSecret string) (App, error) {
	app := App{ClientID: strings.TrimSpace(clientID), ClientSecret: strings.TrimSpace(clientSecret)}
	empty := app.ClientID == "" && app.ClientSecret == ""
	switch {
	case empty && s.App == AppRequired:
		return App{}, ErrAppNeeded
	case empty:
		return App{}, nil
	case s.App != AppOptional && s.App != AppRequired:
		return App{}, ErrAppNotOffered
	case app.ClientID == "" || app.ClientSecret == "":
		return App{}, ErrAppHalf
	case !appCodePattern.MatchString(app.ClientID) || !strings.HasSuffix(app.ClientID, s.clientIDSuffix):
		return App{}, ErrAppClientID
	case !appCodePattern.MatchString(app.ClientSecret):
		return App{}, ErrAppSecret
	}
	return app, nil
}
