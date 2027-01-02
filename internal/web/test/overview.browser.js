// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The overviews of films (overview.js) of the real program in a real
// browser (Chromium, through Playwright): beside the pointer, from the menu,
// a tap on a moment starts the film there, in the player too; the window
// that makes many, with its preview; from one film to the next with the arrow
// keys or a swipe; and all of it on a phone, upright and on its side. Needs ffmpeg for the test films, the program downloads its own:
//
//   node internal/web/test/overview.browser.js [FOLDER FOR PICTURES] [A FILM OF ONE'S OWN]
"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const repo = path.join(__dirname, "..", "..", "..");
const root = fs.mkdtempSync(path.join(os.tmpdir(), "cc-overview-"));
const pictures = process.argv[2] || "", own = process.argv[3] || "";
const scale = pictures ? 2 : 1;
const shot = async (page, name) => { if (pictures) await page.waitForTimeout(300); if (pictures) await page.screenshot({ path: path.join(pictures, name + ".png") }); };

function film(name, seconds) {
  if (own && name.endsWith(".mkv")) return fs.copyFileSync(own, path.join(root, "films", name));
  execFileSync("ffmpeg", ["-v", "error", "-y", "-f", "lavfi", "-i", `testsrc2=s=854x480:r=24:d=${seconds}`, "-f", "lavfi", "-i", `sine=d=${seconds}`,
    "-c:v", "libx264", "-preset", "ultrafast", "-g", "48", "-pix_fmt", "yuv420p", "-c:a", "aac", path.join(root, "films", name)]);
}

const post = (page, to, body) => page.evaluate(async ([to, body]) => {
  const r = await fetch(to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  if (!r.ok) throw new Error(to + " " + r.status + " " + await r.text());
  return r.json();
}, [to, body]);
const row = (page, name) => page.locator("#entries .entry", { hasText: name }).first();
const shown = (page) => page.waitForFunction(() => { const i = document.querySelector(".ov-body img"); return i && i.complete && i.naturalWidth > 0; }, null, { timeout: 30000 });
const plays = (page, at) => page.waitForFunction((at) => { const m = document.querySelector("#viewer video"); return m && m.readyState > 1 && Math.abs(m.currentTime - at) < 3; }, at, { timeout: 15000 }).catch(async (e) => {
  // It fails once in a while, also without load (0.65: twice in some 50 runs): say what was there.
  console.error("plays, at " + at + ":", await page.evaluate(() => { const m = document.querySelector("#viewer video"); return m ? { at: m.currentTime, ready: m.readyState, network: m.networkState, seeking: m.seeking, paused: m.paused, error: m.error && m.error.message } : { viewer: !document.getElementById("viewer").hidden, overview: !!document.querySelector(".ov"), lock: !document.getElementById("lock-view").hidden }; }));
  console.error("the finger before:", await page.evaluate(() => (window.touched || []).slice(-40)));
  throw e;
});
const secondsOf = (label) => label.match(/[\d:]+$/)[0].split(":").reduce((s, x) => 60 * s + Number(x), 0);
const fits = async (page, what) => assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), what + ": wider than the screen");

async function pointer(page) {
  const pic = row(page, "One.mp4").locator(".thumb.has-pic");
  await pic.waitFor({ timeout: 20000 });
  await pic.hover();
  await page.waitForSelector(".thumb-pop:not([hidden])");
  // Nothing there yet: made because the pointer stays.
  await page.waitForFunction(() => { const p = document.querySelector(".thumb-pop.ov:not([hidden])"); return p && p.firstChild.complete && p.firstChild.naturalWidth === 1280; }, null, { timeout: 20000 });
  const box = await page.locator(".thumb-pop").boundingBox();
  const size = page.viewportSize();
  assert.ok(box.x >= 0 && box.y >= 0 && box.x + box.width <= size.width && box.y + box.height <= size.height, "the picture is on the screen: " + JSON.stringify(box));
  await shot(page, "pointer");
  await page.mouse.move(5, 5);
  await page.waitForFunction(() => document.querySelector(".thumb-pop").hidden);
}

