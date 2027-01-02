// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Drives the search of the real program in a real browser (Chromium, through
// Playwright) with two vaults: the buttons, the saved searches, the way to
// the folder of a hit, and hits of both vaults renamed, moved and deleted
// right where they were found; on a computer and on a phone. At last a
// folder with thousands of hits, and pages that stay open over an update.
//
//   node internal/web/test/search.browser.js [FOLDER FOR PICTURES]
"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const repo = path.join(__dirname, "..", "..", "..");
const root = fs.mkdtempSync(path.join(os.tmpdir(), "cc-search-"));
const pictures = process.argv[2] || "";
const CRYPT = { filenameEncryption: "standard", directoryNameEncryption: true, filenameEncoding: "base32", suffix: ".bin" };
const TREES = {
  Films: { "Series/Breaking.Bad.S01E01.mkv": 400, "Series/Breaking.Bad.S01E02.mkv": 300, "Series/Notes.txt": 5, "Holiday.mp4": 900, "Music/Song.mp3": 40 },
  Archive: { "Old/Breaking.Bad.S01E01.mkv": 200, "Old/Beach.jpg": 20, "Holiday.mp4": 100 },
};

// fill makes two vaults that share names; sizes in thousands of bytes.
async function fill(page) {
  await page.evaluate(async ([root, crypt, trees]) => {
    const post = async (to, body) => {
      const r = await fetch(to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
      if (!r.ok) throw new Error(to + " " + r.status + " " + await r.text());
      return r.json();
    };
    await post("/api/setup", { password: "only for this test" });
    await post("/api/disks/search", { on: false }); // only the vaults (the disks: disksearch.browser.js)
    for (const [vaultName, tree] of Object.entries(trees)) {
      const { vault } = await post("/api/vaults/create", { name: vaultName, location: { path: root + "/" + vaultName }, crypt, keys: { password: "vault password", salt: "vault salt" }, profile: "films" });
      await post("/api/files/mkdir", { vault: vault.id, dir: "", name: "Empty" });
      for (const [name, size] of Object.entries(tree)) {
        const at = name.lastIndexOf("/");
        if (at > 0) await fetch("/api/files/mkdir", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ vault: vault.id, dir: "", name: name.slice(0, at) }) });
        const q = new URLSearchParams({ vault: vault.id, path: name, mode: "", modified: "1700000000000" });
        const r = await fetch("/api/upload?" + q, { method: "PUT", headers: { "Content-Type": "application/octet-stream" }, body: new Uint8Array(size * 1000) });
        if (!r.ok) throw new Error(name + " " + r.status);
      }
    }
  }, [root, CRYPT, TREES]);
}

const shot = async (page, name) => { if (pictures) await page.screenshot({ path: path.join(pictures, name + ".png") }); };
const chip = (page, text) => page.locator("#search-bar .chip", { hasText: text });
// hits waits until the list with this id shows exactly these rows ("name, in ...").
async function hits(page, id, want) {
  const now = () => page.$$eval("#" + id + " > .entry", (rows) => rows.map((r) => r.querySelector(".name-text").textContent + ((r.querySelector(".in") || {}).textContent || "").replace(/^in /, " @ ")).sort());
  for (let i = 0; ; i++) {
    const is = await now();
    if (JSON.stringify(is) === JSON.stringify([...want].sort())) return;
    if (i > 80) assert.deepEqual(is, [...want].sort());
    await page.waitForTimeout(100);
  }
}
const row = (page, id, name, where) => page.locator("#" + id + " > .entry", { hasText: name }).filter({ hasText: where });
async function menu(page, r, item) {
  await r.locator(".more").click();
  await page.click("#" + item);
}

