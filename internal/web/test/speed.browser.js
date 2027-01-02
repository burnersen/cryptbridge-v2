// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// An update may only get faster. 0.48.1 made jumping in the cutting panel
// three times as slow as 0.48.0 and no test noticed, because on a fast
// computer both feel the same. So this one starts the program of this folder
// and the last release side by side, puts a slow line in front of both (every
// place of a film waits a second, as at a cloud) and measures by turns what
// one waits for. Slower than the last release, or over a fixed limit, fails.
// CI runs it for every pull request, release.yml before it publishes.
//
//   node internal/web/test/speed.browser.js            against the last release
//   BASE=/path/to/program node ...                     against another program
//   NEW=/path/to/program node ...                      instead of this folder
//   node internal/web/test/speed.browser.js player     only the lists and the player
//   node internal/web/test/speed.browser.js cut        only the cutting panel
//
// Needs Playwright with Chromium and ffmpeg.
"use strict";

const { execFileSync, spawn } = require("node:child_process");
const crypto = require("node:crypto");
const fs = require("node:fs");
const http = require("node:http");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const repo = path.join(__dirname, "..", "..", "..");
const root = fs.mkdtempSync(path.join(os.tmpdir(), "cc-speed-"));
// Until 2027-03-02 (CLAUDE.md, "The old name") address and file of the last
// release are the ones of before 1.0.0, which every release still has.
const RELEASE = "https://github.com/burnersen/cryptbridge-v2/releases/latest/download/";
const PASSWORD = "only for this test";
const LENGTH = 300, KEY = 10; // seconds of the film; a key frame every KEY
const WAIT = 1000, RATE = 8e6; // ms until a place of a film comes, then bytes per second

// What is measured. limit: never more (less, where more is better), whatever
// the last release does, or ten small steps would make it slow after all. The
// limits leave room for a slow computer; the comparison is the sharp one.
const ALL = [
  { part: "player", id: "folder", name: "open a folder of 2000 files", unit: "ms", limit: 5000, slack: 300 },
  { part: "player", id: "search", name: "search in it, first hits", unit: "ms", limit: 3000, slack: 300 },
  { part: "player", id: "open", name: "open a film, first picture", unit: "ms", limit: 6 * WAIT },
  { part: "player", id: "jump", name: "jump in the player, first picture", unit: "ms", limit: 5 * WAIT },
  { part: "cut", id: "click", name: "jump while cutting, first picture", unit: "ms", limit: 1.8 * WAIT },
  { part: "cut", id: "exact", name: "jump while cutting, the exact place", unit: "ms", limit: 5 * WAIT },
  { part: "cut", id: "asked", name: "jump while cutting, asked of the cloud", unit: "times", limit: 4, slack: 1 },
  { part: "cut", id: "drag", name: "drag while cutting, pictures in 4 s", unit: "pictures", more: true, limit: 10, slack: 3 },
];
const PART = process.argv[2] || ""; // CI measures the two parts on two computers
const MEASURES = ALL.filter((m) => !PART || m.part === PART);
if (!MEASURES.length) throw new Error("no such part: " + PART);
const SHARE = 0.15, SLACK = 150; // the noise of a measurement: this share and this many ms

const median = (list) => [...list].sort((a, b) => a - b)[Math.floor(list.length / 2)];
const sleep = (ms) => new Promise((ok) => setTimeout(ok, ms));

function makeFiles() {
  const films = path.join(root, "films"), many = path.join(films, "Many");
  fs.mkdirSync(many, { recursive: true });
  for (let i = 0; i < 2000; i++) fs.writeFileSync(path.join(many, `File ${i}.txt`), "x");
  // One stretch between two key frames, as large as in a real film, repeated.
  const ff = (...args) => execFileSync("ffmpeg", ["-v", "error", "-y", ...args], { stdio: "inherit" });
  ff("-f", "lavfi", "-i", `testsrc2=s=1920x1080:r=25:d=${KEY},noise=alls=20:allf=t`, "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
    "-b:v", "12M", "-maxrate", "12M", "-bufsize", "12M", "-g", "250", "-keyint_min", "250", "-sc_threshold", "0", path.join(root, "one.mp4"));
  ff("-stream_loop", String(LENGTH / KEY - 1), "-i", path.join(root, "one.mp4"), "-c", "copy", "-movflags", "+faststart", path.join(films, "Film.mp4"));
  return films;
}

