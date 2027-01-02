// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Drives the window "Find duplicates" of the real program in a real browser
// (Chromium, through Playwright) with a vault: what is found, films told
// apart by their length, one watched on the way, only what is ticked is
// deleted. Also the size of a file in the viewer. Needs ffmpeg:
//
//   node internal/web/test/doubles.browser.js [FOLDER FOR PICTURES]
"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const repo = path.join(__dirname, "..", "..", "..");
const root = fs.mkdtempSync(path.join(os.tmpdir(), "cc-doubles-"));
const pictures = process.argv[2] || "";
const CRYPT = { filenameEncryption: "standard", directoryNameEncryption: true, filenameEncoding: "base32", suffix: ".bin" };

function film(name, seconds, height, codec) {
  const file = path.join(root, name);
  execFileSync("ffmpeg", ["-v", "error", "-y", "-f", "lavfi", "-i", `testsrc2=s=${Math.round(height * 16 / 18) * 2}x${height}:r=10:d=${seconds}`,
    "-c:v", codec, "-preset", "ultrafast", "-pix_fmt", "yuv420p", ...(codec === "libx265" ? ["-x265-params", "log-level=error"] : []), file]);
  return fs.readFileSync(file).toString("base64");
}

// fill makes a vault with one film in three versions, two other films that
// only share a name, a document that is there twice, and one that is alone.
async function fill(page) {
  const long = film("a.mp4", 12, 360, "libx264"), small = film("b.mkv", 12, 360, "libx265"), low = film("c.mp4", 12, 180, "libx264");
  const one = film("d.mp4", 6, 180, "libx264"), two = film("e.mp4", 20, 180, "libx264");
  const book = Buffer.alloc(300000, "book").toString("base64");
  const files = {
    "Films/datei123.1080p.h264.mp4": long, "Films/datei123.cf.1080p.h265.mkv": small, "Old/datei123.720p.h264.mp4": low,
    "Season 1/Part 1.mp4": one, "Season 2/Part 1.mp4": two, "Films/Alone.mp4": one, "Papers/Book.pdf": book, "Old/Book.pdf": book,
  };
  await page.evaluate(async ([where, crypt, files]) => {
    const post = async (to, body) => {
      const r = await fetch(to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
      if (!r.ok) throw new Error(to + " " + r.status + " " + await r.text());
      return r.json();
    };
    await post("/api/setup", { password: "only for this test" });
    const { vault } = await post("/api/vaults/create", { name: "Films", location: { path: where }, crypt, keys: { password: "vault password", salt: "vault salt" }, profile: "films" });
    for (const dir of ["Films", "Old", "Season 1", "Season 2", "Papers"]) await post("/api/files/mkdir", { vault: vault.id, dir: "", name: dir });
    for (const [name, body] of Object.entries(files)) {
      const raw = Uint8Array.from(atob(body), (c) => c.charCodeAt(0));
      const q = new URLSearchParams({ vault: vault.id, path: name, mode: "", modified: "1700000000000" });
      const r = await fetch("/api/upload?" + q, { method: "PUT", headers: { "Content-Type": "application/octet-stream" }, body: raw });
      if (!r.ok) throw new Error(name + " " + r.status);
    }
    // On its way to the vault for a moment.
    for (let i = 0; i < 100; i++) {
      if ((await post("/api/doubles", { vault: vault.id, path: "" })).files === Object.keys(files).length) return;
      await new Promise((ok) => setTimeout(ok, 100));
    }
    throw new Error("the uploads did not arrive");
  }, [path.join(root, "vault"), CRYPT, files]);
}

const shot = async (page, name) => { if (pictures) await page.screenshot({ path: path.join(pictures, name + ".png") }); };
const groups = (page) => page.$$eval(".double", (list) => list.map((g) => [g.querySelector("h3 span").textContent, g.querySelectorAll(".clean-row").length, (g.querySelector("h3 small") || { textContent: "" }).textContent]));
const tick = (page, name) => page.locator(".double .clean-row", { hasText: name }).first().locator("input").check();
const looked = (page) => page.waitForFunction(() => { const b = document.querySelector(".doubles-tools button"); return b && !b.disabled; }, null, { timeout: 20000 });

async function search(page) {
  // One vault: the search starts by itself.
  await page.click("#menu-button");
  await page.click("#menu-doubles");
  await looked(page);
  const found = await groups(page);
  assert.deepEqual(found.map((g) => g.slice(0, 2)).sort(), [["Book.pdf", 2], ["Part.1", 2], ["datei123", 3]]);
  assert.equal(found.find((g) => g[0] === "datei123")[2], "Equally long");
  assert.match(found.find((g) => g[0] === "Part.1")[2], /Not equally long/);
  assert.equal(await page.locator(".double input:checked").count(), 0, "nothing is ticked by itself");
  assert.ok(await page.locator(".doubles button[type=submit]").isDisabled());

  // The help with the ticks leaves alone what is not proved to be the same.
  await page.click(".doubles-tools button >> nth=0");
  await shot(page, "doubles");
  const ticked = await page.$$eval(".double input:checked", (l) => l.map((x) => x.getAttribute("aria-label")).sort());
  assert.equal(ticked.length, 3);
  assert.ok(ticked.includes("Old/datei123.720p.h264.mp4"), "the smaller picture goes");
  assert.ok(!ticked.some((x) => x.startsWith("Season")), "two different films stay");

  // Watching one on the way: its size is shown, the window comes back as it was.
  await page.click(".doubles-name >> text=datei123.cf.1080p.h265.mkv");
  await page.waitForSelector("#viewer:not([hidden])");
  assert.match(await page.textContent("#viewer-size"), /^[0-9.]+ (KB|MB)$/);
  await shot(page, "viewer");
  await page.click("#viewer-close");
  await page.waitForSelector(".doubles");
  assert.equal(await page.locator(".double input:checked").count(), 3);

  // No is no; yes deletes what is ticked and nothing else.
  await page.click(".doubles button[type=submit]");
  await page.click(".dialog-buttons button >> text=Cancel");
  await page.waitForSelector(".doubles");
  await page.click("text=Tick nothing");
  await tick(page, "datei123.720p.h264.mp4");
  await page.click(".doubles button[type=submit]");
  await page.click(".dialog-buttons .danger-bg");
  await page.waitForFunction(() => [...document.querySelectorAll(".double")].some((g) => g.textContent.includes("datei123") && g.querySelectorAll(".clean-row").length === 2));
  await page.click(".doubles .dialog-buttons .ghost");
  await page.waitForFunction(async () => {
    const vaults = (await (await fetch("/api/vaults")).json());
    const id = (vaults.vaults || vaults)[0].id;
    const r = await (await fetch("/api/doubles", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ vault: id, path: "" }) })).json();
    return r.files === 7;
  }, null, { timeout: 15000, polling: 300 });
}