async function menu(page) {
  await row(page, "One.mp4").click({ button: "right" });
  await page.click("#row-overview");
  await shown(page);
  assert.equal(await page.locator(".ov-at:visible").count(), 20);
  await shot(page, "window");
  // As a JPEG: beside the film, and as a file for this device (1.0.2).
  await page.click(".ov-more button >> text=Save beside the video");
  await row(page, "One.jpg").waitFor({ timeout: 15000, state: "attached" });
  const [down] = await Promise.all([page.waitForEvent("download"), page.click(".ov-more button >> text=Save to this device")]);
  assert.equal(down.suggestedFilename(), "One.jpg");
  assert.deepEqual([...fs.readFileSync(await down.path()).subarray(0, 3)], [0xff, 0xd8, 0xff], "a JPEG");
  const jpg = fs.readFileSync(await down.path());
  const wide = jpg.readUInt16BE(jpg.indexOf(Buffer.from([0xff, 0xc0])) + 7); // the size in its header
  assert.ok(wide > 2700, "large and sharp (1.0.4): " + wide);
  // The quality beside the button (1.0.5) counts at once, and is remembered.
  await page.selectOption(".ov-quality", "small");
  const [less] = await Promise.all([page.waitForEvent("download"), page.click(".ov-more button >> text=Save to this device")]);
  assert.ok(fs.statSync(await less.path()).size < 0.7 * jpg.length, "a smaller file");
  assert.equal(await page.evaluate(() => localStorage.getItem("cc.overviewQuality")), "small");
  const vault = new URL(page.url()).hash.match(/v=([^&]+)/)[1];
  await post(page, "/api/files/delete", { vault, paths: ["One.jpg"], forGood: true });
  const tenth = page.locator(".ov-at").nth(9);
  const at = secondsOf(await tenth.getAttribute("aria-label"));
  assert.ok(at > 20 && at < 40, "the middle of a film of a minute: " + at);
  await tenth.click();
  await plays(page, at);
  assert.ok(!await page.locator(".ov").isVisible());
  // In the player: another moment of the same film.
  await page.click("#viewer-overview");
  await shown(page);
  const last = page.locator(".ov-at").nth(18);
  const late = secondsOf(await last.getAttribute("aria-label"));
  await last.click();
  await plays(page, late);
  // The next film begins where it begins.
  await page.keyboard.press("n");
  await page.waitForFunction(() => document.getElementById("viewer-title").textContent !== "One.mp4");
  await page.waitForFunction(() => { const m = document.querySelector("#viewer video"); return m && m.readyState > 1; }, null, { timeout: 15000 });
  assert.ok(await page.evaluate(() => document.querySelector("#viewer video").currentTime) < 10);
  await page.click("#viewer-close");
}

async function make(page) {
  await page.click("#select-button");
  await page.click("#select-all");
  await page.click("#select-overview");
  const note = (text) => page.waitForFunction((t) => (document.querySelector(".ov-note") || { textContent: "" }).textContent.includes(t), text, { timeout: 30000 });
  await note("20 pictures");
  await page.click(".ov-chip >> text=3 × 5");
  await note("15 pictures");
  await page.click("[data-id='c+']");
  await note("20 pictures");
  assert.equal(await page.evaluate(() => document.activeElement.dataset.id), "c+", "the focus stays on the button");
  await page.selectOption("[data-id=save]", "folder");
  // The tick stays: another grid takes the place of the old one all the same.
  assert.ok(await page.locator(".ov-set .check", { hasText: "Leave out" }).locator("input").isChecked());
  await shot(page, "make");
  await page.click(".ov button[type=submit]");
  await page.waitForFunction(() => { const s = [...document.querySelectorAll("#transfers-list .transfer")].map((x) => x.textContent).join(); return /Made: 3/.test(s) && /Done/.test(s); }, null, { timeout: 60000 });
  await shot(page, "job");
  await row(page, "Overviews").waitFor({ timeout: 10000 });
  await page.evaluate(() => document.getElementById("transfers-hide").click());
}

