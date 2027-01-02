// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Drives the folder as a window, two windows side by side and the folder on
// a phone in a real browser (Chromium, through Playwright): the frame keeps
// its place while the list runs, both windows have the same size on every
// screen, what is marked goes from one into the other by button, menu and
// mouse, and a menu of the phone comes from the bottom. Works in a folder of
// its own (the program calls it its only disk) and in a vault of its own.
//
//   node internal/web/test/windows.browser.js [FOLDER FOR PICTURES]
"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const repo = path.join(__dirname, "..", "..", "..");
const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "cc-windows-")));
const pictures = process.argv[2] || "";
const port = 32800 + process.pid % 350 * 2; // below the ports the system hands out
const base = `http://127.0.0.1:${port}/`;
const mine = path.join(root, "Mine").slice(1); // as the disk "/" names it
const A = mine + "/A", B = mine + "/B";

const shot = async (page, name) => { if (pictures) await page.screenshot({ path: path.join(pictures, name + ".png") }); };
const row = (page, name) => page.locator("#entries .entry", { has: page.locator(`.name-text:text-is("${name}")`) });
const names = (page) => page.$$eval("#entries .entry .name-text", (l) => l.map((x) => x.textContent));
const to = (page, p) => page.evaluate((x) => { location.hash = "#v=disk-root&p=" + encodeURIComponent(x); }, p);
const box = (page, sel) => page.$eval(sel, (x) => { const r = x.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height, end: r.bottom }; });
// A sheet slides in: on a slow computer it is still on its way after any fixed pause.
const rest = (page, sel) => page.$eval(sel, (x) => Promise.all(x.getAnimations().map((a) => a.finished)).then(() => {}));
const colour = (loc) => loc.evaluate((x) => getComputedStyle(x).backgroundColor);
const until = async (what, fn, tenths = 120) => {
  for (let i = 0; i < tenths; i++) { if (await fn()) return; await new Promise((ok) => setTimeout(ok, 100)); }
  throw new Error("waited for: " + what);
};
const there = (dir, name) => fs.existsSync(path.join("/", dir, name));

// One window: a frame around the whole folder, its first and last line stay.
async function one(page) {
  await to(page, mine + "/Long");
  await until("the long folder", async () => (await names(page)).length === 120);
  await page.evaluate(() => scrollTo(0, 900));
  await page.waitForTimeout(150);
  const cap = await box(page, ".win-cap"), foot = await box(page, "#win-foot"), bar = await box(page, ".topbar"), high = page.viewportSize().height;
  assert.ok(cap.y > bar.end && cap.y < bar.end + 20, `the title stays under the bar: ${cap.y}`);
  assert.ok(foot.end <= high && foot.end > high - 20, `the last line stays: ${foot.end} of ${high}`);
  // Between the bar and the frame nothing of the list shows.
  const between = await page.evaluate((y) => document.elementFromPoint(innerWidth / 2, y).closest(".entry") === null, (bar.end + cap.y) / 2);
  assert.ok(between, "a row above the title");
  await page.evaluate(() => scrollTo(0, 0));

  // Under the mouse is not marked, and both are easy to tell apart.
  const a = row(page, "Note 003.txt"), b = row(page, "Note 005.txt");
  const plain = await colour(b);
  await a.hover();
  await a.locator(".pick-box").click();
  await b.hover();
  const under = await colour(b), marked = await colour(a);
  assert.equal(new Set([plain, under, marked]).size, 3, `plain ${plain}, under the mouse ${under}, marked ${marked}`);
  assert.notEqual(await b.evaluate((x) => getComputedStyle(x).boxShadow), "none", "the stripe");
  assert.match(await page.textContent("#win-picked"), /^1 selected, 1 B$/);
  await shot(page, "one");
  await page.keyboard.press("Escape");
  await until("nothing marked", async () => (await page.textContent("#win-picked")) === "");

  // The bar of the places.
  assert.equal(await page.locator("#drive-bar button", { hasText: "Vault" }).count(), 1);
  await page.click("#bar-places");
  await page.waitForSelector("#places-menu");
  await page.keyboard.press("Escape");
  assert.equal(await page.locator("#places-menu").count(), 0);

  // The menu of a film: what changes it is one step further.
  await to(page, A);
  await row(page, "Film.mkv").click({ button: "right" });
  assert.equal(await page.isVisible("#row-over"), false, "no other window yet");
  assert.equal(await page.isVisible("#row-mp4"), false);
  await page.hover("#row-video");
  await page.waitForSelector("#row-mp4", { state: "visible" });
  await shot(page, "menu");
  const sub = await box(page, "#row-sub-pop"), menu = await box(page, "#row-menu");
  assert.ok(sub.x >= menu.x + menu.w || sub.x + sub.w <= menu.x, "the second menu beside the first");
  assert.ok(sub.end <= high && sub.x + sub.w <= page.viewportSize().width, "all of it on the screen");
  await page.hover("#row-rename");
  assert.equal(await page.isVisible("#row-mp4"), false);
  await page.keyboard.press("Escape");
}

