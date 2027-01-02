// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The popup: the cookies of the site in the current tab as cookies.txt,
// saved as a file or copied, for "Portal logins" in CryptCentral. Nothing
// is sent anywhere: the user carries the file over. A player embedded from
// another site has cookies of its own; it is listed with a tick, set where
// a player was really seen, so nobody hands over a login without seeing it.
//
// The cookies are read as soon as the popup opens, so a click only saves or
// copies text that is already there. Asking for access at the click did not
// work: the browser's question closes the popup, and with it the click.
// Access to the sites is given at install (host_permissions); only if the
// user took it away is there a button that asks for it again. Every error
// is shown in the popup, and the text is always there to copy by hand.
"use strict";

(function () {
  const api = globalThis.browser || globalThis.chrome;
  const $ = (id) => document.getElementById(id);
  const t = (key, ...args) => api.i18n.getMessage(key, args.map(String)) || key;
  let site = "";
  let tab = null;
  let got = null;
  let own = [];
  let players = [];

  function show(text, bad) {
    $("result").textContent = text;
    $("result").classList.toggle("bad", !!bad);
    $("result").hidden = false;
  }
  function failed(e) {
    show(t("failed", (e && e.message) || e), true);
  }
  window.addEventListener("error", (e) => failed(e.error || e.message));
  window.addEventListener("unhandledrejection", (e) => failed(e.reason));

  // http and https each: Chrome does not count *:// as part of
  // http://*/* and https://*/*, and refused the old question with it.
  function origins() {
    const o = [];
    for (const s of ["http", "https"]) o.push(s + "://" + site + "/*", s + "://*." + site + "/*");
    return { origins: o };
  }

  async function load() {
    $("access-part").hidden = true;
    own = await vp.cookiesOf(site, tab, tab.url);
    players = [];
    // The site first, usable at once; a slow page may take its time to say
    // what is in its frames.
    write();
    for (const p of await vp.playersOf(tab, site)) {
      const list = await vp.cookiesOf(p.site, tab, p.url);
      if (list.length) players.push({ site: p.site, list, on: p.player });
    }
    $("players").replaceChildren(...players.map(row));
    $("players-part").hidden = !players.length;
    if (players.length) write();
  }

  // row is the tick of one embedded player.
  function row(p) {
    const box = document.createElement("input");
    box.type = "checkbox";
    box.checked = p.on;
    box.addEventListener("change", () => { p.on = box.checked; write(); });
    const label = document.createElement("label");
    label.append(box, " " + p.site);
    return label;
  }

  // write makes the text from the site and the ticked players.
  function write() {
    const on = players.filter((p) => p.on);
    got = vp.netscape(own.concat(...on.map((p) => p.list)), [site, ...on.map((p) => p.site)].join(", "), navigator.userAgent);
    $("text-part").hidden = $("ready-part").hidden = !got.count;
    if (!got.count) {
      show(t("noCookies"), true);
      return;
    }
    $("text").value = got.text;
    show(t("found", got.count));
  }

  // copyByHand: the old way, for a browser that refuses the clipboard API.
  function copyByHand() {
    $("text").focus();
    $("text").select();
    return document.execCommand("copy");
  }

  $("copy").addEventListener("click", () => {
    if (!got) return;
    // writeText starts in the click itself, before any await.
    let done;
    try {
      done = navigator.clipboard.writeText(got.text);
    } catch (e) {
      done = Promise.reject(e);
    }
    done.then(() => show(t("copied", got.count)), (e) => {
      if (copyByHand()) show(t("copied", got.count));
      else failed(e);
    });
  });

  $("save").addEventListener("click", async () => {
    if (!got) return;
    const name = "cookies-" + site + ".txt";
    const url = URL.createObjectURL(new Blob([got.text], { type: "text/plain" }));
    setTimeout(() => URL.revokeObjectURL(url), 60000);
    try {
      await api.downloads.download({ url, filename: name, saveAs: false, conflictAction: "overwrite" });
      show(t("saved", got.count, name));
    } catch (e) {
      // Without the downloads API: a link with download in the popup.
      try {
        const a = document.createElement("a");
        a.href = url;
        a.download = name;
        document.body.appendChild(a);
        a.click();
        a.remove();
        show(t("saved", got.count, name));
      } catch (e2) {
        failed(e);
      }
    }
  });

  // The request must start in the click itself, before any await.
  $("grant").addEventListener("click", () => {
    api.permissions.request(origins()).then((ok) => (ok ? load() : show(t("noAccess"), true))).catch(failed);
  });

  (async function start() {
    document.documentElement.lang = api.i18n.getUILanguage().slice(0, 2);
    document.querySelectorAll("[data-i18n]").forEach((n) => { n.textContent = t(n.dataset.i18n); });
    [tab] = await api.tabs.query({ active: true, currentWindow: true });
    site = tab && tab.url ? vp.siteOf(tab.url) : "";
    if (!site) {
      $("no-site").hidden = false;
      return;
    }
    $("site-part").hidden = false;
    $("site").textContent = site;
    let allowed = true;
    try {
      allowed = await api.permissions.contains(origins());
    } catch (e) {
      // a browser without the question: try to read and see
    }
    if (allowed) await load();
    else $("access-part").hidden = false;
  })().catch(failed);
})();
