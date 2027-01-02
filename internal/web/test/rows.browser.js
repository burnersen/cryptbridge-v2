// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The rows of a list on a phone (0.73) in the real program and a real
// browser: nothing lies over anything else in any size, two fingers change
// the size without moving the page or opening a film, the length and how far
// a film was seen stand on its picture, a long name moves through only after
// a while and can be switched off, and the folders above are one tap away.
// Needs ffmpeg for the test films, the program downloads its own:
//
//   node internal/web/test/rows.browser.js [FOLDER FOR PICTURES]
"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const repo = path.join(__dirname, "..", "..", "..");
const root = fs.mkdtempSync(path.join(os.tmpdir(), "cc-rows-"));
const pictures = process.argv[2] || "";
const shot = async (page, name) => { if (pictures) await page.screenshot({ path: path.join(pictures, name + ".png") }); };

const LONG = "03.The.Quiet.Harbour.Season.2.Episode.07.The.Long.Way.Home.Directors.Cut.German.DL.1080p.h265.mp4";
const FILMS = ["01.1080p.h265.mp4", "02.1080p.h265.mp4", LONG, "04.1080p.h265.mp4"];
const AT = "Videos/Journeys";

function film(name, hue) {
  execFileSync("ffmpeg", ["-v", "error", "-y", "-f", "lavfi", "-i", `testsrc2=s=640x360:r=10:d=20,hue=h=${hue}`,
    "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", path.join(root, "films", AT, name)]);
}
const row = (page, name) => page.locator(".entries .entry:visible", { hasText: name }).first();
const post = (page, to, body) => page.evaluate(async ([to, body]) => {
  const r = await fetch(to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  if (!r.ok) throw new Error(to + " " + r.status + " " + await r.text());
  return r.json().catch(() => null);
}, [to, body]);
const until = async (what, yes, ms = 15000) => {
  for (const end = Date.now() + ms; Date.now() < end;) { if (await yes()) return; await new Promise((ok) => setTimeout(ok, 60)); }
  throw new Error("not in time: " + what);
};

// apart: in every row nothing lies over anything else, nothing leaves it.
async function apart(page, what) {
  const bad = await page.evaluate(() => [...document.querySelectorAll(".entries .entry")].filter((li) => li.offsetParent).flatMap((li) => {
    const box = (e) => { const r = e.getBoundingClientRect(); return { n: e.className, l: r.left, r: r.right, t: r.top, b: r.bottom }; };
    const own = box(li), list = [".name", ".size", ".day", ".left", ".in", ".more"].map((s) => li.querySelector(":scope > " + s)).filter((e) => e && e.offsetParent && e.textContent).map(box);
    const pic = [...li.querySelectorAll(":scope > :is(.icon, .thumb)")].map(box);
    const all = [...pic, ...list], out = [];
    for (const a of all) {
      if (a.l < own.l - 1 || a.r > own.r + 1 || a.t < own.t - 1 || a.b > own.b + 1) out.push(a.n + " leaves its row");
      for (const b of all) if (a !== b && a.l < b.r - 1 && b.l < a.r - 1 && a.t < b.b - 1 && b.t < a.b - 1) out.push(a.n + " over " + b.n);
    }
    for (const s of [".size", ".left"]) { const e = li.querySelector(":scope > " + s); if (e && e.offsetParent && e.scrollWidth > e.clientWidth + 1) out.push(s + " is cut"); }
    return out.map((x) => li.querySelector(".name-text").textContent.slice(0, 12) + ": " + x);
  }));
  assert.deepEqual(bad.slice(0, 6), [], what);
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), what + ": sideways");
}

// fingers: two of them on a row, from so far apart to so far.
async function fingers(page, name, from, to) {
  const cdp = await page.context().newCDPSession(page), b = await row(page, name).boundingBox();
  const x = 150, y = b.y + b.height / 2;
  const at = (gap) => [{ x, y: y - gap / 2, id: 0 }, { x, y: y + gap / 2, id: 1 }];
  await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: at(from).slice(0, 1) });
  await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: at(from) });
  for (let i = 1; i <= 12; i++) { await cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: at(from + (to - from) * i / 12) }); await page.waitForTimeout(20); }
  const after = await row(page, name).boundingBox();
  assert.ok(await page.evaluate(() => scrollY < 1) || (after.y <= y + 2 && after.y + after.height >= y - 2), `${name} stays between the fingers: ${JSON.stringify(after)}, ${y}`);
  await page.waitForTimeout(600); // longer than a finger that stays (Overview.hold)
  await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
  await page.waitForTimeout(150);
  assert.ok(await page.isHidden("#viewer") && await page.isHidden("#overlay"), "two fingers open nothing");
}
const high = async (page) => (await row(page, FILMS[1]).boundingBox()).height;