// Every menu shows whole and goes again (0.71): with Esc, with a press beside
// it, and with one in the other window. f: the page or one of its windows.
async function menus(page, f, what, out) {
  const ways = [["Esc", () => page.keyboard.press("Escape")], ["beside", () => f.locator("#win-foot").click({ position: { x: 4, y: 8 } })]];
  if (out) ways.push(["the other window", out]);
  const right = { button: "right" }, rows = f.locator("#entries .entry"), last = rows.last();
  const list = [
    ["#new-pop", () => f.click("#new-button")], ["#places-menu", () => f.click("#bar-places")], [".col-menu", () => f.click("#entries-head .col-more")],
    [".col-menu", () => f.click("#entries-head .col-name", right)], ["#ctx-menu", () => f.locator("#drive-bar button", { hasText: "Vault" }).click(right)],
    ["#ctx-menu", () => f.locator("#crumbs [data-place]").last().click(right)],
    ["#row-menu", () => last.click(right)], ["#row-menu", () => last.locator(".more").click()], ["#row-menu", () => row(f, "Film.mkv").click(right)],
  ];
  let i = 0;
  for (const [sel, open] of list) {
    const [by, close] = ways[i++ % ways.length], hash = await f.evaluate(() => location.hash);
    await open();
    await f.waitForSelector(sel, { state: "visible" });
    const whole = (s) => f.evaluate((x) => {
      const m = document.querySelector(x), r = m.getBoundingClientRect();
      return r.left >= 0 && r.top >= 0 && r.right <= innerWidth + 0.5 && r.bottom <= innerHeight + 0.5 && m.scrollHeight <= m.clientHeight + 1 && document.documentElement.scrollWidth <= innerWidth;
    }, s);
    assert.ok(await whole(sel), `${what}: ${sel} is cut off`);
    if (sel === "#row-menu" && await f.isVisible("#row-video")) {
      await f.hover("#row-video");
      assert.ok(await whole("#row-sub-pop"), what + ": the second menu is cut off");
    }
    await close();
    await until(`${what}: ${sel} to go (${by})`, () => f.evaluate((x) => { const m = document.querySelector(x); return !m || m.hidden; }, sel), 20);
    assert.equal(await f.evaluate(() => location.hash), hash, "the press only closed the menu");
  }
}

// The zoom keys of the browser move the slider, not the page around it.
async function zoomKeys(page, what) {
  const high = async () => (await box(page, what)).h, was = await high(), bar = (await box(page, ".topbar")).w;
  const turned = (by) => page.evaluate((deltaY) => !document.querySelector("#main-view").dispatchEvent(new WheelEvent("wheel", { deltaY, ctrlKey: true, bubbles: true, cancelable: true })), by);
  for (let i = 0; i < 4; i++) assert.ok(await turned(-100), what + ": the browser's own zoom is held back");
  await until("larger by the wheel", async () => await high() > was + 4);
  await page.waitForTimeout(350);
  await page.keyboard.press("Control+0");
  await until("as usual", async () => Math.abs(await high() - was) < 1);
  await page.keyboard.press("Control+-");
  await until("smaller by the key", async () => await high() < was - 1);
  await page.keyboard.press("Control++");
  await page.keyboard.press("Control++");
  await until("larger by the key", async () => await high() > was + 1);
  await page.keyboard.press("Control+0");
  await until("as usual again", async () => Math.abs(await high() - was) < 1);
  assert.equal((await box(page, ".topbar")).w, bar);
  await page.evaluate(() => UI.openDialog(document.createElement("p")));
  assert.equal(await turned(-100), false, "in a dialog it is the browser's");
  await page.evaluate(() => UI.closeDialog());
  assert.equal(await page.evaluate(() => !document.querySelector("#main-view").dispatchEvent(new WheelEvent("wheel", { deltaY: 100, bubbles: true, cancelable: true }))), false, "scrolling stays scrolling");
}

