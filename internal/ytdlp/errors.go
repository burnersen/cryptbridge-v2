// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ytdlp

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/burnersen/CryptCentral/internal/userr"
)

// yt-dlp writes for developers ("ERROR: [youtube] abc: Sign in to confirm
// you're not a bot. Use --cookies ..."). The usual troubles in sentences
// for the user, after VideoCatcher's and CryptBridge's rules; the first
// match wins.

// errWay marks trouble on the way to a site: the connection, not the
// video. A little later it may be gone (OnTheWay).
var errWay = errors.New("the connection to the site failed")

// OnTheWay says whether a download failed for a reason that may be gone a
// moment later, so another try is worth it.
func OnTheWay(err error) bool { return errors.Is(err, errWay) }

// errLogin marks a site that wants a login, or another one (NeedsLogin).
var errLogin = errors.New("the site wants a login")

// NeedsLogin says whether a download failed because the site wants a login.
func NeedsLogin(err error) bool { return errors.Is(err, errLogin) }

func has(low string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}

var errorPrefix = regexp.MustCompile(`^\[[^\]]+\] (?:[^:\s]+: )?`)
var causedBy = regexp.MustCompile(`\s*\(caused by .*\)$`)

// explain turns what yt-dlp said (its ERROR lines, or its last lines)
// into an error for the user.
func explain(said string) error {
	cause := toolSaid(said)
	low := strings.ToLower(said)
	const status = http.StatusUnprocessableEntity
	switch {
	case has(low, "failed to extract entry:", "decompression resulted in return code", "create temporary directory"): // it unpacks itself at every start (unpack.go)
		return userr.Wrap(cause, http.StatusInsufficientStorage, "yt-dlp could not start: there is no room to unpack it.", "It needs about 100 MB on the disk CryptCentral keeps its data on. Free some space there and try again.")
	case has(low, "not a bot"):
		return userr.Wrap(fmt.Errorf("%w: %w", errLogin, cause), status, "The site takes this internet connection for a robot.", "Wait an hour, or save the cookies of the site under Menu > Portal logins. Servers in a data center often need that.")
	case has(low, "sign in to confirm", "login required", "http error 401", "unauthorized", "requires authentication",
		"registered users", "you need to log in", "private video", "this video is private", "members-only", "join this channel",
		"premium", "subscriber", "purchase", "confirm your age", "age-restricted", "age restricted", "inappropriate for some users"):
		return userr.Wrap(fmt.Errorf("%w: %w", errLogin, cause), status, "The site only shows this video to logged-in users.", "Save the cookies of the site under Menu > Portal logins and try again.")
	case has(low, "drm"):
		return userr.Wrap(cause, status, "The video is protected against copying (DRM).", "yt-dlp cannot load protected videos.")
	case has(low, "not available in your country", "geo restrict", "geo-restrict", "blocked it in your country"):
		return userr.Wrap(cause, status, "The video is not available in the country of this computer.", "The site decides this by the location of the internet connection.")
	case has(low, "parts of the video are missing", "did not get any data blocks", "file is empty"):
		return userr.Wrap(cause, status, "Too many parts of this video are missing on the site's server.", "Try again later, or look for the same video elsewhere.")
	case has(low, "live event will begin", "premieres in", "will begin in", "stream has not started"):
		return userr.Wrap(cause, status, "The live stream has not started yet.", "Try again when it is on.")
	case has(low, "unsupported url"):
		return userr.Wrap(cause, status, "No video was found at this address.", "Some sites give the video only to a real browser: VideoCatcher with its browser extension can catch it there. Or try the address of the video file itself.")
	case has(low, "cloudflare", "anti-bot", "impersonate"):
		return userr.Wrap(cause, status, "The site checks for a real browser and did not let the program in.", "Play the video in your browser, save the cookies of the site right after with the browser extension of CryptCentral under Menu > Portal logins, and try again. If the program runs on a server, the site often refuses all the same: there, VideoCatcher on your PC helps.")
	case has(low, "http error 429", "too many requests", "rate-limit", "rate limit"):
		return userr.Wrap(cause, status, "The site is limiting downloads right now.", "Wait a few minutes and try again.")
	case has(low, "http error 403", "forbidden"):
		return userr.Wrap(cause, status, "The site refused the download.", "Cookies of the site under Menu > Portal logins can help.")
	case has(low, "video unavailable", "is unavailable", "has been removed", "does not exist", "http error 404", "no longer available"):
		return userr.Wrap(cause, status, "The video is gone or the address is wrong.", "Check the address in your browser.")
	case has(low, "no space left", "errno 28", "disk full", "disk quota exceeded", "errno 122"):
		return userr.Wrap(cause, http.StatusInsufficientStorage, "The disk of this computer is full.", "Free some space and try again.")
	case has(low, "unable to download webpage", "getaddrinfo failed", "name or service not known", "timed out", "connection reset",
		"connection refused", "network is unreachable", "temporary failure"):
		return userr.Wrap(fmt.Errorf("%w: %w", errWay, cause), http.StatusBadGateway, "The site could not be reached.", "Check the internet connection and the address, then try again.")
	}
	short := causedBy.ReplaceAllString(errorPrefix.ReplaceAllString(strings.TrimPrefix(strings.TrimSpace(said), "ERROR: "), ""), "")
	if len(short) > 300 {
		short = short[:300] + "…"
	}
	return userr.Wrap(cause, status, "yt-dlp could not load this video.", "yt-dlp says: {said}").With("said", short)
}
