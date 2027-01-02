// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Drives the search over the whole computer of the real program in a real
// browser (Chromium, through Playwright): hits of the disks beside those of
// a vault, what other programs do meanwhile, the choice of the place, the
// button, a restart, the switches; on a computer and, in German, on a phone.
// The disk is the real one of whoever runs this: it is only read, and what
// is written lies in a folder of this test.
//
//   node internal/web/test/disksearch.browser.js [FOLDER FOR PICTURES]
"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const repo = path.join(__dirname, "..", "..", "..");
const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "cc-disksearch-")));
const pictures = process.argv[2] || "";
const mine = path.join(root, "Mine");
const port = 31000 + process.pid % 1000;
const word = "Zebra" + process.pid; // on no disk before

const shot = async (page, name) => { if (pictures) await page.screenshot({ path: path.join(pictures, name + ".png") }); };
async function hits(page, want) {
  const now = () => page.$$eval("#home-hits > .entry", (rows) => rows.map((r) => r.querySelector(".name-text").textContent + " " + r.querySelector(".in").textContent).sort());
  for (let i = 0; ; i++) {
    const is = await now();
    if (JSON.stringify(is) === JSON.stringify([...want].sort())) return;
    if (i > 150) {
      console.error("what the page says:", await page.evaluate(async () => [document.getElementById("search").value, location.hash, document.getElementById("home-hits-info").textContent, document.getElementById("home-hits-block").hidden]));
      console.error("what the program says:", await page.evaluate(async () => Promise.all(["/api/disks/search", "/api/search?deep=1&vault=disk-root&q=" + encodeURIComponent(document.getElementById("search").value)].map(async (a) => (await (await fetch(a)).text()).slice(0, 600)))));
      assert.deepEqual(is, [...want].sort());
    }
    await page.waitForTimeout(100);
  }
}
const until = async (what, fn) => {
  for (let i = 0; i < 300; i++) { if (await fn()) return; await new Promise((ok) => setTimeout(ok, 100)); }
  throw new Error("waited for: " + what);
};
const sheep = word + " one.mp4 in " + mine, goat = word + " two.txt in " + path.join(mine, "Deep"), vault = word + " vault.mp4 in Films";

async function desktop(page) {
  await until("the placeholder", async () => /on this computer/.test(await page.getAttribute("#search", "placeholder")) || (await page.reload(), await page.waitForTimeout(900), false));
  await page.fill("#search", word);
  await hits(page, [sheep, goat, vault]);
  assert.equal(await page.textContent("#home-hits-title"), "Found in vaults and on this computer");
  await until("the line on the index", async () => /^3 found · Index: [\d,]{3,} entries, checked (just now|a minute ago) · without system folders$/.test(await page.textContent("#home-hits-info")));
  await shot(page, "computer-search");

  // Another program works on the disk: the next search knows it.
  fs.renameSync(path.join(mine, word + " one.mp4"), path.join(mine, "Deep", word + " three.mp4"));
  await page.waitForTimeout(2100);
  await page.fill("#search", word + " two|three|tea");
  const moved = word + " three.mp4 in " + path.join(mine, "Deep");
  await hits(page, [goat, moved]);
  fs.writeFileSync(path.join(mine, word + " tea.txt"), "x");
  await page.click("#disks-check");
  await hits(page, [goat, moved, word + " tea.txt in " + mine]);

  // Where to search, kept on this device.
  await page.fill("#search", word);
  await page.selectOption("#home-hits-where select", "vaults");
  await hits(page, [vault]);
  await page.reload();
  await page.waitForSelector(".vault-card");
  await page.fill("#search", word);
  await hits(page, [vault]);
  await page.selectOption("#home-hits-where select", "computer");
  await hits(page, [goat, moved, word + " tea.txt in " + mine]);

  // To the folder of a hit.
  await page.locator("#home-hits .entry", { hasText: "three" }).locator(".more").click();
  await page.click("#row-folder");
  await page.waitForFunction((name) => document.activeElement.title === name, word + " three.mp4");
  await page.goBack();
  await hits(page, [goat, moved, word + " tea.txt in " + mine]);
}