// The slider at the bottom: rows as low as in a file manager, and all around
// them goes with it; kept on this device.
async function size(page) {
  await to(page, A);
  await row(page, "Film.mkv").waitFor();
  const before = [(await box(page, "#entries .entry")).h, (await box(page, ".win-cap")).h, (await box(page, "#drive-bar")).h, (await box(page, "#win-foot")).h];
  await page.focus("#rows-range");
  await page.keyboard.press("Home");
  await until("low rows", async () => (await box(page, "#entries .entry:nth-child(2)")).h <= 22);
  const after = [(await box(page, "#entries .entry")).h, (await box(page, ".win-cap")).h, (await box(page, "#drive-bar")).h, (await box(page, "#win-foot")).h];
  after.forEach((h, i) => assert.ok(h < before[i], `smaller, too: ${after} of ${before}`));
  await page.setViewportSize({ width: 1000, height: 560 });
  await menus(page, page, "low rows");
  await page.reload();
  await row(page, "Film.mkv").waitFor();
  assert.ok((await box(page, "#entries .entry:nth-child(2)")).h <= 22, "kept");
  await shot(page, "low");
  for (let i = 0; i < 7; i++) await page.click("#rows-more");
  await until("as before", async () => Math.abs((await box(page, "#entries .entry")).h - before[0]) < 1);
  await menus(page, page, "one window");
  await page.setViewportSize({ width: 1280, height: 860 });
  await zoomKeys(page, "#entries .entry");

  // "Cut the video" of a row opens the film with the bar of the cut.
  await row(page, "Film.mkv").click({ button: "right" });
  await page.hover("#row-video");
  await page.click("#row-snip");
  await page.waitForSelector("#viewer-cut-panel:not([hidden])");
  await page.click("#viewer-close");

  // The free place under the list has a menu, and a favorite one as well;
  // the folders used last are names, not "[object ...]".
  await page.locator("#folder-view").click({ button: "right", position: { x: 600, y: 500 } });
  await page.locator("#ctx-menu button", { hasText: "Add to the favorites" }).click();
  await until("the star", async () => (await page.textContent("#crumbs .star")) === "★");
  await page.evaluate(() => fetch("/api/places", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ do: "visit", vault: "disk-root", path: decodeURIComponent(location.hash.split("p=")[1].replaceAll("+", " ")).replace(/A$/, "Long") }) }));
  await page.reload();
  await row(page, "Film.mkv").waitFor();
  await page.click("#bar-places");
  const text = await page.innerText("#places-menu");
  assert.ok(!text.includes("[object") && /Used last\s+Long/.test(text), text);
  await page.locator("#places-menu .menu-name").first().click({ button: "right" });
  await page.locator("#ctx-menu button", { hasText: "Remove from the favorites" }).click();
  await until("no star", async () => (await page.textContent("#crumbs .star")) === "☆");
}

