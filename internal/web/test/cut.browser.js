// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Drives the cutting panel of the real program in a real browser (Chromium,
// through Playwright), with the mouse, the keys and a finger, and looks at
// the files it makes. It needs Playwright, ffmpeg and ffprobe, and the
// program downloads its FFmpeg; CI runs it (speed.yml):
//
//   node internal/web/test/cut.browser.js [desktop|studio|live|cutting|finger]
"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const repo = path.join(__dirname, "..", "..", "..");
const root = fs.mkdtempSync(path.join(os.tmpdir(), "cc-cut-"));
const films = path.join(root, "films");
const LENGTH = 240, KEY = 4; // seconds; a key frame every KEY
const PASSWORD = "only for this test";
const START = ".cut-marks button:nth-of-type(1)", END = ".cut-marks button:nth-of-type(2)";

const ff = (...args) => execFileSync("ffmpeg", ["-v", "error", "-y", ...args]);
const lengthOf = (name) => Number(execFileSync("ffprobe", ["-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", path.join(films, name)], { encoding: "utf8" }));
const near = (got, want, by, why) => assert.ok(Math.abs(got - want) <= by, `${why}: ${got}, not ${want}`);

function makeFilms() {
  fs.mkdirSync(films);
  const at = (name) => path.join(films, name);
  ff("-f", "lavfi", "-i", `testsrc2=s=320x180:r=25:d=${LENGTH}`, "-f", "lavfi", "-i", `sine=d=${LENGTH}`, "-c:v", "libx264", "-preset", "ultrafast",
    "-g", String(25 * KEY), "-keyint_min", String(25 * KEY), "-sc_threshold", "0", "-c:a", "aac", at("Film.mp4"));
  fs.writeFileSync(path.join(root, "s.srt"), "1\n00:00:21,000 --> 00:00:23,000\nHello\n");
  ff("-i", at("Film.mp4"), "-i", path.join(root, "s.srt"), "-map", "0", "-map", "1", "-c:v", "copy", "-c:a", "ac3", "-c:s", "srt", at("Sound.mkv"));
}

async function run() {
  makeFilms();
  const exe = path.join(root, "cc");
  execFileSync("go", ["build", "-o", exe, "."], { cwd: repo, stdio: "inherit" });
  // A port of its own: the parts of the tests can run side by side.
  const home = path.join(root, "home");
  fs.mkdirSync(home);
  fs.writeFileSync(path.join(home, "CryptCentral.ini"), `port = ${20000 + process.pid % 10000}\n`);
  const program = spawn(exe, ["-no-browser", "-no-tray"], { env: { ...process.env, CRYPTCENTRAL_HOME: home } });
  const browser = await chromium.launch({ args: ["--autoplay-policy=no-user-gesture-required"] });
  try {
    const url = await new Promise((resolve, reject) => {
      let out = "";
      program.stdout.on("data", (d) => { out += d; const m = out.match(/http:\S+\?t=\w+/); if (m) resolve(m[0]); });
      program.on("exit", () => reject(new Error("the program ended: " + out)));
    });
    const context = await browser.newContext({ viewport: { width: 1280, height: 900 } });
    await setUp(context, url);
    const only = process.argv[2]; // one part of the tests, while working on it
    for (const part of [desktop, studio, live, cutting]) if (!only || only === part.name) await part(await context.newPage(), url);
    const phone = await browser.newContext({ viewport: { width: 390, height: 780 }, hasTouch: true, isMobile: true, storageState: await context.storageState() });
    if (!only || only === finger.name) await finger(await phone.newPage(), url);
    console.log("cut.browser: ok");
  } finally {
    await browser.close();
    program.kill();
    await new Promise((r) => { program.exitCode === null ? program.on("exit", r) : r(); });
    if (process.env.KEEP) console.log(root); else fs.rmSync(root, { recursive: true, force: true });
  }
}

