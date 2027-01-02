// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"fmt"
	"html"
	"net/http"
	"strings"

	"github.com/burnersen/CryptCentral/internal/userr"
)

// The door: what a browser sees that came without the key, for example
// because the user typed the address into another browser than the one
// the program opens. With the master password it gets the key and a
// session, and the page opens as usual.
//
// The door is a page of its own, without script, in the language of the
// browser. It is only there once a master password exists: choosing the
// first one stays with the browser the program opened.

const doorMaxBody = 4 << 10 // a password, not more

// door answers a request without the key: r is nil for the bare page,
// else it is the posted form.
func (s *Server) door(w http.ResponseWriter, r *http.Request) {
	if r == nil {
		doorPage(w, nil, s.app.HasKeyring(), "")
		return
	}
	de := germanBrowser(r)
	if !s.guard.sameOrigin(r) {
		s.log.Warn("door: a form from another site was refused", "origin", r.Header.Get("Origin"))
		doorPage(w, r, s.app.HasKeyring(), pick(de, "This form must be sent from this page.", "Dieses Formular muss von dieser Seite kommen."))
		return
	}
	if !s.app.HasKeyring() {
		doorPage(w, r, false, "")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, doorMaxBody)
	if err := r.ParseForm(); err != nil {
		doorPage(w, r, true, pick(de, "The request is not valid.", "Die Anfrage ist ungültig."))
		return
	}
	if err := s.tryMaster(r, func() error { return s.app.Unlock(r.PostFormValue("password")) }); err != nil {
		if ue, ok := userr.As(err); ok && ue.Status == http.StatusTooManyRequests {
			doorPage(w, r, true, fmt.Sprintf(pick(de, "Too many wrong tries. Wait %s seconds, then try again.", "Zu viele falsche Versuche. Warte %s Sekunden und versuche es dann noch einmal."), ue.Args["seconds"]))
			return
		}
		if userr.Status(err) == http.StatusUnauthorized {
			s.log.Warn("wrong master password at the door")
			doorPage(w, r, true, pick(de, "Wrong master password. Check the keyboard layout and Caps Lock.", "Falsches Masterpasswort. Prüfe Tastaturbelegung und Feststelltaste."))
			return
		}
		s.log.Warn("door: unlock failed", "err", err)
		doorPage(w, r, true, pick(de, "The keyring could not be opened. The log has the details.", "Der Schlüsselbund ließ sich nicht öffnen. Details stehen im Log."))
		return
	}
	if err := s.startOwner(w, false); err != nil {
		s.log.Error("door: session", "err", err)
		doorPage(w, r, true, pick(de, "Something went wrong. The log has the details.", "Etwas ist schiefgegangen. Details stehen im Log."))
		return
	}
	s.guard.setCookie(w)
	s.log.Info("page opened with the master password at the door")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func pick(de bool, en, german string) string {
	if de {
		return german
	}
	return en
}

// germanBrowser: the language the page chose before (its cookie), else
// the browser's first language.
func germanBrowser(r *http.Request) bool {
	if r == nil {
		return false
	}
	if c, err := r.Cookie(langCookie); err == nil && (c.Value == "de" || c.Value == "en") {
		return c.Value == "de"
	}
	return strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "de")
}

// doorPage shows the door. r may be nil (then English and German both
// show where to find the link).
func doorPage(w http.ResponseWriter, r *http.Request, canAsk bool, problem string) {
	de := germanBrowser(r)
	if r == nil {
		de = false
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	// Not no-referrer: with it browsers send "Origin: null" with the form,
	// and the door could not tell this page from another site.
	h.Set("Referrer-Policy", "same-origin")
	// Nothing but this page's own style; the form goes only to here.
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.WriteHeader(http.StatusForbidden)

	lang := pick(de, "en", "de")
	var b strings.Builder
	fmt.Fprintf(&b, `<!DOCTYPE html><html lang="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark"><title>CryptCentral</title>%s%s</head><body><main><h1>CryptCentral</h1>`, lang, iconLinks, doorStyle)
	if canAsk {
		b.WriteString(`<form method="post" action="/door">`)
		fmt.Fprintf(&b, `<p>%s</p>`, html.EscapeString(pick(de, "This browser does not know the program yet. Enter the master password to open the page here.", "Dieser Browser kennt das Programm noch nicht. Gib das Masterpasswort ein, um die Seite hier zu öffnen.")))
		if problem != "" {
			fmt.Fprintf(&b, `<p class="bad" role="alert">%s</p>`, html.EscapeString(problem))
		}
		fmt.Fprintf(&b, `<label>%s<input type="password" name="password" autocomplete="current-password" autofocus required></label><button type="submit">%s</button></form>`,
			html.EscapeString(pick(de, "Master password", "Masterpasswort")), html.EscapeString(pick(de, "Open", "Öffnen")))
		fmt.Fprintf(&b, `<p class="hint">%s</p>`, html.EscapeString(pick(de,
			"The browser keeps this for 400 days. Which browser the program opens is chosen in its settings, or right-click the tray icon: Open in.",
			"Der Browser merkt sich das 400 Tage. Welchen Browser das Programm öffnet, stellst du in den Einstellungen ein, oder per Rechtsklick aufs Tray-Symbol: Öffnen in.")))
	} else {
		if problem != "" {
			fmt.Fprintf(&b, `<p class="bad" role="alert">%s</p>`, html.EscapeString(problem))
		}
		b.WriteString(`<p>Open the page with the link the program shows, or start the program again: it opens the page itself.</p>`)
		b.WriteString(`<p lang="de">Öffne die Seite über den Link, den das Programm anzeigt, oder starte das Programm neu: Es öffnet die Seite selbst.</p>`)
	}
	b.WriteString(`</main></body></html>`)
	_, _ = w.Write([]byte(b.String())) // ignore: the connection may be gone
}

// doorStyle follows the house style (kit 13) in a few lines: the page's
// own style sheet is behind the key.
const doorStyle = `<style>
:root{--bg:#f3f5f9;--fg:#1b2333;--muted:#5b6578;--card:#fff;--border:#dde3ee;--navy:#1c3f78;--on-navy:#fff;--danger:#b3261e}
@media (prefers-color-scheme: dark){:root{--bg:#0f1522;--fg:#e7ecf5;--muted:#9aa6bd;--card:#182133;--border:#2a3650;--navy:#4d7cc7;--danger:#ff8a80}}
body{margin:0;min-height:100vh;display:grid;place-items:center;background:var(--bg);color:var(--fg);font:16px/1.5 "Segoe UI Variable Text","Segoe UI",system-ui,-apple-system,Roboto,Arial,sans-serif}
main{background:var(--card);border:1px solid var(--border);border-radius:14px;padding:28px;max-width:420px;width:calc(100% - 48px);box-sizing:border-box}
h1{margin:0 0 12px;font-size:1.3em;color:var(--navy)}
label{display:block;font-weight:600;margin:16px 0}
input{display:block;width:100%;box-sizing:border-box;margin-top:6px;padding:10px;border:1px solid var(--border);border-radius:9px;background:var(--bg);color:var(--fg);font:inherit}
button{padding:10px 18px;border:0;border-radius:9px;background:var(--navy);color:var(--on-navy);font:inherit;font-weight:600;cursor:pointer}
.hint{color:var(--muted);font-size:.9em;margin-top:20px}
.bad{color:var(--danger);font-weight:600}
</style>`