// The cards of the start page have the slider, too, the hits of a search the
// one of the rows; and a vault that became a drive meanwhile is known as one.
async function start(page) {
  await page.evaluate(() => { location.hash = "#"; });
  await page.waitForSelector("#vault-list .vault-card");
  const card = () => box(page, "#vault-list .vault-card");
  const before = await card();
  await page.focus("#cards-range");
  await page.keyboard.press("Home");
  await until("small cards", async () => (await card()).w < before.w * 0.8 && (await card()).h < before.h * 0.7);
  await shot(page, "start-small");
  await page.reload();
  await page.waitForSelector("#vault-list .vault-card");
  assert.ok((await card()).h < before.h * 0.7, "kept");
  await page.fill("#search", "nothing has this name");
  await page.waitForSelector("#home-hits-block:not([hidden])");
  await until("the slider of the rows", async () => (await page.getAttribute("#cards-range", "max")) === "96");
  await page.fill("#search", "");
  await until("the slider of the cards", async () => (await page.getAttribute("#cards-range", "max")) === "140");
  for (let i = 0; i < 10; i++) await page.click("#cards-more");
  await until("as before", async () => Math.abs((await card()).h - before.h) < 1);
  await zoomKeys(page, "#vault-list .vault-card");
  await to(page, A);
  await row(page, "Film.mkv").waitFor();
  const vault = page.locator("#drive-bar button", { hasText: "Vault" }), entry = (text) => page.locator("#ctx-menu button", { hasText: text });
  await vault.click({ button: "right" });
  await entry("Connect as drive").waitFor();
  await page.keyboard.press("Escape");
  // Connected behind the back of this page: from another window or the tray.
  const call = (what, more) => page.evaluate(async ([to, body]) => {
    const id = (await (await fetch("/api/vaults")).json()).vaults[0].id;
    return (await fetch("/api/drives/" + to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ id, ...body }) })).ok;
  }, [what, more]);
  if (process.platform !== "linux" || !(await call("connect", { point: path.join(root, "drive") }))) { console.log("no FUSE here: the drive is left out"); return; }
  await vault.click({ button: "right" });
  await entry("Disconnect the drive").click();
  await until("no drive any more", () => page.evaluate(async () => !(await (await fetch("/api/vaults")).json()).vaults[0].drive));
  await vault.click({ button: "right" });
  await entry("Connect as drive").click();
  await page.waitForSelector(".dialog");
  await page.fill(".dialog input[type=text]", path.join(root, "drive"));
  await page.click(".dialog .primary");
  await page.waitForSelector(".dialog", { state: "hidden" });
  await vault.click({ button: "right" });
  await entry("Disconnect the drive").click();
  await until("no drive again", () => page.evaluate(async () => !(await (await fetch("/api/vaults")).json()).vaults[0].drive));
}