// The sizes of the folders of a disk in their rows (0.72), from the index:
// with what lies deep in them, also after another program changed it, and
// sorted by them.
async function sizes(page) {
  const before = page.url(), here = "#v=disk-root&p=" + encodeURIComponent(mine.slice(1));
  fs.mkdirSync(path.join(mine, "Small"));
  fs.mkdirSync(path.join(mine, "Deep", "Deeper"));
  fs.writeFileSync(path.join(mine, "Small", "a"), Buffer.alloc(3000));
  fs.writeFileSync(path.join(mine, "Deep", "Deeper", "b"), Buffer.alloc(5000000));
  const rows = () => page.$$eval("#entries > .entry", (list) => list.filter((r) => r._entry.dir).map((r) => r.querySelector(".name-text").textContent + " " + r.querySelector(".size").textContent));
  const are = (...want) => until("the sizes " + want, async () => { const is = JSON.stringify(await rows()); if (is === JSON.stringify(want)) return true; are.last = is; return false; }).catch((e) => { throw new Error(e.message + ", there are " + are.last); });
  await page.goto(before.split("#")[0] + here);
  await are("Deep 5.0 MB", "Small 3.0 KB");
  await shot(page, "computer-sizes");
  await page.click("#entries-head .col-size");
  const first = await rows();
  await page.click("#entries-head .col-size");
  await are(...first.reverse());
  // Deep below the list nothing of it shows: it is asked for again by itself.
  fs.writeFileSync(path.join(mine, "Small", "c"), Buffer.alloc(9000000));
  await page.waitForTimeout(20000); // the page looks every 30 s
  await until("the new size", async () => (await rows()).includes("Small 9.0 MB"));
  await page.click("#entries-head .col-name");
  await are("Deep 5.0 MB", "Small 9.0 MB");
  for (const d of ["Small", "Deep/Deeper"]) fs.rmSync(path.join(mine, d), { recursive: true });
  await page.goto(before);
}

const kept = () => fs.readdirSync(path.join(root, "home", "data", "index")).filter((f) => f.startsWith("disk-")).length;

// The page "This computer": the switches, and the way from there to the search.
async function panel(page) {
  if (await page.isVisible("#search-clear")) await page.click("#search-clear");
  await page.click("#computer-card .vault-card");
  await until("the state", async () => /Index: [\d,]+ entries, checked/.test(await page.textContent("#computer-search").catch(() => "")));
  await shot(page, "computer-switches");
  await page.click("#disks-search");
  await page.waitForFunction(() => document.activeElement.id === "search");
  assert.equal(await page.getAttribute("#search", "placeholder"), "Search on this computer");
  await page.goBack();
  await until("the index to be kept", () => kept() === 1);
  await page.uncheck("#computer-search [data-key=on]");
  await until("the switch", async () => !(await page.isVisible("#disks-check-here")));
  await until("the index to go", () => kept() === 0);
  await page.click("#computer-up");
  await page.waitForSelector(".vault-card");
  await until("only vaults", async () => (await page.getAttribute("#search", "placeholder")) === "Search in all vaults");
  await page.fill("#search", word);
  await hits(page, [vault]);
  assert.equal(await page.isVisible("#home-hits-where"), false);
  await page.click("#search-clear");
  await page.click("#computer-card .vault-card");
  await page.check("#computer-search [data-key=on]");
  await until("it to be read again", async () => /entries, checked/.test(await page.textContent("#computer-search")));
  await until("it to be kept again", () => kept() === 1);
}

// After a restart one finds at once, from what was kept.
async function again(page, restart) {
  await restart();
  await page.goto(page.url().split("#")[0]);
  await page.fill("#lock-password", "only for this test");
  await page.click("#lock-submit");
  await page.waitForSelector(".vault-card");
  await page.click("#computer-card .vault-card");
  await until("the index", async () => (await page.$("#disks-search")) !== null);
  await page.click("#disks-search");
  const began = Date.now();
  await page.fill("#search", word + " two");
  await hits(page, [goat]);
  assert.ok(Date.now() - began < 3000, "found after " + (Date.now() - began) + " ms");
}

