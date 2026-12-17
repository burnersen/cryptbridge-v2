// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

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
//
// Letters and digits are compared without case and accents; space, dot,
// underscore and dash all count as one separator, so "breaking bad" still
// finds "Breaking.Bad"; every other character (brackets, #, & ...) must be
// there as typed. A word with a colon or a comparison that is no known
// filter is searched as text.

import (
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Query is a parsed search query.
type Query struct {
	words   []*regexp.Regexp // in order, on the folded name
	phrases []string         // anywhere, on the plainly folded name
	not     []func(string) bool
	kinds   map[string]bool // "folder", "file" or a kind of KindOf
	exts    map[string]bool // endings without the dot, lower case
	sizes   []func(int64) bool
}

// Empty reports whether the query asks for nothing at all.
func (q *Query) Empty() bool {
	return len(q.words) == 0 && len(q.phrases) == 0 && len(q.not) == 0 &&
		len(q.kinds) == 0 && len(q.exts) == 0 && len(q.sizes) == 0
}

// fold makes a name comparable: lower case, accents removed, every run of
// separators (space, dot, underscore, dash) one space; other characters
// stay as they are.
func fold(s string) string {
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
	return out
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
			re := wordPattern(t)
			if re == nil {
				continue
			}
			if !neg {
				q.words = append(q.words, re)
				continue
			}
			test = func(name string) bool { return re.MatchString(fold(name)) }
		}
		q.not = append(q.not, test)
	}
	return q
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
	sizeFilter = regexp.MustCompile(`^(.+?)(<=|>=|<|>|=)([0-9]+(?:[.,][0-9]+)?)\s*([a-zA-Z]*)$`)
	sizeUnits  = map[string]float64{"": 1, "b": 1, "k": 1e3, "kb": 1e3, "m": 1e6, "mb": 1e6, "g": 1e9, "gb": 1e9, "t": 1e12, "tb": 1e12}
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
	key, value, ok := strings.Cut(t, ":")
	if !ok || value == "" {
		return false
	}
	key = strings.ToLower(key)
	switch {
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

// Match reports whether an entry fits the query.
func (q *Query) Match(e Entry) bool {
	if q.Empty() {
		return false
	}
	if len(q.kinds) > 0 {
		k := KindOf(e.Name)
		if e.Dir {
			k = "folder"
		}
		if !q.kinds[k] && !(q.kinds["file"] && !e.Dir) {
			return false
		}
	}
	if len(q.exts) > 0 {
		if e.Dir || !q.exts[strings.ToLower(strings.TrimPrefix(path.Ext(e.Name), "."))] {
			return false
		}
	}
	if len(q.sizes) > 0 {
		if e.Dir {
			return false
		}
		for _, test := range q.sizes {
			if !test(e.Size) {
				return false
			}
		}
	}
	if len(q.words) > 0 {
		n := fold(e.Name)
		at := 0
		for _, re := range q.words {
			loc := re.FindStringIndex(n[at:])
			if loc == nil {
				return false
			}
			at += loc[1]
		}
	}
	if len(q.phrases) > 0 {
		n := plain(e.Name)
		for _, p := range q.phrases {
			if !strings.Contains(n, p) {
				return false
			}
		}
	}
	for _, test := range q.not {
		if test(e.Name) {
			return false
		}
	}
	return true
}