async function two(page) {
  await to(page, A);
  await until("the folder", async () => (await names(page)).includes("Film.mkv"));
  await page.click("#win-two");
  const pane = async (side) => { const f = await (await page.waitForSelector(`[data-side=${side}] iframe`)).contentFrame(); await f.waitForSelector("#entries"); return f; };
  const left = await pane("left"), right = await pane("right");
  const shows = (f, ...want) => until("the rows " + want, async () => (await names(f)).join() === want.join());
  const isOn = (side) => until(side + " is the one in use", () => page.$eval(`[data-side=${side}]`, (x) => x.classList.contains("on")));
  await until("both folders", async () => (await names(left)).length === 5 && (await names(right)).length === 5);
  for (const size of [{ width: 1100, height: 700 }, { width: 1366, height: 768 }, { width: 1920, height: 1080 }, { width: 1280, height: 860 }]) {
    await page.setViewportSize(size);
    await page.waitForTimeout(100);
    const l = await box(page, "[data-side=left]"), r = await box(page, "[data-side=right]");
    assert.deepEqual([l.w, l.h, l.y], [r.w, r.h, r.y], "the same size at " + size.width);
    assert.ok(l.end > size.height - 20 && l.end <= size.height && r.x + r.w > size.width - 20, "they fill the screen");
    assert.equal(await left.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "no scrolling sideways at " + size.width);
  }

  await page.setViewportSize({ width: 1000, height: 620 });
  await menus(page, left, "left", () => right.locator("#win-foot").click({ position: { x: 4, y: 8 } }));
  await menus(page, right, "right", () => page.click("#mid-same"));
  await page.setViewportSize({ width: 1280, height: 860 });
  // Tab goes to and fro, and the arrow keys work there at once.
  await row(left, "One.txt").focus();
  await page.keyboard.press("Tab");
  await isOn("right");
  await page.keyboard.press("ArrowDown");
  assert.ok(await right.evaluate(() => document.activeElement.classList.contains("entry")), "a row has the keys");
  await page.keyboard.press("Tab");
  await isOn("left");

  // The other folder on the right, through its bar and its path.
  await to(right, B);
  await shows(right, "There.txt");
  await until("its title", async () => (await page.textContent("[data-side=right] .pane-cap strong")) === "B");

  // Nothing marked: it says so and does nothing.
  await row(left, "One.txt").hover();
  await page.click("[data-side=left] .pane-cap");
  await page.click("#mid-copy");
  await page.waitForSelector("#toast:not([hidden])");
  assert.equal(there(B, "One.txt"), false);

  // Copy with the button.
  await row(left, "One.txt").hover();
  await row(left, "One.txt").locator(".pick-box").click();
  await isOn("left");
  await shot(page, "two");
  await page.click("#mid-copy");
  await shows(right, "One.txt", "There.txt");
  assert.ok(there(A, "One.txt") && there(B, "One.txt"));
  assert.equal(await left.isVisible("#transfers"), false, "the tasks show once, around both");

  // Move with the menu of a row.
  await row(left, "Two.txt").click({ button: "right" });
  await left.click("#row-over");
  await shows(right, "One.txt", "There.txt", "Two.txt");
  await shows(left, "Sub", "Film.mkv", "One.txt", "Three.txt");
  assert.ok(!there(A, "Two.txt"));

  // With the mouse from the left list into the open folder on the right ...
  const drag = async (from, dest, ctrl, low = 0) => {
    const a = await from.boundingBox(), b = await dest.boundingBox(); b.y += low;
    await page.mouse.move(a.x + 120, a.y + a.height / 2);
    await page.mouse.down();
    await page.mouse.move(a.x + 140, a.y + a.height / 2 + 4, { steps: 4 });
    await page.mouse.move(b.x + 120, b.y + b.height / 2, { steps: 12 });
    if (ctrl) await page.keyboard.down("Control");
    await page.mouse.move(b.x + 124, b.y + b.height / 2 + 2, { steps: 3 });
    await page.mouse.up();
    if (ctrl) await page.keyboard.up("Control");
  };
  await drag(row(left, "Three.txt"), right.locator("#entries .entry").last(), false, 150); // below the last row
  await shows(right, "One.txt", "There.txt", "Three.txt", "Two.txt");
  assert.ok(!there(A, "Three.txt") && there(B, "Three.txt"));
  // ... and onto a folder on the left, back again, as a copy.
  await drag(row(right, "There.txt"), row(left, "Sub"), true);
  await until("the copy in the folder", () => there(A + "/Sub", "There.txt"));
  assert.ok(there(B, "There.txt"));

  // The one search field is that of the window in use.
  await isOn("right");
  await page.fill("#two-search", "three");
  await shows(right, "Three.txt");
  assert.equal((await names(left)).length, 3);
  await page.fill("#two-search", "");
  await shows(right, "One.txt", "There.txt", "Three.txt", "Two.txt");

  // The search over the whole computer (0.69) works in a window, too: from
  // its start page, and a hit leads to its folder in the same window.
  await right.evaluate(() => { location.hash = "#"; });
  await until("the start page beside a folder", () => right.isVisible("#home-view"));
  await until("the field to say what it searches", async () => /on this computer/.test(await page.getAttribute("#two-search", "placeholder")) || (await page.click("[data-side=left] .pane-cap"), await page.click("[data-side=right] .pane-cap"), false));
  const hit = right.locator("#home-hits .entry", { hasText: "Three.txt" }).filter({ hasText: "/" + B });
  await page.fill("#two-search", "three.txt");
  // The first index of the real disk may take its time (a computer of GitHub
  // fetches its disk from the network), only then the hit has to be there.
  const info = () => right.textContent("#home-hits-info");
  await until("the index", async () => /entries, checked/.test(await info()), 900);
  await until("the hit", async () => (await hit.count()) === 1).catch(async (e) => { throw new Error(`${e.message}: ${await info()} ${await right.locator("#home-hits").innerText()}`); });
  await shot(page, "two-search");
  await hit.locator(".more").click();
  await right.click("#row-folder");
  await shows(right, "One.txt", "There.txt", "Three.txt", "Two.txt");
  await until("the field to be that of the folder again", async () => (await page.inputValue("#two-search")) === "");

  // F6 goes to the other window, Swap and Same folder do what they say.
  await right.locator("#entries .entry").first().focus();
  await page.keyboard.press("F6");
  await isOn("left");
  await page.click("#mid-swap");
  await shows(left, "One.txt", "There.txt", "Three.txt", "Two.txt");
  await shows(right, "Sub", "Film.mkv", "One.txt");
  await page.reload();
  const l2 = await pane("left"), r2 = await pane("right");
  await shows(l2, "One.txt", "There.txt", "Three.txt", "Two.txt");
  await shows(r2, "Sub", "Film.mkv", "One.txt");
  await page.click("[data-side=left] .pane-cap");
  await page.click("#mid-same");
  await shows(r2, "One.txt", "There.txt", "Three.txt", "Two.txt");

  // A file opens over the whole page, and comes back into its window.
  await row(l2, "One.txt").click();
  await until("the whole page", async () => { const b = await box(page, "[data-side=left] iframe"); return b.w === 1280 && b.h === 860; });
  await shot(page, "two-file");
  await l2.click("#viewer-close");
  await until("its own place", async () => (await box(page, "[data-side=left] iframe")).w < 640);

  // The look changes in both, and a vault takes a file, too.
  await page.click("#theme-button");
  const theme = await page.evaluate(() => document.documentElement.dataset.theme);
  for (const f of [l2, r2]) await until("the theme", () => f.evaluate((t) => document.documentElement.dataset.theme === t, theme));
  await r2.locator("#drive-bar button", { hasText: "Vault" }).click();
  await until("the empty vault", () => r2.isVisible("#folder-empty"));
  await row(l2, "Two.txt").click({ button: "right" });
  await l2.click("#row-across");
  await shows(r2, "Two.txt");
  await shot(page, "two-vault");

  // Locked: one page asks for the password, not two small ones.
  await page.click("#menu-button");
  await page.click("#menu-lock");
  await page.waitForSelector("#lock-password", { state: "visible" });
  assert.equal(await page.locator("iframe").count(), 0);
  await page.fill("#lock-password", "only for this test");
  await page.click("#lock-submit");
  const l3 = await pane("left");
  await shows(l3, "One.txt", "There.txt", "Three.txt", "Two.txt");

  // One window again: the folder of the window in use.
  await page.click("#win-one");
  await shows(page, "One.txt", "There.txt", "Three.txt", "Two.txt");
  assert.equal(await page.locator("iframe").count(), 0);
  await page.setViewportSize({ width: 900, height: 700 });
  await until("no room for two", () => page.isHidden("#win-two"));
}