// lastRelease fetches the program of the last release and checks it.
async function lastRelease() {
  const name = `cryptbridge-v2-linux-${process.arch === "arm64" ? "aarch64" : "x86_64"}`, file = path.join(root, "last");
  const get = (what) => execFileSync("curl", ["-fsSL", "--retry", "3", RELEASE + what], { maxBuffer: 1 << 28 });
  const program = get(name), sum = crypto.createHash("sha256").update(program).digest("hex");
  if (!get("SHA256SUMS.txt").toString().split("\n").some((l) => l.startsWith(sum) && l.endsWith(name))) throw new Error("the last release does not match its checksum");
  fs.writeFileSync(file, program, { mode: 0o755 });
  return file;
}

function build() {
  const file = path.join(root, "new");
  execFileSync("go", ["build", "-o", file, "."], { cwd: repo, stdio: "inherit" });
  return file;
}

// line is the slow line: a proxy that lets every range of a film wait, then
// come at RATE. With fast set it waits for nothing (a server at home).
async function line() {
  const it = { asked: 0, fast: false };
  const server = http.createServer((q, r) => {
    const u = new URL(q.url), film = Boolean(q.headers.range);
    const f = http.request({ host: u.hostname, port: u.port, path: u.pathname + u.search, method: q.method, headers: q.headers }, (a) => {
      const go = () => {
        r.writeHead(a.statusCode, a.headers);
        if (!film || it.fast) { a.pipe(r); return; }
        a.on("data", (d) => { a.pause(); r.write(d); setTimeout(() => a.resume(), d.length / RATE * 1000); });
        a.on("end", () => r.end());
      };
      if (film) it.asked++;
      if (film && !it.fast) setTimeout(go, WAIT); else go();
    });
    f.on("error", () => r.destroy());
    r.on("close", () => f.destroy());
    q.pipe(f);
  });
  await new Promise((ok) => server.listen(0, "127.0.0.1", ok));
  it.address = "http://127.0.0.1:" + server.address().port;
  it.close = () => { server.closeAllConnections(); server.close(); };
  return it;
}

// Below 32768: from there on Linux gives ports to connections that go out,
// and one of those had taken the fixed port this test used before.
const port = 20000 + process.pid % 10000;

// start runs one program with a data folder, a line and a browser of its own.
async function start(label, exe, films, port) {
  const home = path.join(root, "home-" + label);
  fs.mkdirSync(home);
  for (const name of ["CryptCentral", "CryptBridge-v2"]) fs.writeFileSync(path.join(home, name + ".ini"), `port = ${port}\n`); // 0.73.2 reads the second one
  const program = spawn(exe, ["-no-browser", "-no-tray"], { env: { ...process.env, CRYPTCENTRAL_HOME: home, CRYPTBRIDGE_V2_HOME: home } });
  const url = await new Promise((resolve, reject) => {
    let out = "";
    for (const s of [program.stdout, program.stderr]) s.on("data", (d) => { out += d; const m = out.match(/http:\S+\?t=\w+/); if (m) resolve(m[0]); });
    program.on("exit", () => reject(new Error(label + " ended: " + out)));
  });
  const slow = await line();
  const browser = await chromium.launch({ args: ["--autoplay-policy=no-user-gesture-required"], proxy: { server: slow.address, bypass: "<-loopback>" } });
  const page = await (await browser.newContext({ viewport: { width: 1600, height: 900 } })).newPage();
  await page.goto(url);
  const post = (to, body) => page.evaluate(async ([to, body]) => {
    const r = await fetch(to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
    if (!r.ok) throw new Error(to + " " + r.status + " " + await r.text());
  }, [to, body]);
  await post("/api/setup", { password: PASSWORD });
  await post("/api/folders/add", { name: "Films", path: films });
  await post("/api/ffmpeg/install", { probe: true }); // the panel looks for key frames beside the film, as at the user's
  return { label, page, slow, stop: async () => { await browser.close(); slow.close(); program.kill(); if (program.exitCode === null) await new Promise((r) => program.on("exit", r)); } };
}

// fresh loads the page anew: nothing of the round before is in memory, and the
// film begins at its beginning. A place kept from the round before costs one
// more wait when it opens, by chance for one of the two only.
async function fresh({ page }) {
  await page.evaluate(() => { location.hash = ""; });
  await page.reload();
  await page.waitForSelector(".vault-card");
  await page.evaluate(async (duration) => {
    const vault = (await UI.get("/api/vaults")).vaults[0].id;
    const r = await fetch("/api/position", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ vault, path: "Film.mp4", position: 0, duration }) });
    if (!r.ok) throw new Error("/api/position " + r.status);
  }, LENGTH);
}

