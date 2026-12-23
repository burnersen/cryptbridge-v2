// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// What the popup needs and the checks test without a browser: the site of
// an address, the cookies of a site from the browser, and the Netscape
// format of a cookies.txt (what yt-dlp and the CryptBridge server read).
// After VideoCatcher's extension (common.js), which does the same for one
// download.
"use strict";

(function (root) {
  const api = root.browser || root.chrome;

  // siteOf: "www.youtube.com" is "youtube.com", "news.bbc.co.uk" is
  // "bbc.co.uk". The same rule as the server's site_of, so a site here is
  // a site in the list of logins there.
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
    if (labels.length >= 3 && labels[labels.length - 1].length === 2 && labels[labels.length - 2].length <= 3) {
      return labels.slice(-3).join(".");
    }
    return labels.slice(-2).join(".");
  }

  // netscape writes cookies in the format of cookies.txt. A cookie with a
  // tab or a line break in it could break the file: it is left out. agent is
  // the browser's User-Agent: what a site hands a browser that passed its
  // check is only good for one with the same name.
  function netscape(list, site, agent) {
    const seen = new Set();
    const lines = ["# Netscape HTTP Cookie File", "# The login of " + site + " for CryptBridge-v2. Like a password: keep it secret, delete it after loading."];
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

  // cookiesOf reads all cookies of a site and its subdomains. Partitioned
  // cookies (Chrome) and first party isolation (Firefox) need words each
  // browser knows differently; a browser refuses words it does not know, so
  // the questions go from the most complete to the plain one.
  async function cookiesOf(site, tab) {
    const storeId = await storeOf(tab);
    const store = storeId ? { storeId } : {};
    const questions = [
      { domain: site, ...store, partitionKey: {}, firstPartyDomain: null },
      { domain: site, ...store, partitionKey: {} },
      { domain: site, ...store },
      { domain: site },
    ];
    for (const q of questions) {
      try {
        return await api.cookies.getAll(q);
      } catch (e) {
        // not a question for this browser: the next one
      }
    }
    return [];
  }

  root.vp = { siteOf, netscape, cookiesOf };
})(globalThis);
