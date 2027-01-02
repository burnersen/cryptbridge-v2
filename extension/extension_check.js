// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Checks of the extension without a browser: node extension/extension_check.js
// Loads the shipped src/cookies.js (not a copy) and checks the site of an
// address, the cookies.txt format, the reading of cookies with a fake
// browser, the manifest and the texts of both languages.
"use strict";
const fs = require("fs");
const path = require("path");
const vm = require("vm");

const src = path.join(__dirname, "src");
let failures = 0;
function check(name, ok, detail) {
  console.log((ok ? "ok    " : "FAIL  ") + name + (ok || detail === undefined ? "" : "\n      " + JSON.stringify(detail)));
  if (!ok) failures++;
}

function load(api) {
  const context = vm.createContext({ URL, console, chrome: api || {} });
  vm.runInContext(fs.readFileSync(path.join(src, "cookies.js"), "utf8"), context, { filename: "cookies.js" });
  return context.vp;
}

(async () => {
  const vp = load();
  const sites = ["https://www.youtube.com/watch?v=x", "https://news.bbc.co.uk/a", "http://example.org", "https://a.b.example.com/",
    "https://www.zdf.de/x", "https://www.ok.ru/video/1", "https://zdf.de/", "https://a.b.com.br/",
    "chrome://extensions", "https://127.0.0.1/x", "http://localhost:8080/", "about:blank"].map((u) => vp.siteOf(u));
  check("site of an address (like the server's SiteOf)", JSON.stringify(sites) === JSON.stringify(["youtube.com", "bbc.co.uk", "example.org", "example.com", "zdf.de", "ok.ru", "zdf.de", "b.com.br", "", "", "", ""]), sites);

  const got = vp.netscape([
    { domain: ".youtube.com", path: "/", secure: true, httpOnly: true, expirationDate: 4102444800.5, name: "SID", value: "abc" },
    { domain: "www.youtube.com", path: "/", secure: false, session: true, name: "PREF", value: "x=1" },
    { domain: ".youtube.com", path: "/", secure: true, httpOnly: true, expirationDate: 1, name: "SID", value: "again" },
    { domain: ".youtube.com", path: "/", name: "bad", value: "a\tb" },
  ], "youtube.com", "Mozilla/5.0 (X11) Firefox/150.0");
  const lines = got.text.trim().split("\n");
  check("cookies.txt starts with the Netscape header", lines[0] === "# Netscape HTTP Cookie File", lines[0]);
  check("cookies.txt lines", lines[2] === "# User-Agent: Mozilla/5.0 (X11) Firefox/150.0" && lines[3] === "#HttpOnly_.youtube.com\tTRUE\t/\tTRUE\t4102444800\tSID\tabc" &&
    lines[4] === "www.youtube.com\tFALSE\t/\tFALSE\t0\tPREF\tx=1" && lines.length === 5 && got.count === 2, lines);

  // A browser that refuses the words it does not know (like Chrome refuses firstPartyDomain).
  const asked = [];
  const fake = { cookies: {
    getAllCookieStores: async () => [{ id: "1", tabIds: [7] }],
    getAll: async (q) => {
      asked.push(Object.keys(q).sort().join(","));
      if ("firstPartyDomain" in q) throw new Error("unexpected property");
      return [{ domain: ".example.org", path: "/", name: "a", value: "1", storeId: q.storeId }];
    },
  } };
  const vp2 = load(fake);
  const list = await vp2.cookiesOf("example.org", { id: 7 });
  check("cookies of a site: falls back to words the browser knows, keeps the tab's store",
    list.length === 1 && list[0].storeId === "1" && asked.length === 2 && asked[1] === "domain,partitionKey,storeId", asked);

  // The same name three times: as a page of its own, embedded in the open
  // page, embedded in some other page. The open page's is the right one.
  const place = { domain: ".player.example", path: "/", name: "s" };
  const vp3 = load({
    cookies: {
      getAllCookieStores: async () => [],
      getAll: async (q) => (q.url ? [{ ...place, name: "url", value: "4" }] : [{ ...place, value: "other", partitionKey: { topLevelSite: "https://else.example" } },
        { ...place, value: "own" }, { ...place, value: "here", partitionKey: { topLevelSite: "https://portal.example" } }]),
    },
    scripting: { executeScript: async () => [
      { result: { url: "https://www.portal.example/film", player: false, large: true } },
      { result: { url: "https://ads.example/1", player: false, large: false } },
      { result: { url: "https://chat.example/1", player: false, large: true } },
      { result: { url: "https://cdn.player.example/e/1", player: false, large: true } },
      { result: { url: "https://www.player.example/e/2", player: true, large: true } },
      { result: { url: "about:blank", player: true, large: true } }, { result: null }, {},
    ] },
  });
  const tab3 = { id: 1, url: "https://www.portal.example/film" };
  const both = vp3.netscape(await vp3.cookiesOf("player.example", tab3, "https://www.player.example/e/2"), "player.example");
  check("cookies of an embedded player: the ones of this page win, the address is asked too",
    both.count === 2 && both.text.includes("\ts\there\n") && both.text.includes("\turl\t4\n"), both.text);
  const players = await vp3.playersOf(tab3, "portal.example");
  check("players of other sites: the real player first, no small frames, not the page itself",
    JSON.stringify(players) === JSON.stringify([{ site: "player.example", url: "https://www.player.example/e/2", player: true }, { site: "chat.example", url: "https://chat.example/1", player: false }]), players);
  check("players: a page nobody may look into has none", (await vp2.playersOf(tab3, "portal.example")).length === 0);

  const m = JSON.parse(fs.readFileSync(path.join(src, "manifest.json"), "utf8"));
  check("manifest: version 3, only the permissions it needs, site access given at install (a question at the click closes the popup)", m.manifest_version === 3 &&
    JSON.stringify(m.permissions) === JSON.stringify(["activeTab", "cookies", "scripting", "downloads", "clipboardWrite"]) &&
    JSON.stringify(m.host_permissions) === JSON.stringify(["http://*/*", "https://*/*"]) && !m.optional_host_permissions, m);
  for (const f of ["popup.html", "popup.js", "popup.css", "cookies.js", ...Object.values(m.icons)]) {
    check("file exists: " + f, fs.existsSync(path.join(src, f)));
  }
  const popup = fs.readFileSync(path.join(src, "popup.js"), "utf8");
  check("popup: asks for http and https each (Chrome refuses \"*://\" against http://*/* and https://*/*)", !popup.includes('"*://'));
  const html = fs.readFileSync(path.join(src, "popup.html"), "utf8");
  check("popup: no inline script or style", !/<script(?![^>]*src=)/.test(html) && !/ style=/.test(html) && !/<style/.test(html));
  const en = JSON.parse(fs.readFileSync(path.join(src, "_locales/en/messages.json"), "utf8"));
  const de = JSON.parse(fs.readFileSync(path.join(src, "_locales/de/messages.json"), "utf8"));
  const used = new Set([...html.matchAll(/data-i18n="([^"]+)"/g)].map((x) => x[1]));
  for (const js of ["popup.js"]) {
    for (const x of fs.readFileSync(path.join(src, js), "utf8").matchAll(/\bt\("([A-Za-z]+)"/g)) used.add(x[1]);
  }
  ["extName", "extDescription"].forEach((k) => used.add(k));
  const missing = [...used].filter((k) => !en[k] || !de[k]);
  const extra = Object.keys(en).filter((k) => !used.has(k)).concat(Object.keys(de).filter((k) => !en[k]));
  check("texts: every text in English and German, none unused", !missing.length && !extra.length, { missing, extra });

  {
    // sign.js: a server of Mozilla's that stumbles must not end a release.
    const { signedFile, token } = require("./sign.js");
    const signed = Buffer.from("signed");
    const answers = [[502, "Bad Gateway"], [200, { file: { status: "unreviewed" } }], [200, "file"], [503, ""], [200, "file"], [200, signed]];
    const requests = [];
    const amo = require("http").createServer((req, res) => {
      requests.push(req.url + " " + (/^JWT [\w-]+\.[\w-]+\.[\w-]+$/.test(req.headers.authorization) ? "key" : "no key"));
      if (req.url.includes("v9.9.9")) { res.writeHead(404).end(); return; }
      const [status, body] = answers.shift();
      const file = { file: { status: "public", url: `http://127.0.0.1:${amo.address().port}/f.xpi`, hash: "sha256:" + require("crypto").createHash("sha256").update(signed).digest("hex") } };
      res.writeHead(status).end(body === "file" ? JSON.stringify(file) : typeof body === "string" || Buffer.isBuffer(body) ? body : JSON.stringify(body));
    });
    await new Promise((r) => amo.listen(0, "127.0.0.1", r));
    const ask = { api: `http://127.0.0.1:${amo.address().port}/`, id: "{a}", version: "1.2.3", issuer: "me", secret: "s", every: 5, atMost: 5000 };
    const got = await signedFile(ask);
    check("signing: goes on after a failed answer, gets the signed file", !!got && got.equals(signed) && requests.length === 6 && requests[0] === "/addons/addon/%7Ba%7D/versions/v1.2.3/ key", requests);
    check("signing: a version Mozilla does not know", (await signedFile({ ...ask, version: "9.9.9" })) === null);
    check("signing: the key says who and for how long", (() => { const c = JSON.parse(Buffer.from(token("me", "s").split(".")[1], "base64url")); return c.iss === "me" && c.exp - c.iat === 60; })());
    amo.close();

    // After signing: the same extension, also with the note web-ext leaves in
    // the folder it sent (the release of 0.63.0 stopped at it); a changed one
    // is found.
    const fs = require("fs"), path = require("path"), { spawnSync } = require("child_process");
    const two = fs.mkdtempSync(path.join(require("os").tmpdir(), "cc-ext-"));
    const put = (name, text) => { fs.mkdirSync(path.dirname(path.join(two, name)), { recursive: true }); fs.writeFileSync(path.join(two, name), text); };
    const same = () => spawnSync("bash", [path.join(__dirname, "..", ".github", "ci", "same-extension.sh"), path.join(two, "signed"), path.join(two, "built")]).status === 0;
    put("built/manifest.json", '{"name":"a","version":"1"}'); put("built/src/a.js", "a"); put("built/.amo-upload-uuid", "x");
    put("signed/manifest.json", '{ "version": "1", "name": "a" }'); put("signed/src/a.js", "a"); put("signed/META-INF/mozilla.rsa", "s");
    check("signing: Mozilla's file is the one that was sent", same());
    put("built/src/a.js", "b");
    check("signing: a changed script is found", !same());
    put("built/src/a.js", "a"); put("built/manifest.json", '{"name":"a","version":"2"}');
    check("signing: a changed manifest is found", !same());
    fs.rmSync(two, { recursive: true, force: true });
  }

  console.log(failures ? `\n${failures} failure(s)` : "\nall checks passed");
  process.exit(failures ? 1 : 0);
})();