// What the Explorer opens with the program: the page goes to its folder and
// opens it, also when it has to ask for the master password first.
async function opened(page) {
  const at = (p) => base + "#open=" + encodeURIComponent(path.join("/", p));
  await page.goto("about:blank");
  await page.goto(at(B + "/There.txt"));
  await page.waitForSelector("#viewer:not([hidden])");
  assert.match(await page.textContent("#viewer-title"), /There\.txt/);
  assert.ok(!page.url().includes("open="), "not in the address any more: " + page.url());
  await page.click("#viewer-close");
  assert.ok((await names(page)).includes("There.txt"), "its folder under it");
  await page.click("#menu-button");
  await page.click("#menu-lock");
  await page.waitForSelector("#lock-password", { state: "visible" });
  await page.goto("about:blank");
  await page.goto(at(A));
  await page.fill("#lock-password", "only for this test");
  await page.click("#lock-submit");
  await until("the folder", async () => (await names(page)).includes("Film.mkv"));
}

// buttons: every entry of a sheet is seen as a button (0.72): an edge all
// around, a symbol, room to the next one, high enough for a finger.
async function buttons(page, sheet) {
  const bad = await page.evaluate((sel) => {
    const ground = getComputedStyle(document.querySelector(sel)).backgroundColor;
    const list = [...document.querySelectorAll(sel + ' [role="menuitem"]')].filter((b) => b.id !== "row-video" && b.offsetParent);
    const boxes = list.map((b) => b.getBoundingClientRect());
    return list.filter((b, i) => {
      const c = getComputedStyle(b), r = boxes[i];
      const near = boxes.some((o, k) => k !== i && o.left < r.right + 5 && o.right > r.left - 5 && o.top < r.bottom + 5 && o.bottom > r.top - 5);
      return near || r.height < 44 || c.backgroundColor === ground || parseFloat(c.borderRadius) < 8 || !b.querySelector("svg") || b.scrollWidth > b.clientWidth + 1;
    }).map((b) => b.id || b.textContent);
  }, sheet);
  assert.deepEqual(bad, [], sheet + ": not seen as buttons");
}