async function sizes(page) {
  const was = await high(page);
  assert.ok(was >= 44 && was <= 58, "as before: " + was);
  await apart(page, "as before");
  await fingers(page, FILMS[1], 60, 110);
  const large = await high(page);
  assert.ok(large > was + 25, `${was} became ${large}`);
  await page.reload();
  await row(page, FILMS[1]).waitFor();
  assert.ok(Math.abs(await high(page) - large) < 1.5, "kept on this device");
  await fingers(page, FILMS[1], 200, 90);
  assert.ok(await high(page) < 45, "small again: " + await high(page));
  // Further down the page moves along, so the row stays between the fingers.
  await page.evaluate(() => scrollTo(0, 500));
  await fingers(page, "Page 20", 60, 130);
  await fingers(page, "Page 20", 130, 60);
  await page.evaluate(() => scrollTo(0, 0));
  for (const px of [42, 50, 55, 58, 62, 66, 77, 78, 92, 104]) {
    await page.evaluate((n) => Look.setPhoneRow(n, true), px);
    await apart(page, px + " px");
    const high = await page.$$eval("#entries .entry:not(.is-dir)", (l) => [...new Set(l.filter((x) => x._entry.name.length < 30).map((x) => Math.round(x.getBoundingClientRect().height)))]);
    assert.ok(high.every((h) => Math.abs(h - px) <= 2), `all as high as chosen, ${px}: ${high}`);
    await shot(page, "rows-" + px);
  }
  await page.setViewportSize({ width: 320, height: 568 });
  for (const px of [42, 66, 104]) { await page.evaluate((n) => Look.setPhoneRow(n, true), px); await apart(page, "a small phone, " + px + " px"); }
  await shot(page, "rows-small-phone");
  await page.setViewportSize({ width: 393, height: 660 });
}

// calm (0.73.2, the user: it flickered): two fingers that tremble on their way
// up and down. In every picture of the screen the row between them stays where
// it is, the rows never go to and fro, and no name finds new lines but where
// it gets its second one.
async function calm(page) {
  await page.evaluate(() => { Look.setPhoneRow(50, true); scrollTo(0, 400); });
  const cdp = await page.context().newCDPSession(page), b = await row(page, "Page 20").boundingBox();
  const x = 150, y = b.y + b.height / 2, at = (gap) => [{ x, y: y - gap / 2, id: 0 }, { x, y: y + gap / 2, id: 1 }];
  const touch = (type, touchPoints) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints });
  await page.evaluate(() => {
    window._seen = [];
    const li = [...document.querySelectorAll("#entries .entry")].find((x) => x._entry.name === "Page 20.txt");
    const look = (t) => { const r = li.getBoundingClientRect(); window._seen.push([t, r.top + r.height / 2, r.height, document.documentElement.className]); if (window._seen) window._look = requestAnimationFrame(look); };
    window._look = requestAnimationFrame(look);
  });
  await touch("touchStart", at(80).slice(0, 1));
  await touch("touchStart", at(80));
  const ways = [];
  for (const [from, to] of [[80, 150], [150, 78]]) {
    await page.evaluate(() => { window._seen.length = 0; });
    for (let i = 1; i <= 40; i++) { await touch("touchMove", at(from + (to - from) * i / 40 + (i % 2 ? 1.5 : -1.5))); await page.waitForTimeout(12); }
    await page.waitForTimeout(250);
    ways.push(await page.evaluate(() => window._seen.slice()));
    assert.deepEqual(await page.$$eval(".near .name-text", (l) => l.filter((n) => n.textContent.length < 20 && (n.scrollWidth > n.clientWidth || n.clientHeight > 24)).map((n) => n.textContent)), [], "a short name stays whole");
    await shot(page, "fingers-" + to);
  }
  await touch("touchEnd", []);
  await page.waitForTimeout(300);
  await page.evaluate(() => cancelAnimationFrame(window._look));
  const told = ways.map((seen, up) => {
    let back = 0, turns = 0;
    for (let i = 1; i < seen.length; i++) { const d = (seen[i][2] - seen[i - 1][2]) * (up ? -1 : 1); if (d < -0.3) back++; if (/rows-two/.test(seen[i][3]) !== /rows-two/.test(seen[i - 1][3])) turns++; }
    const mid = seen.map((s) => s[1]);
    return { pictures: seen.length, back, turns, sway: +(Math.max(...mid) - Math.min(...mid)).toFixed(2), step: +Math.max(...seen.slice(1).map((s, i) => Math.abs(s[2] - seen[i][2]))).toFixed(2), high: seen[seen.length - 1][2].toFixed(1) };
  });
  console.log(told);
  for (const t of told) assert.ok(t.back <= 1 && t.turns === 1 && t.sway < 1.2 && t.pictures > 20, JSON.stringify(t));
  assert.equal(await page.evaluate(() => document.querySelectorAll(".near, .pinching").length + document.querySelectorAll('#entries [style*="--p-"], #entries .name-text[style*="width"]').length), 0, "nothing is left of it");
  await page.evaluate(() => scrollTo(0, 0));
}