const post = (page, to, body) => page.evaluate(async ([to, body]) => {
  const r = await fetch(to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  if (!r.ok) throw new Error(to + " " + r.status + " " + await r.text());
  return r.json().catch(() => null);
}, [to, body]);

async function setUp(context, url) {
  const page = await context.newPage();
  await page.goto(url);
  await post(page, "/api/setup", { password: PASSWORD });
  await post(page, "/api/folders/add", { name: "Films", path: films });
  await post(page, "/api/ffmpeg/install", { probe: true });
  await page.close();
}

// ready gives the page what the tests need.
async function ready(page, url) {
  page.on("pageerror", (e) => { throw e; });
  await page.goto(url);
  await page.waitForSelector(".vault-card");
  page.film = async (name) => {
    await page.evaluate(async (name) => {
      const vault = (await UI.get("/api/vaults")).vaults[0].id;
      const { entries } = await UI.get("/api/list", { vault, path: "" });
      await Player.open(vault, entries.find((e) => e.name === name), entries, {});
    }, name);
    await page.waitForFunction(() => { const m = document.querySelector("#viewer video"); return m && m.readyState >= 2 && m.duration > 0; });
    await page.evaluate(() => document.querySelector("#viewer video").pause());
  };
  page.snap = (on) => page.evaluate((on) => PlayerBar.store.set("cutsnap", on ? "1" : "0"), on);
  await page.snap(false); // most tests want the marks where they were set; snapping() has its own
  page.at = (t) => page.evaluate((t) => { document.querySelector("#viewer video").currentTime = t; }, t);
  page.time = () => page.evaluate(() => document.querySelector("#viewer video").currentTime);
  page.parts = () => page.evaluate(() => [...document.querySelectorAll(".cut-list li")].map((li) => [...li.querySelectorAll("input")].map((i) => i.value).join("-")).join(" "));
  page.mark = async (from, to) => { await page.at(from); await page.click(START); await page.at(to); await page.click(END); };
  page.panel = () => page.click("#viewer-cut");
  page.clear = async () => { while (await page.locator(".cut-remove").count()) await page.locator(".cut-remove").first().click(); };
  page.what = (mode) => page.click(`.cut-choice [data-v="${mode}"]`);
  page.box = (sel) => page.locator(sel).first().boundingBox();
}

async function drag(page, sel, by, steps = 5) {
  const b = await page.box(sel), y = b.y + b.height / 2, x = b.x + b.width / 3; // not at its middle
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + by, y, { steps });
  await page.mouse.up();
}

