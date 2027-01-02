// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

// The search query (0.33, the user's wish: "(1).mp4" found everything with
// a 1 and mp4 in it). A query is words, and each word must be in the name,
// in the order typed:
//
//	break bad        finds Breaking.Bad.S01E01.mkv (not Bad.Breaking.mkv)
//	(1).mp4          finds video.(1).mp4 and video (1).mp4, not abc1.mp4
//	"Teil 2"         exactly this text (case and accents do not count)
//	-sample          not with this word
//	S01E*.mkv        * any characters, ? one character
//	type:video       also typ: (video, audio, image, text, pdf, subtitle,
//	                 folder, file; German words too)
//	ext:ts           also endung: (several with commas: ext:mp4,mkv)
//	size>1gb         also größe>, groesse>; < > <= >= =, B KB MB GB TB
//	size:1gb..5gb    from, to; size:1gb is about that much
//	date:today       also datum: (heute, gestern, woche, monat, jahr; 7d;
//	                 2025, 2025-03, 03.2025, 14.03.2025; a..b), date>2025
//	folder:series    also ordner:, in: - a folder on the way has this in its
//	                 name
//	type:empty       empty folders (also leer:, empty:)
//	overview:no      films without an overview, overview:yes with one (also
//	                 übersicht:nein, übersicht:ja)
//	film|series      one or the other
//
// Letters and digits are compared without case and accents; space, dot,
// underscore and dash all count as one separator, so "breaking bad" still
// finds "Breaking.Bad"; every other character (brackets, #, & ...) must be
// there as typed. A word with a colon or a comparison that is no known
// filter is searched as text.

import (
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Query is a parsed search query.
type Query struct {
	words   []word   // in order, on the folded name
	phrases []string // anywhere, on the plainly folded name
	not     []func(string) bool
	kinds   map[string]bool // "folder", "file" or a kind of KindOf
	exts    map[string]bool // endings without the dot, lower case
	sizes   []func(int64) bool
	dates   []func(time.Time) bool
	folders []func(dir string) bool // on the path of the folder the entry is in
	empty   bool
	// overview: "yes", "no" or "" (not asked); only films. Who searches knows
	// which have one (SearchHow.Overview).
	overview string
}

// word is one word of a query: most are plain text, which is found many times
// faster than a pattern.
type word struct {
	text string // "": re
	re   *regexp.Regexp
}

func newWord(w string) (word, bool) {
	if !strings.ContainsAny(w, "*?") {
		text := fold(w)
		return word{text: text}, text != ""
	}
	re := wordPattern(w)
	return word{re: re}, re != nil
}

// end is where the first place of the word in s ends; -1: it is not there.
func (w word) end(s string) int {
	if w.text != "" {
		if i := strings.Index(s, w.text); i >= 0 {
			return i + len(w.text)
		}
		return -1
	}
	if loc := w.re.FindStringIndex(s); loc != nil {
		return loc[1]
	}
	return -1
}

// needle is a text every folded name that fits has in it, the longest one
// known; "": there is none. The index of a disk jumps from one to the next.
func (q *Query) needle() string {
	best := ""
	for _, w := range q.words {
		if len(w.text) > len(best) {
			best = w.text
		}
	}
	for _, p := range q.phrases {
		if f := fold(p); len(f) > len(best) {
			best = f
		}
	}
	return best
}

// NeedsTree reports whether the query asks for what only the index knows.
func (q *Query) NeedsTree() bool { return q.empty }

// Empty reports whether the query asks for nothing at all.
func (q *Query) Empty() bool {
	return len(q.words) == 0 && len(q.phrases) == 0 && len(q.not) == 0 &&
		len(q.kinds) == 0 && len(q.exts) == 0 && len(q.sizes) == 0 &&
		len(q.dates) == 0 && len(q.folders) == 0 && !q.empty && q.overview == ""
}

// fold makes a name comparable: lower case, accents removed, every run of
// separators (space, dot, underscore, dash) one space; other characters
// stay as they are.
func fold(s string) string {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return foldAll(s)
		}
	}
	// Most names: the same as foldAll, without looking up every character.
	b := make([]byte, 0, len(s))
	space := true
	for i := range len(s) {
		c := s[i]
		switch {
		case c == ' ' || (c >= '\t' && c <= '\r') || c == '.' || c == '_' || c == '-':
			if !space {
				b = append(b, ' ')
			}
			space = true
			continue
		case c >= 'A' && c <= 'Z':
			c += 'a' - 'A'
		}
		b = append(b, c)
		space = false
	}
	if n := len(b); n > 0 && b[n-1] == ' ' {
		b = b[:n-1]
	}
	return string(b)
}

