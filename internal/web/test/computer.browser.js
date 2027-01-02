// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Drives "This computer" of the real program in a real browser (Chromium,
// through Playwright), on a computer and on a phone: from the start page to
// a folder of the disk and back up, a new folder, moving to another one,
// hidden files, links, copy, cut and paste. The
// phone is an administrator's in the home network, with the page in German;
// an account that only watches sees nothing of the computer.
// The disk is the real one of whoever runs this, so it writes only into a
// folder of its own and deletes nothing through the page (that is tested in
// internal/server/disks_test.go, on a disk made for it).
//
//   node internal/web/test/computer.browser.js [FOLDER FOR PICTURES]
"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const repo = path.join(__dirname, "..", "..", "..");
const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "cc-computer-")));
const pictures = process.argv[2] || "";
const mine = path.join(root, "Mine");
// Two ports of its own, away from those of the other tests (20000 on): they
// run side by side, with neighbouring process IDs.
const port = 12000 + process.pid % 3500 * 2;

const shot = async (page, name) => { if (pictures) await page.screenshot({ path: path.join(pictures, name + ".png") }); };
const names = (page) => page.$$eval("#entries .name-text", (l) => l.map((x) => x.textContent));
const crumbs = (page) => page.$$eval("#crumbs button", (l) => l.map((x) => x.textContent));
const until = async (what, fn) => {
  for (let i = 0; i < 100; i++) { if (await fn()) return; await new Promise((ok) => setTimeout(ok, 100)); }
  throw new Error("waited for: " + what);
};
const enter = (page, name) => page.locator("#entries .entry", { has: page.locator(`.name-text:text-is("${name}")`) }).locator(".name-text").click();

async function walk(page, phone) {
  await page.waitForSelector("#computer-card .vault-card");
  await until("the name of the computer", async () => (await page.textContent("#computer-card .where")).includes(os.hostname()));
  await shot(page, phone ? "start-phone" : "start");
  await page.click("#computer-card .vault-card");
  await page.waitForSelector("#computer-list .vault-card");
  const cards = await page.$$eval("#computer-list .where", (l) => l.map((x) => x.textContent));
  assert.ok(cards.includes("/"), "the file system: " + cards);
  assert.ok(cards.includes(os.homedir()), "the home folder: " + cards);
  assert.equal(await page.isVisible("#search"), false, "no search over all disks");
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "wider than the screen");
  await shot(page, phone ? "computer-phone" : "computer");

  await page.locator("#computer-list .vault-card", { has: page.locator(".where:text-is(\"/\")") }).click();
  await page.waitForSelector("#entries .entry");
  const top = await names(page);
  assert.ok(top.includes("home"), "top: " + top);
  for (const part of mine.split("/").filter(Boolean)) {
    await until(part, async () => (await names(page)).includes(part));
    await enter(page, part);
  }
  await until("the files", async () => (await names(page)).includes("Notes.txt"));
  assert.deepEqual((await crumbs(page)).slice(0, 2), phone ? ["Dieser Computer", "Dateisystem"] : ["This computer", "File system"]);
  assert.ok(!(await names(page)).includes(".hidden"));
  await shot(page, phone ? "folder-phone" : "folder");
}

const row = (page, name) => page.locator("#entries .entry", { has: page.locator(`.name-text:text-is("${name}")`) });
const has = (page, name) => until(name, async () => (await names(page)).includes(name));
const here = (...parts) => fs.existsSync(path.join(mine, ...parts));

// What the system hides shows on a click and stays so; links lead on.
async function hidden(page) {
  assert.equal(await page.textContent("#hidden-button"), "show 2 hidden");
  await page.click("#hidden-button");
  await has(page, ".hidden");
  assert.ok((await row(page, ".settings").getAttribute("class")).includes("hidden-file"));
  await page.reload();
  await has(page, ".settings");
  await shot(page, "hidden");
  await enter(page, ".settings");
  await has(page, "one.conf");
  await page.click("#up-row");
  await has(page, "Way");
  assert.equal(await page.locator("#entries .link-mark").count(), 1);
  await enter(page, "Way");
  await has(page, "Far.txt");
  await page.click("#up-row");
  await has(page, ".hidden");
  await page.click("#hidden-button");
  await until("the hidden ones to go", async () => !(await names(page)).includes(".hidden"));
}

