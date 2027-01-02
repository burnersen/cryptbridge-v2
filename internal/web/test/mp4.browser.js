// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Videos and folders into MP4s in one go (convert.js) of the real program in
// a real browser (Chromium, through Playwright): a folder with what films
// come in, the list before the start, leaving a kind out, the job, and that
// the browser then plays what it did not play before, with sound. Needs
// ffmpeg for the test films, the program downloads its own:
//
//   node internal/web/test/mp4.browser.js [FOLDER FOR PICTURES]
"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const repo = path.join(__dirname, "..", "..", "..");
const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "cc-mp4-")));
const films = path.join(root, "films");
const pictures = process.argv[2] || "";
const port = 31000 + process.pid % 700; // below the ports the system hands out
const shot = async (page, name) => { if (pictures) { await page.waitForTimeout(300); await page.screenshot({ path: path.join(pictures, name + ".png") }); } };

// The browser of the test plays no H.264, so the pictures are VP9: for the
// program that is the same, they are copied.
function film(name, ...args) {
  const file = path.join(films, name);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  execFileSync("ffmpeg", ["-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=320x240:r=24:d=4", "-f", "lavfi", "-i", "sine=d=4", "-pix_fmt", "yuv420p", ...args, file]);
}
const vp9 = ["-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "8", "-b:v", "300k"];

const post = (page, to, body) => page.evaluate(async ([to, body]) => {
  const r = await fetch(to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  if (!r.ok) throw new Error(to + " " + r.status + " " + await r.text());
  return r.json();
}, [to, body]);
const row = (page, name) => page.locator("#entries .entry", { has: page.locator(`.name-text:text-is("${name}")`) });
// part: the films under a heading of the window, each with its tick.
const part = (page, heading) => page.evaluate((heading) => {
  const h = [...document.querySelectorAll(".dialog .shrink-head")].find((x) => !x.hidden && x.textContent.startsWith(heading));
  if (!h) return [];
  let list = h.nextElementSibling;
  while (!list.classList.contains("clean-list")) list = list.nextElementSibling;
  return [...list.querySelectorAll(".clean-row:not([hidden])")].map((r) => (r.querySelector("input").checked ? "+" : "-") + r.querySelector(".clean-old").textContent.replace("Mixed/", "")).sort();
}, heading);
const ready = (page) => page.waitForFunction(() => { const s = document.querySelector(".dialog .shrink-status"); return s && !/Reading|Looking/.test(s.textContent); });

async function folder(page) {
  await row(page, "Mixed").locator(".more").click();
  if (await page.evaluate(() => !document.documentElement.classList.contains("phone"))) await page.hover("#row-video"); // one step further with a mouse (0.70)
  await page.click("#row-mp4");
  await page.waitForSelector(".dialog .clean-row");
  await ready(page);
  await shot(page, "window");
  assert.deepEqual(await part(page, "To be converted"), ["+Deep/Sound.mp4", "+Dts.mkv"]);
  assert.deepEqual(await part(page, "Old formats"), ["-Old.avi"]);
  assert.deepEqual(await part(page, "Stay as they are"), ["-Broken.mkv", "-Good.mp4", "-There.mkv", "-There.mp4"]);
  const text = await page.textContent(".dialog");
  for (const s of ["only the sound: Dolby Digital → AAC", "There.mp4 is there already", "MPEG-4 (DivX, Xvid)", "Plays in every browser already."]) assert.ok(text.includes(s), s);
  const go = page.locator(".dialog button[type=submit]");
  assert.equal(await go.textContent(), "Convert 2");
  // A kind left out, and back.
  const mkv = page.locator(".mp4-kinds label", { hasText: "MKV" }).locator("input");
  await mkv.uncheck();
  assert.deepEqual(await part(page, "To be converted"), ["+Deep/Sound.mp4"]);
  assert.equal(await go.textContent(), "Convert");
  await mkv.check();
  await page.locator(".dialog .clean-row", { hasText: "Old.avi" }).locator("input").check();
  await page.locator(".dialog .check", { hasText: "Delete each original" }).locator("input").check();
  assert.equal(await go.textContent(), "Convert 3");
  await go.click();
  await page.waitForFunction(() => /Converted: 3/.test(document.getElementById("transfers-list").textContent) && /Done/.test(document.getElementById("transfers-list").textContent), null, { timeout: 40000 });
  await shot(page, "job");
  assert.deepEqual(fs.readdirSync(path.join(films, "Mixed")).sort(), ["Broken.mkv", "Deep", "Dts.mp4", "Good.mp4", "Old.mp4", "There.mkv", "There.mp4"]);
  assert.deepEqual(fs.readdirSync(path.join(films, "Mixed", "Deep")), ["Sound.mp4"], "the new MP4 takes the name of the old one");
  await page.evaluate(() => document.getElementById("transfers-hide").click());
}

// sounds: the browser plays the film, and decodes its sound.
async function sounds(page, dir, name) {
  await page.evaluate((h) => { location.hash = h; }, dir);
  await row(page, name).locator(".name-text").click();
  await page.waitForFunction(() => { const m = document.querySelector("#viewer video"); return m && m.currentTime > 0.3 && m.webkitAudioDecodedByteCount > 0 && m.webkitDecodedFrameCount > 0; }, null, { timeout: 15000 });
  await page.click("#viewer-close");
}

// A file the job cannot make says so without a click, and a film chosen
// alone is ticked.
async function alone(page, id, base) {
  await page.evaluate((h) => { location.hash = h; }, `#v=${id}&p=` + encodeURIComponent(base + "/Mixed"));
  await row(page, "Good.mp4").locator(".more").click();
  if (await page.evaluate(() => !document.documentElement.classList.contains("phone"))) await page.hover("#row-video"); // one step further with a mouse (0.70)
  await page.click("#row-mp4");
  await page.waitForSelector(".dialog .clean-row");
  await ready(page);
  assert.deepEqual(await part(page, "Stay as they are"), ["+Good.mp4"]);
  await page.keyboard.press("Escape");
  await post(page, "/api/mp4/start", { vault: id, paths: [base + "/Mixed/Broken.mkv", base + "/Mixed/There.mkv"] });
  await page.reload();
  await page.waitForFunction(() => { const f = document.querySelector(".mp4-failed"); return f && /Broken\.mkv/.test(f.textContent); }, null, { timeout: 15000 });
  await shot(page, "failed");
}

async function phone(browser, context, hash) {
  const page = await (await browser.newContext({ storageState: await context.storageState(), viewport: { width: 390, height: 717 }, isMobile: true, hasTouch: true, locale: "de-DE", deviceScaleFactor: pictures ? 2 : 1 })).newPage();
  await page.goto(`http://127.0.0.1:${port}/${hash}`);
  await row(page, "Mixed").locator(".more").click();
  if (await page.evaluate(() => !document.documentElement.classList.contains("phone"))) await page.hover("#row-video"); // one step further with a mouse (0.70)
  await page.click("#row-mp4");
  await page.waitForSelector(".dialog .clean-row");
  await page.waitForFunction(() => { const s = document.querySelector(".dialog .shrink-status"); return !/Lese|Schaue|…|von/.test(s.textContent); });
  await shot(page, "phone");
  assert.ok(await page.evaluate(() => { const d = document.querySelector(".dialog"); return d.scrollWidth <= d.clientWidth && document.documentElement.scrollWidth <= innerWidth; }), "wider than the phone");
}

async function run() {
  const home = path.join(root, "home"), exe = path.join(root, "cryptcentral");
  if (pictures) fs.mkdirSync(pictures, { recursive: true });
  execFileSync("go", ["build", "-o", exe, "."], { cwd: repo, stdio: "inherit" });
  fs.mkdirSync(home);
  film("Mixed/Dts.mkv", ...vp9, "-c:a", "ac3");
  film("Mixed/Deep/Sound.mp4", ...vp9, "-c:a", "ac3");
  film("Mixed/Good.mp4", ...vp9, "-c:a", "aac");
  film("Mixed/There.mkv", ...vp9, "-c:a", "aac");
  film("Mixed/There.mp4", ...vp9, "-c:a", "aac");
  film("Mixed/Old.avi", "-c:v", "mpeg4", "-vtag", "XVID", "-c:a", "mp3");
  fs.writeFileSync(path.join(films, "Mixed", "Broken.mkv"), "no film");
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
    await page.goto(url);
    await post(page, "/api/setup", { password: "only for this test" });
    await post(page, "/api/ffmpeg/install", {});
    await page.reload();
    await page.waitForSelector("#computer-card .vault-card");
    const id = "disk-root", at = (p) => `#v=${id}&p=` + encodeURIComponent(films.slice(1) + p);
    await page.evaluate((h) => { location.hash = h; }, at(""));
    await folder(page);
    await sounds(page, at("/Mixed"), "Dts.mp4");
    await sounds(page, at("/Mixed/Deep"), "Sound.mp4");
    await alone(page, id, films.slice(1));
    await phone(browser, context, at(""));
    console.log("mp4.browser: ok");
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