// other: the grid of one film changed; a page that was open all the time
// shows the new one too (0.62.1).
async function other(page) {
  const beside = await page.context().newPage();
  await beside.goto(page.url());
  const cells = async (p) => {
    await row(p, "Two.mp4").click({ button: "right" });
    await p.click("#row-overview");
    await shown(p);
    const n = await p.locator(".ov-at:visible").count();
    return n;
  };
  assert.equal(await cells(beside), 20);
  await beside.click(".ov .dialog-buttons .primary");
  assert.equal(await cells(page), 20);
  await page.click(".ov-more button >> text=Other grid");
  await page.click(".ov-chip >> text=5 × 6");
  await page.waitForFunction(() => document.querySelector(".ov-note").textContent.includes("30 pictures"), null, { timeout: 30000 });
  await page.click(".ov button[type=submit]");
  await page.waitForFunction(() => document.querySelectorAll(".ov-body .ov-at").length === 30, null, { timeout: 30000 });
  await page.click(".ov .dialog-buttons .primary");
  assert.equal(await cells(beside), 30, "the page that was open");
  await beside.close();
  assert.equal(await cells(page), 30);
  await page.click(".ov .dialog-buttons .primary");
}

// again: just what the user did (31.12.2026): the files and all kept
// overviews deleted, then 4 × 3 for the whole folder and for one film.
async function again(page) {
  await post(page, "/api/thumbs/clear", { sheets: true });
  await page.reload();
  await row(page, "Overviews").waitFor();
  await row(page, "Overviews").click({ button: "right" });
  await page.click("#row-delete");
  await page.click(".dialog-buttons .danger, .dialog-buttons .primary");
  await page.waitForFunction(() => ![...document.querySelectorAll("#entries .entry")].some((x) => x.textContent.includes("Overviews")), null, { timeout: 15000 });
  const less = async (id, times) => { for (let i = 0; i < times; i++) await page.click(`[data-id='${id}-']`); };
  await page.click("#select-button");
  await page.click("#select-all");
  await page.click("#select-overview");
  await page.click(".ov-chip >> text=4 × 5");
  await less("r", 2);
  await page.waitForFunction(() => document.querySelector(".ov-note").textContent.includes("12 pictures"), null, { timeout: 30000 });
  await page.click(".ov button[type=submit]");
  await row(page, "Overviews").waitFor({ timeout: 30000 });
  await page.waitForFunction(() => /Made: 3/.test(document.getElementById("transfers-list").textContent), null, { timeout: 30000 });
  await page.evaluate(() => document.getElementById("transfers-hide").click());
  for (const name of ["One.mp4", "Two.mp4", "Three.mkv"]) {
    await row(page, name).click({ button: "right" });
    await page.click("#row-overview");
    await shown(page);
    assert.deepEqual(await grid(page, ".ov-at"), [4, 12], name);
    await page.click(".ov .dialog-buttons .primary");
  }
}

// at waits until the window shows the overview of the film name, its pictures too.
const LONG = { "One.mp4": "1:00", "Two.mp4": "1:30", "Three.mkv": "0:45" }; // tells whose pictures they are
const at = (page, name, place) => page.waitForFunction(([name, place, long]) => {
  const t = document.querySelector(".ov-one h2"), f = document.querySelector(".ov-one .ov-facts"), p = document.querySelector(".ov-one .ov-place");
  return t && f && t.textContent === name && f.textContent.startsWith(long) && p.textContent.replace(/[^\d]+/g, " ").trim() === place;
}, [name, place, LONG[name]], { timeout: 30000 });
const title = (page) => page.locator(".ov-one h2").textContent();