async function facts(page) {
  await page.evaluate(() => Look.setPhoneRow(92, true));
  await until("the pictures", () => page.evaluate((n) => document.querySelectorAll("#entries .thumb.has-pic").length === n, FILMS.length), 30000);
  const of = (name) => row(page, name).evaluate((li) => ({
    left: (li.querySelector(".left") || {}).textContent, long: li.querySelector(".long").textContent, seen: !!li.querySelector(".long").offsetParent,
    done: li.querySelector(".done") ? getComputedStyle(li.querySelector(".done"), "::before").width : "", bar: li.querySelector(".wbar") ? li.querySelector(".wbar").offsetWidth : 0,
  }));
  const one = await of(FILMS[0]), two = await of(FILMS[1]), three = await of(LONG);
  assert.equal(one.left, "5 min left");
  assert.equal(one.long, "51:24");
  assert.ok(one.seen && parseFloat(one.done) > 90 && one.bar === 0, JSON.stringify(one));
  assert.equal(two.left, "✓ Watched");
  assert.equal(three.long, "", "not known, and not read for it");
  // Its overview knows how long it is.
  const info = await page.evaluate((n) => { const e = [...document.querySelectorAll("#entries .entry")].map((x) => x._entry).find((e) => e.name === n); return { vault: location.hash.match(/v=([^&]+)/)[1], path: e.path }; }, LONG);
  await post(page, "/api/overview", { ...info, make: true });
  await until("its length", async () => (await of(LONG)).long === "0:20", 30000);
  await apart(page, "with pictures");
  await shot(page, "facts");
  // Marking: the box and the dot do not lie over one another.
  await page.tap("#win-select .ghost");
  assert.equal(await row(page, "A folder").locator(".pick-box").evaluate((b) => { const r = b.getBoundingClientRect(); return document.elementFromPoint(r.x + 9, r.y + 9) === b; }), true, "a box takes its tap");
  const both = await row(page, LONG).evaluate((li) => [".pick-box", ".ov-dot"].map((s) => { const r = li.querySelector(s).getBoundingClientRect(); return [r.left, r.right]; }));
  assert.ok(both[0][1] <= both[1][0], "box and dot: " + both);
  await shot(page, "marking");
  await page.tap("#win-select .ghost");
}

