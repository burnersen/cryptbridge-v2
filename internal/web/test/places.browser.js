// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Drives favorites, the folders used last, the menu of a row and the list
// of the keys in a real browser (Chromium, through Playwright), on a
// computer and on a phone, and two faults the user met on 01.01.2027: a
// folder that stayed empty until F5, and a menu cut off at the bottom the
// first time. The address without the key opens in a browser of its own.
//
//   node internal/web/test/places.browser.js [FOLDER FOR PICTURES]
"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const repo = path.join(__dirname, "..", "..", "..");
const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "cc-places-")));
const pictures = process.argv[2] || "";
const port = 32000 + process.pid % 350 * 2; // below the ports the system hands out
const base = `http://127.0.0.1:${port}/`;
const mine = path.join(root, "Mine").slice(1); // as the disk "/" names it

const shot = async (page, name) => { if (pictures) await page.screenshot({ path: path.join(pictures, name + ".png") }); };
const row = (page, name) => page.locator("#entries .entry", { has: page.locator(`.name-text:text-is("${name}")`) });
const texts = (page, sel) => page.$$eval(sel, (l) => l.map((x) => x.textContent));
const to = (page, p) => page.evaluate((x) => { location.hash = "#v=disk-root&p=" + encodeURIComponent(x); }, p);
// shows waits for the rows of the folder p itself and says how long it took.
async function shows(page, p) {
  const t = Date.now();
  await page.waitForFunction((x) => {
    const l = [...document.querySelectorAll("#entries .entry")];
    return l.length && l.every((e) => e.dataset.path.slice(0, e.dataset.path.lastIndexOf("/")) === x);
  }, p);
  return Date.now() - t;
}
const until = async (what, fn) => {
  for (let i = 0; i < 100; i++) { if (await fn()) return; await new Promise((ok) => setTimeout(ok, 100)); }
  throw new Error("waited for: " + what);
};

// From folder to folder, quickly: each shows at once. Before 0.67 the
// waiting questions of the folders before took all connections.
async function folders(page) {
  for (let i = 1; i <= 8; i++) {
    for (const p of [`${mine}/F${i}`, `${mine}/F${i}/Deep`, `${mine}/F${i}`, mine]) {
      await to(page, p);
      const ms = await shows(page, p);
      assert.ok(ms < 3000, `${p} stayed empty for ${ms} ms`);
    }
  }
}

// The menu of a row is whole the first time, or scrolls to its last entry.
async function menu(page, name, file) {
  await row(page, file).locator(".more").click();
  const at = await page.evaluate(async () => {
    const m = document.getElementById("row-menu");
    await Promise.all(m.getAnimations().map((a) => a.finished)); // on a phone it comes from the bottom
    const r = m.getBoundingClientRect();
    return { top: r.top, bottom: r.bottom, high: innerHeight, scrolls: m.scrollHeight > m.clientHeight + 1 };
  });
  await shot(page, name);
  assert.ok(at.top >= 0 && at.bottom <= at.high, `${name}: from ${at.top} to ${at.bottom} of ${at.high}`);
  if (at.high >= 700) assert.equal(at.scrolls, false, name + ": room for all of it");
  await page.locator("#row-delete").scrollIntoViewIfNeeded();
  const last = await page.locator("#row-delete").boundingBox();
  assert.ok(last.y + last.height <= at.high, name + ": the last entry");
  await page.keyboard.press("Escape");
  await until("the menu to go", () => page.locator("#row-menu").isHidden());
}