async function phone(browser, context) {
  const small = await browser.newContext({ viewport: { width: 390, height: 780 }, hasTouch: true, isMobile: true, deviceScaleFactor: pictures ? 2 : 1, locale: "de-DE", storageState: await context.storageState() });
  await small.addCookies([{ name: "cc_lang", value: "de", url: `http://127.0.0.1:${port}` }]);
  const page = await small.newPage();
  page.setDefaultTimeout(15000);
  page.on("pageerror", (e) => { throw e; });
  await page.goto(`http://127.0.0.1:${port}/`);
  await page.waitForSelector(".vault-card");
  await page.fill("#search", word);
  await until("the hits", async () => (await page.$$("#home-hits > .entry")).length > 0);
  await until("the line", async () => /Index: [\d.]+ Einträge, .*geprüft/.test(await page.textContent("#home-hits-info")));
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "wider than the screen");
  await page.waitForTimeout(pictures ? 400 : 0);
  await shot(page, "computer-search-phone");
  await page.goto(`http://127.0.0.1:${port}/#v=disks`);
  await page.waitForSelector("#disks-check-here");
  await page.locator("#disks-check-here").scrollIntoViewIfNeeded();
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "wider than the screen");
  await shot(page, "computer-switches-phone");
  await small.close();
}

async function run() {
  const home = path.join(root, "home"), exe = path.join(root, "cryptcentral");
  if (pictures) fs.mkdirSync(pictures, { recursive: true });
  execFileSync("go", ["build", "-o", exe, "."], { cwd: repo, stdio: "inherit" });
  fs.mkdirSync(home);
  fs.mkdirSync(path.join(mine, "Deep"), { recursive: true });
  fs.writeFileSync(path.join(mine, word + " one.mp4"), "1");
  fs.writeFileSync(path.join(mine, "Deep", word + " two.txt"), "2");
  fs.writeFileSync(path.join(home, "CryptCentral.ini"), `port = ${port}\n`);
  let program;
  const begin = () => {
    program = spawn(exe, ["-no-browser", "-no-tray"], { env: { ...process.env, CRYPTCENTRAL_HOME: home } });
    return new Promise((resolve, reject) => {
      let out = "";
      program.stdout.on("data", (d) => { out += d; const m = out.match(/http:\S+/); if (m) resolve(m[0]); });
      program.on("exit", () => reject(new Error("the program ended: " + out)));
    });
  };
  const end = () => new Promise((r) => { if (program.exitCode !== null || program.signalCode) { r(); return; } program.on("exit", r); program.kill(); });
  const browser = await chromium.launch();
  let page;
  try {
    const url = await begin();
    const context = await browser.newContext({ viewport: { width: 1280, height: 860 }, deviceScaleFactor: pictures ? 2 : 1 });
    page = await context.newPage();
    page.on("pageerror", (e) => { throw e; });
    page.setDefaultTimeout(15000);
    await page.goto(url);
    await page.evaluate(async ([place, name]) => {
      const post = async (to, body) => { const r = await fetch(to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }); if (!r.ok) throw new Error(to + " " + await r.text()); return r.json(); };
      await post("/api/setup", { password: "only for this test" });
      const { vault } = await post("/api/vaults/create", { name: "Films", location: { path: place }, crypt: { filenameEncryption: "standard", directoryNameEncryption: true, filenameEncoding: "base32", suffix: ".bin" }, keys: { password: "vault password", salt: "vault salt" }, profile: "films" });
      await fetch("/api/upload?" + new URLSearchParams({ vault: vault.id, path: name, mode: "", modified: "1700000000000" }), { method: "PUT", headers: { "Content-Type": "application/octet-stream" }, body: new Uint8Array(9000) });
    }, [path.join(root, "Vault"), word + " vault.mp4"]);
    await page.reload();
    await page.waitForSelector(".vault-card");
    await desktop(page);
    await sizes(page);
    await panel(page);
    await again(page, async () => { await end(); await begin(); });
    await phone(browser, context);
    console.log("disksearch.browser: ok");
  } catch (e) {
    if (pictures && page) await shot(page, "failed").catch(() => {});
    throw e;
  } finally {
    await browser.close();
    await end();
    fs.rmSync(root, { recursive: true, force: true });
  }
}
run().catch((e) => { console.error(e); process.exitCode = 1; });