async function desktop(page, url) {
  await ready(page, url);
  await page.film("Film.mp4");
  await page.panel();
  assert.ok(await page.isHidden(".pseek") && await page.isHidden(".pctl .ptime"), "one time line");
  const buttons = await page.box(END);

  // The user's bug: a second end took the start away.
  await page.mark(50, 100);
  assert.equal(await page.parts(), "0:50.0-1:40.0");
  near((await page.box(END)).y, buttons.y, 2, "the buttons stay under the mouse");
  await page.at(110);
  await page.click(END);
  assert.equal(await page.parts(), "0:50.0-1:50.0", "a second end corrects the end");
  await page.dblclick(END);
  assert.equal(await page.parts(), "0:50.0-1:50.0", "a double click changes nothing");

  // The marks outlive another film and the closed player.
  await page.film("Sound.mkv");
  assert.ok(!(await page.isVisible("#viewer-cut-panel")));
  await page.film("Film.mp4");
  await page.panel();
  assert.equal(await page.parts(), "0:50.0-1:50.0");
  await page.evaluate(() => Player.close());
  await page.waitForTimeout(300);
  await page.film("Film.mp4");
  await page.panel();
  assert.equal(await page.parts(), "0:50.0-1:50.0");

  // Handles: a click moves nothing, a drag moves as far as the mouse.
  await drag(page, ".cut-handle.start", 1);
  assert.equal(await page.parts(), "0:50.0-1:50.0", "a click with a trembling hand");
  near(await page.time(), 50, 0.05, "the film shows the place of the handle");
  const track = await page.box(".cut-track"), perPixel = LENGTH / track.width;
  await drag(page, ".cut-handle.start", 100);
  near(await page.evaluate(() => Cut.parse(document.querySelector(".cut-list input").value)), 50 + 100 * perPixel, 0.2, "dragged by 100 px");
  await drag(page, ".cut-handle.end", 2000);
  assert.match(await page.parts(), /-4:00\.0$/, "the end stops at the end of the film");
  await drag(page, ".cut-handle.start", -2000);
  assert.equal(await page.parts(), "0:00.0-4:00.0");

  // Handles with the keys: they keep the focus, Space plays.
  await page.clear();
  await page.mark(50, 50.6);
  const [s, e] = [await page.box(".cut-handle.start"), await page.box(".cut-handle.end")];
  assert.ok(s.x + s.width <= e.x + 0.5, "the handles of a short part do not cover each other");
  await page.mouse.click(e.x + 8, e.y + 20);
  await page.keyboard.press("ArrowRight");
  await page.waitForTimeout(600);
  await page.keyboard.press("Shift+ArrowRight");
  await page.waitForTimeout(600);
  assert.equal(await page.parts(), "0:50.0-0:51.7");
  await page.keyboard.press("Space");
  await page.waitForFunction(() => !document.querySelector("#viewer video").paused);
  await page.keyboard.press("Space");
  await page.waitForFunction(() => document.querySelector("#viewer video").paused);

  // The arrows go through the film, also after a click on the bar; comma
  // and full stop go by a picture.
  await page.click(".cut-track", { position: { x: 300, y: 20 } });
  const was = await page.time();
  await page.keyboard.press("ArrowRight");
  near(await page.time(), was + 10, 0.01, "10 s ahead");
  await page.keyboard.press(".");
  near(await page.time(), was + 10.04, 0.002, "one picture ahead");
  await page.keyboard.press(",");
  near(await page.time(), was + 10, 0.002, "and back");

  // I and O, also in a row; start and end of a new part where another is.
  await page.clear();
  for (const [t, k] of [[20, "i"], [40, "o"], [60, "i"], [80, "o"]]) { await page.at(t); await page.keyboard.press(k); }
  assert.equal(await page.parts(), "0:20.0-0:40.0 1:00.0-1:20.0");
  await page.mark(25, 35);
  assert.equal(await page.parts(), "0:25.0-0:35.0 1:00.0-1:20.0", "the newest marks count as they were set");
  await page.at(30);
  await page.click(START);
  await page.at(10);
  await page.click(END);
  assert.equal(await page.parts(), "0:25.0-0:35.0 1:00.0-1:20.0", "an end before the start is refused");
  const line = await page.box(".cut-pending"), bar = await page.box(".cut-track");
  near((line.x - bar.x) / bar.width * LENGTH, 30, 0.5, "the start stays where it was set");
  await page.locator("#viewer-cut-panel .primary").last().click();
  assert.ok(!(await page.evaluate(() => UI.dialogOpen())), "nothing is cut while a part has no end");
  assert.match(await page.locator(".cut-told").textContent(), /0:30\.0/);
  await page.click(".cut-told .danger");
  assert.ok(await page.isHidden(".cut-pending"));

  // Times typed in.
  const field = page.locator(".cut-list input");
  await field.nth(1).fill("0:55");
  await field.nth(1).press("Enter");
  await field.nth(0).fill("50");
  await field.nth(0).press("Enter");
  assert.equal(await page.parts(), "0:50.0-0:55.0 1:00.0-1:20.0");
  await field.nth(1).fill("1:10");
  await field.nth(1).press("Enter");
  assert.equal(await page.parts(), "0:50.0-0:55.0 1:00.0-1:20.0", "parts never overlap");

  // Firefox and Safari go to the key frame near a place at once (fastSeek)
  // while one drags; where one lets go it must be the place itself.
  await page.evaluate(() => { document.querySelector("#viewer video").fastSeek = function (t) { this.currentTime = Math.floor(t / 4) * 4; }; });
  const wide = await page.box(".cut-track");
  // currentTime says the new place at once, the picture ("seeked") comes
  // later: on a slow computer that of this click counted for the next one.
  await page.evaluate(() => {
    const m = document.querySelector("#viewer video");
    window.saw = [];
    m.addEventListener("seeked", () => saw.push(Math.round(m.currentTime * 10) / 10));
  });
  await page.mouse.click(wide.x + wide.width * 150.5 / LENGTH, wide.y + 20);
  await page.waitForFunction(() => Math.abs(saw.at(-1) - 150.5) < 0.2, null, { timeout: 10000 }); // a click on the bar in Firefox
  // First the picture of the key frame, thrown away by nothing, then the place itself.
  await page.evaluate(() => { saw.length = 0; });
  await page.mouse.click(wide.x + wide.width * 50.5 / LENGTH, wide.y + 20);
  await page.waitForFunction(() => saw.length === 2);
  const saw = await page.evaluate(() => saw);
  assert.equal(saw[0], 48, "the key frame first");
  near(saw[1], 50.5, 0.2, "then the place");
  // A mark set before the exact place is there counts from there all the same.
  await page.evaluate(([x, y]) => {
    const track = document.querySelector(".cut-track"), ev = (n, e) => e.dispatchEvent(new PointerEvent(n, { clientX: x, clientY: y, bubbles: true, pointerId: 1 }));
    track.setPointerCapture = () => { /* no real pointer */ };
    ev("pointerdown", track);
    ev("pointerup", track);
    window.rough = document.querySelector("#viewer video").currentTime;
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "i", bubbles: true }));
    delete track.setPointerCapture;
  }, [wide.x + wide.width * 190.5 / LENGTH, wide.y + 20]);
  assert.equal(await page.evaluate(() => rough), 188);
  assert.match(await page.locator(".cut-told").textContent(), /3:10\.[4-6]/, "marked where one clicked");
  await page.click(".cut-told .danger");
  await page.evaluate(() => { delete document.querySelector("#viewer video").fastSeek; });

  // The bar: a click goes to the place, also on a scaled page.
  for (const scale of [100, 125, 80]) {
    await page.evaluate((s) => Look.setScale(s), scale);
    const b = await page.box(".cut-track");
    await page.mouse.click(b.x + b.width * 0.75, b.y + b.height / 2);
    near(await page.time(), LENGTH * 0.75, 0.5, `a click on the bar at ${scale} %`);
    const at = await page.box(".cut-playhead");
    near(at.x + at.width / 2, b.x + b.width * 0.75, 2, `the line where the film is at ${scale} %`);
  }
  await page.evaluate(() => Look.setScale(100));

  // At the end of the film no other file starts while cutting.
  await page.evaluate(() => PlayerBar.store.set("autonext", "1"));
  await page.at(LENGTH - 0.5);
  await page.evaluate(() => document.querySelector("#viewer video").play());
  await page.waitForFunction(() => document.querySelector("#viewer video").ended);
  await page.waitForTimeout(300);
  assert.equal(await page.locator(".pnext").count(), 0);
  await page.evaluate(() => PlayerBar.store.set("autonext", "0"));
  if (process.env.KEEP) { await page.at(150); await page.mark(90, 91); await page.mark(130, 170); await page.mark(200, 215); await page.at(150); await page.waitForTimeout(1500); }
  if (process.env.KEEP) await page.screenshot({ path: path.join(root, "desktop.png") });
  await page.close();
}

