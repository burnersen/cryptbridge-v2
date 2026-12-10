// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package web

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/burnersen/cryptbridge-v2/internal/tuning"
)

// germanTable reads the German lines of i18n.js, between its markers.
func germanTable(t *testing.T) map[string]string {
	t.Helper()
	out, err := German()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func asset(t *testing.T, name string) string {
	t.Helper()
	raw, err := files.ReadFile("assets/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

var (
	jsT       = regexp.MustCompile(`\bT\(\s*"((?:[^"\\]|\\.)*)"`)
	jsMsg     = regexp.MustCompile(`\b(?:msg|hint)\s*:\s*"((?:[^"\\]|\\.)*)"`)
	jsVerdict = regexp.MustCompile(`\["(?:ok-box|note|error-box|warn-box)",\s*"((?:[^"\\]|\\.)*)"\]`)
	htmlT     = regexp.MustCompile(`<[a-z0-9]+\b[^>]*\sdata-t(?:\s[^>]*)?>([^<]*)<`)
	htmlPh    = regexp.MustCompile(`data-t-(?:placeholder|title)="([^"]+)"`)
	jsID      = regexp.MustCompile(`\bel\("([a-z0-9-]+)"\)`)
	htmlID    = regexp.MustCompile(`\bid="([a-z0-9-]+)"`)
)

// pageTexts are the texts of the page and its scripts.
func pageTexts(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, _ := files.ReadDir("assets")
	for _, e := range entries {
		name := e.Name()
		switch {
		case name == "i18n.js" || name == "sw.js":
			continue
		case strings.HasSuffix(name, ".js"):
			src := asset(t, name)
			for _, re := range []*regexp.Regexp{jsT, jsMsg, jsVerdict} {
				for _, m := range re.FindAllStringSubmatch(src, -1) {
					s, err := strconv.Unquote(`"` + m[1] + `"`)
					if err != nil {
						t.Fatalf("%s: %q: %v", name, m[1], err)
					}
					out[s] = name
				}
			}
		case name == "index.html":
			src := asset(t, name)
			for _, re := range []*regexp.Regexp{htmlT, htmlPh} {
				for _, m := range re.FindAllStringSubmatch(src, -1) {
					out[strings.TrimSpace(m[1])] = name
				}
			}
		}
	}
	return out
}

// programTexts are the messages of the program the page shows: every
// userr.New and userr.Wrap, the reasons of an import, the profiles.
func programTexts(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "dist") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				sel, ok := n.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkg, ok := sel.X.(*ast.Ident)
				if !ok || pkg.Name != "userr" || (sel.Sel.Name != "New" && sel.Sel.Name != "Wrap") {
					return true
				}
				args := n.Args[len(n.Args)-2:]
				for i, a := range args {
					lit, ok := a.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						// Only literal texts can be checked for a translation.
						t.Errorf("%s: userr.%s needs literal texts", fset.Position(a.Pos()), sel.Sel.Name)
						continue
					}
					s, _ := strconv.Unquote(lit.Value)
					if s == "" && i == 1 {
						continue // no hint
					}
					out[s] = fset.Position(a.Pos()).String()
				}
			case *ast.CompositeLit:
				if id, ok := n.Type.(*ast.Ident); ok && id.Name == "Skipped" && len(n.Elts) == 2 {
					if lit, ok := n.Elts[1].(*ast.BasicLit); ok {
						s, _ := strconv.Unquote(lit.Value)
						out[s] = fset.Position(lit.Pos()).String()
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range tuning.Profiles() {
		out[p.Name] = "tuning"
		out[p.Use] = "tuning"
	}
	return out
}

// Every text the user can see has its German line, and the table holds
// no line nobody uses any more.
func TestEveryTextIsTranslated(t *testing.T) {
	de := germanTable(t)
	used := map[string]string{}
	for k, v := range pageTexts(t) {
		used[k] = v
	}
	for k, v := range programTexts(t) {
		used[k] = v
	}
	for text, where := range used {
		if _, ok := de[text]; !ok {
			t.Errorf("no German line for %q (%s)", text, where)
		}
	}
	for text, german := range de {
		if _, ok := used[text]; !ok {
			t.Errorf("German line for %q is not used any more", text)
		}
		if strings.ContainsAny(german, "\u2014\u2013") || strings.ContainsAny(text, "\u2014\u2013") {
			t.Errorf("dash in %q", text)
		}
		for _, arg := range regexp.MustCompile(`\{\w+\}`).FindAllString(text, -1) {
			if !strings.Contains(german, arg) {
				t.Errorf("German line for %q lacks %s", text, arg)
			}
		}
	}
}

// Every element the scripts look up exists in the page.
func TestScriptsFindTheirElements(t *testing.T) {
	page := asset(t, "index.html")
	ids := map[string]bool{}
	for _, m := range htmlID.FindAllStringSubmatch(page, -1) {
		if ids[m[1]] {
			t.Errorf("id %q twice", m[1])
		}
		ids[m[1]] = true
	}
	entries, _ := files.ReadDir("assets")
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".js") {
			continue
		}
		for _, m := range jsID.FindAllStringSubmatch(asset(t, e.Name()), -1) {
			if !ids[m[1]] {
				t.Errorf("%s looks up #%s, which the page lacks", e.Name(), m[1])
			}
		}
	}
}

// The page keeps to the strict CSP: no inline script or style, no event
// attributes, no innerHTML.
func TestNoInlineCodeOrHTMLInjection(t *testing.T) {
	page := asset(t, "index.html")
	if regexp.MustCompile(`<script(?:\s[^>]*)?>\s*[^<\s]`).MatchString(page) || strings.Contains(page, "<style") ||
		regexp.MustCompile(`\s(?:on[a-z]+|style)=`).MatchString(page) {
		t.Error("index.html has inline script, style or event attributes")
	}
	entries, _ := files.ReadDir("assets")
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".js") {
			continue
		}
		src := asset(t, e.Name())
		for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval("} {
			if strings.Contains(src, bad) {
				t.Errorf("%s uses %s", e.Name(), bad)
			}
		}
	}
}

