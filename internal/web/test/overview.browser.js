// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// The overviews of films (overview.js) of the real program in a real
// browser (Chromium, through Playwright): beside the pointer, from the menu,
// a tap on a moment starts the film there, in the player too; the window
// that makes many, with its preview; and all of it on a phone, upright and
// on its side. Needs ffmpeg for the test films, the program downloads its own:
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
const root = fs.mkdtempSync(path.join(os.tmpdir(), "cb2-overview-"));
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
const plays = (page, at) => page.waitForFunction((at) => { const m = document.querySelector("#viewer video"); return m && m.readyState > 1 && Math.abs(m.currentTime - at) < 3; }, at, { timeout: 15000 });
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
  await page.locator(".ov-set .check", { hasText: "Leave out" }).locator("input").uncheck();
  await shot(page, "make");
  await page.click(".ov button[type=submit]");
  await page.waitForFunction(() => { const s = [...document.querySelectorAll("#transfers-list .transfer")].map((x) => x.textContent).join(); return /Made: 3/.test(s) && /Done/.test(s); }, null, { timeout: 60000 });
  await shot(page, "job");
  await row(page, "Overviews").waitFor({ timeout: 10000 });
  await page.evaluate(() => document.getElementById("transfers-hide").click());
}

async function phone(browser, desktop, way, viewport) {
  const context = await browser.newContext({ viewport, hasTouch: true, isMobile: true, deviceScaleFactor: scale, locale: "de-DE", storageState: await desktop.context().storageState() });
  const page = await context.newPage();
  page.on("pageerror", (e) => { throw e; });
  await page.goto(desktop.url());
  await row(page, "Two.mp4").waitFor();
  await row(page, "Two.mp4").locator("button").last().tap();
  await page.locator("#row-overview").tap();
  await page.waitForSelector(".ov-tile");
  assert.ok(!await page.locator(".ov-body .ov-pic").isVisible());
  await page.waitForTimeout(300);
  await fits(page, way);
  await shot(page, "phone-" + way);
  const tile = page.locator(".ov-tile").nth(7);
  const box = await tile.boundingBox();
  assert.ok(box.width >= 140 && box.height >= 80, "large enough for a finger: " + JSON.stringify(box));
  const at = secondsOf(await tile.locator("span").last().textContent());
  await tile.tap();
  await plays(page, at);
  await page.locator("#viewer-overview").scrollIntoViewIfNeeded();
  await shot(page, "phone-player-" + way);
  await page.locator("#viewer-close").tap();
  await row(page, "Two.mp4").locator("button").last().tap();
  await page.locator("#row-overview").tap();
  await page.locator(".ov-more button").first().tap();
  await page.waitForFunction(() => { const i = document.querySelector(".ov-view img"); return i && i.complete && !document.querySelector(".ov-view.busy"); }, null, { timeout: 30000 });
  await fits(page, way + ", making");
  if (pictures) await page.screenshot({ path: path.join(pictures, "phone-make-" + way + ".png") });
  await context.close();
}

(async () => {
  fs.mkdirSync(path.join(root, "films"));
  film("One.mp4", 60);
  film("Two.mp4", 90);
  film("Three.mkv", 45);
  const exe = path.join(root, "cryptbridge-v2");
  execFileSync("go", ["build", "-o", exe, "."], { cwd: repo, stdio: "inherit" });
  const data = path.join(root, "data");
  fs.mkdirSync(data);
  fs.writeFileSync(path.join(data, "CryptBridge-v2.ini"), "port = 23461\n");
  const program = spawn(exe, ["-no-browser", "-no-tray"], { env: { ...process.env, CRYPTBRIDGE_V2_HOME: data }, stdio: ["ignore", "pipe", "inherit"] });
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
    for (const [name, part] of [["pointer", pointer], ["menu", menu], ["make", make]]) {
      await part(page);
      console.log(name + ": ok");
    }
    for (const [way, size] of [["upright", { width: 390, height: 780 }], ["side", { width: 844, height: 390 }]]) {
      await phone(browser, page, way, size);
      console.log("phone, " + way + ": ok");
    }
  } finally {
    await browser.close();
    program.kill();
    await new Promise((ok) => setTimeout(ok, 500));
    fs.rmSync(root, { recursive: true, force: true });
  }
})().catch((e) => { console.error(e); process.exit(1); });
