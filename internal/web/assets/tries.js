// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The card on the start page when somebody tries to get in from another
// device (0.66, tallies.go). Nobody is blocked for it: it says what happened
// and what to do, if anything.
"use strict";

const Tries = (() => {
  const { h, post } = UI;
  let asked = 0; // only the newest answer counts

  // show asks the program and fills box; until closes the notice made then.
  async function show(box, owner, until) {
    const mine = ++asked;
    let a;
    try { a = await post("/api/tries", until ? { until } : {}); } catch (err) { return; } // the card is not worth a message
    if (mine !== asked) return;
    box.hidden = !a.notice;
    if (a.notice) box.replaceChildren(card(box, owner, a));
  }

  function card(box, owner, a) {
    const n = a.notice, bad = !!(n.in || n.coded);
    const time = (unix) => UI.dateTime(new Date(unix * 1000).toISOString());
    const names = a.names || [];
    let title;
    const says = [], buttons = [];
    const button = (text, onclick) => buttons.push(h("button", { type: "button", class: "primary", text, onclick }));
    if (bad) {
      title = n.in ? T("Somebody had the right password after many wrong tries.") : T("Somebody had the right password, but not the code.");
      says.push(T("Last on {when}.", { when: time(n.in || n.coded) }));
      if (owner && a.master) says.push(T("It was the master password."));
      if (names.length) says.push(T("It was the password of: {names}.", { names: names.join(", ") }));
      says.push(owner ? T("Was that you or the person it belongs to? Then all is well. If not, change the password now.")
        : T("Was that you? Then all is well. If not, ask the owner for a new password now."));
      if (owner && a.master) button(T("Settings"), () => Dialogs.settings());
      if (names.length) button(T("Accounts"), () => Dialogs.accounts());
    } else {
      title = T("{n} wrong tries to sign in since {when}.", { n: n.wrong, when: time(n.since) });
      if (n.own) says.push(T("All of them came from your own connection or home network. Most likely somebody mistyped, or a device still has an old password."));
      else {
        says.push(n.places > 1 ? T("They came from {n} connections, and all of them were wrong.", { n: n.places }) : T("They came from one connection, and all of them were wrong."));
        says.push(a.advise ? T("That is common on the internet. With the second step (2FA) a guessed password alone would not be enough either.") : T("That is common on the internet. You need not do anything."));
        if (a.advise) button(T("Sign-in and security"), () => Second.open());
      }
    }
    return h("div", { class: "card tries" + (bad ? " bad" : ""), role: "status" },
      h("h2", { text: title }), h("p", { text: says.join(" ") }),
      h("div", { class: "row" }, ...buttons,
        h("button", { type: "button", class: "ghost", text: T("Got it"), onclick: () => show(box, owner, n.until) })));
  }

  return { show };
})();