// studio: what came with 0.49: key frames, the longer bar, the picture that
// follows, the buttons of a part, the list beside the film.
async function studio(page, url) {
  await ready(page, url);
  await page.snap(true);
  await page.film("Film.mp4");
  await page.panel();
  const shows = (want) => page.waitForFunction((want) => [...document.querySelectorAll(".cut-list li")]
    .map((li) => [...li.querySelectorAll("input")].map((i) => i.value).join("-")).join(" ") === want, want, { timeout: 5000 });

  // A start goes to its key frame, also one without an end yet; never into the part before.
  await page.at(41.5);
  await page.click(START);
  await page.waitForFunction(() => /0:40\.0/.test(document.querySelector(".cut-told").textContent));
  await page.at(61);
  await page.click(END);
  assert.equal(await page.parts(), "0:40.0-1:01.0");
  await page.mark(62, 70);
  await page.waitForTimeout(1500);
  assert.equal(await page.parts(), "0:40.0-1:01.0 1:02.0-1:10.0", "not into the part before");
  await drag(page, ".cut-handle.start", 20);
  await shows("0:44.0-1:01.0 1:02.0-1:10.0");
  // Dragged by hand it snaps like a mark set with the button (0.50, the
  // user's wish), and the film goes along to where the part begins now.
  await page.waitForFunction(() => Math.abs(document.querySelector("#viewer video").currentTime - 44) < 0.05, null, { timeout: 3000 });
  // Held still for a moment, its key frame is known before one lets go: then it is there at once.
  const grip = await page.box(".cut-handle.start"), px = (await page.box(".cut-track")).width / LENGTH;
  await page.mouse.move(grip.x + 1, grip.y + 20);
  await page.mouse.down();
  await page.mouse.move(grip.x + 1 + 6.5 * px, grip.y + 20, { steps: 4 });
  await page.waitForTimeout(1500);
  assert.match(await page.locator(".cut-tip").textContent(), /^0:50\.[3-7]$/, "under the hand it stays where the hand is");
  await page.mouse.up();
  await page.waitForTimeout(60);
  assert.equal(await page.parts(), "0:48.0-1:01.0 1:02.0-1:10.0", "at once");
  // An end may lie anywhere and stays where one lets go.
  await drag(page, ".cut-mark:nth-child(2) .cut-handle.end", 7 * px);
  await page.waitForTimeout(1200);
  assert.equal(await page.parts(), "0:48.0-1:01.0 1:02.0-1:17.0", "the end is free");
  await page.locator(".cut-list input").nth(3).fill("1:10");
  await page.locator(".cut-list input").nth(3).press("Enter");
  await drag(page, ".cut-handle.start", -3 * px);
  await shows("0:44.0-1:01.0 1:02.0-1:10.0");
  await page.waitForTimeout(600);
  // With the keys from one key frame to the next and back.
  const start = await page.box(".cut-handle.start");
  await page.mouse.click(start.x + 1, start.y + 20);
  await page.keyboard.press("ArrowRight");
  await shows("0:48.0-1:01.0 1:02.0-1:10.0");
  await page.waitForTimeout(1200);
  await page.keyboard.press("ArrowLeft");
  await shows("0:44.0-1:01.0 1:02.0-1:10.0");
  // A time typed in goes there too, without taking the field away.
  await page.locator(".cut-list input").nth(0).fill("0:51");
  await page.locator(".cut-list input").nth(0).press("Tab");
  await shows("0:48.0-1:01.0 1:02.0-1:10.0");
  // Removing parts it is the end, where the film goes on.
  await page.clear();
  await page.what("drop");
  await page.mark(41, 62);
  await shows("0:41.0-1:00.0");
  await drag(page, ".cut-handle.end", 6 * px);
  await shows("0:41.0-1:04.0");
  await page.what("keep");
  await page.uncheck(".cut-tools .check input");
  await page.clear();
  await page.mark(41, 61);
  await page.waitForTimeout(1500);
  assert.equal(await page.parts(), "0:41.0-1:01.0", "switched off, the marks stay");

  // The buttons of a part, Ctrl and the arrows, and "Show" stops at the end.
  await page.at(43);
  await page.click(".cut-here >> nth=0");
  await page.at(45);
  await page.click(".cut-here >> nth=1");
  assert.equal(await page.parts(), "0:43.0-0:45.0");
  await page.at(42);
  await page.click(".cut-here >> nth=1");
  assert.equal(await page.parts(), "0:43.0-0:45.0", "an end before the start is refused");
  await page.click(".cut-show");
  await page.waitForFunction(() => { const m = document.querySelector("#viewer video"); return m.paused && m.currentTime > 44.9; });
  near(await page.time(), 45, 0.01, "stopped at the end of the part");
  await page.keyboard.press("Control+ArrowRight");
  near(await page.time(), 46, 0.01, "one second ahead");
  await page.keyboard.press("Space");
  await page.waitForTimeout(500);
  assert.ok(!(await page.evaluate(() => document.querySelector("#viewer video").paused)), "past the part it plays on");
  await page.keyboard.press("Space");

  // The longer bar: the time under the mouse stays there, marks keep to their time.
  const track = await page.box(".cut-track"), x = track.x + track.width * 0.3, y = track.y + 20;
  const click = async (share) => { await page.mouse.click(track.x + track.width * share, y); await page.waitForTimeout(100); return page.time(); };
  near(await click(0.3), LENGTH * 0.3, 0.3, "before");
  await page.mouse.move(x, y);
  for (let i = 0; i < 2; i++) await page.mouse.wheel(0, -120);
  await page.waitForFunction(() => document.querySelector(".cut-times").textContent === "4×");
  near((await page.box(".cut-playhead")).x, x, 3, "the wheel keeps the place under the mouse");
  near(await click(0.4), LENGTH * 0.3 + LENGTH / 40, 0.2, "a click on the longer bar");
  near((await page.box(".cut-playhead")).x, track.x + track.width * 0.4, 3, "its line");
  await page.mouse.wheel(0, -120);
  await page.waitForFunction(() => document.querySelector(".cut-times").textContent === "8×");
  await page.keyboard.press("Shift+ArrowRight"); // a minute ahead, out of what the bar shows
  await page.waitForFunction(() => { const p = document.querySelector(".cut-playhead"), t = p.parentElement; return !p.hidden && p.offsetLeft >= 0 && p.offsetLeft <= t.offsetWidth; });
  assert.ok(await page.isHidden(".cut-mark"), "a part beside what the bar shows");
  await page.waitForFunction(() => !document.querySelector("#viewer video").seeking);
  await page.waitForTimeout(300); // the bar follows the film once more when it gets there
  const whole = await page.box(".cut-scroll");
  await page.mouse.click(whole.x + whole.width * 44 / LENGTH, whole.y + 3);
  await page.waitForSelector(".cut-mark", { timeout: 3000 }); // the slim line goes there
  await drag(page, ".cut-handle.end", 5000);
  const end = await page.evaluate(() => [Cut.parse(document.querySelectorAll(".cut-list input")[1].value), Cut.parse(document.querySelector(".cut-scale > :last-child").textContent)]);
  near(end[0], end[1], 0.11, "a handle goes no further than the bar shows");
  for (let i = 0; i < 4; i++) await page.click(".cut-zoom button >> nth=0", { force: true });
  assert.ok(await page.isHidden(".cut-scroll"));

  // While one drags, the film goes from picture to picture, never throwing one away.
  await page.evaluate(() => {
    const m = document.querySelector("#viewer video");
    window.went = { asked: 0, lost: 0 };
    let open = false;
    m.addEventListener("seeking", () => { went.asked++; if (open) went.lost++; open = true; });
    m.addEventListener("seeked", () => { open = false; });
  });
  const h = await page.box(".cut-handle.end");
  await page.mouse.move(h.x + 1, h.y + 20);
  await page.mouse.down();
  for (let i = 1; i <= 60; i++) { await page.mouse.move(h.x + 1 + i * 4, h.y + 20); await page.waitForTimeout(10); }
  const tip = await page.locator(".cut-tip").textContent();
  await page.waitForTimeout(400);
  near(await page.time(), await page.evaluate((t) => Cut.parse(t), tip), 0.06, "at rest the film is where the handle is, before one lets go");
  const went = await page.evaluate(() => went);
  assert.ok(went.asked > 5 && went.lost === 0, "pictures on the way: " + JSON.stringify(went));
  await page.mouse.up();

  // The list beside the film on a wide screen, below it on a narrower one; nothing covers anything.
  for (const [width, height, beside] of [[1920, 950, true], [1100, 700, true], [1000, 800, false], [760, 900, false]]) {
    await page.setViewportSize({ width, height });
    const [film, list, bar] = [await page.box("#viewer-body"), await page.box(".cut-choice"), await page.box(".cut-marks")];
    assert.equal(list.x >= film.x + film.width - 1, beside, `the list at ${width}`);
    assert.ok(beside || list.y >= bar.y + bar.height, `the rows at ${width}`);
    assert.ok(film.height > height * 0.3, `room for the film at ${width}: ${film.height}`);
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `nothing sideways at ${width}`);
    if (process.env.KEEP) await page.screenshot({ path: path.join(root, `w${width}.png`) });
  }
  await page.clear();
  await page.close();
}

