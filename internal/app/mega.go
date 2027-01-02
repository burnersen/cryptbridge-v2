// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/burnersen/CryptCentral/internal/rcloneconf"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// megaSession signs in to MEGA with what the page sent (user, pass, 2fa:
// rclone's names) and returns the settings of a remote with the session.
func megaSession(ctx context.Context, params map[string]string) (map[string]string, error) {
	creds, err := rcloneconf.NewCredentials(params["user"], params["pass"], params["2fa"])
	if err != nil {
		return nil, megaErr(err)
	}
	session, err := rcloneconf.MegaSession(ctx, creds)
	if err != nil {
		return nil, megaErr(err)
	}
	return session, nil
}

// megaErr puts a failed MEGA sign-in into words.
func megaErr(err error) error {
	switch {
	case errors.Is(err, rcloneconf.ErrMegaMissing):
		return userr.New(http.StatusBadRequest, "Enter the e-mail address and the password of your MEGA account.", "")
	case errors.Is(err, rcloneconf.ErrMegaUser):
		return userr.New(http.StatusBadRequest, "The e-mail address does not look right.", "")
	case errors.Is(err, rcloneconf.ErrMegaCodeForm):
		return userr.New(http.StatusBadRequest, "The two-factor code has six digits.", "Leave it empty if your account has no two-factor authentication.")
	case errors.Is(err, rcloneconf.ErrMegaWrong):
		return userr.Wrap(err, http.StatusUnauthorized, "MEGA does not know this e-mail address with this password.", "Check both and try again.")
	case errors.Is(err, rcloneconf.ErrMegaNeedsCode):
		return userr.Wrap(err, http.StatusUnauthorized, "Your MEGA account has two-factor authentication.", "Enter the six-digit code your authenticator app shows right now.")
	case errors.Is(err, rcloneconf.ErrMegaCode):
		return userr.Wrap(err, http.StatusUnauthorized, "MEGA did not accept the two-factor code.", "Enter the code your authenticator app shows right now.")
	case errors.Is(err, rcloneconf.ErrMegaBlocked):
		return userr.Wrap(err, http.StatusForbidden, "MEGA has blocked the account.", "Sign in at mega.nz in the browser to see why.")
	case errors.Is(err, rcloneconf.ErrMegaWait):
		return userr.Wrap(err, http.StatusTooManyRequests, "MEGA asks to wait after many sign-ins.", "Try again in a few minutes.")
	case errors.Is(err, context.DeadlineExceeded):
		return userr.Wrap(err, http.StatusGatewayTimeout, "MEGA did not answer in time.", "Try again later.")
	}
	return userr.Wrap(err, http.StatusBadGateway, "The sign-in to MEGA did not work.", "The log has the details.")
}

// SignInMega signs in to a MEGA connection anew with password and code,
// after MEGA ended its session (a changed password, a sign-out of all
// devices). As with every new sign-in, it is made under a spare name and
// moved in place once it works; only the session is kept.
func (a *App) SignInMega(ctx context.Context, name string, params map[string]string) error {
	if _, err := a.keyringOrErr(); err != nil {
		return err
	}
	conf := a.confNow()
	section, ok := conf.Snapshot()[name]
	if !ok || section["type"] != "mega" {
		return errNoRemote()
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	session, err := megaSession(ctx, params)
	if err != nil {
		return err
	}
	spare := freeName(conf, name+"-signin")
	if err := rcloneconf.Recreate(ctx, spare, "mega", session); err != nil {
		a.log.Warn("sign in to MEGA again", "name", name, "err", err)
		return userr.Wrap(err, http.StatusBadGateway, "The sign-in did not work.", "The log has the details.")
	}
	if err := a.takeOver(ctx, spare, name); err != nil {
		return err
	}
	a.log.Info("signed in again", "name", name, "type", "mega")
	return nil
}
