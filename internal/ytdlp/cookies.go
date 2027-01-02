// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ytdlp

import (
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Portal logins: the cookies of video portals in Netscape format (the
// format of cookies.txt, which yt-dlp reads), kept per site. They are
// like passwords: the program keeps them only in the keyring and gives
// them to a download in a file of its own that goes with the job.

// CookiesMax is the largest cookies.txt that is read.
const CookiesMax = 2 << 20

const cookieHeader = "# Netscape HTTP Cookie File\n# Written by CryptCentral for one download. Like a password: keep it secret.\n"

var cookieDomain = regexp.MustCompile(`^\.?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
var siteName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
var number = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

// secondLevel are the words countries put before their own ending ("co.uk",
// "com.br"). A list, not a length: "zdf" in "www.zdf.de" is short too, and
// is the site. The same list as in extension/src/cookies.js.
var secondLevel = map[string]bool{
	"ac": true, "co": true, "com": true, "edu": true, "gob": true, "gouv": true, "gov": true, "gub": true, "gv": true,
	"ltd": true, "mil": true, "ne": true, "net": true, "nom": true, "or": true, "org": true, "plc": true, "sch": true,
}

// SiteOf is the site a cookie belongs to: "www.example.org" and
// ".example.org" are "example.org", "news.bbc.co.uk" is "bbc.co.uk",
// "www.zdf.de" is "zdf.de".
func SiteOf(domain string) string {
	labels := strings.FieldsFunc(strings.ToLower(domain), func(r rune) bool { return r == '.' })
	if n := len(labels); n >= 3 && len(labels[n-1]) == 2 && secondLevel[labels[n-2]] {
		return strings.Join(labels[n-3:], ".")
	}
	if len(labels) > 2 {
		labels = labels[len(labels)-2:]
	}
	return strings.Join(labels, ".")
}

// ValidSite says whether s can be the name of a site.
func ValidSite(s string) bool { return len(s) <= 253 && siteName.MatchString(s) }

// cookieFields are the seven fields of a line, or nil when it is no cookie.
func cookieFields(line string) []string {
	line = strings.TrimPrefix(line, "#HttpOnly_")
	if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") || strings.ContainsAny(line, "\x00\r") {
		return nil
	}
	f := strings.Split(line, "\t")
	if len(f) != 7 || !cookieDomain.MatchString(strings.ToLower(f[0])) || (f[1] != "TRUE" && f[1] != "FALSE") ||
		(f[3] != "TRUE" && f[3] != "FALSE") || !number.MatchString(f[4]) || f[5] == "" {
		return nil
	}
	return f
}

// cookieLine puts a line right that was copied as text: on the way through a
// clipboard tabs can become spaces, and the tab before an empty value at the
// end can get lost. yt-dlp reads only the exact form.
func cookieLine(line string) string {
	f := strings.Split(line, "\t")
	if len(f) == 1 {
		f = spacedFields(line)
	}
	if len(f) == 6 {
		f = append(f, "")
	}
	if len(f) != 7 {
		return line
	}
	f[0] = strings.TrimSpace(f[0])
	f[1], f[3] = strings.ToUpper(f[1]), strings.ToUpper(f[3])
	return strings.Join(f, "\t")
}

// spacedFields takes a line with spaces apart; a value may hold some itself.
func spacedFields(line string) []string {
	var f []string
	rest := strings.TrimSpace(line)
	for len(f) < 6 && rest != "" {
		field, after, _ := strings.Cut(rest, " ")
		f, rest = append(f, field), strings.TrimLeft(after, " ")
	}
	if rest != "" {
		f = append(f, rest)
	}
	return f
}

// ParseCookies reads the text of a cookies.txt and gives its cookie lines
// by site; lines that are no cookies are left out.
func ParseCookies(text string) map[string][]string {
	sites := map[string][]string{}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = cookieLine(line)
		if f := cookieFields(line); f != nil {
			site := SiteOf(f[0])
			sites[site] = append(sites[site], line)
		}
	}
	return sites
}

// agentLine is what the browser extension writes about the browser the
// cookies come from: some are only good for a browser that names itself so.
const agentLine = "# User-Agent: "

var agentText = regexp.MustCompile(`^Mozilla/[ -~]{4,400}$`)

// CookieAgent is the User-Agent a cookies.txt names, or "".
func CookieAgent(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if agent, ok := strings.CutPrefix(line, agentLine); ok {
			if agent = strings.TrimSpace(agent); agentText.MatchString(agent) {
				return agent
			}
		}
	}
	return ""
}

// CookieStats counts the cookies in lines and gives the latest end of
// one (Unix seconds; 0: all are for the session).
func CookieStats(lines string) (count int, expires int64) {
	for _, line := range strings.Split(lines, "\n") {
		f := cookieFields(line)
		if f == nil {
			continue
		}
		count++
		if v, err := strconv.ParseFloat(f[4], 64); err == nil && int64(v) > expires {
			expires = int64(v)
		}
	}
	return count, expires
}

// CookieFile is the text of one cookies.txt with the lines of all sites;
// "" when there are none.
func CookieFile(sites map[string]string) string {
	names := make([]string, 0, len(sites))
	for name := range sites {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		for _, line := range strings.Split(sites[name], "\n") {
			if cookieFields(line) != nil {
				b.WriteString(line + "\n")
			}
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return cookieHeader + b.String()
}

// cookiesFor is the Cookie header of a request to u from the text of a
// cookies.txt: the cookies of its host that have not ended.
func cookiesFor(file string, u *url.URL, now time.Time) string {
	host := strings.ToLower(u.Hostname())
	var pairs []string
	for _, line := range strings.Split(file, "\n") {
		f := cookieFields(line)
		if f == nil {
			continue
		}
		domain := strings.TrimPrefix(strings.ToLower(f[0]), ".")
		if host != domain && !(strings.HasSuffix(host, "."+domain) && (f[1] == "TRUE" || strings.HasPrefix(f[0], "."))) {
			continue
		}
		if f[3] == "TRUE" && u.Scheme != "https" {
			continue
		}
		path := u.EscapedPath()
		if path == "" {
			path = "/"
		}
		if !strings.HasPrefix(path, f[2]) {
			continue
		}
		if v, err := strconv.ParseFloat(f[4], 64); err == nil && v > 0 && int64(v) < now.Unix() {
			continue
		}
		pairs = append(pairs, f[5]+"="+f[6])
	}
	return strings.Join(pairs, "; ")
}