// The part of style.css between the house style markers is the kit's.
// The kit check compares it; here only that both markers are there.
func TestStyleHasHouseStyle(t *testing.T) {
	css := asset(t, "style.css")
	if !strings.Contains(css, "/* == house style begin ==") || !strings.Contains(css, "/* == house style end == */") {
		t.Fatal("house style markers missing")
	}
}

func TestAssetTypes(t *testing.T) {
	for name, want := range map[string]string{"app.js": "text/javascript", "style.css": "text/css", "icon-192.png": "image/png"} {
		_, typ, ok := Asset(name)
		if !ok || !strings.HasPrefix(typ, want) {
			t.Errorf("%s: %q %v", name, typ, ok)
		}
	}
	if _, _, ok := Asset("../web.go"); ok {
		t.Error("a path out of the assets was served")
	}
}

// The choices of order and view in the page are the ones browse.js knows,
// in the same order: a value only one side has would be lost on reload.
func TestSortAndViewChoicesAgree(t *testing.T) {
	page, js := asset(t, "index.html"), asset(t, "browse.js")
	for _, c := range []struct{ list, sel string }{{"SORTS", "sort-select"}, {"VIEWS", "view-select"}} {
		m := regexp.MustCompile(`const ` + c.list + ` = \[([^\]]*)\]`).FindStringSubmatch(js)
		if m == nil {
			t.Fatalf("browse.js lacks %s", c.list)
		}
		var want []string
		for _, q := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(m[1], -1) {
			want = append(want, q[1])
		}
		sel := regexp.MustCompile(`(?s)<select id="` + c.sel + `"[^>]*>(.*?)</select>`).FindStringSubmatch(page)
		if sel == nil {
			t.Fatalf("index.html lacks #%s", c.sel)
		}
		var got []string
		for _, o := range regexp.MustCompile(`<option value="([^"]+)"`).FindAllStringSubmatch(sel[1], -1) {
			got = append(got, o[1])
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("#%s offers %v, browse.js knows %v", c.sel, got, want)
		}
	}
}
