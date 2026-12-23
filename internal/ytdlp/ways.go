// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package ytdlp

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// What a download tries after a failure, each once, as VideoCatcher does
// (its ways.go): go on without parts the server does not have, answer like
// a browser, take another quality.

// toolSaid is what yt-dlp said when it failed: the cause of the error the
// user sees (explain).
type toolSaid string

func (s toolSaid) Error() string { return "yt-dlp: " + string(s) }

// ways are the ones a Page has taken.
type ways struct {
	skipGaps  bool // leave parts out that are missing on the server
	asBrowser bool // answer like a browser (--impersonate)
	checked   bool // take a quality that really loads
	before    error
}

// The names of the ways, for the log.
const (
	wayGaps    = "without the missing parts"
	wayBrowser = "as a browser"
	wayOther   = "another quality"
)

// next takes the next way after the failure err. When nothing is left that
// could help it gives the error the user sees. gone: a part of the video is
// not on the server.
func (p *Page) next(err error, gone bool) error {
	var said toolSaid
	if p.ways.before != nil && errors.As(err, &said) && cannotImpersonate(strings.ToLower(string(said))) {
		return p.ways.before // that try never reached the site
	}
	way := p.ways.pick(err, gone)
	if way == "" {
		return err
	}
	p.ways.before = err
	if p.Another != nil {
		p.Another(way, err)
	}
	return nil
}

func (w *ways) pick(err error, gone bool) string {
	if gone && !w.skipGaps {
		w.skipGaps = true
		return wayGaps
	}
	var said toolSaid
	if !errors.As(err, &said) {
		return ""
	}
	low := strings.ToLower(string(said))
	switch {
	case !w.asBrowser && !cannotImpersonate(low) && has(low, "cloudflare", "anti-bot", "impersonat", "http error 403", "forbidden"):
		// The site lets browsers in and turned yt-dlp away.
		w.asBrowser = true
		return wayBrowser
	case !w.checked && has(low, "unable to download video data", "did not get any data blocks", "file is empty"):
		w.checked = true
		return wayOther
	}
	return ""
}

// cannotImpersonate: this yt-dlp has nothing to answer like a browser with.
func cannotImpersonate(low string) bool {
	return has(low, "impersonate target", "impersonation dependency")
}

// args are yt-dlp's options for the ways taken; load: also those that only
// count when a video is loaded.
func (w ways) args(load bool) []string {
	var a []string
	if w.asBrowser {
		a = append(a, "--impersonate", "chrome")
	}
	if !load {
		return a
	}
	if w.checked {
		a = append(a, "--check-formats")
	}
	if w.skipGaps {
		return append(a, "--skip-unavailable-fragments", "--fragment-retries", "3")
	}
	return append(a, "--abort-on-unavailable-fragments")
}

const (
	goneTries  = 3  // asked this often, a part that is "not found" stays that way
	minMissing = 2  // a short video may miss this many parts
	onePartOf  = 20 // a longer one one in so many; more is a stream that is not there
)

var (
	partRetry = regexp.MustCompile(`Got error: HTTP Error (\d{3})\b.*Retrying fragment (\d+) \((\d+)/`)
	partSkip  = regexp.MustCompile(`Skipping fragment (\d+)`)
	partTotal = regexp.MustCompile(`^\[\w+\] Total fragments: (\d+)`)
)

// partsWatch reads what yt-dlp says about the parts of a stream while it
// loads them. A run stops early when a part is gone for good: yt-dlp alone
// would ask for it ten times, with longer and longer pauses.
type partsWatch struct {
	skipping bool // this run leaves missing parts out
	total    int  // parts of the file loaded now
	missing  int  // left out in this file
	before   int  // left out in the files before (picture, sound)
	gone     bool // stop: a part is not there
	tooMany  bool // stop: too many are not there
}

// line looks at one line and says whether the run should stop.
func (w *partsWatch) line(s string) (stop bool) {
	if m := partTotal.FindStringSubmatch(s); m != nil {
		w.before, w.missing = w.before+w.missing, 0
		w.total, _ = strconv.Atoi(m[1]) // ignore: the pattern allows only digits
		return false
	}
	if w.skipping {
		if partSkip.MatchString(s) {
			w.missing++
			w.tooMany = w.missing > max(minMissing, w.total/onePartOf)
		}
		return w.tooMany
	}
	if m := partRetry.FindStringSubmatch(s); m != nil && (m[1] == "404" || m[1] == "410") {
		if n, _ := strconv.Atoi(m[3]); n >= goneTries { // ignore: only digits
			w.gone = true
		}
	}
	return w.gone
}

func (w *partsWatch) all() int { return w.before + w.missing }
