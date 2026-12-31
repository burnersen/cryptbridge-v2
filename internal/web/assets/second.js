// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// Sign-in and security (0.55): the second step (2FA) of the owner and of
// every account, and the streaming passwords for video players. The list of
// streaming passwords is also in the owner's dialog of each account
// (dialogs.js).
"use strict";

const Second = (() => {
  const { h, get, post, showError, toast, openDialog, closeDialog, confirmDialog, busy } = UI;

  const field = (label, input, hint) => h("label", { class: "field" }, h("span", { text: label }), input, hint ? h("span", { class: "hint", text: hint }) : null);
  const buttons = (...b) => h("div", { class: "dialog-buttons" }, ...b);
  const ghost = (text, onclick, more) => h("button", { type: "button", class: "ghost" + (more ? " " + more : ""), text, onclick });
  const password = () => h("input", { type: "password", autocomplete: "current-password", required: true });
  const codeField = () => h("input", { type: "text", inputmode: "numeric", autocomplete: "one-time-code", spellcheck: "false", maxlength: "20", required: true, class: "mono" });
  const day = (unix) => UI.date(new Date(unix * 1000).toISOString());

  function copyButton(text) {
    return ghost(T("Copy"), async (e) => {
      try {
        await navigator.clipboard.writeText(text);
        toast(T("Copied."));
      } catch (err) { // http in the home network has no clipboard: mark it to copy by hand
        const box = e.target.closest(".copyrow, .codes-box").querySelector(".selectable");
        const range = document.createRange();
        range.selectNodeContents(box);
        getSelection().removeAllRanges();
        getSelection().addRange(range);
      }
    });
  }

  // A form with an error box: send() runs busy, its error is shown.
  function form(ok, send, ...inside) {
    const errBox = h("div", { class: "error-box", hidden: true });
    return h("form", { onsubmit: (e) => {
      e.preventDefault();
      busy(ok, T("Checking …"), async () => {
        showError(errBox, null);
        try { await send(); } catch (err) { showError(errBox, err); }
      });
    } }, ...inside.slice(0, -1), errBox, inside[inside.length - 1]);
  }

  // ---------- the dialog of the menu ----------

  async function open() {
    let res;
    try { res = await get("/api/second"); } catch (err) { toast(T(err.msg, err.args), true); return; }
    const s = res.step;
    const more = [];
    if (s.on) {
      more.push(
        h("p", { class: "ok-box", text: T("It is on. Signing in also asks for a code of your app.") }),
        h("p", { class: "hint", text: T("Spare codes left: {n}.", { n: s.spare }) + (s.remembered ? " " + T("Remembered devices that are not asked for a code: {n}.", { n: s.remembered }) : "") }),
        h("div", { class: "row" },
          ghost(T("New spare codes"), () => confirmStep(res, "spare")),
          s.remembered ? ghost(T("Forget the devices"), forget) : null,
          s.must ? null : ghost(T("Switch off"), () => confirmStep(res, "off"), "danger-text")),
        s.must ? h("p", { class: "hint", text: T("The owner of the program wants a second step for this account.") }) : null);
    } else if (res.owner && !res.far) {
      more.push(h("p", { class: "note", text: T("Not needed here: the master password works on this computer only, nobody can sign in with it from another device.") }));
    } else {
      more.push(
        h("p", { class: "muted", text: T("It is off. When it is on, a stolen password alone lets nobody in: signing in also asks for a code of an app on your phone, for example Passwords on the iPhone or Google Authenticator.") }),
        res.owner ? h("p", { class: "hint", text: T("At the computer itself the master password alone stays enough. There you can also switch it off when the phone is gone.") }) : null,
        h("div", { class: "row" }, h("button", { type: "button", class: "primary", text: T("Set up"), onclick: () => begin(res, open) })));
    }
    openDialog([
      h("h2", { text: T("Sign-in and security") }),
      h("h3", { text: T("Second step (2FA)") }),
      ...more,
      h("h3", { text: T("Streaming passwords") }),
      res.owner
        ? h("p", { class: "muted", text: T("For Infuse and other video players. They belong to an account: open it under Accounts for other devices.") })
        : players(res.players, "", s.on, open),
      buttons(ghost(T("Close"), closeDialog)),
    ]);
  }

  async function forget() {
    try { await post("/api/second", { what: "forget" }); toast(T("Every device is asked for a code again.")); } catch (err) { toast(T(err.msg, err.args), true); }
    open();
  }

  // Switching off and new spare codes: the password and a code. The owner
  // at the computer itself needs no code.
  function confirmStep(res, what) {
    const pw = password(), code = codeField(), here = res.owner && res.here;
    const ok = h("button", { type: "submit", class: "primary" + (what === "off" ? " danger-bg" : ""), text: what === "off" ? T("Switch off") : T("New spare codes") });
    openDialog(form(ok, async () => {
      const r = await post("/api/second", { what, password: pw.value, code: code.value });
      if (what === "spare") { codes(r.codes, open); return; }
      toast(T("The second step is off."));
      open();
    },
      h("h2", { text: what === "off" ? T("Switch off the second step") : T("New spare codes") }),
      what === "off" ? h("p", { class: "muted", text: T("The password alone is enough again, also for whoever steals it.") }) : h("p", { class: "muted", text: T("The spare codes from before stop working.") }),
      field(res.owner ? T("Master password") : T("Password"), pw),
      here ? null : field(T("Code of the app, or a spare code"), code),
      buttons(ghost(T("Back"), open), ok)));
  }

  // ---------- setting it up: password, picture and first code, spare codes ----------

  // done runs at the end; quit, only when the step is a duty, replaces Back.
  function begin(res, done, quit) {
    const pw = password();
    // One key for several programs, so the app has one entry for all (0.56).
    const own = h("input", { type: "text", class: "mono", autocomplete: "off", autocapitalize: "characters", spellcheck: "false", maxlength: "600" });
    const ok = h("button", { type: "submit", class: "primary", text: T("Next") });
    openDialog(form(ok, async () => scan(await post("/api/second", { what: "begin", password: pw.value, secret: own.value.trim() }), done, quit, !!own.value.trim()),
      h("h2", { text: T("Set up the second step") }),
      quit ? h("p", { class: "note", text: T("The owner of the program wants a second step for this account. It takes a minute.") }) : null,
      h("p", { class: "muted", text: T("You need an app for codes on your phone, for example Passwords on the iPhone or Google Authenticator.") }),
      field(res.owner ? T("Master password") : T("Password"), pw),
      h("details", {}, h("summary", { text: T("Choose the key myself (optional)") }),
        h("p", { class: "hint", text: T("The app makes the six digits out of this key. Make one up, or take the one you use elsewhere already (its otpauth link works too): then the same codes work here. At least 16 characters (best 16 or 32), only the letters A to Z and the digits 2 to 7.") }),
        field(T("Your key"), own),
        h("p", { class: "hint", text: T("Mind: whoever knows or guesses the key has the codes of every program that uses it.") })),
      res.owner ? null : h("p", { class: "hint", text: T("Video players such as Infuse need a streaming password afterwards; the password of the account no longer works there.") }),
      buttons(quit ? ghost(T("Sign out"), quit) : ghost(T("Back"), done), ok)));
  }

  // own: the key is most likely in the app already, so the picture is folded.
  function scan(a, done, quit, own) {
    const code = codeField();
    const ok = h("button", { type: "submit", class: "primary", text: T("Switch on") });
    const picture = [
      h("img", { class: "qr", src: "data:image/svg+xml," + encodeURIComponent(a.picture), alt: T("QR code for the app") }),
      h("p", { class: "center" }, h("a", { class: "button ghost", href: a.link, text: T("Open in the app on this device") })),
    ];
    openDialog(form(ok, async () => codes((await post("/api/second", { what: "on", code: code.value })).codes, done),
      h("h2", { text: T("Set up the second step") }),
      ...(own ? [
        h("p", { text: T("Your key is taken. Type the code your app shows for it now.") }),
        h("details", {}, h("summary", { text: T("Not in the app yet?") }), ...picture),
      ] : [
        h("p", { text: T("Scan the picture with the app on your phone. If this is that phone, tap the button instead.") }),
        ...picture,
        h("details", {}, h("summary", { text: T("Or type this key into the app") }),
          h("div", { class: "copyrow" }, h("p", { class: "mono selectable grow", text: a.secret.replace(/(.{4})(?=.)/g, "$1 ") }), copyButton(a.secret))),
      ]),
      field(T("The code the app shows now"), code),
      buttons(quit ? ghost(T("Sign out"), quit) : ghost(T("Back"), done), ok)));
    code.focus();
  }

  function codes(list, done) {
    openDialog([
      h("h2", { text: T("Your spare codes") }),
      h("p", { text: T("Each works once in place of a code of the app, for example when the phone is gone. Keep them somewhere safe, not only on the phone. They are shown only now.") }),
      h("div", { class: "codes-box" }, h("p", { class: "mono selectable codes", text: list.join("\n") }), copyButton(list.join("\n"))),
      buttons(h("button", { type: "button", class: "primary", text: T("I have kept them"), onclick: done })),
    ]);
  }

  // must is for an account that has to set it up before it gets anything:
  // leaving means signing out.
  function must(done, quit) { begin({}, done, quit); }

  // ---------- streaming passwords ----------

  // players is the list with what can be done; account names it for the
  // owner ("": the own ones), again shows the dialog around it anew.
  function players(list, account, step, again) {
    const box = h("div", { class: "players" });
    box.append(h("p", { class: "hint", text: step
      ? T("For video players such as Infuse, one for each device. They only read, never on this page. With the second step on, players get in with these alone.")
      : T("For video players such as Infuse, one for each device. They only read, never on this page.") }));
    if (list.length) box.append(h("ul", { class: "list" }, list.map((p) => h("li", {},
      h("span", { class: "grow" }, h("span", { text: p.name }), h("span", { class: "hint", text: about(p) })),
      ghost(T("Delete"), async () => {
        const yes = await confirmDialog(T("Delete the streaming password {name}?", { name: p.name }), T("The device that uses it gets in no more."), T("Delete"), true);
        if (yes) {
          try { await post("/api/players/remove", { account, id: p.id }); toast(T("Deleted.")); } catch (err) { toast(T(err.msg, err.args), true); }
        }
        again();
      }, "danger-text")))));
    box.append(h("div", { class: "row" }, ghost(T("New streaming password"), () => newPlayer(account, again))));
    return box;
  }

  function about(p) {
    const parts = [p.ended ? T("Expired on {day}", { day: day(p.expires) }) : p.expires ? T("Valid until {day}", { day: day(p.expires) }) : T("Valid until you delete it")];
    parts.push(p.used ? T("last used on {day}", { day: day(p.used) }) : T("not used yet"));
    return parts.join(", ");
  }

  function newPlayer(account, again) {
    const name = h("input", { type: "text", autocomplete: "off", spellcheck: "false", maxlength: "40", required: true, placeholder: T("for example Apple TV") });
    const days = h("select", {}, [["0", T("Until I delete it")], ["1", T("1 day")], ["7", T("1 week")], ["30", T("1 month")], ["365", T("1 year")]].map(([value, text]) => h("option", { value, text })));
    const ok = h("button", { type: "submit", class: "primary", text: T("Create") });
    openDialog(form(ok, async () => {
      const r = await post("/api/players/add", { account, name: name.value.trim(), days: Number(days.value) });
      openDialog([
        h("h2", { text: T("Streaming password for {name}", { name: name.value.trim() }) }),
        h("p", { text: T("Type it into the video player, with the name of the account. The dashes may be left out. It is shown only now.") }),
        h("div", { class: "copyrow" }, h("p", { class: "mono selectable grow player-password", text: r.password }), copyButton(r.password)),
        buttons(h("button", { type: "button", class: "primary", text: T("Done"), onclick: again })),
      ]);
    },
      h("h2", { text: T("New streaming password") }),
      field(T("Device"), name),
      field(T("Valid"), days),
      buttons(ghost(T("Back"), again), ok)));
  }

  return { open, must, players };
})();