async function openFilm({ page }) {
  await page.evaluate(async () => {
    const vault = (await UI.get("/api/vaults")).vaults[0].id, { entries } = await UI.get("/api/list", { vault, path: "" });
    window.seen = [];
    window.since = performance.now();
    Player.open(vault, entries.find((e) => e.name === "Film.mp4"), entries, {});
    const m = await new Promise((ok) => { const look = () => { const v = document.querySelector("#viewer video"); if (v) ok(v); else requestAnimationFrame(look); }; look(); });
    const frame = (now, d) => { seen.push([performance.now(), d.mediaTime]); m.requestVideoFrameCallback(frame); };
    m.requestVideoFrameCallback(frame);
    // Firefox and Safari show the key frame near a place at once (fastSeek).
    // Chromium does not have it, so it gets one that does the same.
    m.fastSeek = function (t) { this.currentTime = Math.floor(t / 10) * 10 + 0.001; };
  });
  await page.waitForFunction(() => seen.length > 0, null, { timeout: 30000 });
  const took = await page.evaluate(() => seen[0][0] - since);
  await page.evaluate(() => document.querySelector("#viewer video").pause());
  await sleep(1500);
  return took;
}

// pictures does something and gives the ms until the first picture and until
// the one of the place at; Infinity if that never comes (0.48.0 stayed at the
// key frame).
async function pictures({ page }, at, act) {
  await page.evaluate(() => { window.seen = []; window.since = performance.now(); });
  await act();
  await page.waitForFunction((at) => seen.some(([, t]) => Math.abs(t - at) < 0.8), at, { timeout: 10 * WAIT }).catch(() => {});
  await sleep(300);
  return page.evaluate((at) => {
    const took = (one) => one ? one[0] - since : Infinity;
    return [took(seen[0]), took(seen.find(([, t]) => Math.abs(t - at) < 0.8))];
  }, at);
}

// round measures everything once; n chooses places no round before had.
async function round(it, n) {
  return { ...(PART === "cut" ? {} : await roundPlayer(it, n)), ...(PART === "player" ? {} : await roundCut(it, n)) };
}

async function roundPlayer(it, n) {
  const { page, slow } = it, got = {};
  slow.fast = false;
  await fresh(it);
  got.folder = await page.evaluate(async () => {
    const vault = (await UI.get("/api/vaults")).vaults[0].id, since = performance.now();
    location.hash = new URLSearchParams({ v: vault, p: "Many" }).toString();
    await new Promise((ok) => { const look = () => { if (document.querySelectorAll("#entries .entry").length >= 50) requestAnimationFrame(() => ok()); else requestAnimationFrame(look); }; look(); });
    return performance.now() - since;
  });
  got.search = await page.evaluate(async () => {
    const field = document.querySelector("#search"), info = document.querySelector("#folder-info");
    const ask = async (q, done) => {
      const since = performance.now();
      field.value = q;
      field.dispatchEvent(new Event("input", { bubbles: true }));
      await new Promise((ok) => { const look = () => { if (done()) requestAnimationFrame(() => ok()); else requestAnimationFrame(look); }; look(); });
      return performance.now() - since;
    };
    await ask("File 1999", () => document.querySelectorAll("#entries .entry").length === 1); // the index is there
    const took = await ask("ext:txt", () => document.querySelectorAll("#entries .entry").length >= 50 && /^2/.test(info.textContent));
    await ask("", () => !/found|gefunden/.test(info.textContent));
    return took;
  });
  await fresh(it);
  got.open = await openFilm(it);
  const digit = [7, 4, 8, 3, 6][n % 5];
  got.jump = (await pictures(it, LENGTH * digit / 10, () => page.keyboard.press(String(digit))))[0];
  return got;
}

