// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// The page under a finger (0.63) in the real program and a real browser: the
// bar of the viewer on every size of screen (the whole name, every word on
// its button, one row), nothing that can be marked by a finger that stays,
// and the dot of a film that has its overview. Needs ffmpeg for the test
// films, the program downloads its own:
//
//   node internal/web/test/phone.browser.js [FOLDER FOR PICTURES]
"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const repo = path.join(__dirname, "..", "..", "..");
const root = fs.mkdtempSync(path.join(os.tmpdir(), "cb2-phone-"));
const pictures = process.argv[2] || "";
const shot = async (page, name) => { if (pictures) { await page.waitForTimeout(300); await page.screenshot({ path: path.join(pictures, name + ".png") }); } };

const LONG = "The.Quiet.Harbour.Season.2.Episode.07.Directors.Cut.German.DL.2160p.UHD.BluRay.HDR10.x265-EXAMPLE.mp4";
const SIZES = [
  ["upright", { width: 390, height: 763 }, true],
  ["small", { width: 320, height: 568 }, true],
  ["side", { width: 750, height: 393 }, true], // an iPhone without the strips beside its camera
  ["tablet", { width: 820, height: 1180 }, true],
  ["tablet-side", { width: 1180, height: 820 }, true],
  ["computer", { width: 1440, height: 860 }, false],
  ["window", { width: 860, height: 700 }, false],
];

function film(name, seconds) {
  execFileSync("ffmpeg", ["-v", "error", "-y", "-f", "lavfi", "-i", `testsrc2=s=854x480:r=24:d=${seconds}`, "-f", "lavfi", "-i", `sine=d=${seconds}`,
    "-c:v", "libx264", "-preset", "ultrafast", "-g", "48", "-pix_fmt", "yuv420p", "-c:a", "aac", path.join(root, "films", name)]);
}

const post = (page, to, body) => page.evaluate(async ([to, body]) => {
  const r = await fetch(to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  if (!r.ok) throw new Error(to + " " + r.status + " " + await r.text());
  return r.json();
}, [to, body]);
const row = (page, name) => page.locator("#entries .entry", { hasText: name }).first();
const dots = (page) => page.evaluate(() => [...document.querySelectorAll(".entries .entry")].filter((x) => x.offsetParent && x.querySelector(".ov-dot")).map((x) => x.querySelector(".name-text").textContent));

// bar: the bar of the viewer as it stands on this screen.
async function bar(page, name, what) {
  const seen = await page.evaluate(() => {
    const box = (e) => { const r = e.getBoundingClientRect(); return { x: r.x, y: r.y, right: r.right, bottom: r.bottom, w: r.width, h: r.height }; };
    const head = document.querySelector(".viewer-head");
    const buttons = [...document.querySelectorAll(".viewer-tools .vtool")].filter((b) => b.offsetParent);
    return {
      wide: document.documentElement.scrollWidth <= innerWidth,
      name: document.getElementById("viewer-title").textContent,
      cut: head.scrollHeight > head.clientHeight + 1 || head.scrollWidth > head.clientWidth + 1,
      head: box(head), close: box(document.getElementById("viewer-close")),
      tight: buttons.filter((b) => b.scrollWidth > b.clientWidth + 1).map((b) => b.id),
      buttons: buttons.map((b) => Object.assign(box(b), { id: b.id, text: b.innerText.trim(), icon: !!b.querySelector("svg") })),
      film: box(document.getElementById("viewer-body")).h,
    };
  });
  const says = what + ": " + JSON.stringify(seen);
  assert.ok(seen.wide, "wider than the screen, " + says);
  assert.equal(seen.name, name);
  assert.ok(!seen.cut, "the whole name is to be read, " + says);
  assert.deepEqual(seen.tight, [], "every word fits on its button, " + says);
  assert.ok(seen.buttons.length >= 5 && seen.buttons.every((b) => b.icon && b.text), says);
  assert.equal(new Set(seen.buttons.map((b) => Math.round(b.y))).size, 1, "one row of buttons, " + says);
  assert.equal(new Set(seen.buttons.map((b) => Math.round(b.h))).size, 1, "all as high as one another, " + says);
  assert.ok(seen.close.y < seen.head.bottom && seen.close.x >= seen.head.right, "closing stands beside the name, " + says);
  return seen;
}

// marks: what a finger could mark although it is no field.
const marks = (page) => page.evaluate(() => [...document.querySelectorAll("body, body *")].filter((e) =>
  e.offsetParent && !e.matches("input, textarea") && getComputedStyle(e).userSelect !== "none").map((e) => e.tagName + "." + e.className));

async function finger(page, what) {
  assert.deepEqual(await marks(page), [], what + ": nothing can be marked");
}

// stay: a finger that stays on the middle of an element.
async function stay(page, where) {
  const cdp = await page.context().newCDPSession(page);
  const b = await page.locator(where).first().boundingBox();
  await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: b.x + Math.min(60, b.width / 2), y: b.y + Math.min(12, b.height / 2) }] });
  await page.waitForTimeout(900);
  await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
  assert.equal(await page.evaluate(() => getSelection().toString()), "", where + ": a finger that stays marks nothing");
}

