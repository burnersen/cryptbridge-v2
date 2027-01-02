// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// What the popup needs and the checks test without a browser: the site of
// an address, the cookies of a site from the browser, and the Netscape
// format of a cookies.txt (what yt-dlp and the CryptCentral server read).
// After VideoCatcher's extension (common.js), which does the same for one
// download.
"use strict";

(function (root) {
  const api = root.browser || root.chrome;

  // The words countries put before their own ending ("co.uk", "com.br"). A
  // list, not a length: "zdf" in "www.zdf.de" is short too, and is the site.
  const second = new Set(["ac", "co", "com", "edu", "gob", "gouv", "gov", "gub", "gv", "ltd", "mil", "ne", "net", "nom", "or", "org", "plc", "sch"]);

  // siteOf: "www.youtube.com" is "youtube.com", "news.bbc.co.uk" is
  // "bbc.co.uk", "www.zdf.de" is "zdf.de". The same rule and list as SiteOf
  // in internal/ytdlp/cookies.go, so a site here is a site in the list of
  // logins there.
  function siteOf(url) {
    let host;
    try {
      const u = new URL(url);
      if (u.protocol !== "http:" && u.protocol !== "https:") return "";
      host = u.hostname;
    } catch (e) {
      return "";
    }
    if (/^[0-9.]+$/.test(host) || host.includes(":") || !host.includes(".")) return "";
    const labels = host.toLowerCase().split(".").filter(Boolean);
    if (labels.length >= 3 && labels[labels.length - 1].length === 2 && second.has(labels[labels.length - 2])) {
      return labels.slice(-3).join(".");
    }
    return labels.slice(-2).join(".");
  }

  // netscape writes cookies in the format of cookies.txt. Of two with the
  // same name for the same place the first one counts. A cookie with a
  // tab or a line break in it could break the file: it is left out. agent is
  // the browser's User-Agent: what a site hands a browser that passed its
  // check is only good for one with the same name.
  function netscape(list, site, agent) {
    const seen = new Set();
    const lines = ["# Netscape HTTP Cookie File", "# The login of " + site + " for CryptCentral. Like a password: keep it secret, delete it after loading."];
    if (agent && /^[ -~]+$/.test(agent)) lines.push("# User-Agent: " + agent);
    let count = 0;
    for (const c of list || []) {
      const key = [c.domain, c.path, c.name].join("\u0000");
      if (seen.has(key) || /[\t\r\n]/.test(c.name + c.value + c.domain + c.path)) continue;
      seen.add(key);
      const domain = (c.httpOnly ? "#HttpOnly_" : "") + c.domain;
      const sub = c.domain.startsWith(".") ? "TRUE" : "FALSE";
      const expires = c.session || !c.expirationDate ? 0 : Math.floor(c.expirationDate);
      lines.push([domain, sub, c.path || "/", c.secure ? "TRUE" : "FALSE", expires, c.name, c.value].join("\t"));
      count++;
    }
    return { text: lines.join("\n") + "\n", count };
  }

  // storeOf: a private window and a Firefox container keep cookies of their
  // own; the ones of the tab are the ones the user is logged in with.
  async function storeOf(tab) {
    if (!tab) return undefined;
    if (tab.cookieStoreId) return tab.cookieStoreId;
    try {
      const stores = await api.cookies.getAllCookieStores();
      const store = stores.find((s) => (s.tabIds || []).includes(tab.id));
      return store ? store.id : undefined;
    } catch (e) {
      return undefined;
    }
  }

  // inOrder puts the cookies a browser really sends in this tab first: the
  // same site can have others when it is embedded in some other page, and a
  // cookies.txt knows only one for each name.
  function inOrder(list, tab) {
    const top = tab && tab.url ? siteOf(tab.url) : "";
    const rank = (c) => {
      const page = c.partitionKey && c.partitionKey.topLevelSite;
      if (!page) return 1;
      return top && siteOf(page) === top ? 0 : 2;
    };
    return list.map((c, i) => [rank(c), i, c]).sort((a, b) => a[0] - b[0] || a[1] - b[1]).map((x) => x[2]);
  }

  // cookiesOf: the cookies of a site and its subdomains, and those the
  // browser itself names for the address (url, optional), whatever siteOf
  // made of it.
  async function cookiesOf(site, tab, url) {
    const storeId = await storeOf(tab);
    const store = storeId ? { storeId } : {};
    const list = await ask({ domain: site }, store);
    if (url) list.push(...await ask({ url }, store));
    return inOrder(list, tab);
  }

  // ask reads the cookies for one question. Partitioned
  // cookies (Chrome) and first party isolation (Firefox) need words each
  // browser knows differently; a browser refuses words it does not know, so
  // the questions go from the most complete to the plain one.
  async function ask(where, store) {
    const questions = [
      { ...where, ...store, partitionKey: {}, firstPartyDomain: null },
      { ...where, ...store, partitionKey: {} },
      { ...where, ...store },
      { ...where },
    ];
    for (const q of questions) {
      try {
        return [...await api.cookies.getAll(q)];
      } catch (e) {
        // not a question for this browser: the next one
      }
    }
    return [];
  }

  // lookIntoFrame runs in every frame of the page (it is handed over as
  // text, so it uses nothing from here): where it is from, how large, and
  // whether a player is in it.
  function lookIntoFrame() {
    return { url: location.href, player: !!document.querySelector("video, audio"), large: innerWidth >= 300 && innerHeight >= 150 };
  }

  // playersOf: the other sites whose frames in the page hold a player, or
  // are large enough to be one that starts at a click. Small frames
  // (adverts, counters) are nobody's login. At most five, players first.
  // injectImmediately: not waiting for frames that never finish loading.
  async function playersOf(tab, site) {
    let frames;
    try {
      frames = await api.scripting.executeScript({ target: { tabId: tab.id, allFrames: true }, func: lookIntoFrame, injectImmediately: true });
    } catch (e) {
      return []; // a page the browser lets no extension look into
    }
    const found = new Map();
    for (const f of frames || []) {
      const r = f && f.result;
      const other = r && siteOf(r.url);
      if (!other || other === site || !(r.player || r.large)) continue;
      const known = found.get(other);
      if (!known || (r.player && !known.player)) found.set(other, { site: other, url: r.url, player: !!r.player });
    }
    return [...found.values()].sort((a, b) => b.player - a.player).slice(0, 5);
  }

  root.vp = { siteOf, netscape, cookiesOf, playersOf };
})(globalThis);