async function favorites(page) {
  await to(page, `${mine}/F1`);
  await shows(page, `${mine}/F1`);
  assert.equal(await page.textContent("#star"), "☆");
  await page.click("#star");
  await until("the star", async () => (await page.textContent("#star")) === "★");
  await page.click("#up-row");
  await shows(page, mine);
  await row(page, "F2").locator(".more").click();
  await page.click("#row-fav");
  await page.waitForTimeout(200);
  await to(page, `${mine}/F3/Deep`);
  await shows(page, `${mine}/F3/Deep`);
  await page.waitForTimeout(4600); // long enough to count as used
  await page.click("#home-button");
  await until("two favorites", async () => (await texts(page, "#favorites-list .title span")).join() === "F1,F2");
  await until("the folder used last", async () => (await texts(page, "#recent-list button")).join() === "Deep");
  await shot(page, "start");
  await page.click("#favorites-arrange");
  await page.locator(".fav-order li").nth(1).locator("button").first().click();
  await until("the order", async () => (await texts(page, "#favorites-list .title span")).join() === "F2,F1");
  await page.locator(".fav-order input").first().fill("Films to see");
  await page.keyboard.press("Tab");
  await until("the name", async () => (await texts(page, "#favorites-list .title span")).join() === "Films to see,F1");
  await shot(page, "arrange");
  await page.click(".dialog .primary");
  await page.click("#favorites-list .fav-card >> nth=0");
  await shows(page, `${mine}/F2`);

  // A target of "Move to"; the folder open now stays the one chosen.
  await row(page, "Film 1.txt").hover();
  await page.keyboard.press("Control+m");
  await page.waitForSelector(".dialog select");
  const places = await texts(page, ".dialog select option");
  assert.ok(places[0].startsWith("★ Films to see") && places[1].startsWith("★ F1"), "places: " + places);
  assert.ok(!(await page.$eval(".dialog select", (s) => s.selectedOptions[0].textContent)).startsWith("★"));
  await page.keyboard.press("Escape");
  await page.reload();
  await shows(page, `${mine}/F2`);
  assert.equal(await page.textContent("#star"), "★", "the star after a reload");
  await page.click("#star");
  await page.click("#home-button");
  await until("one favorite", async () => (await texts(page, "#favorites-list .title span")).join() === "F1");
}

async function keys(page) {
  await page.keyboard.press("?");
  await page.waitForSelector(".keys-groups");
  await page.waitForTimeout(pictures ? 300 : 0);
  await shot(page, "keys");
  assert.ok((await texts(page, ".keys-groups h3")).length === 5);
  assert.equal(await page.$eval(".dialog", (d) => d.scrollWidth <= d.clientWidth), true, "wider than the window");
  await page.keyboard.press("Escape");
  await to(page, mine);
  await shows(page, mine);
  await page.focus("#search");
  await page.keyboard.type("?");
  assert.equal(await page.isVisible(".keys-groups"), false, "in a field it is a character");
  await page.keyboard.press("Escape");
}

// The start page whose vaults come late changes nothing in the folder one is
// in by then (0.68: the search field went away while one typed).
async function lateStart(page) {
  let answer = null; // only the first answer waits, that of the start page
  const asked = new Promise((ok) => page.route("**/api/vaults", async (r) => {
    if (!answer) { const late = new Promise((go) => { answer = go; }); ok(); await late; }
    await r.continue();
  }));
  await page.click("#home-button");
  await asked;
  await to(page, mine + "/F3");
  await shows(page, mine + "/F3");
  await page.focus("#search");
  const came = page.waitForResponse("**/api/vaults");
  answer();
  await came;
  await page.waitForTimeout(200);
  assert.equal(await page.evaluate(() => document.activeElement.id), "search", "the search field stays");
  await page.unroute("**/api/vaults");
}