// phone: the window of one folder, from its menu, fits a narrow screen.
async function phone(browser, desktop) {
  const context = await browser.newContext({ viewport: { width: 390, height: 780 }, hasTouch: true, isMobile: true, deviceScaleFactor: pictures ? 2 : 1, storageState: await desktop.context().storageState() });
  const page = await context.newPage();
  page.on("pageerror", (e) => { throw e; });
  await page.goto(desktop.url().split("#")[0]);
  await page.waitForSelector(".vault-card");
  await page.click("#menu-button");
  await page.click("#menu-doubles");
  await looked(page);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "wider than the screen");
  await shot(page, "doubles-phone");
  await page.click(".doubles-name >> nth=0");
  await page.waitForSelector("#viewer:not([hidden])");
  await page.waitForTimeout(400);
  await shot(page, "viewer-phone");
  const box = await page.locator("#viewer-size").boundingBox();
  assert.ok(box && box.x >= 0 && box.x + box.width <= 390, "the size is on the screen");
  await context.close();
}

// there: a video was not loaded because the folder has one of its name. The
// running tasks say which, and each of the three answers does its thing.
async function there(browser, desktop) {
  const context = await browser.newContext({ viewport: { width: 390, height: 780 }, locale: "de-DE", hasTouch: true, isMobile: true, deviceScaleFactor: pictures ? 2 : 1, storageState: await desktop.context().storageState() });
  const page = await context.newPage();
  page.on("pageerror", (e) => { throw e; });
  let jobs = [], sent = [];
  const old = "Eine Woche an der Nordsee, mit dem Rad von Husum bis Sankt Peter-Ording.mp4";
  const job = (id, again) => ({ id, kind: "fetch", vault: "v", dir: "Films", title: again[0].title, count: again.length, state: "failed", files: 0, done: 0, bytes: 0, moved: 0, share: 0, started: "2026-12-31T00:00:00Z", ended: "2026-12-31T00:01:00Z",
    live: { n: 1, of: again.length, quality: "1080", again }, error: { msg: "The folder already has a video of this name.", hint: "It was not loaded again, and nothing was changed. You choose what happens." } });
  await page.route("**/api/jobs", (r) => r.fulfill({ json: { jobs } }));
  await page.route("**/api/jobs/clear", (r) => { sent.push(["clear", r.request().postDataJSON().id]); jobs = []; return r.fulfill({ json: { ok: true } }); });
  await page.route("**/api/files/fetch", (r) => { sent.push(["fetch", r.request().postDataJSON()]); return r.fulfill({ json: { job: "new" } }); });
  await page.goto(desktop.url().split("#")[0]);
  await page.waitForSelector(".vault-card");
  const isThere = { url: "https://example.org/a", item: 0, title: "Eine Woche an der Nordsee", name: "", there: old, size: 1400000000 };
  const failed = { url: "https://example.org/b", item: 0, title: "Lost", name: "" };
  for (const [i, answer] of ["leave", "replace", "keep"].entries()) {
    sent = [];
    jobs = [job("j" + i, [isThere])];
    await page.evaluate(() => Files.showPanel());
    await page.waitForSelector(`.fetch-there [data-id=j${i}][data-mode=${answer}]`);
    const text = await page.textContent(".fetch-there");
    assert.ok(text.includes(old) && /1[.,]4 GB/.test(text), text);
    assert.equal(await page.locator(".transfer .fetch-finish").count(), 0, "no second button for the same");
    if (!i) {
      await shot(page, "there-phone");
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "wider than the screen");
    }
    await page.click(`.fetch-there [data-mode=${answer}]`);
    await page.waitForFunction(() => !document.querySelector(".fetch-there"));
    const asked = sent.filter((x) => x[0] === "fetch").map((x) => x[1].videos[0]);
    assert.deepEqual(asked.map((v) => [v.mode, v.there]), answer === "leave" ? [] : [[answer, old]]);
    assert.deepEqual(sent.at(-1), ["clear", "j" + i]);
  }
  // Another version of the film, in another folder: which one, where it is,
  // and what the new one has.
  sent = [];
  jobs = [job("other", [{ ...isThere, there: "Nordsee.720p.h264.mp4", other: true, in: "Alt/Reisen", marks: "720p h264", lines: 1080 }])];
  jobs[0].error = { msg: "You have this film already, in another version.", hint: "It was not loaded, and nothing was changed. You choose what happens." };
  await page.evaluate(() => Files.showPanel());
  await page.waitForSelector(".fetch-there [data-id=other][data-mode=replace]");
  const text = await page.textContent(".fetch-there");
  assert.ok(text.includes("In anderer Fassung: Alt/Reisen/Nordsee.720p.h264.mp4 · 720p h264 · 1") && text.includes("die neue: 1080p") && text.includes("Deine vorhandene Fassung"), text);
  await shot(page, "other-phone");
  await page.click(".fetch-there [data-mode=replace]");
  await page.waitForFunction(() => !document.querySelector(".fetch-there"));
  assert.deepEqual(sent.filter((x) => x[0] === "fetch").map((x) => [x[1].videos[0].mode, x[1].videos[0].other, x[1].videos[0].in]), [["replace", true, "Alt/Reisen"]]);
  // Beside one that failed for another reason: each has its own button.
  sent = [];
  jobs = [job("mixed", [isThere, failed])];
  await page.evaluate(() => Files.showPanel());
  await page.click(".fetch-there [data-id=mixed][data-mode=keep]");
  await page.waitForFunction(() => !document.querySelector(".fetch-there"));
  await page.click(".transfer .fetch-finish");
  await page.waitForFunction(() => !document.querySelector(".transfer .fetch-finish"));
  assert.deepEqual(sent.map((x) => x[1].videos.map((v) => v.title)), [[isThere.title], ["Lost"]]);
  await context.close();
}

async function run() {
  const exe = path.join(root, "cc"), home = path.join(root, "home");
  execFileSync("go", ["build", "-o", exe, "."], { cwd: repo, stdio: "inherit" });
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
    const page = await browser.newPage({ viewport: { width: 1280, height: 860 }, deviceScaleFactor: pictures ? 2 : 1 });
    page.on("pageerror", (e) => { throw e; });
    await page.goto(url);
    await fill(page);
    await page.reload();
    await page.waitForSelector(".vault-card");
    await search(page);
    await phone(browser, page);
    await there(browser, page);
    console.log("doubles.browser: ok");
  } finally {
    await browser.close();
    program.kill();
    await new Promise((r) => { program.exitCode === null ? program.on("exit", r) : r(); });
    fs.rmSync(root, { recursive: true, force: true });
  }
}
run().catch((e) => { console.error(e); process.exitCode = 1; });