// browse (0.64): V over a film, the arrow keys to the ones beside it, and the
// next one is made before one gets there. What is no film is passed over.
async function browse(page, vault) {
  await post(page, "/api/thumbs/clear", { sheets: true });
  await page.reload();
  await row(page, "Sample.txt").waitFor();
  const there = (name) => page.evaluate(async ([vault, name]) => !(await (await fetch("/api/overview", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ vault, path: name }) })).json()).none, [vault, name]);
  await row(page, "Sample.txt").hover();
  await page.keyboard.press("v");
  assert.ok(!await page.locator(".ov-one").isVisible(), "no film, no window");
  await row(page, "One.mp4").hover();
  await page.keyboard.press("v");
  await at(page, "One.mp4", "1 3");
  await shot(page, "browse");
  await page.keyboard.press("ArrowLeft");
  assert.equal(await title(page), "One.mp4", "the first one is the end");
  for (let i = 0; !await there("Three.mkv"); i++) { assert.ok(i < 100, "the next one is made ahead"); await page.waitForTimeout(100); }
  assert.ok(!await there("Two.mp4"), "only the next one");
  // Now it is there at once: no waiting, no request that makes something.
  await page.waitForTimeout(500);
  await page.keyboard.press("ArrowRight");
  assert.equal(await page.locator(".ov-one .ov-at").count(), 12, "at once");
  await at(page, "Three.mkv", "2 3");
  await page.keyboard.press("ArrowRight");
  await at(page, "Two.mp4", "3 3");
  await page.keyboard.press("ArrowRight");
  assert.equal(await title(page), "Two.mp4", "the last one is the end");
  // Quickly there and back: the pictures are those of the film named.
  for (const k of ["ArrowLeft", "ArrowLeft", "ArrowRight", "ArrowLeft", "ArrowRight"]) await page.keyboard.press(k);
  await at(page, "Three.mkv", "2 3");
  // The same key closes it, over the next film it opens again.
  await page.keyboard.press("v");
  assert.ok(!await page.locator(".ov-one").isVisible());
  assert.ok(await page.locator(".thumb-pop").isHidden());
  // None there: quickly through all of them, what is left behind is given up.
  await post(page, "/api/thumbs/clear", { sheets: true });
  await page.reload();
  await row(page, "One.mp4").hover();
  await page.keyboard.press("v");
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("ArrowRight");
  await at(page, "Two.mp4", "3 3");
  await page.keyboard.press("ArrowLeft");
  await at(page, "Three.mkv", "2 3");
  const cell = page.locator(".ov-one .ov-at").nth(6);
  const sec = secondsOf(await cell.getAttribute("aria-label"));
  await cell.click();
  await plays(page, sec);
  assert.equal(await page.locator("#viewer-title").textContent(), "Three.mkv", "the film that was shown last plays");
  // From the player too; there the film goes on until another one is chosen.
  await page.click("#viewer-overview");
  await at(page, "Three.mkv", "2 3");
  await page.keyboard.press("ArrowLeft");
  await at(page, "One.mp4", "1 3");
  assert.equal(await page.locator("#viewer-title").textContent(), "Three.mkv");
  await page.locator(".ov-one .ov-at").nth(3).click();
  await page.waitForFunction(() => document.getElementById("viewer-title").textContent === "One.mp4");
  await page.click("#viewer-close");
  // Space still marks a row, and v in a field is a letter.
  await page.waitForTimeout(500);
  await row(page, "One.mp4").focus();
  await page.keyboard.press("Space");
  assert.ok(await row(page, "One.mp4").locator(".pick-box").isChecked());
  await page.keyboard.press("Space");
  await page.focus("#search");
  await row(page, "One.mp4").hover();
  await page.keyboard.press("v");
  assert.equal(await page.inputValue("#search"), "v");
  assert.ok(!await page.locator(".ov-one").isVisible());
  await page.keyboard.press("Escape");
  await page.reload();
  await row(page, "Two.mp4").waitFor();
}

