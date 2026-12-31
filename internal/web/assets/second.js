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
        h("div", { class: "row" }, h("button", { type: "button", class: "primary", text: T("Switch on"), onclick: () => begin(res, open) })));
    }
    openDialog([
      h("h2", { text: T("Sign-in and security") }),
      h("h3", { text: T("Second step (2FA)") }),
      ...more,
      h("h3", { text: T("Passkeys") }),
      passkeys(res),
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
    const ok = h("button", { type: "submit", class: "primary", text: T("Next") });
    openDialog(form(ok, async () => scan(await post("/api/second", { what: "begin", password: pw.value }), done, quit),
      h("h2", { text: T("Switch on 2FA") }),
      quit ? h("p", { class: "note", text: T("The owner of the program wants a second step for this account. It takes a minute.") }) : null,
      h("p", { class: "muted", text: T("You need an app for codes on your phone, for example Passwords on the iPhone or Google Authenticator.") }),
      field(res.owner ? T("Master password") : T("Password"), pw),
      res.owner ? null : h("p", { class: "hint", text: T("Video players such as Infuse need a streaming password afterwards; the password of the account no longer works there.") }),
      buttons(quit ? ghost(T("Sign out"), quit) : ghost(T("Back"), done), ok)));
  }

  // scan shows the QR code and its text, made by the program or the user's
  // own (own), and asks for the number of the app: only then 2FA is on.
  function scan(a, done, quit, own) {
    const code = codeField();
    const ok = h("button", { type: "submit", class: "primary", text: T("Confirm") });
    openDialog(form(ok, async () => codes((await post("/api/second", { what: "on", code: code.value })).codes, done),
      h("h2", { text: T("Switch on 2FA") }),
      own
        ? h("p", { class: "ok-box", text: T("Your own code is taken. If it is in your app already, just confirm with the number below.") })
        : h("p", { text: T("Scan the QR code with the app on your phone, or type the text into it.") }),
      h("img", { class: "qr", src: "data:image/svg+xml," + encodeURIComponent(a.picture), alt: T("QR code for the app") }),
      h("div", { class: "copyrow" }, h("p", { class: "mono selectable grow", text: a.secret.replace(/(.{4})(?=.)/g, "$1 ") }), copyButton(a.secret)),
      h("p", { class: "center" }, h("a", { class: "button ghost", href: a.link, text: T("Open in the app on this device") })),
      h("p", { class: "center" }, own
        ? ghost(T("Have a new one made instead"), async () => {
          try { scan(await post("/api/second", { what: "own", was: a.secret }), done, quit); } catch (err) { toast(T(err.msg, err.args), true); }
        })
        : ghost(T("Use my own QR code or text (optional)"), () => ownCode(a, done, quit))),
      field(T("The number your app shows now"), code),
      buttons(quit ? ghost(T("Sign out"), quit) : ghost(T("Back"), done), ok)));
    if (own) code.focus();
  }

  // ownCode takes the user's own code in place of the one of a (0.57): one
  // entry in the app then serves several programs.
  function ownCode(a, done, quit) {
    const text = h("input", { type: "text", class: "mono", autocomplete: "off", autocapitalize: "characters", spellcheck: "false", maxlength: "600", required: true });
    const file = h("input", { type: "file", accept: "image/*", hidden: true });
    const errBox = h("div", { class: "error-box", hidden: true });
    const ok = h("button", { type: "submit", class: "primary", text: T("Take it") });
    const pick = ghost(T("Choose a picture with the QR code"), () => file.click());
    const send = (button, what) => busy(button, T("Checking …"), async () => {
      showError(errBox, null);
      try { scan(await post("/api/second", { what: "own", was: a.secret, ...await what() }), done, quit, true); } catch (err) { showError(errBox, err); }
    });
    file.onchange = () => {
      const f = file.files[0];
      file.value = "";
      if (f) send(pick, async () => ({ picture: await small(f) }));
    };
    openDialog(h("form", { onsubmit: (e) => { e.preventDefault(); send(ok, async () => ({ secret: text.value.trim() })); } },
      h("h2", { text: T("Your own QR code or text") }),
      h("p", { class: "muted", text: T("Take the one you use in another program already, then one entry in your app is enough for both. Or make a text up.") }),
      h("p", {}, pick), file,
      field(T("Or the text"), text, T("At least 16 characters (best 16 or 32), only the letters A to Z and the digits 2 to 7.")),
      h("p", { class: "hint", text: T("Mind: whoever knows or guesses it has the numbers of every program that uses it.") }),
      errBox,
      buttons(ghost(T("Back"), () => scan(a, done, quit)), ok)));
  }

  // small gives a picture as a JPEG of 1200 pixels at most, in base64.
  async function small(f) {
    const img = new Image();
    try {
      img.src = await new Promise((ok, no) => { const r = new FileReader(); r.onload = () => ok(r.result); r.onerror = no; r.readAsDataURL(f); });
      await img.decode();
    } catch (err) {
      throw { msg: "This picture cannot be read.", hint: "Take a photo or a picture of the screen, as JPEG or PNG." };
    }
    const by = Math.min(1, 1200 / Math.max(img.naturalWidth, img.naturalHeight));
    const c = h("canvas", { width: Math.max(1, Math.round(img.naturalWidth * by)), height: Math.max(1, Math.round(img.naturalHeight * by)) });
    const ctx = c.getContext("2d");
    ctx.fillStyle = "#fff"; // where it is transparent
    ctx.fillRect(0, 0, c.width, c.height);
    ctx.drawImage(img, 0, 0, c.width, c.height);
    return c.toDataURL("image/jpeg", 0.85).split(",")[1];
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

  // ---------- passkeys (0.59) ----------

  const canPasskey = () => !!(window.PublicKeyCredential && navigator.credentials);
  const bytes = (text) => Uint8Array.from(atob(text.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
  const base64 = (buffer) => btoa(Array.from(new Uint8Array(buffer), (b) => String.fromCharCode(b)).join(""));

  // ask lets the device do its part; null when the user closed its window.
  async function ask(what) {
    try { return await what(); } catch (err) {
      if (err.name === "NotAllowedError" || err.name === "AbortError") return null;
      if (err.name === "InvalidStateError") throw { msg: "This device has a passkey for this already.", hint: "It is in the list." };
      throw { msg: "The device could not do that.", hint: "Check that Face ID, the fingerprint or a screen lock is set up on it, then try again." };
    }
  }

  // passkeySignIn says whether somebody came in.
  async function passkeySignIn() {
    const q = await post("/api/passkey", {});
    const c = await ask(() => navigator.credentials.get({ publicKey: { challenge: bytes(q.challenge), rpId: q.host, userVerification: "required", timeout: q.timeout } }));
    if (!c) return false;
    const a = c.response;
    await post("/api/passkey", { challenge: q.challenge, answer: { id: c.id, client: base64(a.clientDataJSON), data: base64(a.authenticatorData), signature: base64(a.signature) } });
    return true;
  }

  function thisDevice() {
    const ua = navigator.userAgent;
    const known = [[/iPhone/, "iPhone"], [/iPad/, "iPad"], [/Android/, "Android"], [/Windows/, "Windows"], [/Mac/, navigator.maxTouchPoints > 1 ? "iPad" : "Mac"], [/Linux/, "Linux"]].find(([re]) => re.test(ua));
    return known ? known[1] : "";
  }

  // passkeys is the part of the dialog about them.
  function passkeys(res) {
    const box = h("div", { class: "passkeys" });
    box.append(h("p", { class: "muted", text: T("Sign in with Face ID, your fingerprint or Windows Hello, without a password and a code. A fake page gets nothing it could use. The password stays as the other way in.") }));
    if (res.passkeys.length) box.append(h("ul", { class: "list" }, res.passkeys.map((p) => h("li", {},
      h("span", { class: "grow" }, h("span", { text: p.name }), h("span", { class: "hint", text: [
        T("for {host}", { host: p.host }), p.used ? T("last used on {day}", { day: day(p.used) }) : T("not used yet")].join(", ") })),
      ghost(T("Delete"), async () => {
        const yes = await confirmDialog(T("Delete the passkey {name}?", { name: p.name }), T("Nobody signs in with it any more, and every other device has to sign in again. Then delete it on the device too, among its passwords."), T("Delete"), true);
        if (yes) {
          try { await post("/api/passkeys", { what: "remove", id: p.id }); toast(T("Deleted.")); } catch (err) { toast(T(err.msg, err.args), true); }
        }
        open();
      }, "danger-text")))));
    if (!res.host) box.append(h("p", { class: "note", text: T("Passkeys are made on the device that will use them, at the address of the server with https://, not on this page.") }));
    else if (!canPasskey()) box.append(h("p", { class: "note", text: T("This browser knows no passkeys.") }));
    else box.append(h("div", { class: "row" }, ghost(T("Set up a passkey on this device"), () => newPasskey(res))));
    return box;
  }

  // newPasskey asks for the password (and the code) once more, then for the
  // face or finger: a passkey opens the door without them from then on.
  function newPasskey(res) {
    const name = h("input", { type: "text", autocomplete: "off", spellcheck: "false", maxlength: "60", required: true, value: thisDevice() });
    const pw = password(), code = codeField();
    const ok = h("button", { type: "submit", class: "primary", text: T("Next") });
    openDialog(form(ok, async () => {
      const q = await post("/api/passkeys", { what: "begin", password: pw.value, code: code.value });
      ready(q, name.value.trim());
    },
      h("h2", { text: T("Set up a passkey") }),
      field(T("Name of the device"), name),
      field(res.owner ? T("Master password") : T("Password"), pw),
      res.step.on ? field(T("Code of the app, or a spare code"), code) : null,
      buttons(ghost(T("Back"), open), ok)));
  }

  // ready waits for one more tap: Safari shows Face ID only right after one.
  function ready(q, name) {
    const ok = h("button", { type: "submit", class: "primary", text: T("Continue with Face ID, fingerprint or Hello") });
    openDialog(form(ok, async () => {
      const c = await ask(() => navigator.credentials.create({ publicKey: {
        challenge: bytes(q.challenge), rp: { id: q.host, name: "CryptBridge-v2" },
        user: { id: bytes(q.user), name: q.name, displayName: q.name },
        pubKeyCredParams: q.algorithms.map((alg) => ({ type: "public-key", alg })),
        excludeCredentials: q.exclude.map((id) => ({ type: "public-key", id: bytes(id) })),
        authenticatorSelection: { residentKey: "required", requireResidentKey: true, userVerification: "required" },
        attestation: "none", timeout: q.timeout,
      } }));
      if (!c) return;
      const a = c.response, key = a.getPublicKey && a.getPublicKey();
      if (!key) throw { msg: "This browser knows no passkeys.", hint: "Update it, or take another one." };
      await post("/api/passkeys", { what: "add", challenge: q.challenge, name, answer: { id: c.id, client: base64(a.clientDataJSON), data: base64(a.getAuthenticatorData()), key: base64(key) } });
      toast(T("Done. Next time tap \"Sign in with a passkey\"."));
      open();
    },
      h("h2", { text: T("Set up a passkey") }),
      h("p", { text: T("Your device now asks for your face, your finger or its code. That stays on the device, the server only gets a key to check it with.") }),
      buttons(ghost(T("Back"), open), ok)));
  }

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

  return { open, must, players, canPasskey, passkeySignIn };
})();