// Ctrl+C, Ctrl+X, Ctrl+V as in every file manager.
async function clipboard(page) {
  await row(page, "Song.mp3").hover();
  await page.keyboard.press("Control+c");
  await page.waitForSelector("#clip-bar:not([hidden])");
  assert.match(await page.textContent("#clip-bar"), /Copied Song\.mp3/);
  await enter(page, "Holiday");
  await until("the empty folder", async () => (await names(page)).length === 0);
  await page.keyboard.press("Control+v");
  await until("the copy", () => here("Holiday", "Song.mp3"));
  await has(page, "Song.mp3");
  assert.ok(here("Song.mp3"), "a copy leaves the file");
  await page.keyboard.press("Control+v");
  await has(page, "Song (2).mp3"); // again, beside the first

  await row(page, "Song (2).mp3").hover();
  await page.keyboard.press("Control+x");
  await page.waitForSelector("#entries .entry.cut");
  await shot(page, "cut");
  const tab = await page.context().newPage(); // another tab knows it too
  await tab.goto(page.url());
  await tab.waitForSelector("#clip-paste");
  await page.click("#up-row");
  await has(page, "Holiday");
  await tab.click("#up-row");
  await has(tab, "Holiday");
  await tab.click("#clip-paste");
  await until("the move", () => here("Song (2).mp3") && !here("Holiday", "Song (2).mp3"));
  await tab.waitForSelector("#clip-bar", { state: "hidden" });
  await page.waitForSelector("#clip-bar", { state: "hidden" });
  await tab.close();

  // Files copied in the file manager of the computer are uploaded.
  await page.bringToFront();
  await page.evaluate(() => {
    const data = new DataTransfer();
    data.items.add(new File(["from outside"], "Outside.txt"));
    document.body.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true }));
  });
  await until("the upload", () => here("Outside.txt"));
  // In a field the keys belong to the field.
  await page.fill("#search", "notes");
  await page.focus("#search");
  await page.keyboard.press("Control+a");
  await page.keyboard.press("Control+c");
  assert.equal(await page.isVisible("#clip-bar"), false);
  await page.fill("#search", "");
  await has(page, "Holiday");
}

async function work(page) {
  await page.click("#new-button");
  await page.click("#new-folder-button");
  await page.fill(".dialog input[type=text]", "Made here");
  await page.keyboard.press("Enter");
  await until("the new folder", async () => (await names(page)).includes("Made here"));
  assert.ok(fs.statSync(path.join(mine, "Made here")).isDirectory());

  // To another folder of the same disk: chosen already, with the way there.
  await page.locator("#entries .entry", { hasText: "Notes.txt" }).hover();
  await page.keyboard.press("Control+m");
  await page.waitForSelector(".dialog select");
  await until("the folders", async () => (await page.$$eval(".dialog .pick", (l) => l.map((x) => x.textContent))).includes("Made here"));
  const places = await page.$$eval(".dialog select option", (l) => l.map((x) => x.textContent));
  assert.ok(places.includes("Films") && places.includes("This computer: File system") && places.includes("This computer: Personal folder"), "places: " + places);
  await page.waitForTimeout(pictures ? 400 : 0); // the dialog fades in
  await shot(page, "move");
  await page.click(".dialog .pick >> text=Made here");
  await until("going into it", async () => (await page.$$eval(".dialog .crumbs button", (l) => l.map((x) => x.textContent))).at(-1) === "Made here");
  await page.click(".dialog .primary");
  await until("the move", () => fs.existsSync(path.join(mine, "Made here", "Notes.txt")));

  // Into a vault, chosen in the list.
  await until("the folder", async () => (await names(page)).includes("Song.mp3"));
  await row(page, "Song.mp3").click({ button: "right" });
  await page.click("#row-copy");
  await page.waitForSelector(".dialog select");
  await page.selectOption(".dialog select", { label: "Films" });
  await until("the vault", async () => (await page.textContent(".dialog .crumbs")) === "Films");
  await page.click(".dialog .primary");
  await page.evaluate(async () => {
    const { vaults } = await (await fetch("/api/vaults")).json();
    for (let i = 0; i < 100; i++) {
      const { entries } = await (await fetch("/api/list?vault=" + vaults[0].id + "&path=")).json();
      if (entries.some((e) => e.name === "Song.mp3")) return;
      await new Promise((ok) => setTimeout(ok, 100));
    }
    throw new Error("not in the vault");
  });

  // The search looks into this folder; back up, step by step, with the keys.
  await page.fill("#search", "notes");
  await until("the hit", async () => (await names(page)).join() === "Notes.txt");
  await page.fill("#search", "");
  await until("the folder again", async () => (await names(page)).includes("Song.mp3"));
  await page.locator("#entries .entry").first().focus();
  for (let i = mine.split("/").filter(Boolean).length; i > 0; i--) {
    const before = (await crumbs(page)).length;
    await page.keyboard.press("Backspace");
    await until("one up", async () => (await crumbs(page)).length < before && (await names(page)).length > 0);
  }
  assert.match(await page.textContent("#up-name"), /This computer/);
  await page.click("#up-row");
  await page.waitForSelector("#computer-list .vault-card:focus");
  await page.click("#computer-up");
  await page.waitForSelector("#computer-card .vault-card:focus");
  await page.goBack();
  await page.waitForSelector("#computer-list .vault-card");
}