// swipes: a real finger goes from one film to the next, from the pictures as
// from anywhere else in the window. Two.mp4 is open, the last one.
async function swipes(page) {
  const cdp = await page.context().newCDPSession(page);
  const size = page.viewportSize(), mid = size.width / 2;
  const swipe = async (x, y, dx, dy) => {
    await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x, y }] });
    for (let i = 1; i <= 6; i++) { // as fast as a hand, no faster: Chromium drops the tap after an impossible one
      await page.waitForTimeout(16);
      await cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x: x + dx * i / 6, y: y + dy * i / 6 }] });
    }
    // The finger rests before it lets go. Otherwise the page glides on, and a
    // tap that stops gliding is no click in Chromium (measured: 12 of 12 taps
    // gone while it glides, none after a rest; on a busy computer it glides
    // longer than one thinks).
    await page.waitForTimeout(120);
    await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
  };
  const y = size.height * .6;
  await at(page, "Two.mp4", "3 3");
  await swipe(mid + 60, y, -120, 0);
  await page.waitForTimeout(300);
  assert.equal(await title(page), "Two.mp4", "the last one is the end");
  await swipe(mid - 60, y, 120, 8);
  await at(page, "Three.mkv", "2 3");
  await swipe(mid - 10, y, 14, -140); // scrolls
  await page.waitForTimeout(300);
  assert.equal(await title(page), "Three.mkv", "up and down scrolls");
  await swipe(mid - 60, y, 120, 0);
  await at(page, "One.mp4", "1 3");
  await swipe(mid + 60, y, -120, 0);
  await at(page, "Three.mkv", "2 3");
  await swipe(mid + 60, y, -120, -10);
  await at(page, "Two.mp4", "3 3");
  await page.waitForTimeout(500);
  assert.ok(await page.evaluate(() => document.getElementById("viewer").hidden), "a swipe is no tap on a picture");
  await fits(page, "after swiping");
}

// tablet: as wide as a computer, but with a finger.
async function tablet(browser, desktop) {
  const context = await browser.newContext({ viewport: { width: 820, height: 1180 }, hasTouch: true, isMobile: true, deviceScaleFactor: scale, locale: "de-DE", storageState: await desktop.context().storageState() });
  const page = await context.newPage();
  page.on("pageerror", (e) => { throw e; });
  await page.goto(desktop.url());
  await row(page, "Two.mp4").waitFor();
  await row(page, "Two.mp4").locator("button").last().tap();
  await page.locator("#row-overview").tap();
  await swipes(page);
  await shot(page, "tablet");
  await context.close();
}

// grid: how many stand side by side, and how many there are.
const grid = (page, what) => page.evaluate((what) => { const t = [...document.querySelectorAll(what)].map((x) => Math.round(x.getBoundingClientRect().top)); return [t.filter((y) => Math.abs(y - t[0]) < 2).length, t.length]; }, what);

// holdRow: a real finger (through the browser's own protocol) stays on a film,
// moves away or taps.
async function holdRow(page) {
  const cdp = await page.context().newCDPSession(page);
  const touch = (type, x, y) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x, y }] });
  // The list is read again after the player closed, so its rows may be new ones.
  const place = async () => {
    await page.waitForTimeout(800);
    return page.evaluate(() => {
      const r = [...document.querySelectorAll("#entries .entry")].find((x) => x.textContent.includes("Two.mp4")).querySelector(".name");
      // Just below the head of the list, which stays in view.
      scrollBy(0, r.getBoundingClientRect().top - document.querySelector(".folder-top").getBoundingClientRect().bottom - 12);
      const b = r.getBoundingClientRect();
      return { x: b.x, y: b.y, height: b.height };
    });
  };
  const box = await place();
  const x = box.x + 20, y = box.y + box.height / 2;
  const open = () => page.locator(".ov").isVisible();
  // A finger that moves scrolls.
  await touch("touchStart", x, y);
  await touch("touchMove", x, y - 40);
  await page.waitForTimeout(900);
  await touch("touchEnd");
  assert.ok(!await open(), "moved: no overview");
  const now = await place();
  // One that stays opens it, and letting go neither closes it nor plays.
  await touch("touchStart", now.x + 20, now.y + now.height / 2);
  await page.waitForSelector(".ov-tile", { timeout: 5000 });
  await touch("touchEnd");
  await page.waitForTimeout(500);
  assert.ok(await open(), "still open after letting go");
  assert.ok(await page.evaluate(() => document.getElementById("viewer").hidden && document.getElementById("row-menu").hidden), "neither the player nor the menu");
  // The next tap counts again.
  await page.locator(".ov .dialog-buttons .primary").tap();
  assert.ok(!await open());
  await row(page, "Two.mp4").locator(".name").tap();
  await page.waitForSelector("#viewer:not([hidden])");
  await page.locator("#viewer-close").tap();
}

