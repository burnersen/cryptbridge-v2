// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ytdlp

import (
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestSiteOf(t *testing.T) {
	for in, want := range map[string]string{
		"www.youtube.com": "youtube.com", ".youtube.com": "youtube.com", "news.bbc.co.uk": "bbc.co.uk",
		"www.zdf.de": "zdf.de", ".zdf.de": "zdf.de", "www.ok.ru": "ok.ru", "a.b.com.br": "b.com.br", "a.b.example.org": "example.org",
	} {
		if got := SiteOf(in); got != want {
			t.Errorf("%s: %q, not %q", in, got, want)
		}
	}
}

// The extension and the program must mean the same site, or the program
// does not find what the extension saved.
func TestSiteListIsTheExtensions(t *testing.T) {
	b, err := os.ReadFile("../../extension/src/cookies.js")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`const second = new Set\(\[(.*)\]\);`).FindSubmatch(b)
	if m == nil {
		t.Fatal("the list of the extension was not found")
	}
	words := strings.Split(strings.ReplaceAll(string(m[1]), `"`, ""), ", ")
	for _, w := range words {
		if !secondLevel[w] {
			t.Errorf("%q is only in the extension", w)
		}
	}
	if len(words) != len(secondLevel) {
		t.Errorf("the extension has %d words, the program %d", len(words), len(secondLevel))
	}
}

// The file as the extension writes it for a page with an embedded player,
// up to what each server gets: every host its own cookies, no other's.
func TestCookiesOfTheExtension(t *testing.T) {
	const agent = "Mozilla/5.0 (X11; Linux x86_64; rv:150.0) Gecko/20100101 Firefox/150.0"
	text := "# Netscape HTTP Cookie File\n# The login of zdf.de, player.example for CryptCentral. Like a password: keep it secret, delete it after loading.\n" +
		"# User-Agent: " + agent + "\n" +
		"#HttpOnly_.zdf.de\tTRUE\t/\tTRUE\t4102444800\tlogin\tportal\n" +
		"#HttpOnly_embed.player.example\tFALSE\t/\tTRUE\t0\tcf_clearance\tpass\n"
	if got := CookieAgent(text); got != agent {
		t.Errorf("agent %q", got)
	}
	kept := map[string]string{}
	for site, lines := range ParseCookies(text) {
		kept[site] = strings.Join(lines, "\n")
	}
	if len(kept) != 2 || kept["zdf.de"] == "" || kept["player.example"] == "" {
		t.Fatalf("sites: %v", kept)
	}
	file := CookieFile(kept)
	for link, want := range map[string]string{
		"https://www.zdf.de/film": "login=portal", "https://embed.player.example/e/1": "cf_clearance=pass",
		"https://cdn.player.example/v.mp4": "", "https://other.example/": "",
	} {
		u, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		if got := cookiesFor(file, u, time.Now()); got != want {
			t.Errorf("%s: %q, not %q", link, got, want)
		}
	}
}