// The cutting panel, in a player that has nothing loaded.
async function roundCut(it, n) {
  const { page, slow } = it, got = {};
  slow.fast = false;
  await fresh(it);
  await openFilm(it);
  await page.click("#viewer-cut");
  await page.waitForSelector(".cut-track");
  await sleep(1500);
  const clicks = [];
  for (const base of [118.5, 229.2]) {
    const at = base + 10 * (n % 5), b = await page.locator(".cut-track").boundingBox();
    slow.asked = 0;
    const x = b.x + b.width * at / LENGTH, y = b.y + b.height / 3;
    const [first, exact] = await pictures(it, at, async () => { await page.mouse.move(x, y); await page.mouse.down(); await sleep(80); await page.mouse.up(); });
    clicks.push([first, exact, slow.asked]);
    await sleep(1500);
  }
  [got.click, got.exact, got.asked] = [0, 1, 2].map((i) => (clicks[0][i] + clicks[1][i]) / 2);

  slow.fast = true;
  const b = await page.locator(".cut-track").boundingBox(), y = b.y + b.height / 3;
  await page.mouse.move(b.x + b.width * 0.3, y);
  await page.mouse.down();
  await sleep(800);
  await page.evaluate(() => { window.seen = []; });
  for (const since = Date.now(); Date.now() - since < 4000;) {
    await page.mouse.move(b.x + b.width * (0.3 + 0.4 * (Date.now() - since) / 4000), y);
    await sleep(16);
  }
  got.drag = await page.evaluate(() => seen.length);
  await page.mouse.up();
  return got;
}

// judge names what is worse than before or over its limit.
function judge(rounds) {
  const bad = [], rows = [];
  for (const m of MEASURES) {
    const [was, is] = ["last", "new"].map((l) => median(rounds[l].map((r) => r[m.id])));
    const slack = m.slack || SLACK;
    const worse = m.more ? is < was * (1 - SHARE) - slack : is > was * (1 + SHARE) + slack;
    const over = m.more ? is < m.limit : is > m.limit;
    rows.push({ measure: m.name, "last release": +was.toFixed(1), new: +is.toFixed(1), limit: m.limit, unit: m.unit, verdict: worse ? "WORSE" : over ? "OVER THE LIMIT" : "ok" });
    if (worse || over) bad.push(m.name);
  }
  return { bad, rows };
}

async function run() {
  const films = makeFiles();
  const programs = [];
  try {
    programs.push(await start("last", process.env.BASE || await lastRelease(), films, port));
    programs.push(await start("new", process.env.NEW || build(), films, port + 1));
    const rounds = { last: [], new: [] };
    let result;
    // By turns, so a busy moment of the computer hits both. Something worse
    // is measured again before it counts.
    for (let n = 0; n < 5; n++) {
      for (const it of n % 2 ? [...programs].reverse() : programs) rounds[it.label].push(await round(it, n));
      if (n < 2) continue;
      result = judge(rounds);
      if (!result.bad.length) break;
    }
    console.table(result.rows);
    for (const m of MEASURES) console.log(m.id + ":", ["last", "new"].map((l) => `${l} ${rounds[l].map((r) => Math.round(r[m.id])).join(" ")}`).join(", "));
    if (result.bad.length) throw new Error("slower than it may be: " + result.bad.join("; "));
    console.log("speed.browser: ok");
  } finally {
    for (const it of programs) await it.stop();
    fs.rmSync(root, { recursive: true, force: true });
  }
}

run().catch((e) => { console.error(e); process.exit(1); });