func foldAll(s string) string {
	var b strings.Builder
	space := true
	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case unicode.IsSpace(r) || r == '.' || r == '_' || r == '-' || unicode.Is(unicode.Pd, r):
			if !space {
				b.WriteByte(' ')
				space = true
			}
		default:
			b.WriteRune(unicode.ToLower(r))
			space = false
		}
	}
	return strings.TrimSpace(b.String())
}

// plain folds only case and accents: for "exact" phrases.
func plain(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// tokens splits a query at spaces; text in double quotes stays one token,
// with its quotes.
func tokens(q string) []string {
	var out []string
	var cur strings.Builder
	quoted := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range q {
		switch {
		case r == '"' || r == '“' || r == '”' || r == '„':
			cur.WriteRune('"')
			quoted = !quoted
			if !quoted {
				flush()
			}
		case unicode.IsSpace(r) && !quoted:
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	// "a | b", "a| b" and "a"|"b" are one word.
	joined := out[:0]
	for _, t := range out {
		if n := len(joined); n > 0 && (strings.HasPrefix(t, "|") || strings.HasSuffix(joined[n-1], "|")) {
			joined[n-1] += t
			continue
		}
		joined = append(joined, t)
	}
	return joined
}

// ParseQuery reads a search query.
func ParseQuery(text string) *Query {
	q := &Query{}
	for _, t := range tokens(text) {
		neg := false
		if len(t) > 1 && t[0] == '-' {
			neg, t = true, t[1:]
		}
		if !neg && q.filter(t) {
			continue
		}
		if strings.Contains(t, "|") {
			if either(t, neg, q) {
				continue
			}
			if t = strings.Trim(t, "|"); t == "" {
				continue
			}
		}
		var test func(string) bool
		if strings.HasPrefix(t, `"`) {
			p := plain(strings.Trim(t, `"`))
			if strings.TrimSpace(p) == "" {
				continue
			}
			if !neg {
				q.phrases = append(q.phrases, p)
				continue
			}
			test = func(name string) bool { return strings.Contains(plain(name), p) }
		} else {
			w, ok := newWord(t)
			if !ok {
				continue
			}
			if !neg {
				q.words = append(q.words, w)
				continue
			}
			test = func(name string) bool { return w.end(fold(name)) >= 0 }
		}
		q.not = append(q.not, test)
	}
	return q
}

// either takes a word with "|" in it: one of its parts must be there. false:
// there are no two parts.
func either(t string, neg bool, q *Query) bool {
	var words []string
	var tests []func(string) bool
	for _, part := range strings.Split(t, "|") {
		if strings.HasPrefix(part, `"`) {
			if p := plain(strings.Trim(part, `"`)); strings.TrimSpace(p) != "" {
				tests = append(tests, func(name string) bool { return strings.Contains(plain(name), p) })
			}
		} else if re := wordPattern(part); re != nil {
			words = append(words, re.String())
			tests = append(tests, func(name string) bool { return re.MatchString(fold(name)) })
		}
	}
	if len(tests) < 2 {
		return false
	}
	if !neg && len(words) == len(tests) { // in the order of the other words
		q.words = append(q.words, word{re: regexp.MustCompile("(?:" + strings.Join(words, "|") + ")")})
		return true
	}
	q.not = append(q.not, func(name string) bool {
		return slices.ContainsFunc(tests, func(test func(string) bool) bool { return test(name) }) == neg
	})
	return true
}

// wordPattern turns a word into a pattern on the folded name: * any
// characters, ? one character, everything else as it is.
func wordPattern(word string) *regexp.Regexp {
	var b strings.Builder
	wild := false
	start := 0
	for i, r := range word {
		if r != '*' && r != '?' {
			continue
		}
		b.WriteString(regexp.QuoteMeta(fold(word[start:i])))
		if r == '*' {
			b.WriteString(".*")
		} else {
			b.WriteString(".")
		}
		start = i + 1
		wild = true
	}
	b.WriteString(regexp.QuoteMeta(fold(word[start:])))
	s := b.String()
	if s == "" || (wild && strings.Trim(s, ".*") == "") {
		return nil // nothing to look for: only separators or only wildcards
	}
	return regexp.MustCompile(s)
}

// The names of the filters, English and German.
var (
	typeKeys = map[string]bool{"type": true, "typ": true, "art": true}
	extKeys  = map[string]bool{"ext": true, "endung": true}
	sizeKeys = map[string]bool{"size": true, "größe": true, "groesse": true, "grösse": true}
	typeOf   = map[string]string{
		"video": "video", "videos": "video", "film": "video", "filme": "video", "movie": "video",
		"audio": "audio", "musik": "audio", "music": "audio", "ton": "audio", "song": "audio",
		"image": "image", "bild": "image", "bilder": "image", "picture": "image", "foto": "image", "photo": "image",
		"text": "text", "pdf": "pdf",
		"subtitle": "subtitle", "untertitel": "subtitle",
		"folder": "folder", "ordner": "folder", "dir": "folder",
		"file": "file", "datei": "file", "dateien": "file", "files": "file",
	}
	dateKeys     = map[string]bool{"date": true, "datum": true}
	folderKeys   = map[string]bool{"folder": true, "ordner": true, "in": true}
	overviewKeys = map[string]bool{"overview": true, "übersicht": true, "uebersicht": true}
	yesNo        = map[string]string{"yes": "yes", "ja": "yes", "no": "no", "nein": "no"}
	emptyWords   = map[string]bool{"empty": true, "leer": true}
	dateFilter   = regexp.MustCompile(`^(.+?)(<=|>=|<|>|=)(.+)$`)
	oneSize      = regexp.MustCompile(`^([0-9]+(?:[.,][0-9]+)?)\s*([a-zA-Z]*)$`)
	lastDays     = regexp.MustCompile(`^([0-9]{1,4})[dt]$`)
	yearFirst    = regexp.MustCompile(`^([0-9]{4})(?:-([0-9]{1,2})(?:-([0-9]{1,2}))?)?$`)
	yearLast     = regexp.MustCompile(`^(?:(?:([0-9]{1,2})\.)?([0-9]{1,2})\.)([0-9]{4})$`)
	sizeFilter   = regexp.MustCompile(`^(.+?)(<=|>=|<|>|=)([0-9]+(?:[.,][0-9]+)?)\s*([a-zA-Z]*)$`)
	sizeUnits    = map[string]float64{"": 1, "b": 1, "k": 1e3, "kb": 1e3, "m": 1e6, "mb": 1e6, "g": 1e9, "gb": 1e9, "t": 1e12, "tb": 1e12}
)

// filter takes a filter word; false: it is none, search it as text.
func (q *Query) filter(t string) bool {
	if m := sizeFilter.FindStringSubmatch(t); m != nil && sizeKeys[strings.ToLower(m[1])] {
		unit, ok := sizeUnits[strings.ToLower(m[4])]
		n, err := strconv.ParseFloat(strings.ReplaceAll(m[3], ",", "."), 64)
		if !ok || err != nil {
			return false
		}
		limit := int64(n * unit)
		var test func(int64) bool
		switch m[2] {
		case "<":
			test = func(s int64) bool { return s < limit }
		case "<=":
			test = func(s int64) bool { return s <= limit }
		case ">":
			test = func(s int64) bool { return s > limit }
		case ">=":
			test = func(s int64) bool { return s >= limit }
		default:
			test = func(s int64) bool { return s == limit }
		}
		q.sizes = append(q.sizes, test)
		return true
	}
	if m := dateFilter.FindStringSubmatch(t); m != nil && dateKeys[strings.ToLower(m[1])] {
		return q.date(m[2], m[3])
	}
	key, value, ok := strings.Cut(t, ":")
	key = strings.ToLower(key)
	if ok && value == "" && emptyWords[key] {
		q.empty = true
		return true
	}
	if !ok || value == "" {
		return false
	}
	switch {
	case overviewKeys[key]:
		q.overview = yesNo[strings.ToLower(value)]
		return q.overview != ""
	case typeKeys[key] && emptyWords[strings.ToLower(value)]:
		q.empty = true
		return true
	case sizeKeys[key]:
		if m := sizeFilter.FindStringSubmatch("size" + value); m != nil { // size:>1gb
			return q.filter("size" + value)
		}
		return q.sizeRange(value)
	case dateKeys[key]:
		if m := dateFilter.FindStringSubmatch("date" + value); m != nil && m[1] == "date" {
			return q.date(m[2], m[3])
		}
		return q.date("", value)
	case folderKeys[key]:
		value = strings.Trim(value, `"`)
		re := wordPattern(value)
		if re == nil {
			return false
		}
		q.folders = append(q.folders, func(dir string) bool {
			return dir != "" && slices.ContainsFunc(strings.Split(dir, "/"), func(name string) bool { return re.MatchString(fold(name)) })
		})
		return true
	case typeKeys[key]:
		set := map[string]bool{}
		for _, v := range strings.Split(strings.ToLower(value), ",") {
			k, ok := typeOf[v]
			if !ok {
				return false
			}
			set[k] = true
		}
		if q.kinds == nil {
			q.kinds = set
		} else { // two type filters: both must hold
			for k := range q.kinds {
				if !set[k] {
					delete(q.kinds, k)
				}
			}
			if len(q.kinds) == 0 {
				q.kinds["none"] = true
			}
		}
		return true
	case extKeys[key]:
		if q.exts == nil {
			q.exts = map[string]bool{}
		}
		for _, v := range strings.Split(strings.ToLower(value), ",") {
			if v = strings.TrimPrefix(v, "."); v != "" {
				q.exts[v] = true
			}
		}
		return true
	}
	return false
}

// sizeOf reads "1.5gb"; false: it is no size.
func sizeOf(s string) (int64, bool) {
	m := oneSize.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	unit, ok := sizeUnits[strings.ToLower(m[2])]
	n, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
	return int64(n * unit), ok && err == nil
}

// sizeRange takes "1gb..5gb", "1gb..", "..5gb" and "1gb" (about that much).
func (q *Query) sizeRange(value string) bool {
	from, to := int64(0), int64(math.MaxInt64)
	a, b, both := strings.Cut(value, "..")
	if !both {
		n, ok := sizeOf(value)
		if !ok {
			return false
		}
		from, to = n-n/20, n+n/20
	} else {
		var ok bool
		if a != "" {
			if from, ok = sizeOf(a); !ok {
				return false
			}
		}
		if b != "" {
			if to, ok = sizeOf(b); !ok {
				return false
			}
		}
		if a == "" && b == "" {
			return false
		}
	}
	q.sizes = append(q.sizes, func(s int64) bool { return s >= from && s <= to })
	return true
}

// now is the time a query is asked at; tests set it.
var now = time.Now

// span is the time a word for a date means: from from up to, not with, to.
func span(word string) (from, to time.Time, ok bool) {
	at := now()
	day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
	next := day.AddDate(0, 0, 1)
	word = strings.ToLower(strings.TrimSpace(word))
	switch word {
	case "today", "heute":
		return day, next, true
	case "yesterday", "gestern":
		return day.AddDate(0, 0, -1), day, true
	case "week", "woche":
		return day.AddDate(0, 0, -6), next, true
	case "month", "monat":
		return day.AddDate(0, -1, 0), next, true
	case "year", "jahr":
		return day.AddDate(-1, 0, 0), next, true
	}
	if m := lastDays.FindStringSubmatch(word); m != nil {
		n, err := strconv.Atoi(m[1])
		return day.AddDate(0, 0, 1-n), next, err == nil && n > 0
	}
	y, mo, d := "", "", ""
	if m := yearFirst.FindStringSubmatch(word); m != nil {
		y, mo, d = m[1], m[2], m[3]
	} else if m := yearLast.FindStringSubmatch(word); m != nil {
		y, mo, d = m[3], m[2], m[1]
	} else {
		return from, to, false
	}
	year, _ := strconv.Atoi(y) // ignore the errors: digits
	month, _ := strconv.Atoi(mo)
	dom, _ := strconv.Atoi(d)
	switch {
	case mo == "":
		from = time.Date(year, 1, 1, 0, 0, 0, 0, at.Location())
		return from, from.AddDate(1, 0, 0), true
	case month < 1 || month > 12:
		return from, to, false
	case d == "":
		from = time.Date(year, time.Month(month), 1, 0, 0, 0, 0, at.Location())
		return from, from.AddDate(0, 1, 0), true
	}
	from = time.Date(year, time.Month(month), dom, 0, 0, 0, 0, at.Location())
	return from, from.AddDate(0, 0, 1), from.Day() == dom
}

// date takes a filter of the date; op is "" for a word or a range.
func (q *Query) date(op, value string) bool {
	if a, b, both := strings.Cut(value, ".."); both && op == "" {
		var from, to time.Time
		ok := a != "" || b != ""
		if a != "" {
			var fine bool
			from, _, fine = span(a)
			ok = ok && fine
		}
		if b != "" {
			var fine bool
			_, to, fine = span(b)
			ok = ok && fine
		}
		if ok {
			q.dates = append(q.dates, func(t time.Time) bool { return !t.Before(from) && (to.IsZero() || t.Before(to)) })
		}
		return ok
	}
	from, to, ok := span(value)
	if !ok {
		return false
	}
	var test func(time.Time) bool
	switch op {
	case "<":
		test = func(t time.Time) bool { return t.Before(from) }
	case "<=":
		test = func(t time.Time) bool { return t.Before(to) }
	case ">":
		test = func(t time.Time) bool { return !t.Before(to) }
	case ">=":
		test = func(t time.Time) bool { return !t.Before(from) }
	default:
		test = func(t time.Time) bool { return !t.Before(from) && t.Before(to) }
	}
	q.dates = append(q.dates, test)
	return true
}

// facts is what a query looks at; what costs time is asked for only when the
// query wants it.
type facts struct {
	name, folded string
	dir, empty   bool // empty: a folder with nothing in it
	size         int64
	modified     int64     // Unix nanoseconds; 0: not known, or in at
	at           time.Time // the same, for an entry of a list
	kind         string    // "": by the name
}

// Match reports whether an entry fits the query.
func (q *Query) Match(e Entry) bool {
	return !q.Empty() && q.inFolder(parentOf(e.Path)) &&
		q.fits(facts{name: e.Name, folded: fold(e.Name), dir: e.Dir, size: e.Size, at: e.Modified})
}

// inFolder reports whether what lies in the folder dir may fit.
func (q *Query) inFolder(dir string) bool {
	for _, test := range q.folders {
		if !test(dir) {
			return false
		}
	}
	return true
}

// fits is Match for what is in a folder inFolder agreed to; the query is not
// Empty.
func (q *Query) fits(x facts) bool {
	if q.empty && !x.empty {
		return false
	}
	at := 0
	for _, w := range q.words {
		n := w.end(x.folded[at:])
		if n < 0 {
			return false
		}
		at += n
	}
	if len(q.sizes) > 0 {
		if x.dir {
			return false
		}
		for _, test := range q.sizes {
			if !test(x.size) {
				return false
			}
		}
	}
	if len(q.kinds) > 0 || q.overview != "" {
		k := x.kind
		if x.dir {
			k = "folder"
		} else if k == "" {
			k = KindOf(x.name)
		}
		if q.overview != "" && k != "video" {
			return false
		}
		if len(q.kinds) > 0 && !q.kinds[k] && !(q.kinds["file"] && !x.dir) {
			return false
		}
	}
	if len(q.exts) > 0 {
		if x.dir || !q.exts[strings.ToLower(strings.TrimPrefix(path.Ext(x.name), "."))] {
			return false
		}
	}
	if len(q.dates) > 0 {
		if x.at.IsZero() && x.modified != 0 {
			x.at = time.Unix(0, x.modified)
		}
		for _, test := range q.dates {
			if x.at.IsZero() || !test(x.at) {
				return false
			}
		}
	}
	if len(q.phrases) > 0 {
		n := plain(x.name)
		for _, p := range q.phrases {
			if !strings.Contains(n, p) {
				return false
			}
		}
	}
	for _, test := range q.not {
		if test(x.name) {
			return false
		}
	}
	return true
}