// live: a film whose sound the browser does not play comes through FFmpeg
// (tracks.js) and is marked in the time of the film all the same.
async function live(page, url) {
  await ready(page, url);
  await page.film("Sound.mkv");
  await page.waitForFunction(() => document.querySelector("#viewer video").src.includes("live=1"));
  await page.panel();
  const to = async (t) => {
    const b = await page.box(".cut-track"), at = [b.x + b.width * t / LENGTH, b.y + b.height / 2]; // the note of a start may move it
    const hit = await page.evaluate(([x, y]) => { const e = document.elementFromPoint(x, y); return e.closest(".cut-track") ? "" : e.outerHTML.slice(0, 200); }, at);
    assert.equal(hit, "", "something lies over the bar");
    await page.mouse.click(...at);
    await page.waitForFunction((t) => Math.abs(document.querySelector("#viewer video").currentTime - t) < 4, t, { timeout: 10000 });
    await page.waitForTimeout(1500);
  };
  await to(121);
  near(await page.time(), 120, 1.6, "a jump in a film played live");
  await page.click(START);
  await to(181);
  await page.click(END);
  const [from, end] = await page.evaluate(() => [...document.querySelectorAll(".cut-list input")].map((i) => Cut.parse(i.value)));
  near(from, 120, 1.6, "start");
  near(end, 180, 1.6, "end");
  await page.close();
}

