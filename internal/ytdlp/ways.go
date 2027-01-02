// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ytdlp

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// What a download tries after a failure, each once, as VideoCatcher does
// (its ways.go): take the next login, go on without parts the server does not
// have, answer like a browser, take another quality.

// toolSaid is what yt-dlp said when it failed: the cause of the error the
// user sees (explain).
type toolSaid string

func (s toolSaid) Error() string { return "yt-dlp: " + string(s) }

// ways are the ones a Page has taken.
type ways struct {
	skipGaps bool // leave parts out that are missing on the server
	browsers int  // answer like a browser (--impersonate): 1 the login's, else Chrome; 2 another one
	checked  bool // take a quality that really loads
	logins   int  // so many of Page.More are used up
	before   error
	wall     error // the site said that it checks for a real browser
}

// The names of the ways, for the log.
const (
	wayLogin   = "with the other login"
	wayGaps    = "without the missing parts"
	wayBrowser = "as a browser"
	waySecond  = "as another browser"
	wayOther   = "another quality"
)

// next takes the next way after the failure err. When nothing is left that
// could help it gives the error the user sees. gone: a part of the video is
// not on the server.
func (p *Page) next(err error, gone bool) error {
	var said toolSaid
	errors.As(err, &said) // not yt-dlp's: ""
	low := strings.ToLower(string(said))
	if p.ways.before != nil && cannotImpersonate(low) {
		return p.ways.before // that try never reached the site
	}
	if p.ways.checked && p.ways.before != nil && has(low, "requested format is not available") {
		return p.ways.before // no quality loads: why the first one did not says more
	}
	if p.ways.wall == nil && has(low, "cloudflare", "anti-bot") {
		p.ways.wall = err
	}
	way := ""
	if NeedsLogin(err) && p.ways.logins < len(p.More) {
		p.Login = p.More[p.ways.logins]
		p.ways.logins++
		way = wayLogin
	} else {
		way = p.ways.pick(err, gone)
	}
	if way == "" {
		// To a browser that is refused yt-dlp only says "403".
		if p.ways.wall != nil && refused(low) {
			return p.ways.wall
		}
		return err
	}
	p.ways.before = err
	if p.Another != nil {
		p.Another(way, err)
	}
	return nil
}

// waysNote is what the note about the ways in the folder of a download
// holds, so it goes on after a pause or a restart in the way that worked.
type waysNote struct {
	SkipGaps bool `json:"skipGaps,omitempty"`
	Browsers int  `json:"browsers,omitempty"`
	Checked  bool `json:"checked,omitempty"`
	Logins   int  `json:"logins,omitempty"`
}

func (p *Page) keepWays(file string) {
	data, err := json.Marshal(waysNote{p.ways.skipGaps, p.ways.browsers, p.ways.checked, p.ways.logins})
	if err == nil {
		err = os.WriteFile(file, data, 0o600)
	}
	_ = err // ignore: without it the next run begins with the first way
}

func (p *Page) takeUp(file string) {
	var n waysNote
	data, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(data, &n) != nil {
		return
	}
	p.ways.skipGaps, p.ways.browsers, p.ways.checked = n.SkipGaps, min(max(n.Browsers, 0), 2), n.Checked
	if n.Logins > 0 && n.Logins <= len(p.More) {
		p.ways.logins, p.Login = n.Logins, p.More[n.Logins-1]
	}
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
	case w.browsers < 2 && !cannotImpersonate(low) && refused(low):
		// The site lets browsers in and turned yt-dlp away. Some know one
		// browser yt-dlp plays, but not the other.
		w.browsers++
		if w.browsers == 2 {
			return waySecond
		}
		return wayBrowser
	case !w.checked && has(low, "unable to download video data", "did not get any data blocks", "file is empty"):
		w.checked = true
		return wayOther
	}
	return ""
}

// refused: the site turned the request away, not the video is missing.
func refused(low string) bool {
	return has(low, "cloudflare", "anti-bot", "impersonat", "http error 403", "forbidden")
}

// cannotImpersonate: this yt-dlp has nothing to answer like a browser with.
func cannotImpersonate(low string) bool {
	return has(low, "impersonate target", "impersonation dependency")
}

// args are yt-dlp's options for the ways taken; load: also those that only
// count when a video is loaded. agent is the browser the login of the site
// comes from (Page.Agent), or "": what a site hands a browser that passed
// its check is only good for one that looks the same.
func (w ways) args(load bool, agent string) []string {
	browser, other := "chrome", "firefox"
	if strings.Contains(agent, "Firefox/") {
		browser, other = other, browser
	}
	var a []string
	switch w.browsers {
	case 1:
		a = append(a, "--impersonate", browser)
	case 2:
		a, agent = append(a, "--impersonate", other), ""
	}
	if agent != "" {
		a = append(a, "--add-headers", "User-Agent:"+agent)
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