async function phone(browser) {
  const signIn = async (name) => {
    const context = await browser.newContext({ viewport: { width: 390, height: 780 }, hasTouch: true, isMobile: true, deviceScaleFactor: pictures ? 2 : 1, locale: "de-DE" });
    const page = await context.newPage();
    page.on("pageerror", (e) => { throw e; });
    page.setDefaultTimeout(15000);
    await page.goto(`http://127.0.0.1:${port + 1}/`);
    await page.fill("#lock-name", name);
    await page.fill("#lock-password", "a word for " + name);
    await page.click("#lock-submit");
    await page.waitForSelector("#main-view:not([hidden])");
    return page;
  };
  const anna = await signIn("Anna");
  await walk(anna, true);
  await row(anna, "Song.mp3").locator(".more").click();
  await shot(anna, "menu-phone");
  await anna.click("#row-take");
  assert.match(await anna.textContent("#hidden-button"), /2 versteckte anzeigen/);
  await enter(anna, "Holiday");
  await anna.waitForTimeout(pictures ? 400 : 0);
  await shot(anna, "paste-phone");
  await anna.click("#clip-paste");
  await has(anna, "Song (2).mp3");
  assert.equal(await anna.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "wider than the screen");
  await anna.setViewportSize({ width: 780, height: 360 });
  await anna.goto(anna.url().split("#")[0] + "#v=disks");
  await anna.waitForSelector("#computer-list .vault-card");
  assert.equal(await anna.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "wider than the screen");
  await shot(anna, "computer-sideways");
  const ben = await signIn("Ben");
  await ben.waitForTimeout(300);
  assert.equal(await ben.isVisible("#computer-card .vault-card"), false, "only for the owner and administrators");
  assert.equal(await ben.evaluate(async () => (await fetch("/api/disks")).ok), false);
}

async function run() {
  const home = path.join(root, "home"), exe = path.join(root, "cryptcentral");
  if (pictures) fs.mkdirSync(pictures, { recursive: true });
  execFileSync("go", ["build", "-o", exe, "."], { cwd: repo, stdio: "inherit" });
  fs.mkdirSync(home);
  fs.mkdirSync(path.join(mine, "Holiday"), { recursive: true });
  for (const name of ["Notes.txt", "Song.mp3", ".hidden"]) fs.writeFileSync(path.join(mine, name), "x".repeat(2000));
  fs.mkdirSync(path.join(mine, ".settings"));
  fs.writeFileSync(path.join(mine, ".settings", "one.conf"), "1");
  fs.mkdirSync(path.join(root, "Elsewhere"));
  fs.writeFileSync(path.join(root, "Elsewhere", "Far.txt"), "far");
  fs.symlinkSync(path.join(root, "Elsewhere"), path.join(mine, "Way"));
  fs.writeFileSync(path.join(home, "CryptCentral.ini"), `port = ${port}\nremoteAddress = 127.0.0.1:${port + 1}\n`);
  const program = spawn(exe, ["-no-browser", "-no-tray"], { env: { ...process.env, CRYPTCENTRAL_HOME: home } });
  const browser = await chromium.launch();
  try {
    const url = await new Promise((resolve, reject) => {
      let out = "";
      program.stdout.on("data", (d) => { out += d; const m = out.match(/http:\S+\?t=\w+/); if (m) resolve(m[0]); });
      program.on("exit", () => reject(new Error("the program ended: " + out)));
      setTimeout(() => reject(new Error("the program does not start, see its log: " + out)), 30000).unref();
    });
    const context = await browser.newContext({ viewport: { width: 1280, height: 860 }, deviceScaleFactor: pictures ? 2 : 1 });
    const page = await context.newPage();
    page.on("pageerror", (e) => { throw e; });
    page.setDefaultTimeout(15000);
    await page.goto(url);
    await page.evaluate(async (place) => {
      const post = async (to, body) => { const r = await fetch(to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }); if (!r.ok) throw new Error(to + " " + await r.text()); };
      await post("/api/setup", { password: "only for this test" });
      await post("/api/vaults/create", { name: "Films", location: { path: place }, crypt: { filenameEncryption: "standard", directoryNameEncryption: true, filenameEncoding: "base32", suffix: ".bin" }, keys: { password: "vault password", salt: "vault salt" }, profile: "films" });
      await post("/api/accounts/add", { name: "Anna", password: "a word for Anna", admin: true });
      await post("/api/accounts/add", { name: "Ben", password: "a word for Ben", admin: false });
    }, path.join(root, "Vault"));
    await page.reload();
    await walk(page, false);
    await hidden(page);
    await clipboard(page);
    await work(page);
    fs.writeFileSync(path.join(mine, "Notes.txt"), "again"); // another program: the folder shows it
    await phone(browser);
    console.log("computer.browser: ok");
  } catch (e) {
    if (pictures) for (const c of browser.contexts()) for (const p of c.pages()) await p.screenshot({ path: path.join(pictures, "failed.png") }).catch(() => {});
    throw e;
  } finally {
    await browser.close();
    program.kill();
    await new Promise((r) => { program.exitCode === null ? program.on("exit", r) : r(); });
    fs.rmSync(root, { recursive: true, force: true });
  }
}
run().catch((e) => { console.error(e); process.exitCode = 1; });