// cutting makes files and measures them.
async function cutting(page, url) {
  await ready(page, url);
  const go = page.locator("#viewer-cut-panel .primary").last();
  const wait = (name) => { // the file is there and whole
    const file = path.join(films, name);
    return page.waitForTimeout(100).then(async () => {
      for (let i = 0; i < 150; i++) {
        const { jobs } = await page.evaluate(() => UI.get("/api/jobs"));
        if (fs.existsSync(file) && jobs.every((j) => j.state !== "running")) return;
        await page.waitForTimeout(200);
      }
      throw new Error("no " + name);
    });
  };
  await page.film("Film.mp4");
  await page.panel();
  await page.mark(41, 61);
  // The page says where the part really begins, and offers the next place.
  const really = page.locator(".cut-list .cut-really");
  await page.waitForFunction(() => document.querySelector(".cut-list .cut-really").textContent);
  assert.match(await really.textContent(), /0:40\.0.*0:44\.0/);
  const early = await page.box(".cut-early"), track = await page.box(".cut-track");
  near((early.x - track.x) / track.width * LENGTH, 40, 0.5, "the stretch that comes along");
  if (process.env.KEEP) await page.screenshot({ path: path.join(root, "keys.png") });
  await really.locator("button").click();
  assert.equal(await page.parts(), "0:44.0-1:01.0");
  await page.waitForTimeout(1500);
  assert.equal(await really.textContent(), "", "right at a key frame nothing comes along");
  await page.what("drop");
  if (process.env.KEEP) { await page.waitForTimeout(1500); await page.screenshot({ path: path.join(root, "drop.png") }); }
  await page.waitForFunction(() => /1:00\.0.*1:04\.0/.test(document.querySelector(".cut-list .cut-really").textContent));
  await page.what("keep");
  // A time typed in and at once a click on "Cut": the click counts.
  await page.locator(".cut-list input").nth(1).fill("1:03");
  await go.click();
  await page.waitForFunction(() => document.getElementById("viewer").hidden, null, { timeout: 5000 }); // nothing left to do in the player
  await wait("Film-cut.mp4");
  near(lengthOf("Film-cut.mp4"), 63 - 44, 0.2, "one part");
  const again = async () => {
    await page.waitForFunction(() => document.getElementById("viewer").hidden);
    await page.film("Film.mp4");
    await page.panel();
  };
  await again();
  assert.equal(await page.parts(), "", "the marks are done with");

  await page.mark(40, 60);
  await page.mark(100, 120);
  await go.click();
  await wait("Film-cut (2).mp4");
  near(lengthOf("Film-cut (2).mp4"), 40, 0.3, "two parts in one file");

  await again();
  await page.mark(40, 60);
  await page.mark(100, 120);
  await page.what("drop");
  await go.click();
  await wait("Film-cut (3).mp4");
  near(lengthOf("Film-cut (3).mp4"), LENGTH - 40, 0.4, "two parts removed");

  await again();
  await page.what("keep");
  await page.mark(40, 60);
  await page.mark(100, 120);
  await page.uncheck(".cut-go .check:not([hidden]) input >> nth=0");
  await go.click();
  await wait("Film-cut2.mp4");
  near(lengthOf("Film-cut1.mp4"), 20, 0.2, "the first of two files");
  near(lengthOf("Film-cut2.mp4"), 20, 0.2, "the second of two files");

  // Subtitles: the page asks, then they lie beside the cut.
  await page.film("Sound.mkv");
  await page.panel();
  await page.mark(20, 40);
  await go.click();
  await page.locator(".dialog-buttons .primary").click();
  await wait("Sound-cut.mp4");
  near(lengthOf("Sound-cut.mp4"), 20, 0.3, "a film with subtitles");
  assert.match(fs.readFileSync(path.join(films, "Sound-cut.srt"), "utf8"), /00:00:01,\d+ --> 00:00:03,\d+\r?\nHello/);
  await page.close();
}