async function run() {
  const home = path.join(root, "home"), exe = path.join(root, "cryptcentral");
  if (pictures) fs.mkdirSync(pictures, { recursive: true });
  execFileSync("go", ["build", "-o", exe, "."], { cwd: repo, stdio: "inherit" });
  fs.mkdirSync(home);
  for (let i = 1; i <= 8; i++) {
    fs.mkdirSync(path.join("/", mine, "F" + i, "Deep"), { recursive: true });
    for (const d of ["", "Deep"]) for (let j = 1; j <= 3; j++) fs.writeFileSync(path.join("/", mine, "F" + i, d, `Film ${j}.txt`), "x");
  }
  for (const n of ["A.mkv", "Z.mkv"]) fs.writeFileSync(path.join("/", mine, n), "no film");
  fs.writeFileSync(path.join(home, "CryptCentral.ini"), `port = ${port}\nremoteAddress = 127.0.0.1:${port + 1}\n`);
  const program = spawn(exe, ["-no-browser", "-no-tray"], { env: { ...process.env, CRYPTCENTRAL_HOME: home } });
  const browser = await chromium.launch();
  try {
    const url = await new Promise((resolve, reject) => {
      let out = "";
      program.stdout.on("data", (d) => { out += d; const m = out.match(/http:\S+\?t=\w+/); if (m) resolve(m[0]); });
      program.on("exit", () => reject(new Error("the program ended: " + out)));
      setTimeout(() => reject(new Error("the program does not start: " + out)), 30000).unref();
    });
    const open = async (opt) => {
      const page = await (await browser.newContext(Object.assign({ viewport: { width: 1280, height: 860 } }, opt))).newPage();
      page.on("pageerror", (e) => { throw e; });
      page.setDefaultTimeout(28000);
      return page;
    };
    const page = await open();
    await page.goto(url);
    await page.evaluate(async () => {
      const post = async (to, body) => { const r = await fetch(to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }); if (!r.ok) throw new Error(to + " " + await r.text()); };
      await post("/api/setup", { password: "only for this test" });
      await post("/api/accounts/add", { name: "Anna", password: "a word for Anna", admin: true });
    });
    await page.reload();
    await page.waitForSelector("#computer-card .vault-card");
    await to(page, mine);
    await shows(page, mine);
    await menu(page, "menu", "Z.mkv");
    await folders(page);
    await favorites(page);
    await keys(page);
    await lateStart(page);

    // A browser the program does not know: the address alone is enough.
    const other = await open();
    await other.goto(base);
    await other.fill("input[name=password]", "only for this test");
    await other.click("button");
    await other.waitForSelector("#favorites-list .fav-card");
    assert.equal(other.url(), base);

    // The phone of the user: what Safari's bar leaves of an iPhone.
    const phone = await open({ viewport: { width: 390, height: 717 }, hasTouch: true, isMobile: true, deviceScaleFactor: pictures ? 2 : 1, locale: "de-DE" });
    await phone.goto(`http://127.0.0.1:${port + 1}/`);
    await phone.fill("#lock-name", "Anna");
    await phone.fill("#lock-password", "a word for Anna");
    await phone.click("#lock-submit");
    await phone.waitForSelector("#computer-card .vault-card");
    await to(phone, mine);
    await shows(phone, mine);
    assert.equal(await phone.isVisible("#row-with"), false);
    await menu(phone, "menu-phone", "Z.mkv");
    assert.equal(await phone.locator("#row-show").evaluate((b) => b.hidden), true, "no windows of the computer from a phone");
    await phone.click("#star");
    await phone.click("#home-button");
    await phone.waitForSelector("#favorites-list .fav-card");
    await shot(phone, "start-phone");
    await phone.click("#menu-button");
    await phone.click("#menu-keys");
    await shot(phone, "keys-phone");
    await phone.click(".dialog .primary");
    // Whose program this is and where its source is: for accounts too, the
    // license asks for it (about.js).
    await phone.click("#menu-button");
    await phone.click("#menu-about");
    assert.ok((await phone.textContent(".dialog")).includes("Freie Software unter der GNU AGPL"));
    assert.match(await phone.getAttribute(".dialog .about-links a", "href"), /^https:\/\/github\.com\/burnersen\/CryptCentral\/tree\//);
    await phone.waitForTimeout(300); // the window fades in
    await shot(phone, "about-phone");
    await phone.click(".dialog .primary");
    await phone.setViewportSize({ width: 780, height: 340 });
    await to(phone, mine);
    await shows(phone, mine);
    await menu(phone, "menu-sideways", "A.mkv");
    console.log("places.browser: ok");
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
