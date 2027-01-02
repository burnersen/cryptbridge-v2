// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/cache"
	"github.com/rclone/rclone/fs/config"

	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/rcloneconf"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// Own apps, as in the old CryptBridge: for pCloud, Google Drive and
// Dropbox the user can (Google: must) sign in through an app of their own
// instead of rclone's shared one, which the services block or limit from
// time to time. The app is kept in the keyring with the connection; it
// takes effect with the next sign-in. A new sign-in is made under a spare
// name and takes the place of the old one only once it works, so the
// vaults stay exactly as they are.

// RemoteInfo is what the page may know about a cloud connection: never a
// token, password or client secret. The client ID is no secret.
type RemoteInfo struct {
	Name        string             `json:"name"`
	Type        string             `json:"type"`
	Title       string             `json:"title"`
	App         rcloneconf.AppRule `json:"app"`
	RedirectURL string             `json:"redirectUrl,omitempty"`
	OAuth       bool               `json:"oauth"`
	OwnApp      bool               `json:"ownApp"`   // an own app is saved
	ClientID    string             `json:"clientId"` // of the saved app
	// SignedInWithOwnApp: the current sign-in went through the saved app.
	SignedInWithOwnApp bool `json:"signedInWithOwnApp"`
	// Password: the service signs in with e-mail address, password and
	// two-factor code (MEGA); User is the address it was signed in with.
	Password bool   `json:"password"`
	User     string `json:"user,omitempty"`
	// Label is the user's own name of the connection; "" shows Name.
	Label string `json:"label"`
}

// remoteInfos describes the connections of conf with the apps of d.
func remoteInfos(conf *rcloneconf.Store, d keyring.Data) []RemoteInfo {
	snap := conf.Snapshot()
	out := []RemoteInfo{}
	for _, r := range conf.List() {
		svc := rcloneconf.ServiceOf(r.Type)
		app := d.Apps[r.Name]
		out = append(out, RemoteInfo{
			Name: r.Name, Type: r.Type, Title: svc.Title, App: svc.App, RedirectURL: svc.RedirectURL,
			OAuth: rcloneconf.HasOAuth(r.Type), OwnApp: app.IsSet(), ClientID: app.ClientID,
			SignedInWithOwnApp: app.IsSet() && snap[r.Name]["client_id"] == app.ClientID,
			Label:              d.Labels[r.Name],
		})
		if r.Type == "mega" {
			out[len(out)-1].Password = true
			out[len(out)-1].User = rcloneconf.MegaUser(snap[r.Name])
		}
	}
	return out
}

// checkApp checks the codes of an own app for a service and explains a
// refusal.
func checkApp(svc rcloneconf.Service, clientID, clientSecret string) (rcloneconf.App, error) {
	app, err := rcloneconf.NewApp(svc, clientID, clientSecret)
	switch {
	case err == nil:
		return app, nil
	case errors.Is(err, rcloneconf.ErrAppNeeded):
		return app, userr.New(http.StatusBadRequest, "{service} needs your own app.", "Enter its client ID and client secret. The guide shows how to get them.").With("service", svc.Title)
	case errors.Is(err, rcloneconf.ErrAppNotOffered):
		return app, userr.New(http.StatusBadRequest, "{service} works with rclone's app only.", "Leave the client ID and the client secret empty.").With("service", svc.Title)
	case errors.Is(err, rcloneconf.ErrAppHalf):
		return app, userr.New(http.StatusBadRequest, "Enter both the client ID and the client secret of your app.", "")
	case errors.Is(err, rcloneconf.ErrAppClientID) && svc.Type == "drive":
		return app, userr.New(http.StatusBadRequest, "The client ID does not look right.", "Copy it again from your app. It ends with .apps.googleusercontent.com.")
	case errors.Is(err, rcloneconf.ErrAppClientID):
		return app, userr.New(http.StatusBadRequest, "The client ID does not look right.", "Copy it again from your app.")
	default:
		return app, userr.New(http.StatusBadRequest, "The client secret does not look right.", "Copy it again from your app.")
	}
}

// SetRemoteApp saves the own app of a connection; two empty codes mean
// rclone's shared app again where the service allows it. It takes effect
// with the next sign-in: the current one keeps working until then.
func (a *App) SetRemoteApp(name, clientID, clientSecret string) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	conf := a.confNow()
	section, ok := conf.Snapshot()[name]
	if !ok || section["type"] == "crypt" {
		return errNoRemote()
	}
	app, err := checkApp(rcloneconf.ServiceOf(section["type"]), clientID, clientSecret)
	if err != nil {
		return err
	}
	err = k.Update(func(d *keyring.Data) error {
		if d.Apps == nil {
			d.Apps = map[string]rcloneconf.App{}
		}
		if app.IsSet() {
			d.Apps[name] = app
		} else {
			delete(d.Apps, name)
		}
		return nil
	})
	if err != nil {
		return userr.Wrap(err, http.StatusInternalServerError, "The keyring could not be saved.", "The log has the details.")
	}
	a.log.Info("own app of a connection", "name", name, "set", app.IsSet())
	return nil
}

