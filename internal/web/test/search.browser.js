// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// Drives the search of the real program in a real browser (Chromium, through
// Playwright) with two vaults: the buttons, the saved searches, the way to
// the folder of a hit, and hits of both vaults renamed, moved and deleted
// right where they were found; on a computer and on a phone.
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
const root = fs.mkdtempSync(path.join(os.tmpdir(), "cb2-search-"));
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

async function run() {
  const exe = path.join(root, "cb2"), home = path.join(root, "home");
  execFileSync("go", ["build", "-o", exe, "."], { cwd: repo, stdio: "inherit" });
  fs.mkdirSync(home);
  fs.writeFileSync(path.join(home, "CryptBridge-v2.ini"), `port = ${20000 + process.pid % 10000}\n`);
  const program = spawn(exe, ["-no-browser", "-no-tray"], { env: { ...process.env, CRYPTBRIDGE_V2_HOME: home } });
  const browser = await chromium.launch({ args: ["--autoplay-policy=no-user-gesture-required"] });
  try {
    const url = await new Promise((resolve, reject) => {
      let out = "";
      program.stdout.on("data", (d) => { out += d; const m = out.match(/http:\S+\?t=\w+/); if (m) resolve(m[0]); });
      program.on("exit", () => reject(new Error("the program ended: " + out)));
    });
    const page = await browser.newPage({ viewport: { width: 1280, height: 860 }, deviceScaleFactor: pictures ? 2 : 1 });
    page.setDefaultTimeout(8000);
    page.on("pageerror", (e) => { throw e; });
    await page.goto(url);
    await fill(page);
    await page.reload();
    await page.waitForSelector(".vault-card");
    await desktop(page);
    await phone(browser, page);
    console.log("search.browser: ok");
  } finally {
    await browser.close();
    program.kill();
    await new Promise((r) => { program.exitCode === null ? program.on("exit", r) : r(); });
    fs.rmSync(root, { recursive: true, force: true });
  }
}
run().catch((e) => { console.error(e); process.exitCode = 1; });