const moving = (page) => page.evaluate(() => [...document.querySelectorAll(".name-run")].map((n) => new DOMMatrix(getComputedStyle(n.firstChild).transform)).map((m) => Math.round(Math.abs(m.e) + Math.abs(m.f))));
async function names(page) {
  const wake = () => page.evaluate(() => window.dispatchEvent(new Event("scroll")));
  for (const px of [50, 92]) {
    await page.evaluate((n) => Look.setPhoneRow(n, true), px);
    const before = await high(page), own = (await row(page, LONG).boundingBox()).height;
    await wake();
    await page.waitForTimeout(1200);
    assert.deepEqual(await moving(page), [], "nothing moves at once");
    await until("the long name moves", async () => { const m = await moving(page); return m.length === 1 && m[0] > 4; }, 5000);
    assert.equal(await high(page), before);
    assert.ok(Math.abs((await row(page, LONG).boundingBox()).height - own) < 1, "its row stays as it is");
    await shot(page, "name-" + px);
    await wake();
    assert.deepEqual(await moving(page), [], "scrolling stops it");
    assert.equal(await row(page, LONG).locator(".name-text").innerHTML(), LONG);
  }
  await page.evaluate(() => Look.change({ names: "still" }));
  await wake();
  await page.waitForTimeout(2600);
  assert.deepEqual(await moving(page), [], "switched off under Appearance");
  await page.evaluate(() => Look.change({ names: "" }));
  await until("on again", async () => (await moving(page)).length === 1, 5000);
  await wake();
}

// glide: how far a name is in every picture of the screen, for a while.
const glide = (page, where, ms) => page.evaluate(([where, ms]) => new Promise((ok) => {
  const out = [], from = performance.now();
  const look = (now) => {
    const n = document.querySelector(where + " .name-run > span");
    if (n) { const m = new DOMMatrix(getComputedStyle(n).transform); out.push([n.getAnimations()[0].currentTime, Math.abs(m.e) + Math.abs(m.f)]); }
    if (now - from < ms) requestAnimationFrame(look); else ok(out);
  };
  requestAnimationFrame(look);
}), [where, ms]);
// speedOf: px a second in the even part, and how far single pictures are off it.
function speedOf(seen) {
  const even = seen.filter(([t]) => t > 400 && t < 1900), a = even[0], b = even[even.length - 1];
  const v = (b[1] - a[1]) / (b[0] - a[0]);
  const off = Math.max(...even.map(([t, x]) => Math.abs(x - a[1] - v * (t - a[0]))));
  return { v: v * 1000, off };
}

// pace (0.73.1): the speed of long names, its example under Appearance, back
// to the beginning by itself, without a jump.
async function pace(page) {
  const wake = () => page.evaluate(() => window.dispatchEvent(new Event("scroll")));
  await page.evaluate(() => Look.setPhoneRow(50, true));
  const v = {};
  for (const n of [-10, 0, 10]) {
    await page.evaluate((x) => Look.change({ pace: x }), n);
    await wake();
    await page.waitForSelector(".entries .name-run", { timeout: 5000 });
    const s = speedOf(await glide(page, ".entries", 2000));
    v[n] = s.v;
    assert.ok(s.off < 0.5, "even, off by " + s.off + " px");
  }
  console.log("px a second:", v);
  assert.ok(Math.abs(v[0] - 38) < 2 && Math.abs(v[10] / v[0] - 3) < 0.2 && Math.abs(v[0] / v[-10] - 3) < 0.2, JSON.stringify(v));
  const all = await glide(page, ".entries", 9000);
  assert.ok(all[all.length - 1][1] < 20, "back at its beginning");
  assert.equal(await page.locator(".entries .name-run").count(), 0, "once, then it rests");

  await page.evaluate(() => { Look.change({ pace: 0 }); Look.open(); });
  for (const px of [50, 92]) {
    await page.evaluate((n) => Look.setPhoneRow(n, true), px);
    await page.evaluate(() => { UI.closeDialog(); Look.open(); });
    await page.waitForSelector(".name-demo .name-run", { timeout: 5000 });
    await page.locator(".name-demo").scrollIntoViewIfNeeded();
    await shot(page, "pace-" + px);
  }
  const box = page.locator('.dialog input[type="range"]').nth(1);
  const before = await page.evaluate(() => document.querySelector(".name-demo .name-run > span").getAnimations()[0].currentTime);
  await box.evaluate((e) => { e.value = "10"; e.dispatchEvent(new Event("input", { bubbles: true })); });
  await page.waitForTimeout(100);
  const now = await page.evaluate(() => { const a = document.querySelector(".name-demo .name-run > span").getAnimations()[0]; return [a.currentTime, a.playbackRate]; });
  assert.ok(now[0] >= before && Math.abs(now[1] - 3) < 0.01, "goes on from where it is: " + now);
  await box.evaluate((e) => e.dispatchEvent(new Event("change", { bubbles: true })));
  assert.ok(Math.abs(await page.evaluate(() => Look.pace()) - 3) < 0.01);
  await until("the example begins again", () => page.evaluate(() => { const e = document.querySelector(".name-demo .name-run > span"); return !!e && e.getAnimations()[0].playbackRate === 1; }), 20000);
  await page.evaluate(() => { UI.closeDialog(); Look.change({ pace: 0 }); });
}