// VaultsOn returns the ids of the vaults that live in a connection.
func (a *App) VaultsOn(name string) []string {
	k, err := a.keyringOrErr()
	if err != nil {
		return nil
	}
	var ids []string
	for _, v := range k.Data().Vaults {
		if v.Location.Remote == name {
			ids = append(ids, v.ID)
		}
	}
	return ids
}

// SignInAgain signs in to a connection anew, through its saved own app or
// rclone's shared one. The vaults in it stay as they are; the opened ones
// are closed once the new sign-in works and open again on their next use.
// A question of rclone (a OneDrive drive that is gone) comes back as Asked.
func (a *App) SignInAgain(ctx context.Context, name string) (*Asked, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return nil, err
	}
	conf := a.confNow()
	section, ok := conf.Snapshot()[name]
	if !ok || section["type"] == "crypt" {
		return nil, errNoRemote()
	}
	typ := section["type"]
	if !rcloneconf.HasOAuth(typ) {
		return nil, userr.New(http.StatusBadRequest, "This connection does not sign in in the browser.", "Remove it and add it again with the new values.")
	}
	svc := rcloneconf.ServiceOf(typ)
	app := k.Data().Apps[name]
	if svc.App == rcloneconf.AppRequired && !app.IsSet() {
		return nil, userr.New(http.StatusBadRequest, "{service} needs your own app.", "Enter its client ID and client secret. The guide shows how to get them.").With("service", svc.Title)
	}
	params := map[string]string{}
	for key, v := range section {
		switch key {
		case "type", "token":
			continue
		case "client_id", "client_secret":
			if svc.App != rcloneconf.AppGeneric {
				continue // the saved app decides, or rclone's shared one
			}
		}
		params[key] = v
	}
	if app.IsSet() {
		params["client_id"], params["client_secret"] = app.ClientID, app.ClientSecret
	}

	spare := freeName(conf, name+"-signin")
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	err = rcloneconf.Recreate(ctx, spare, typ, params)
	fail := func(err error) error {
		a.log.Warn("sign in again", "name", name, "type", typ, "err", err)
		return userr.Wrap(err, http.StatusBadGateway, "The sign-in did not work.", "Finish it in the browser within 5 minutes. With an own app, check that its redirect address is allowed. The log has the details.")
	}
	finish := func(ctx context.Context) error {
		if err := a.takeOver(ctx, spare, name); err != nil {
			return err
		}
		a.log.Info("signed in again", "name", name, "type", typ, "ownApp", app.IsSet())
		return nil
	}
	return a.afterRclone(ctx, spare, err, finish, fail)
}

// takeOver tests the new sign-in under the spare name and moves it in
// place of the connection's old one.
func (a *App) takeOver(ctx context.Context, spare, name string) error {
	conf := a.confNow()
	f, err := fs.NewFs(ctx, spare+":")
	if err == nil {
		_, err = f.List(ctx, "")
	}
	if err != nil {
		config.DeleteRemote(spare)
		cache.ClearConfig(spare)
		a.log.Warn("sign in again: test", "name", name, "err", err)
		return userr.Wrap(err, http.StatusBadGateway, "The sign-in worked, but the cloud does not answer.", "The old sign-in is kept. Try again later. The log has the details.")
	}
	// The opened vaults still hold the old sign-in, and rclone would save
	// its refreshed tokens over the new one: close them first.
	drives := map[string]string{}
	for _, id := range a.VaultsOn(name) {
		drives[id] = a.closeDrive(id)
	}
	conf.MoveSection(spare, name)
	cache.ClearConfig(spare)
	cache.ClearConfig(name)
	saveErr := conf.Save()
	for id, point := range drives {
		a.reconnect(id, point)
	}
	if saveErr != nil {
		return userr.Wrap(saveErr, http.StatusInternalServerError, "The keyring could not be saved.", "The log has the details.")
	}
	return nil
}

func (a *App) confNow() *rcloneconf.Store {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.conf
}

func errNoRemote() error {
	return userr.New(http.StatusNotFound, "This cloud connection does not exist.", "Reload the page.")
}