async function phone(browser, desktop, way, viewport) {
  const context = await browser.newContext({ viewport, hasTouch: true, isMobile: true, deviceScaleFactor: scale, locale: "de-DE", storageState: await desktop.context().storageState() });
  const page = await context.newPage();
  page.on("pageerror", (e) => { throw e; });
  await page.addInitScript(() => {
    window.touched = [];
    for (const t of ["touchstart", "touchend", "touchcancel", "pointerdown", "pointerup", "pointercancel", "click", "scroll"]) {
      document.addEventListener(t, (e) => { touched.push([Math.round(performance.now()), t, e.target.className || e.target.nodeName, Math.round(e.clientX || 0), Math.round(e.clientY || 0)].join(" ")); }, true);
    }
  });
  await page.goto(desktop.url());
  await row(page, "Two.mp4").waitFor();
  await row(page, "Two.mp4").locator("button").last().tap();
  await page.locator("#row-overview").tap();
  await page.waitForSelector(".ov-tile");
  assert.ok(!await page.locator(".ov-body .ov-pic").isVisible());
  await page.waitForTimeout(300);
  await fits(page, way);
  await shot(page, "phone-" + way);
  // The grid as it was chosen, or large by choice.
  assert.deepEqual(await grid(page, ".ov-tile"), way === "upright" ? [4, 12] : [3, 15]);
  assert.ok(await page.evaluate(() => [...document.querySelectorAll(".ov-tile-at")].every((x) => x.scrollWidth <= x.parentElement.clientWidth)), "the times fit");
  await page.locator(".ov-size button").last().tap();
  assert.equal((await grid(page, ".ov-tile"))[0], way === "upright" ? 2 : 3);
  await shot(page, "phone-large-" + way);
  await swipes(page);
  assert.equal((await grid(page, ".ov-tile"))[0], way === "upright" ? 2 : 3, "still large");
  const tile = page.locator(".ov-tile").nth(7);
  const box = await tile.boundingBox();
  assert.ok(box.width >= 140 && box.height >= 80, "large enough for a finger: " + JSON.stringify(box));
  const sec = secondsOf(await tile.locator("span").last().textContent());
  // A hand sees the picture first; why a tap can go missing: swipes above.
  await tile.scrollIntoViewIfNeeded();
  await page.waitForTimeout(400);
  await tile.tap();
  await plays(page, sec);
  await page.locator("#viewer-overview").scrollIntoViewIfNeeded();
  await shot(page, "phone-player-" + way);
  await page.locator("#viewer-close").tap();
  await holdRow(page);
  await row(page, "Two.mp4").locator("button").last().tap();
  await page.locator("#row-overview").tap();
  // Safari shares only right after a tap, the large picture takes longer: the
  // button says so, and the next tap has it at once (1.0.4).
  await page.evaluate(() => {
    window.shares = [];
    navigator.canShare = () => true;
    navigator.share = async (d) => { shares.push(d.files[0].name); if (shares.length === 1) throw new DOMException("too late", "NotAllowedError"); };
  });
  const device = page.locator(".ov-more button").last();
  await device.tap();
  await page.waitForFunction(() => [...document.querySelectorAll(".ov-more button")].pop().textContent === "Fertig: zum Sichern tippen", null, { timeout: 20000 });
  await device.tap();
  await page.waitForFunction(() => shares.length === 2);
  await page.locator(".ov-more button").first().tap();
  await page.waitForFunction(() => { const i = document.querySelector(".ov-view img"); return i && i.complete && !document.querySelector(".ov-view.busy"); }, null, { timeout: 30000 });
  await fits(page, way + ", making");
  // Another one: 3 × 5 upright, the user's 4 × 3 on its side.
  const [cols, all] = way === "upright" ? [3, 15] : [4, 12];
  await page.locator(".ov-chip", { hasText: cols + " × 5" }).tap();
  for (let r = 5; r > all / cols; r--) await page.locator("[data-id='r-']").tap();
  await page.waitForFunction((n) => document.querySelector(".ov-note").textContent.startsWith(n + " "), all, { timeout: 30000 });
  await page.locator(".ov button[type=submit]").tap();
  await page.waitForFunction((n) => document.querySelectorAll(".ov-tile").length === n, all, { timeout: 30000 });
  await page.locator(".ov-size button").first().tap();
  assert.deepEqual(await grid(page, ".ov-tile"), [cols, all], "the new grid");
  await shot(page, "phone-new-" + way);
  if (pictures) await page.screenshot({ path: path.join(pictures, "phone-make-" + way + ".png") });
  await context.close();
}

