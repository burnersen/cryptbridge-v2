// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Small tools every part of the page uses: building elements (text only
// through textContent, kit 13 G8), calling the program, errors, toasts,
// dialogs, downloads, theme, sizes and times.
"use strict";

const UI = (() => {
  const el = (id) => document.getElementById(id);

  // h("button", { class: "ghost", onclick: fn }, "text", child...)
  function h(tag, attrs, ...children) {
    const e = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs || {})) {
      if (v === undefined || v === null || v === false) continue;
      if (k.startsWith("on") && typeof v === "function") e.addEventListener(k.slice(2), v);
      else if (k === "class") e.className = v;
      else if (k === "text") e.textContent = v;
      else if (v === true) e.setAttribute(k, "");
      else e.setAttribute(k, String(v));
    }
    for (const c of children.flat(Infinity)) {
      if (c === null || c === undefined || c === false) continue;
      e.append(c instanceof Node ? c : document.createTextNode(String(c)));
    }
    return e;
  }

  // An error from the program: { msg, hint, args } with English source texts.
  class ApiError extends Error {
    constructor(status, body) {
      const e = (body && body.error) || {};
      super(e.msg || "Something went wrong.");
      this.status = status;
      this.msg = e.msg || "Something went wrong.";
      this.hint = e.hint || "";
      this.args = e.args || {};
    }
  }

  let onLocked = () => {};

  async function call(method, path, body, signal) {
    const opt = { method, headers: {}, credentials: "same-origin", signal };
    if (body !== undefined) {
      opt.headers["Content-Type"] = "application/json";
      opt.body = JSON.stringify(body);
    }
    let resp;
    try {
      resp = await fetch(path, opt);
    } catch (err) {
      throw new ApiError(0, { error: { msg: "The program does not answer.", hint: "Check that CryptCentral is still running, or start it again." } });
    }
    let data = null;
    try { data = await resp.json(); } catch (err) { data = null; }
    if (!resp.ok) {
      const e = new ApiError(resp.status, data);
      if (resp.status === 401 && path !== "/api/unlock" && path !== "/api/setup" && path !== "/api/vaults/sheet" && path !== "/api/vaults/export" && path !== "/api/master/change" && path !== "/api/account/signin") onLocked();
      throw e;
    }
    return data;
  }
  const get = (path, params, signal) => call("GET", params ? path + "?" + new URLSearchParams(params) : path, undefined, signal);
  const post = (path, body, signal) => call("POST", path, body || {}, signal);

  // Shows an error as the house style wants it: message bold, hint below.
  function showError(box, err) {
    box.replaceChildren();
    if (!err) { box.hidden = true; return; }
    const msg = err.msg || "Something went wrong.";
    box.append(h("p", { class: "msg", text: T(msg, err.args) }));
    if (err.hint) box.append(h("p", { class: "hint", text: T(err.hint, err.args) }));
    box.hidden = false;
    if (!(err instanceof ApiError)) console.error(err);
  }
  const errorBox = (err) => { const b = h("div", { class: "error-box" }); showError(b, err); return b; };
  // patch makes the element old look like fresh and keeps it in the page: a
  // list drawn anew every second would jump back to its top and lose a
  // click whose button is replaced while it is pressed. So nothing in fresh
  // may listen for itself; the list listens and reads data-act. Children
  // with a data-k stay the same element wherever they stand.
  function patch(old, fresh) {
    if (old.nodeType === Node.TEXT_NODE) {
      if (old.data !== fresh.data) old.data = fresh.data;
      return;
    }
    for (const a of [...old.attributes]) if (!fresh.hasAttribute(a.name)) old.removeAttribute(a.name);
    for (const a of fresh.attributes) if (old.getAttribute(a.name) !== a.value) old.setAttribute(a.name, a.value);
    patchChildren(old, fresh);
  }
  function patchChildren(old, fresh) {
    const key = (n) => (n.dataset && n.dataset.k) || "";
    const left = [...old.childNodes];
    const pairs = [...fresh.childNodes].map((f) => {
      const i = left.findIndex((o) => o.nodeName === f.nodeName && key(o) === key(f));
      return [f, i < 0 ? null : left.splice(i, 1)[0]];
    });
    left.forEach((n) => n.remove());
    let at = old.firstChild;
    for (const [f, o] of pairs) {
      if (!o) { old.insertBefore(f, at); continue; }
      if (o === at) at = at.nextSibling; else old.insertBefore(o, at);
      patch(o, f);
    }
  }

  let toastTimer = 0;
  function toast(text, bad) {
    const t = el("toast");
    t.textContent = text;
    t.className = "toast" + (bad ? " bad" : "");
    t.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { t.hidden = true; }, 3200);
  }

  // copyText puts text into the clipboard. Without the clipboard of the
  // browser (plain HTTP in the home network) through a hidden text field;
  // failing that what is shown of it is selected.
  async function copyText(text, shown) {
    try {
      await navigator.clipboard.writeText(text);
      toast(T("Copied."));
      return;
    } catch (err) {
      // no clipboard here: the old way
    }
    const area = h("textarea", { class: "offscreen", readonly: true });
    area.value = text;
    document.body.append(area);
    area.select();
    let done = false;
    try { done = document.execCommand("copy"); } catch (err) { done = false; }
    area.remove();
    if (done) {
      toast(T("Copied."));
      return;
    }
    const range = document.createRange();
    range.selectNodeContents(shown);
    const sel = window.getSelection();
    sel.removeAllRanges();
    sel.addRange(range);
    toast(T("Selected. Copy it with Ctrl+C."), true);
  }

  // With a finger nothing on the page can be marked (style.css, 0.63, the
  // user's wish), so what is there to be taken along, an address, a password
  // of the emergency sheet, is copied by a tap.
  const finger = window.matchMedia("(pointer: coarse)");
  document.addEventListener("click", (ev) => {
    if (!finger.matches || !ev.target.closest) return;
    const value = ev.target.closest(".sheet dd, p.mono.selectable");
    if (value) copyText(value.textContent, value);
  });
  // The menu of the browser for a picture or a link under a finger that
  // stays; in a field it is there for pasting.
  document.addEventListener("contextmenu", (ev) => {
    if (ev.pointerType === "touch" && !(ev.target.closest && ev.target.closest("input, textarea"))) ev.preventDefault();
  });

  // Dialogs: one at a time. open(nodes) shows them, close() ends it.
  let dialogClose = null;
  function openDialog(build, onClose) {
    const d = el("dialog");
    d.replaceChildren(...[].concat(build).filter((x) => x !== null && x !== undefined && x !== false));
    el("overlay").hidden = false;
    dialogClose = onClose || null;
    const first = d.querySelector("input:not([hidden]), select, textarea, button.primary");
    if (first) first.focus();
  }
  function closeDialog() {
    el("overlay").hidden = true;
    el("dialog").replaceChildren();
    const cb = dialogClose;
    dialogClose = null;
    if (cb) cb();
  }
  const dialogOpen = () => !el("overlay").hidden;

  // A question with two buttons; resolves true or false. With no (0.48) the
  // button that changes nothing has a text of its own and is the one in
  // front: for questions a slip of the finger must not answer with yes.
  function confirmDialog(title, text, yes, danger, no) {
    return new Promise((resolve) => {
      let answered = false;
      const done = (v) => { answered = true; closeDialog(); resolve(v); };
      if (no) {
        openDialog([
          h("h2", { text: title }),
          h("p", { text }),
          h("div", { class: "dialog-buttons" },
            h("button", { type: "button", class: "ghost" + (danger ? " danger-text" : ""), onclick: () => done(true), text: yes }),
            h("button", { type: "button", class: "primary", onclick: () => done(false), text: no })),
        ], () => { if (!answered) resolve(false); });
        return;
      }
      openDialog([
        h("h2", { text: title }),
        h("p", { text }),
        h("div", { class: "dialog-buttons" },
          h("button", { type: "button", class: "ghost", onclick: () => done(false), text: T("Cancel") }),
          h("button", { type: "button", class: danger ? "primary danger-bg" : "primary", onclick: () => done(true), text: yes })),
      ], () => { if (!answered) resolve(false); });
    });
  }

  // Runs fn with the button disabled and a busy text; enabled again in
  // every case (kit 13, section 2).
  async function busy(button, text, fn) {
    const old = button.textContent;
    button.disabled = true;
    if (text) button.textContent = text;
    try { return await fn(); } finally { button.disabled = false; button.textContent = old; }
  }

  // ---------- downloads ----------
  //
  // The home screen app of an iPhone or iPad saves a download without
  // asking, or not at all (kit 12, iOS downloads). There a small window
  // hands a short link to Safari, which asks and puts the file into Files
  // > Downloads, or offers the link to copy. Everywhere else, Safari's tab
  // included, the browser downloads as always.
  const APPLE = /iPad|iPhone|iPod/.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
  const appleApp = () => APPLE && (navigator.standalone === true || window.matchMedia("(display-mode: standalone)").matches);

  // download(plain, link, name): plain() gives the usual address, link()
  // the answer of /api/link or of a ZIP with "link" (one file, short
  // life). Both are called only when needed; errors go to a toast.
  async function download(plain, link, name) {
    const app = appleApp();
    let res;
    try {
      res = app ? await link() : { url: await plain() };
    } catch (err) {
      toast(T(err.msg || "Something went wrong.", err.args), true);
      return;
    }
    if (!app) {
      const a = h("a", { href: res.url, download: "" });
      document.body.append(a);
      a.click();
      a.remove();
      return;
    }
    // The address is there before the window opens, so the tap uses it at once.
    const url = new URL(res.url, location.href).href;
    const n = res.minutes || 30;
    const copy = h("button", { type: "button", class: "ghost", text: T("Copy link") });
    copy.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(url);
        closeDialog();
        toast(T("Link copied. Paste it into Safari; it is valid for {n} minutes.", { n }));
      } catch (err) {
        // No clipboard: the link to copy by hand.
        const field = h("textarea", { class: "selectable mono", readonly: true, rows: "4" });
        field.value = url;
        copy.replaceWith(field);
        field.focus();
        field.select();
      }
    });
    openDialog([
      h("h2", { text: T("Download") }),
      h("p", { class: "selectable", text: name }),
      h("p", { class: "hint", text: T("In the app iOS cannot ask where to save a file. Safari can: it asks and puts the file into Files > Downloads.") }),
      h("p", { class: "hint", text: T("The link opens only this file and is valid for {n} minutes. Do not pass it on.", { n }) }),
      h("div", { class: "dialog-buttons" },
        h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Cancel") }),
        copy,
        h("button", {
          type: "button", class: "primary", text: T("Download in Safari"),
          // Safari's own way in, from iOS 17 on: x-safari-https://… (or http in the home network).
          onclick: () => { closeDialog(); location.href = "x-safari-" + url; },
        })),
    ]);
  }

  function size(bytes) {
    if (!(bytes >= 0)) return "";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let i = 0, n = bytes;
    while (n >= 1000 && i < units.length - 1) { n /= 1000; i++; }
    return (i === 0 ? n : n.toFixed(n < 10 ? 1 : 0)) + " " + units[i];
  }
  function date(iso) {
    const d = new Date(iso);
    if (isNaN(d)) return "";
    return d.toLocaleDateString(I18N.lang(), { year: "numeric", month: "2-digit", day: "2-digit" });
  }
  // dateTime: the day and the time of day, for the lists of files.
  function dateTime(iso) {
    const d = new Date(iso);
    if (isNaN(d) || d.getTime() <= 0) return "";
    return d.toLocaleString(I18N.lang(), { year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
  }
  function clock(seconds) {
    const s = Math.max(0, Math.floor(seconds || 0));
    const hh = Math.floor(s / 3600), mm = Math.floor((s % 3600) / 60), ss = s % 60;
    const two = (n) => String(n).padStart(2, "0");
    return hh ? hh + ":" + two(mm) + ":" + two(ss) : mm + ":" + two(ss);
  }

  // Remembered choices of this device. Only known values count; private
  // windows may throw (kit 13, pitfall "remembered view choices").
  function remember(key, value) { try { localStorage.setItem("cc." + key, value); } catch (e) { /* private mode */ } }
  function recall(key, allowed, fallback) {
    let v = null;
    try { v = localStorage.getItem("cc." + key); } catch (e) { v = null; }
    return allowed.includes(v) ? v : fallback;
  }

  // Theme: like the system, light, dark, black. A cookie, so the program
  // paints the first frame right (kit 13, G3).
  const THEMES = ["", "light", "dark", "black"];
  const themeNow = () => document.documentElement.dataset.theme || "";
  const themeName = (t) => ({ light: T("Light"), dark: T("Dark"), black: T("Black") })[t] || T("Like the system");
  function setTheme(t) {
    Look.change({ theme: t }); // look.js: kept with the account, the bar of the browser follows
    showTheme();
  }
  function showTheme() {
    const label = el("theme-label");
    if (label) label.textContent = themeName(themeNow());
    const item = el("menu-theme-name"); // on a phone it is in the menu (0.70)
    if (item) item.textContent = T("Theme: {name}", { name: themeName(themeNow()) });
  }
  function nextTheme() {
    const t = THEMES[(THEMES.indexOf(themeNow()) + 1) % THEMES.length];
    setTheme(t);
    toast(T("Theme: {name}", { name: themeName(t) }));
  }

  // Natural order: "Episode 2" before "Episode 10" (kit 13 pitfall).
  let collator = new Intl.Collator("en", { numeric: true, sensitivity: "base" });
  const compare = (a, b) => collator.compare(a, b) || (a < b ? -1 : a > b ? 1 : 0);
  function setCollatorLang(lang) { collator = new Intl.Collator(lang, { numeric: true, sensitivity: "base" }); }

  // What this page may do: the owner on this computer everything; on
  // another device an account sees only what is ticked for it, and only
  // an administrator changes files. The page sets it after /api/state.
  const mode = { remote: false, change: true };
  function setMode(remote, change) {
    mode.remote = remote;
    mode.change = change;
    document.body.classList.toggle("remote", remote);
    document.body.classList.toggle("watch-only", !change);
  }

  return { patchChildren,
    mode, setMode,
    el, h, call, get, post, ApiError, showError, errorBox, toast, openDialog, closeDialog, dialogOpen,
    confirmDialog, busy, copyText, download, appleApp, size, date, dateTime, clock, remember, recall, setTheme, showTheme, nextTheme, themeNow,
    compare, setCollatorLang, set onLocked(fn) { onLocked = fn; },
  };
})();