async function phone(page) {
  await page.goto(base + "#v=disk-root&p=" + encodeURIComponent(A));
  await until("the folder", async () => (await names(page)).includes("Film.mkv"));
  const wide = page.viewportSize().width, high = page.viewportSize().height;
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "sideways");
  assert.ok((await box(page, ".topbar")).h < 62, "the bar at the top is one line");
  assert.equal(await page.isVisible("#win-two"), false);
  const r = await box(page, "#entries .entry");
  assert.ok(r.h >= 44 && r.h <= 56, "a row: " + r.h);
  await shot(page, "phone");
  await row(page, "Film.mkv").locator(".more").tap();
  await page.waitForTimeout(300);
  await rest(page, "#row-menu");
  const m = await box(page, "#row-menu");
  assert.ok(m.x === 0 && m.w === wide && Math.abs(m.end - high) < 1, "the menu stands at the bottom");
  assert.equal(await page.textContent("#row-name"), "Film.mkv");
  for (const id of ["row-open", "row-move", "row-copy", "row-rename"]) assert.ok((await box(page, "#" + id)).h >= 56, id + " is a large key");
  assert.ok(await page.isVisible("#row-mp4"), "what changes a film is in the sheet");
  await buttons(page, "#row-menu");
  const last = await box(page, "#row-delete");
  assert.ok(last.end <= high && last.w > wide - 40, "delete alone at the end");
  await shot(page, "phone-menu");
  await page.touchscreen.tap(wide / 2, 20);
  await until("the menu to go", () => page.isHidden("#row-menu"));
  assert.equal(await page.evaluate(() => location.hash.includes("p=")), true, "the tap beside it did nothing else");
  await page.tap("#new-button");
  await page.waitForTimeout(300);
  await shot(page, "phone-new");
  await rest(page, "#new-pop");
  const sheet = await box(page, "#new-pop");
  assert.ok(sheet.w === wide && Math.abs(sheet.end - high) < 1, "New is a sheet, too");
  await page.touchscreen.tap(wide / 2, 20);
  await until("New to go", () => page.isHidden("#new-pop"));
  await page.tap("#win-select .ghost");
  await row(page, "One.txt").tap();
  await until("one marked", () => page.isVisible("#select-bar"));
  await page.tap("#select-clear");
  await page.tap("#menu-button");
  await page.waitForSelector("#menu-theme", { state: "visible" });
  await page.waitForTimeout(300);
  await shot(page, "phone-main");
  assert.ok(await page.isVisible("#menu-add"));
  assert.equal(await page.isVisible("#menu-signout"), false, "signing out is for other devices");
  await buttons(page, "#menu");
  // Another language takes the words only, not the symbols and keys.
  for (const [lang, word] of [["de", "Einstellungen"], ["en", "Settings"]]) {
    await page.tap(`#menu [data-lang="${lang}"]`);
    await until("the words in " + lang, async () => (await page.textContent("#menu-settings")).trim() === word);
    await buttons(page, "#menu");
    assert.equal(await page.locator("#row-move svg, #row-move kbd").count(), 2);
  }
  await page.touchscreen.tap(wide / 2, 20);
  // From folder to folder the title keeps one star and the plus (until 0.71
  // the second folder had "null" there), and the plus still works.
  const title = async (what) => {
    assert.equal(await page.locator("#win-slot .star").count(), 1, what + ": one star");
    assert.equal((await page.textContent("#win-slot")).replace(/\s+/g, " ").trim().replace("★", "☆"), "☆ + New", what);
    await page.tap("#new-button");
    await page.waitForSelector("#new-pop", { state: "visible" });
    await page.waitForTimeout(250);
    await page.touchscreen.tap(wide / 2, 20);
    await until("New to go", () => page.isHidden("#new-pop"));
  };
  await title("the first folder");
  await page.tap("#win-up");
  await until("one folder up", async () => (await names(page)).includes("Long"));
  await title("the second folder");
  await row(page, "B").tap();
  await until("the third", async () => (await names(page)).includes("There.txt"));
  await title("the third folder");
  await page.tap("#win-slot .star");
  await until("a favorite", async () => (await page.textContent("#win-slot .star")) === "★");
  await page.setViewportSize({ width: 820, height: 717 }); // turned, or a window made wider: all go back to their places
  await until("the star by the path", () => page.evaluate(() => !!document.querySelector("#crumbs .star") && !!document.querySelector("#folder-tools .new-menu") && !document.querySelector("#win-slot").textContent));
  await page.setViewportSize({ width: wide, height: high });
  await until("the star in the title again", () => page.evaluate(() => !!document.querySelector("#win-slot .star") && !!document.querySelector("#win-slot .new-menu")));
  await title("narrow again");
}