async function desktop(page) {
  // All vaults: the buttons come with the field and work without a word.
  await page.click("#search");
  await page.waitForSelector("#search-bar:not([hidden])");
  await chip(page, "Videos").click();
  await hits(page, "home-hits", ["Breaking.Bad.S01E01.mkv @ Films › Series", "Breaking.Bad.S01E02.mkv @ Films › Series", "Holiday.mp4 @ Films", "Breaking.Bad.S01E01.mkv @ Archive › Old", "Holiday.mp4 @ Archive"]);
  await page.fill("#search", "breaking");
  await hits(page, "home-hits", ["Breaking.Bad.S01E01.mkv @ Films › Series", "Breaking.Bad.S01E02.mkv @ Films › Series", "Breaking.Bad.S01E01.mkv @ Archive › Old"]);

  // Saved, chosen again, removed.
  await chip(page, "Save this search").click();
  await page.fill("#dialog input", "My series");
  await page.click("#dialog button[type=submit]");
  await chip(page, "★ My series").waitFor();
  await shot(page, "search");
  await page.click("#search-clear");
  await page.waitForSelector("#vaults-block:not([hidden])");
  await page.reload();
  await page.waitForSelector(".vault-card");
  await page.click("#search");
  await chip(page, "★ My series").click();
  assert.equal(await page.inputValue("#search"), "breaking");
  await hits(page, "home-hits", ["Breaking.Bad.S01E01.mkv @ Films › Series", "Breaking.Bad.S01E02.mkv @ Films › Series", "Breaking.Bad.S01E01.mkv @ Archive › Old"]);

  // One selection is of one vault: the same path in the other stays out.
  const box = (r) => r.locator(".pick-box").click({ force: true });
  await box(row(page, "home-hits", "S01E01", "Films"));
  await box(row(page, "home-hits", "S01E02", "Films"));
  assert.match(await page.textContent("#select-count"), /^2/);
  await shot(page, "search-selected");
  await box(row(page, "home-hits", "S01E01", "Archive"));
  assert.match(await page.textContent("#select-count"), /^1/);
  await page.keyboard.press("Escape");
  await page.waitForSelector("#select-bar", { state: "hidden" });

  // Renamed and deleted where it was found; the other vault is left alone.
  await menu(page, row(page, "home-hits", "S01E01", "Archive"), "row-rename");
  await page.fill("#dialog input", "Breaking.Bad.Pilot.mkv");
  await page.click("#dialog button[type=submit]");
  await hits(page, "home-hits", ["Breaking.Bad.S01E01.mkv @ Films › Series", "Breaking.Bad.S01E02.mkv @ Films › Series", "Breaking.Bad.Pilot.mkv @ Archive › Old"]);
  await menu(page, row(page, "home-hits", "S01E02", "Films"), "row-delete");
  await page.click("#dialog .danger-bg");
  await hits(page, "home-hits", ["Breaking.Bad.S01E01.mkv @ Films › Series", "Breaking.Bad.Pilot.mkv @ Archive › Old"]);

  // Moved into the other vault.
  await menu(page, row(page, "home-hits", "Pilot", "Archive"), "row-move");
  await page.waitForFunction(() => document.querySelector("#dialog .crumbs").textContent.includes("Old"));
  await page.selectOption("#dialog select", { label: "Films" });
  await page.click("#dialog li.pick >> text=Music");
  await page.waitForFunction(() => document.querySelector("#dialog .crumbs").textContent.includes("Music"));
  await page.click("#dialog .dialog-buttons .primary");
  await hits(page, "home-hits", ["Breaking.Bad.S01E01.mkv @ Films › Series", "Breaking.Bad.Pilot.mkv @ Films › Music"]);

  // To the folder of a hit, and back to the hits.
  await menu(page, row(page, "home-hits", "Pilot", "Films"), "row-folder");
  await page.waitForFunction(() => document.querySelector("#crumbs").textContent.includes("Music"));
  await page.waitForFunction(() => document.activeElement.dataset.path === "Music/Breaking.Bad.Pilot.mkv");
  await page.goBack();
  await hits(page, "home-hits", ["Breaking.Bad.S01E01.mkv @ Films › Series", "Breaking.Bad.Pilot.mkv @ Films › Music"]);

  // In one vault: size, folder, empty folders, and "Back" to the search.
  await page.click("#home-button");
  await page.click(".vault-card >> text=Films");
  await page.waitForSelector("#entries .entry");
  await page.click("#search");
  await page.fill("#search", "size:350kb..1mb");
  await hits(page, "entries", ["Holiday.mp4", "Breaking.Bad.S01E01.mkv @ Series"]);
  await menu(page, row(page, "entries", "S01E01", "Series"), "row-folder");
  await page.waitForFunction(() => document.querySelector("#crumbs").textContent.includes("Series"));
  assert.equal(await page.inputValue("#search"), "");
  await page.goBack();
  await hits(page, "entries", ["Holiday.mp4", "Breaking.Bad.S01E01.mkv @ Series"]);
  assert.equal(await page.inputValue("#search"), "size:350kb..1mb");
  await page.fill("#search", "");
  await chip(page, "Empty folders").click();
  await hits(page, "entries", ["Empty"]);
  await page.selectOption("#search-bar select >> nth=1", "date:today");
  await chip(page, "Empty folders").click();
  await page.waitForFunction(() => document.querySelectorAll("#entries > .entry").length > 0);
  await page.click("#search-clear");
  await hits(page, "entries", ["Empty", "Holiday.mp4", "Music", "Series"]);
  await page.keyboard.press("Escape");
  await page.click("#home-button");
}