// stroke (0.73.2): a finger sideways over a row moves its name, opens nothing
// and scrolls nothing; up and down it scrolls as ever. And "all the time".
async function stroke(page) {
  const cdp = await page.context().newCDPSession(page);
  const touch = (type, touchPoints) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints });
  const over = async (name, dx, dy) => {
    const b = await row(page, name).boundingBox(), x = dx < 0 ? 300 : 150, y = b.y + b.height / 2;
    await touch("touchStart", [{ x, y }]);
    for (let i = 1; i <= 10; i++) { await touch("touchMove", [{ x: x + dx * i / 10, y: y + dy * i / 10 }]); await page.waitForTimeout(16); }
    await page.waitForTimeout(120); // stands before it goes: no push
    await touch("touchEnd", []);
  };
  const shut = async () => assert.ok(await page.isHidden("#viewer"), "nothing is opened");
  await page.evaluate(() => { Look.change({ names: "still" }); scrollTo(0, 0); });
  for (const [px, far] of [[50, 70], [92, 12]]) { // one line, two lines
    await page.evaluate((n) => Look.setPhoneRow(n, true), px);
    const high0 = (await row(page, LONG).boundingBox()).height;
    await over(LONG, -90, 6);
    const one = (await moving(page))[0];
    assert.ok(one >= far, "along with the finger: " + one);
    assert.ok(Math.abs((await row(page, LONG).boundingBox()).height - high0) < 1);
    assert.equal(await page.evaluate(() => scrollY), 0);
    await shot(page, "stroke-" + px);
    await over(LONG, 40, 0);
    const two = (await moving(page))[0];
    assert.ok(two < one && two > 0, `and back: ${one}, ${two}`);
    await shut();
    await over(LONG, -250, 0);
    await over(LONG, -250, 0);
    await over(LONG, -250, 0);
    assert.ok(await page.evaluate(() => { const s = document.querySelector(".name-run > span").getBoundingClientRect(), n = document.querySelector(".name-run").getBoundingClientRect(); return Math.abs(s.right - n.right) < 2 || Math.abs(s.bottom - n.bottom) < 2; }), "the end of the name is there, and not more");
    await until("back by itself", async () => (await moving(page)).length === 0, 6000);
    assert.equal(await row(page, LONG).locator(".name-text").innerHTML(), LONG);
  }
  await over(FILMS[0], -90, 0);
  assert.deepEqual(await moving(page), [], "a name that is whole stays");
  await page.evaluate(() => scrollTo(0, 300));
  await over("Page 20", -5, -120);
  await until("up and down it scrolls", () => page.evaluate(() => scrollY > 340));
  await shut();
  await page.evaluate(() => { scrollTo(0, 0); Look.setPhoneRow(50, true); Look.change({ names: "loop", pace: 10 }); });
  await page.waitForSelector(".entries .name-run", { timeout: 5000 });
  // The way back is the way there, and it never ends.
  const loop = await page.evaluate(() => {
    const s = document.querySelector(".entries .name-run > span"), a = s.getAnimations()[0], t = a.effect.getTiming(), REST = 1400, go = t.duration / 2 - REST;
    const at = (ms) => { a.currentTime = ms; const m = new DOMMatrix(getComputedStyle(s).transform); return Math.abs(m.e) + Math.abs(m.f); };
    return { ends: t.iterations !== Infinity, there: [0.1, 0.5, 0.9].map((x) => at(go * x)), back: [0.1, 0.5, 0.9].map((x) => at(2 * go + REST - go * x)), again: at(t.duration + go * 0.5) };
  });
  assert.ok(!loop.ends && loop.there.every((x, i) => x > 3 && Math.abs(x - loop.back[i]) < 1) && Math.abs(loop.again - loop.there[1]) < 1, JSON.stringify(loop));
  await page.evaluate(() => Look.change({ names: "", pace: 0 }));
}