async function run() {
  const home = path.join(root, "home"), exe = path.join(root, "cryptcentral");
  if (pictures) fs.mkdirSync(pictures, { recursive: true });
  execFileSync("go", ["build", "-o", exe, "."], { cwd: repo, stdio: "inherit" });
  fs.mkdirSync(home);
  for (const d of ["A/Sub", "B", "Long"]) fs.mkdirSync(path.join("/", mine, d), { recursive: true });
  for (const n of ["A/One.txt", "A/Two.txt", "A/Three.txt", "A/Film.mkv", "B/There.txt"]) fs.writeFileSync(path.join("/", mine, n), "x");
  for (let i = 1; i <= 120; i++) fs.writeFileSync(path.join("/", mine, "Long", `Note ${String(i).padStart(3, "0")}.txt`), "x");
  fs.writeFileSync(path.join(home, "CryptCentral.ini"), `port = ${port}\n`);
  const program = spawn(exe, ["-no-browser", "-no-tray"], { env: { ...process.env, CRYPTCENTRAL_HOME: home } });
  const browser = await chromium.launch();
  try {
    const url = await new Promise((resolve, reject) => {
      let out = "";
      program.stdout.on("data", (d) => { out += d; const m = out.match(/http:\S+\?t=\w+/); if (m) resolve(m[0]); });
      program.on("exit", () => reject(new Error("the program ended: " + out)));
      setTimeout(() => reject(new Error("the program does not start: " + out)), 30000).unref();
    });
    const context = await browser.newContext({ viewport: { width: 1280, height: 860 } });
    const page = await context.newPage();
    page.on("pageerror", (e) => { throw e; });
    page.setDefaultTimeout(15000);
    await page.goto(url);
    await page.evaluate(async (at) => {
      const post = async (to, body) => { const r = await fetch(to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }); if (!r.ok) throw new Error(to + " " + await r.text()); };
      await post("/api/setup", { password: "only for this test" });
      await post("/api/vaults/create", { name: "Vault", location: { path: at }, crypt: { filenameEncryption: "standard", directoryNameEncryption: true, filenameEncoding: "base32", suffix: ".bin" }, keys: { password: "vault password", salt: "vault salt" }, profile: "films" });
    }, path.join(root, "V"));
    await page.reload();
    await page.waitForSelector("#computer-card .vault-card");
    await one(page);
    await size(page);
    await start(page);
    await two(page);
    await opened(page);
    const hand = await browser.newContext({ viewport: { width: 390, height: 717 }, hasTouch: true, isMobile: true, deviceScaleFactor: pictures ? 2 : 1, storageState: await context.storageState() });
    const p = await hand.newPage();
    p.on("pageerror", (e) => { throw e; });
    p.setDefaultTimeout(15000);
    await phone(p);
    console.log("the folder as a window, two windows, phone: ok");
  } catch (err) {
    if (pictures) for (const c of browser.contexts()) for (const p of c.pages()) await p.screenshot({ path: path.join(pictures, "failed.png") });
    throw err;
  } finally {
    await browser.close();
    program.kill();
    await new Promise((ok) => (program.exitCode !== null ? ok() : program.on("exit", ok)));
    fs.rmSync(root, { recursive: true, force: true });
  }
}

run().catch((err) => { console.error(err); process.exit(1); });