// phone: the buttons in one row that scrolls sideways, fields for a finger,
// selecting with the button, nothing wider than the screen; upright and on
// its side.
async function phone(browser, desktop) {
  const context = await browser.newContext({ viewport: { width: 390, height: 780 }, locale: "de-DE", hasTouch: true, isMobile: true, deviceScaleFactor: pictures ? 2 : 1, storageState: await desktop.context().storageState() });
  const page = await context.newPage();
  page.setDefaultTimeout(8000);
  page.on("pageerror", (e) => { throw e; });
  await page.goto(desktop.url().split("#")[0]);
  await page.waitForSelector(".vault-card");
  await page.tap("#search");
  await page.waitForSelector("#search-bar:not([hidden])");
  await shot(page, "search-phone-open");
  await chip(page, "Videos").tap();
  await page.waitForFunction(() => document.querySelectorAll("#home-hits > .entry").length === 4);
  const fits = () => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth);
  assert.equal(await fits(), true, "wider than the screen");
  assert.ok((await chip(page, "Videos").boundingBox()).height >= 43.5, "high enough for a finger");
  await page.tap("#home-select");
  await row(page, "home-hits", "Holiday", "Archive").tap();
  assert.match(await page.textContent("#select-count"), /^1/);
  await shot(page, "search-phone");
  await page.tap("#select-clear");
  await row(page, "home-hits", "Holiday", "Archive").locator(".more").tap();
  await shot(page, "search-phone-menu");
  await page.keyboard.press("Escape");
  await page.setViewportSize({ width: 780, height: 360 });
  await page.waitForTimeout(200);
  await shot(page, "search-phone-side");
  assert.equal(await fits(), true, "wider than the screen on its side");
  await context.close();
}