async function screen(browser, first, [way, viewport, touch]) {
  const context = await browser.newContext({ viewport, hasTouch: touch, isMobile: touch, deviceScaleFactor: pictures ? 2 : 1, locale: "de-DE", storageState: await first.context().storageState() });
  const page = await context.newPage();
  page.on("pageerror", (e) => { throw e; });
  await page.goto(first.url());
  await row(page, LONG).waitFor();
  if (touch) await finger(page, way + ", the list");
  await shot(page, way + "-list");
  const press = (where) => (touch ? page.locator(where).tap() : page.locator(where).click());
  await row(page, LONG).locator(".name").click();
  await page.waitForFunction(() => { const m = document.querySelector("#viewer video"); return m && m.readyState > 1; }, null, { timeout: 15000 });
  await page.waitForSelector("#viewer-overview:not([hidden])");
  const seen = await bar(page, LONG, way);
  await shot(page, way);
  if (touch) {
    assert.ok(seen.buttons.every((b) => b.h >= (way === "side" ? 36 : 44) && b.w >= 44), "large enough for a finger: " + JSON.stringify(seen.buttons));
    await finger(page, way + ", the player");
    await stay(page, "#viewer-title");
    // All as wide as one another: the row is filled.
    const w = seen.buttons.map((b) => b.w);
    assert.ok(Math.max(...w) - Math.min(...w) < 24, "about the same width: " + w);
  }
  // The question before deleting fits too, and goes away by itself.
  await press("#viewer-delete");
  assert.equal(await page.locator("#viewer-delete").innerText(), await page.evaluate(() => (document.querySelector("#viewer-delete .short").offsetParent ? "Sicher?" : "Wirklich löschen?")));
  await bar(page, LONG, way + ", asking");
  await shot(page, way + "-delete");
  if (touch) {
    await press("#viewer-overview");
    await page.waitForSelector(".ov-tile");
    await finger(page, way + ", the overview");
    await page.locator(".ov .dialog-buttons .primary").tap();
  }
  await press("#viewer-close");
  // From a search in the folders below: one button more.
  await page.fill("#search", "harbour");
  await row(page, "Below").waitFor({ timeout: 10000 });
  await row(page, "Below").locator(".name").click();
  await page.waitForSelector("#viewer-folder:not([hidden])");
  await page.waitForSelector("#viewer-cut:not([hidden])");
  assert.equal((await bar(page, "Harbour.Below.mp4", way + ", a hit")).buttons.length, 6);
  await shot(page, way + "-hit");
  await press("#viewer-close");
  if (touch) {
    // A field stays a field.
    await page.locator("#search").tap();
    assert.equal(await page.evaluate(() => getComputedStyle(document.getElementById("search")).userSelect), "text");
  }
  await context.close();
}