async function above(page) {
  await page.tap("#win-title");
  await page.waitForSelector("#above-menu", { state: "visible" });
  await page.waitForTimeout(250);
  await shot(page, "above");
  const list = await page.$$eval("#above-menu .menu-name", (x) => x.map((e) => e.textContent));
  const key = await page.locator("#above-menu button").first().boundingBox();
  assert.ok(key.height >= 44 && key.height < 60, "its keys: " + key.height);
  assert.deepEqual(list, ["Start page", "Films", "Videos", "Journeys"]);
  await page.touchscreen.tap(190, 20);
  await until("closed by a tap beside it", () => page.evaluate(() => !document.getElementById("above-menu")));
  await page.tap("#win-title");
  await page.locator("#above-menu button", { hasText: "Films" }).tap();
  await until("the top of the vault", async () => (await page.textContent("#win-name")) === "Films");
  await row(page, "Videos").tap();
  await until("down again", async () => (await page.textContent("#win-name")) === "Videos");
}

(async () => {
  fs.mkdirSync(path.join(root, "films", AT, "A folder"), { recursive: true });
  FILMS.forEach((f, i) => film(f, i * 80));
  for (let i = 10; i < 40; i++) fs.writeFileSync(path.join(root, "films", AT, "Page " + i + ".txt"), "text " + i);
  const exe = path.join(root, "cryptcentral");
  execFileSync("go", ["build", "-o", exe, "."], { cwd: repo, stdio: "inherit" });
  const data = path.join(root, "data");
  fs.mkdirSync(data);
  fs.writeFileSync(path.join(data, "CryptCentral.ini"), "port = 23479\n");
  const program = spawn(exe, ["-no-browser", "-no-tray"], { env: { ...process.env, CRYPTCENTRAL_HOME: data }, stdio: ["ignore", "pipe", "inherit"] });
  const browser = await chromium.launch();
  try {
    const url = await new Promise((ok, no) => {
      let out = "";
      program.stdout.on("data", (d) => { out += d; const m = out.match(/http:\S+\?t=\w+/); if (m) ok(m[0]); });
      program.on("exit", () => no(new Error("the program ended: " + out)));
    });
    const context = await browser.newContext({ viewport: { width: 393, height: 660 }, hasTouch: true, isMobile: true, deviceScaleFactor: pictures ? 2 : 1, locale: "en-US" });
    const page = await context.newPage();
    page.on("pageerror", (e) => { throw e; });
    await page.goto(url);
    await post(page, "/api/setup", { password: "only for this test" });
    const { vault } = await post(page, "/api/folders/add", { name: "Films", path: path.join(root, "films") });
    await post(page, "/api/ffmpeg/install", {});
    await post(page, "/api/position", { vault: vault.id, path: AT + "/" + FILMS[0], position: 2773, duration: 3084 });
    await post(page, "/api/position", { vault: vault.id, path: AT + "/" + FILMS[1], position: 2829, duration: 2830 });
    await page.goto(url.split("?")[0] + "#v=" + vault.id + "&p=" + encodeURIComponent(AT));
    await page.reload();
    await row(page, FILMS[1]).waitFor();
    for (const step of [sizes, calm, facts, names, pace, stroke]) { await step(page); console.log(step.name + ": ok"); }
    // The hits of a search have the same rows, with the folder under them.
    await page.fill("#search", "harbour");
    await until("the hit", () => page.evaluate(() => document.querySelectorAll("#entries .entry").length === 1));
    await apart(page, "a hit");
    await page.fill("#search", "");
    await row(page, FILMS[1]).waitFor();
    await above(page);
    console.log("above: ok");
  } finally {
    await browser.close();
    program.kill();
    await new Promise((ok) => setTimeout(ok, 500));
    fs.rmSync(root, { recursive: true, force: true });
  }
})().catch((e) => { console.error(e); process.exit(1); });
