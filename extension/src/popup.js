// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// The popup: the cookies of the site in the current tab as cookies.txt,
// saved as a file or copied, for "Portal logins" in CryptBridge-v2. Nothing
// is sent anywhere: the user carries the file over.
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
    got = vp.netscape(await vp.cookiesOf(site, tab), site, navigator.userAgent);
    if (!got.count) {
      show(t("noCookies"), true);
      return;
    }
    $("text").value = got.text;
    $("text-part").hidden = false;
    $("ready-part").hidden = false;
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