// finger: the same on a phone.
async function finger(page, url) {
  await ready(page, url);
  await page.film("Film.mp4");
  await page.locator("#viewer-cut").tap();
  for (const [t, b] of [[50, START], [100, END], [110, END]]) { await page.at(t); await page.locator(b).tap(); }
  assert.equal(await page.parts(), "0:50.0-1:50.0");
  // One bar for moving about; what belongs to the whole file is out of the way.
  for (const sel of [".pctl .pother", ".pctl .ptime", ".pctl .prate", "#viewer-delete", "#viewer-download"]) assert.ok(await page.isHidden(sel), sel + " while cutting");
  assert.equal(await page.locator(".cut-time").textContent(), "1:50.0 / 4:00.0");
  for (const one of await page.locator(".pctl .pmain:visible").all()) { const at = await one.boundingBox(); assert.ok(at.width >= 40 && at.height >= 44, "wide enough for a finger: " + JSON.stringify(at)); }
  const b = await page.box(".cut-track");
  await page.touchscreen.tap(b.x + b.width / 4, b.y + b.height / 2);
  near(await page.time(), LENGTH / 4, 0.5, "a tap on the bar");
  const steps = page.locator(".pctl .pcut:is(button)"), was = await page.time();
  await steps.nth(3).tap();
  near(await page.time(), was + 1, 0.002, "one second ahead");
  await steps.nth(1).tap();
  near(await page.time(), was + 0.96, 0.002, "one picture back");
  // A finger on the handle, through the protocol: Playwright only taps.
  const cdp = await page.context().newCDPSession(page);
  const h = await page.box(".cut-handle.end"), x = h.x + h.width / 2, y = h.y + h.height / 2;
  const touch = (type, dx) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x: x + dx, y }] });
  await touch("touchStart", 0);
  for (let i = 1; i <= 10; i++) await touch("touchMove", 5 * i);
  await touch("touchEnd");
  const end = await page.evaluate(() => Cut.parse(document.querySelectorAll(".cut-list input")[1].value));
  near(end, 110 + 50 * LENGTH / b.width, 1, "the handle under a finger");
  for (const side of [".cut-handle.start", ".cut-handle.end"]) {
    await drag(page, side, side.endsWith("start") ? -1000 : 1000);
    const at = await page.box(side);
    assert.ok(at.x >= 0 && at.x + at.width <= 390, side + " stays on the screen at the edge");
  }
  const [marks, mode] = [await page.box(".cut-marks"), await page.box(".cut-choice")];
  assert.ok(mode.y >= marks.y + marks.height, "the rows do not cover each other");
  assert.ok(await page.evaluate(() => { const p = document.getElementById("viewer-cut-panel"); return p.scrollWidth <= p.clientWidth; }), "nothing to scroll sideways");
  if (process.env.KEEP) await page.screenshot({ path: path.join(root, "phone.png") });
  // Scrolled down to the parts, the bar stays in view.
  await page.evaluate(() => { const p = document.getElementById("viewer-cut-panel"); p.scrollTop = p.scrollHeight; });
  assert.ok((await page.box(".cut-track")).y >= (await page.box("#viewer-cut-panel")).y, "the bar while scrolling");
  // The panel closed, the player is as it was.
  await page.locator("#viewer-cut").tap();
  for (const sel of [".cut-time", ".pctl .pcut >> nth=0"]) assert.ok(await page.isHidden(sel), sel + " after cutting");
  for (const sel of ["#viewer-delete", ".pctl .pother", ".pctl .prate"]) assert.ok(await page.isVisible(sel), sel + " after cutting");
  await page.close();
}

run().catch((err) => { console.error(err); process.exitCode = 1; });