// dot: only films that have an overview, at once, also on a page that was open.
async function dot(page) {
  const beside = await page.context().newPage();
  await beside.goto(page.url());
  await row(beside, LONG).waitFor();
  assert.deepEqual(await dots(page), []);
  await row(page, LONG).click({ button: "right" });
  await page.click("#row-overview");
  await page.waitForSelector(".ov-body .ov-at", { timeout: 30000 });
  assert.deepEqual(await dots(page), [LONG]);
  await page.click(".ov .dialog-buttons .primary");
  await beside.waitForSelector(".ov-dot", { timeout: 15000 });
  assert.deepEqual(await dots(beside), [LONG]);
  await beside.close();
  await page.reload();
  await row(page, LONG).waitFor();
  assert.deepEqual(await dots(page), [LONG], "after loading anew");
  const place = await page.evaluate(() => {
    const li = document.querySelector(".ov-dot").closest(".entry"), box = (s) => li.querySelector(s).getBoundingClientRect();
    return { dot: [box(".ov-dot").left, box(".ov-dot").right], pic: box(".thumb").right, text: box(".name-text").left };
  });
  assert.ok(place.dot[0] >= place.pic && place.dot[1] <= place.text, "between picture and name: " + JSON.stringify(place));
  await page.fill("#search", "harbour");
  await page.waitForFunction(() => document.querySelectorAll("#entries .entry").length === 2);
  assert.deepEqual(await dots(page), [LONG], "among the hits");
  await page.fill("#search", "");
  await row(page, "Other").waitFor();
  await page.evaluate(() => Thumbs.clear("", "", true));
  await page.waitForFunction(() => !document.querySelector("#entries .ov-dot"));
  await post(page, "/api/overview", { vault: await page.evaluate(() => location.hash.match(/v=([^&]+)/)[1]), path: LONG, make: true });
}

(async () => {
  fs.mkdirSync(path.join(root, "films", "Sub"), { recursive: true });
  film(LONG, 60);
  film("Other.mp4", 20);
  film(path.join("Sub", "Harbour.Below.mp4"), 20);
  const exe = path.join(root, "cryptbridge-v2");
  execFileSync("go", ["build", "-o", exe, "."], { cwd: repo, stdio: "inherit" });
  const data = path.join(root, "data");
  fs.mkdirSync(data);
  fs.writeFileSync(path.join(data, "CryptBridge-v2.ini"), "port = 23471\n");
  const program = spawn(exe, ["-no-browser", "-no-tray"], { env: { ...process.env, CRYPTBRIDGE_V2_HOME: data }, stdio: ["ignore", "pipe", "inherit"] });
  const browser = await chromium.launch({ args: ["--autoplay-policy=no-user-gesture-required"] });
  try {
    const url = await new Promise((ok, no) => {
      let out = "";
      program.stdout.on("data", (d) => { out += d; const m = out.match(/http:\S+\?t=\w+/); if (m) ok(m[0]); });
      program.on("exit", () => no(new Error("the program ended: " + out)));
    });
    const context = await browser.newContext({ viewport: { width: 1280, height: 860 }, locale: "en-US" });
    const page = await context.newPage();
    page.on("pageerror", (e) => { throw e; });
    await page.goto(url);
    await post(page, "/api/setup", { password: "only for this test" });
    const { vault } = await post(page, "/api/folders/add", { name: "Films", path: path.join(root, "films") });
    await post(page, "/api/ffmpeg/install", {});
    await page.goto(url.split("?")[0] + "#v=" + vault.id);
    await page.reload();
    await row(page, LONG).waitFor();
    await dot(page);
    console.log("dot: ok");
    for (const size of SIZES) {
      await screen(browser, page, size);
      console.log(size[0] + ": ok");
    }
  } finally {
    await browser.close();
    program.kill();
    await new Promise((ok) => setTimeout(ok, 500));
    fs.rmSync(root, { recursive: true, force: true });
  }
})().catch((e) => { console.error(e); process.exit(1); });