(async () => {
  fs.mkdirSync(path.join(root, "films"));
  film("One.mp4", 60);
  film("Two.mp4", 90);
  film("Three.mkv", 45);
  fs.writeFileSync(path.join(root, "films", "Sample.txt"), "no film");
  const exe = path.join(root, "cryptcentral");
  execFileSync("go", ["build", "-o", exe, "."], { cwd: repo, stdio: "inherit" });
  const data = path.join(root, "data");
  fs.mkdirSync(data);
  fs.writeFileSync(path.join(data, "CryptCentral.ini"), "port = 23461\n");
  const program = spawn(exe, ["-no-browser", "-no-tray"], { env: { ...process.env, CRYPTCENTRAL_HOME: data }, stdio: ["ignore", "pipe", "inherit"] });
  const browser = await chromium.launch({ args: ["--autoplay-policy=no-user-gesture-required"] });
  try {
    const url = await new Promise((ok, no) => {
      let out = "";
      program.stdout.on("data", (d) => { out += d; const m = out.match(/http:\S+\?t=\w+/); if (m) ok(m[0]); });
      program.on("exit", () => no(new Error("the program ended: " + out)));
    });
    const context = await browser.newContext({ viewport: { width: 1280, height: 860 }, deviceScaleFactor: scale, locale: "en-US" });
    const page = await context.newPage();
    page.on("pageerror", (e) => { throw e; });
    await page.goto(url);
    await post(page, "/api/setup", { password: "only for this test" });
    const { vault } = await post(page, "/api/folders/add", { name: "Films", path: path.join(root, "films") });
    await post(page, "/api/ffmpeg/install", {});
    await page.goto(url.split("?")[0]);
    await page.waitForSelector(".vault-card");
    await page.goto(url.split("?")[0] + "#v=" + vault.id);
    await page.reload();
    await row(page, "One.mp4").waitFor();
    for (const [name, part] of [["pointer", pointer], ["menu", menu], ["make", make], ["other", other], ["again", again], ["browse", browse]]) {
      await part(page, vault.id);
      console.log(name + ": ok");
    }
    for (const [way, size] of [["upright", { width: 390, height: 780 }], ["side", { width: 844, height: 390 }]]) {
      await phone(browser, page, way, size);
      console.log("phone, " + way + ": ok");
    }
    await tablet(browser, page);
    console.log("tablet: ok");
  } finally {
    await browser.close();
    program.kill();
    await new Promise((ok) => setTimeout(ok, 500));
    fs.rmSync(root, { recursive: true, force: true });
  }
})().catch((e) => { console.error(e); process.exit(1); });