// many: thousands of hits (0.58): all of them are found, selected and shown,
// the rows drawn as one scrolls towards them; the time is printed. HITS=10000
// tries more of them.
async function many(browser, desktop) {
  const count = Number(process.env.HITS || 3260), dir = path.join(root, "Many");
  for (let i = 0; i < count; i++) {
    const at = path.join(dir, `Season ${i % 20}`);
    if (i < 20) fs.mkdirSync(at, { recursive: true });
    fs.writeFileSync(path.join(at, `Clip ${String(i).padStart(5, "0")}.mp4`), "x".repeat(i % 7));
  }
  const last = `Clip ${String(count - 1).padStart(5, "0")}.mp4`;
  await desktop.evaluate(async (dir) => {
    const r = await fetch("/api/folders/add", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: "Many", path: dir }) });
    if (!r.ok) throw new Error(r.status + " " + await r.text());
  }, dir);
  const state = await desktop.context().storageState(), url = desktop.url().split("#")[0];
  for (const small of [false, true]) {
    const context = await browser.newContext(small ? { viewport: { width: 390, height: 780 }, hasTouch: true, isMobile: true, storageState: state } : { viewport: { width: 1280, height: 860 }, storageState: state });
    const page = await context.newPage();
    page.setDefaultTimeout(20000);
    page.on("pageerror", (e) => { throw e; });
    if (small) await (await context.newCDPSession(page)).send("Emulation.setCPUThrottlingRate", { rate: 4 }); // a phone is slower
    await page.goto(url);
    await page.click(".vault-card >> text=Many");
    await page.waitForSelector("#entries .entry");
    const drawn = () => page.$$eval("#entries > .entry", (rows) => rows.length);
    const inSight = (name) => page.waitForFunction((name) => {
      const at = (y) => { const r = document.elementFromPoint(innerWidth / 2, y); return r && r.closest(".entry"); };
      const li = [...document.querySelectorAll("#entries > .entry")].find((x) => x.querySelector(".name-text").textContent === name);
      if (!li) return false;
      const b = li.getBoundingClientRect();
      return b.top >= 0 && b.bottom <= innerHeight + 1 && !!at(b.top + b.height / 2);
    }, name);
    let from = Date.now();
    const took = {};
    const lap = (what) => { took[what] = Date.now() - from; from = Date.now(); };
    await page.fill("#search", "type:video clip");
    await page.waitForFunction(() => document.querySelector("#entries .name-text") && /Clip/.test(document.querySelector("#entries .name-text").textContent));
    lap("first hits");
    await page.evaluate(() => { window.firstRow = document.querySelector("#entries > .entry"); });
    await page.waitForFunction((n) => parseInt(document.querySelector("#folder-info").textContent.replace(/\D/g, ""), 10) === n && document.querySelector("#entries").style.paddingBottom, count);
    // "All" chosen before the rest is there means all of them, too.
    await page.click(small ? "#select-button" : "#entries-head .head-box");
    if (small) await page.click("#select-all");
    await page.waitForFunction((n) => parseInt(document.querySelector("#select-count").textContent.replace(/\D/g, ""), 10) === n, count);
    lap("all selected");
    assert.ok(await drawn() <= 400, "only what is needed is drawn: " + await drawn());
    assert.ok(await page.evaluate(() => window.firstRow.isConnected), "the rows stay when the rest comes");
    // Dragged to the very end: the last one is there, drawn and selected.
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    for (let i = 0; i < 100 && await drawn() < count; i++) { await page.waitForTimeout(50); await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight)); }
    lap("to the end");
    assert.equal(await drawn(), count);
    await inSight(last);
    assert.equal(await page.$$eval("#entries > .entry.picked", (rows) => rows.length), count, "rows drawn later are marked too");
    await shot(page, small ? "many-phone" : "many");
    if (small) { await context.close(); console.log("phone, ms:", took); continue; }
    // One of them is taken away again, then the key End from the top.
    await page.locator("#entries > .entry", { hasText: last }).locator(".pick-box").click({ force: true });
    assert.equal(parseInt((await page.textContent("#select-count")).replace(/\D/g, ""), 10), count - 1);
    await page.keyboard.press("Escape");
    await page.fill("#search", "ext:mp4");
    await page.waitForFunction(() => document.querySelectorAll("#entries > .entry").length === 200);
    await page.waitForTimeout(1000);
    assert.equal(await drawn(), 200, "a new search starts at the top");
    await page.locator("#entries > .entry").first().focus();
    from = Date.now();
    await page.keyboard.press("End");
    await inSight(last);
    lap("the key End");
    // All of them handed to one action: more than the page ever sent before.
    await page.keyboard.press("Control+a");
    await page.waitForFunction((n) => parseInt(document.querySelector("#select-count").textContent.replace(/\D/g, ""), 10) === n, count);
    from = Date.now();
    await page.click("#select-delete");
    await page.waitForSelector("#dialog button");
    assert.match((await page.textContent("#dialog")).replace(/[.,]/g, ""), new RegExp(String(count)), "the question says how many");
    lap("the question");
    await page.keyboard.press("Escape");
    // From the start page the same.
    await page.keyboard.press("Escape");
    await page.click("#home-button");
    await page.fill("#search", "type:video clip");
    await page.waitForFunction((n) => parseInt(document.querySelector("#home-hits-info").textContent.replace(/\D/g, ""), 10) === n && document.querySelector("#home-hits").style.paddingBottom, count);
    assert.ok(await page.$$eval("#home-hits > .entry", (rows) => rows.length) <= 400);
    await page.click("#search-clear");
    await page.click(".vault-card >> text=Many");
    await page.waitForFunction(() => document.querySelectorAll("#entries > .entry").length === 20);
    assert.equal(await page.evaluate(() => document.querySelector("#entries").style.paddingBottom), "", "a folder has no gap at its end");
    await context.close();
    console.log("computer, ms:", took);
  }
}

// renewed: a page that stayed open over an update loads itself anew, once,
// and is the page of the new version (0.59.1, the user's phone: it went on
// with 500 hits until it was loaded by hand). Two pages: one that was in use,
// one that showed the lock screen already.
async function renewed(page, restart) {
  const url = page.url().split("#")[0];
  const other = await page.context().newPage();
  const pages = [page, other];
  const loads = [0, 0];
  await other.goto(url);
  await other.waitForSelector(".vault-card");
  const version = (p) => p.evaluate(() => document.documentElement.dataset.version);
  assert.equal(await version(page), "1.0.0");
  await other.click("#menu-button");
  await other.click("#menu-lock");
  await other.waitForSelector("#lock-view:not([hidden])");
  pages.forEach((p, i) => p.on("load", () => { loads[i]++; }));
  await restart();
  for (const p of pages) {
    // Back on the page, and the first question gets no answer: the way to
    // the program is not there again yet.
    let lost = 0;
    await p.route("**/api/state", (r) => (lost++ ? r.continue() : r.abort()));
    await p.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
    await p.waitForFunction(() => document.documentElement.dataset.version === "2.0.0");
    assert.ok(lost > 1, "asked again");
    await p.unroute("**/api/state");
  }
  // Both stand at the lock screen before one of them unlocks: a page that asks
  // only afterwards is open at once, and rightly so.
  for (const p of pages) await p.waitForSelector("#lock-view:not([hidden])");
  for (const p of pages) {
    await p.fill("#lock-password", "only for this test");
    await p.click("#lock-submit");
    await p.waitForFunction(() => document.documentElement.dataset.version === "2.0.0" && !document.querySelector("#main-view").hidden);
    await p.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  }
  await page.waitForTimeout(500);
  assert.deepEqual(loads, [1, 1], "each page loads itself anew once");
  await other.close();
}

async function run() {
  const exe = path.join(root, "cc"), next = path.join(root, "cc-next"), home = path.join(root, "home");
  for (const [file, version] of [[exe, "1.0.0"], [next, "2.0.0"]]) execFileSync("go", ["build", "-ldflags", "-X main.version=" + version, "-o", file, "."], { cwd: repo, stdio: "inherit" });
  fs.mkdirSync(home);
  fs.writeFileSync(path.join(home, "CryptCentral.ini"), `port = ${20000 + process.pid % 10000}\n`);
  let program;
  const begin = (file) => {
    program = spawn(file, ["-no-browser", "-no-tray"], { env: { ...process.env, CRYPTCENTRAL_HOME: home } });
    return new Promise((resolve, reject) => {
      let out = "";
      program.stdout.on("data", (d) => { out += d; const m = out.match(/http:\S+/); if (m) resolve(m[0]); });
      program.on("exit", () => reject(new Error("the program ended: " + out)));
    });
  };
  const end = () => new Promise((r) => { if (program.exitCode !== null || program.signalCode) { r(); return; } program.on("exit", r); program.kill(); });
  const browser = await chromium.launch({ args: ["--autoplay-policy=no-user-gesture-required"] });
  try {
    const url = await begin(exe);
    const page = await (await browser.newContext({ viewport: { width: 1280, height: 860 }, deviceScaleFactor: pictures ? 2 : 1 })).newPage();
    page.setDefaultTimeout(8000);
    page.on("pageerror", (e) => { throw e; });
    await page.goto(url);
    await fill(page);
    await page.reload();
    await page.waitForSelector(".vault-card");
    await desktop(page);
    await phone(browser, page);
    await many(browser, page);
    await renewed(page, async () => { await end(); await begin(next); });
    console.log("search.browser: ok");
  } finally {
    await browser.close();
    await end();
    fs.rmSync(root, { recursive: true, force: true });
  }
}
run().catch((e) => { console.error(e); process.exitCode = 1; });
