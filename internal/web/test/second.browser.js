// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Drives the second step of the sign-in and the streaming passwords of the
// real program in a real browser (Chromium, through Playwright), as on a
// server: HTTPS in front (a small proxy here, Caddy there), the owner and an
// account from a phone and a computer, a video player over WebDAV.
//
//   node internal/web/test/second.browser.js [FOLDER FOR PICTURES]
"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const crypto = require("node:crypto");
const fs = require("node:fs");
const http = require("node:http");
const https = require("node:https");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const repo = path.join(__dirname, "..", "..", "..");
const root = fs.mkdtempSync(path.join(os.tmpdir(), "cc-second-"));
const pictures = process.argv[2] || "";
const MASTER = "only for this test", WORDS = "four short easy words";
const CRYPT = { filenameEncryption: "standard", directoryNameEncryption: true, filenameEncoding: "base32", suffix: ".bin" };
// All below 32768: from there on Linux gives ports to connections that go out.
const port = 20000 + (process.pid % 4000), far = port + 4000, tls = port + 8000;
const site = `https://localhost:${tls}/`;

// code is what the app on the phone shows for the key.
function code(key, ahead = 0) {
  const bits = [...key.replace(/\s/g, "")].map((c) => "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567".indexOf(c).toString(2).padStart(5, "0")).join("");
  const raw = Buffer.from(bits.match(/.{8}/g).map((b) => parseInt(b, 2)));
  const step = Buffer.alloc(8);
  step.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000) + ahead));
  const mac = crypto.createHmac("sha1", raw).update(step).digest();
  return String((mac.readUInt32BE(mac[19] & 15) & 0x7fffffff) % 1000000).padStart(6, "0");
}

// proxy is Caddy's part: HTTPS outside, http to the program.
function proxy() {
  execFileSync("openssl", ["req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1", "-nodes", "-days", "2", "-subj", "/CN=localhost",
    "-keyout", path.join(root, "key.pem"), "-out", path.join(root, "cert.pem")], { stdio: "ignore" });
  const server = https.createServer({ key: fs.readFileSync(path.join(root, "key.pem")), cert: fs.readFileSync(path.join(root, "cert.pem")) }, (req, res) => {
    const up = http.request({ host: "127.0.0.1", port: far, method: req.method, path: req.url,
      headers: { ...req.headers, "x-forwarded-proto": "https", "x-forwarded-for": "203.0.113.7" } }, (r) => { res.writeHead(r.statusCode, r.headers); r.pipe(res); });
    up.on("error", () => { res.writeHead(502); res.end(); });
    req.pipe(up);
  });
  return new Promise((ok) => server.listen(tls, "127.0.0.1", () => ok(server)));
}

const shot = async (page, name) => { if (pictures) await page.screenshot({ path: path.join(pictures, name + ".png") }); };
const fits = async (page, what) => {
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, what + ": wider than the screen");
  assert.deepEqual(await page.$$eval("#dialog button, #dialog input, #dialog p", (l) => l.filter((e) => { const b = e.getBoundingClientRect(), d = e.closest("#dialog").getBoundingClientRect(); return b.width && (b.left < d.left - 1 || b.right > d.right + 1); }).map((e) => e.textContent)), [], what + ": beside the dialog");
};
const dialog = (page, text) => page.waitForFunction((t) => { const h = document.querySelector("#overlay:not([hidden]) #dialog h2"); return h && h.textContent === t; }, text);
const submit = (page) => page.click("#dialog button[type=submit]");
const menu = async (page, id) => { await page.click("#menu-button"); await page.click(id); };

// setUp goes from the question for the password to the end; gives the key.
// own: first another text, then a picture of the QR code from the start.
async function setUp(page, words, name, own) {
  await dialog(page, "2FA einschalten");
  await fits(page, name);
  await page.fill("#dialog input[type=password]", words);
  await submit(page);
  const picture = async (what) => {
    await page.waitForSelector("#dialog .qr");
    assert.ok(await page.$eval("#dialog .qr", async (i) => { await i.decode(); return i.clientWidth; }) > 150, "the picture is there");
    assert.match(await page.getAttribute("#dialog a", "href"), /^otpauth:\/\/totp\//);
    await fits(page, name + what);
    await shot(page, name + what);
    return (await page.textContent("#dialog .copyrow .mono")).replace(/ /g, "");
  };
  let key = await picture("-qr"); // made by the program, at once
  if (own) {
    const made = key;
    const png = await page.locator("#dialog .qr").screenshot();
    const open = async () => { await page.getByRole("button", { name: "Eigenen QR-Code oder Text nehmen" }).click(); await dialog(page, "Eigener QR-Code oder Text"); };
    const refused = () => page.waitForSelector("#dialog .error-box:not([hidden])");
    await open();
    await page.fill("#dialog .mono", own);
    await fits(page, name + ", own");
    await shot(page, name + "-own");
    await page.fill("#dialog .mono", "123456");
    await submit(page);
    await refused();
    await page.setInputFiles("#dialog input[type=file]", { name: "empty.png", mimeType: "image/png", buffer: await page.locator("#dialog h2").screenshot() });
    await page.waitForFunction(() => /kein QR-Code/.test(document.querySelector("#dialog .error-box").textContent));
    await page.fill("#dialog .mono", own);
    await submit(page);
    await dialog(page, "2FA einschalten");
    key = await picture("-own-qr");
    assert.equal(key, own.replace(/ /g, "").toUpperCase());
    // Another one after all, then the first one again, from its picture.
    await page.getByRole("button", { name: "Doch einen neuen" }).click();
    await page.getByRole("button", { name: "Eigenen QR-Code oder Text nehmen" }).waitFor();
    assert.notEqual(await picture("-again"), key);
    await open();
    await page.setInputFiles("#dialog input[type=file]", { name: "code.png", mimeType: "image/png", buffer: png });
    await page.waitForSelector("#dialog .qr");
    assert.equal(key = await picture("-from-picture"), made, "the key of the picture");
  }
  await page.fill("#dialog input[inputmode=numeric]", "000000");
  await submit(page);
  await page.waitForSelector("#dialog .error-box:not([hidden])");
  await page.fill("#dialog input[inputmode=numeric]", code(key));
  await submit(page);
  await dialog(page, "Deine Ersatzcodes");
  const spare = (await page.textContent("#dialog .codes")).split("\n");
  assert.equal(spare.length, 8);
  await fits(page, name + ", spare codes");
  await shot(page, name + "-codes");
  await page.click("#dialog .primary");
  return { key, spare };
}

async function signIn(page, name, words) {
  await page.waitForSelector("#lock-view:not([hidden])");
  if (name) await page.fill("#lock-name", name);
  else if (await page.isVisible("#lock-name-field")) await page.click("#lock-owner");
  await page.fill("#lock-password", words);
  await page.click("#lock-submit");
}

const dav = (user, words, method = "PROPFIND") => new Promise((ok, no) => {
  const r = https.request({ host: "127.0.0.1", port: tls, path: "/dav/", method, rejectUnauthorized: false, headers: { Host: `localhost:${tls}`, Depth: "0", Authorization: "Basic " + Buffer.from(user + ":" + words).toString("base64") } },
    (res) => { res.resume(); ok(res.statusCode); });
  r.on("error", no);
  r.end();
});

// addPasskey sets one up in the dialog that is open, on a device Chromium
// plays (its answers are real ones); off makes the device refuse.
async function addPasskey(page, words, spare, name) {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  const { authenticatorId } = await cdp.send("WebAuthn.addVirtualAuthenticator", { options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true } });
  const verified = (isUserVerified) => cdp.send("WebAuthn.setUserVerified", { authenticatorId, isUserVerified });
  await page.getByRole("button", { name: "Passkey auf diesem Gerät einrichten" }).click();
  await dialog(page, "Passkey einrichten");
  await fits(page, name + ", new passkey");
  await shot(page, name + "-new");
  await page.fill("#dialog input[type=text]", "Mein Gerät");
  await page.fill("#dialog input[type=password]", words);
  await page.fill("#dialog input[inputmode=numeric]", "000000");
  await submit(page);
  await page.waitForSelector("#dialog .error-box:not([hidden])");
  await page.fill("#dialog input[inputmode=numeric]", spare);
  await submit(page);
  await page.getByRole("button", { name: "Weiter mit Face ID" }).waitFor();
  await fits(page, name + ", Face ID");
  await shot(page, name + "-face");
  await submit(page);
  await dialog(page, "Anmeldung und Sicherheit");
  assert.match(await page.textContent("#dialog .passkeys .list"), /Mein Gerät.*für localhost, noch nicht benutzt/);
  await page.locator("#dialog .passkeys").scrollIntoViewIfNeeded();
  await fits(page, name + ", the list");
  await shot(page, name + "-list");
  await page.keyboard.press("Escape");
  return { verified };
}

async function owner(browser) {
  const context = await browser.newContext({ viewport: { width: 1280, height: 860 }, locale: "de-DE", ignoreHTTPSErrors: true, deviceScaleFactor: pictures ? 2 : 1 });
  const page = await context.newPage();
  page.on("pageerror", (e) => { throw e; });
  await page.goto(site);
  await signIn(page, "", MASTER);
  await page.waitForSelector(".vault-card");
  // What strangers tried yesterday (run): said on the start page, gone once read.
  await page.waitForSelector("#tries:not([hidden]) .bad");
  assert.match(await page.textContent("#tries"), /Jemand hatte das richtige Passwort, aber nicht den Code\.Zuletzt am .*Es war das Masterpasswort\./);
  await shot(page, "tries");
  await page.setViewportSize({ width: 390, height: 780 });
  await fits(page, "the notice on a phone");
  await shot(page, "tries-phone");
  await page.setViewportSize({ width: 1280, height: 860 });
  await page.click("#tries .primary");
  await dialog(page, "Einstellungen");
  await page.keyboard.press("Escape");
  await page.click("#tries .ghost");
  await page.waitForSelector("#tries", { state: "hidden" });
  await menu(page, "#menu-second");
  await dialog(page, "Anmeldung und Sicherheit");
  await shot(page, "owner-off");
  await page.click("#dialog .primary");
  const { spare } = await setUp(page, MASTER, "owner");
  await dialog(page, "Anmeldung und Sicherheit");
  await page.waitForSelector("#dialog .ok-box");
  await shot(page, "owner-on");
  await page.keyboard.press("Escape");

  // Locked and in again: the code is asked for, once when remembered.
  await menu(page, "#menu-lock");
  await signIn(page, "", MASTER);
  await page.waitForSelector("#lock-code-field:not([hidden])");
  await page.waitForFunction(() => document.activeElement.id === "lock-code");
  await shot(page, "owner-code");
  await page.fill("#lock-code", "123");
  await page.click("#lock-submit");
  await page.waitForSelector("#lock-error:not([hidden])");
  await page.fill("#lock-code", spare[0]);
  await page.check("#lock-trust");
  await page.click("#lock-submit");
  await page.waitForSelector(".vault-card");
  await menu(page, "#menu-lock");
  await signIn(page, "", MASTER);
  await page.waitForSelector(".vault-card");

  // With a passkey: no name, no password, no code, and the owner comes in.
  await menu(page, "#menu-second");
  await addPasskey(page, MASTER, spare[1], "owner-passkey");
  await menu(page, "#menu-lock");
  await page.waitForSelector("#lock-passkey:not([hidden])");
  await shot(page, "owner-passkey-door");
  await page.click("#lock-passkey");
  await page.waitForSelector(".vault-card");
  assert.ok(await page.isVisible("#menu-button"));

  // An account must have one, and gets a password for its TV.
  await menu(page, "#menu-accounts");
  await page.click("#dialog .list .link");
  await dialog(page, "Anna");
  await page.locator("#dialog label.check", { hasText: "muss einen zweiten Schritt haben" }).locator("input").check();
  await page.waitForFunction(() => { const b = [...document.querySelectorAll("#dialog label.check")].find((l) => l.textContent.includes("muss einen")); return b && b.querySelector("input").checked && !b.querySelector("input").disabled; });
  await page.click("#dialog .players .row button");
  await dialog(page, "Neues Streaming-Passwort");
  await page.fill("#dialog input", "Apple TV");
  await page.selectOption("#dialog select", "30");
  await submit(page);
  await dialog(page, "Streaming-Passwort für Apple TV");
  const tv = await page.textContent("#dialog .player-password");
  assert.match(tv, /^[a-z]{4}(-[a-z]{4}){3}$/);
  await shot(page, "player-password");
  await page.click("#dialog .primary");
  await dialog(page, "Anna");
  assert.match(await page.textContent("#dialog .players .list"), /Apple TV.*Gültig bis/);
  await fits(page, "the account");
  await page.locator("#dialog .players").scrollIntoViewIfNeeded();
  await shot(page, "account");
  return { page, tv };
}

async function phone(browser) {
  const context = await browser.newContext({ viewport: { width: 390, height: 780 }, locale: "de-DE", hasTouch: true, isMobile: true, ignoreHTTPSErrors: true, deviceScaleFactor: pictures ? 2 : 1 });
  const page = await context.newPage();
  page.on("pageerror", (e) => { throw e; });
  await page.goto(site);
  // The duty: nothing else opens, leaving signs out.
  await signIn(page, "Anna", WORDS);
  await dialog(page, "2FA einschalten");
  await shot(page, "phone-must");
  await page.keyboard.press("Escape");
  await page.reload();
  await dialog(page, "2FA einschalten");
  assert.ok(await page.isHidden("#main-view"));
  await page.click("#dialog .dialog-buttons .ghost");
  await page.waitForFunction(() => document.querySelector("#overlay").hidden);
  await page.reload();
  await signIn(page, "Anna", WORDS);
  const { key, spare } = await setUp(page, WORDS, "phone", "mein eige nerx schl uess el22");
  await page.waitForSelector("#main-view:not([hidden])");
  await menu(page, "#menu-second");
  await dialog(page, "Anmeldung und Sicherheit");
  await fits(page, "phone");
  await shot(page, "phone-on");
  assert.equal(await page.getByRole("button", { name: "Ausschalten" }).count(), 0, "a duty cannot be switched off");
  await page.keyboard.press("Escape");
  await menu(page, "#menu-signout");
  await signIn(page, "Anna", WORDS);
  await page.waitForSelector("#lock-code-field:not([hidden])");
  await fits(page, "phone, code");
  await shot(page, "phone-code");
  await page.fill("#lock-code", code(key, 1));
  await page.click("#lock-submit");
  await page.waitForSelector("#main-view:not([hidden])");
  // New spare codes: the ones from before are worth nothing.
  await menu(page, "#menu-second");
  await page.getByRole("button", { name: "Neue Ersatzcodes" }).click();
  await dialog(page, "Neue Ersatzcodes");
  await page.fill("#dialog input[type=password]", WORDS);
  await page.fill("#dialog input.mono", spare[0]);
  await submit(page);
  await dialog(page, "Deine Ersatzcodes");
  const fresh = (await page.textContent("#dialog .codes")).split("\n");
  assert.ok(!fresh.includes(spare[1]));
  await page.click("#dialog .primary");
  await dialog(page, "Anmeldung und Sicherheit");

  // The passkey of an account; not with a face that does not fit, and not
  // any more once it is deleted.
  const { verified } = await addPasskey(page, WORDS, fresh[0], "phone-passkey");
  await menu(page, "#menu-signout");
  await page.waitForSelector("#lock-passkey:not([hidden])");
  await fits(page, "phone, door");
  await shot(page, "phone-passkey-door");
  await verified(false);
  await page.click("#lock-passkey");
  await page.waitForFunction(() => !document.querySelector("#lock-passkey").disabled);
  assert.ok(await page.isHidden("#main-view"), "in without a face");
  await verified(true);
  await page.click("#lock-passkey");
  await page.waitForSelector("#main-view:not([hidden])");
  await menu(page, "#menu-second");
  await dialog(page, "Anmeldung und Sicherheit");
  assert.match(await page.textContent("#dialog .passkeys .list"), /zuletzt benutzt/);
  await page.click("#dialog .passkeys .danger-text");
  await page.click("#dialog .danger-bg");
  await page.waitForFunction(() => document.querySelector("#dialog .passkeys") && !document.querySelector("#dialog .passkeys .list"));
  await page.keyboard.press("Escape");
  await menu(page, "#menu-signout");
  await page.waitForSelector("#lock-passkey:not([hidden])"); // the owner has one still
  await page.click("#lock-passkey");
  await page.waitForFunction(() => /kennt das Programm nicht/.test(document.querySelector("#lock-error").textContent));
  await context.close();
}

async function run() {
  const exe = path.join(root, "cc"), home = path.join(root, "home");
  execFileSync("go", ["build", "-o", exe, "."], { cwd: repo, stdio: "inherit" });
  fs.mkdirSync(home);
  fs.writeFileSync(path.join(home, "CryptCentral.ini"), `port = ${port}\nremoteAddress = 127.0.0.1:${far}\nremoteHosts = localhost\ntrustProxy = true\nownerFromOtherDevices = true\n`);
  // Strangers were at the door yesterday: many passwords, and one was right (tally.go).
  const tried = Math.floor(Date.now() / 1000) - 86400;
  fs.mkdirSync(path.join(home, "data"), { recursive: true });
  fs.writeFileSync(path.join(home, "data", "signin-tries.json"), JSON.stringify({ owner: { since: tried, last: tried + 600, tries: [
    { line: "198.51.100.4", wrong: 40 }, { line: "192.0.2.77", who: "owner", wrong: 3, coded: 3, first: tried, last: tried + 600 }] } }));
  const program = spawn(exe, ["-no-browser", "-no-tray"], { env: { ...process.env, CRYPTCENTRAL_HOME: home } });
  const caddy = await proxy();
  const browser = await chromium.launch();
  try {
    const url = await new Promise((resolve, reject) => {
      let out = "";
      program.stdout.on("data", (d) => { out += d; const m = out.match(/http:\S+\?t=\w+/); if (m) resolve(m[0]); });
      program.on("exit", () => reject(new Error("the program ended: " + out)));
    });
    const here = await (await browser.newContext({ locale: "de-DE" })).newPage();
    here.on("pageerror", (e) => { throw e; });
    await here.goto(url);
    await here.evaluate(async ([where, crypt, master, words]) => {
      const post = async (to, body) => {
        const r = await fetch(to, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
        if (!r.ok) throw new Error(to + " " + r.status + " " + await r.text());
      };
      await post("/api/setup", { password: master });
      await post("/api/vaults/create", { name: "Films", location: { path: where }, crypt, keys: { password: "vault password", salt: "vault salt" }, profile: "films" });
      await post("/api/accounts/add", { name: "Anna", password: words, admin: true });
    }, [path.join(root, "vault"), CRYPT, MASTER, WORDS]);

    assert.equal(await dav("Anna", WORDS), 207, "without a second step the password of the account is enough");
    const { page, tv } = await owner(browser);
    assert.equal(await dav("Anna", WORDS), 401);
    assert.equal(await dav("Anna", tv), 207);
    assert.equal(await dav("Anna", tv.toUpperCase().replaceAll("-", "")), 207);
    assert.equal(await dav("Anna", tv, "MKCOL"), 403);
    await phone(browser);

    // The owner takes the password of the TV back, and helps when the phone is gone.
    await page.keyboard.press("Escape");
    await menu(page, "#menu-accounts");
    await page.click("#dialog .list .link");
    await dialog(page, "Anna");
    await page.click("#dialog .players .danger-text");
    await page.click("#dialog .danger-bg");
    await page.waitForFunction(() => document.querySelector("#dialog .players") && !document.querySelector("#dialog .players .list"));
    assert.equal(await dav("Anna", tv), 401);
    await page.getByRole("button", { name: "Zweiten Schritt des Kontos ausschalten" }).click();
    await page.click("#dialog .danger-bg");
    await page.waitForFunction(() => document.querySelector("#dialog .players") && !document.body.textContent.includes("Zweiten Schritt des Kontos ausschalten"));

    // At the computer itself: the master password alone, also to switch it off.
    await here.reload();
    await here.click("#lock-forgot"); // a dialog over the lock screen can be reached
    await here.click("#dialog .ghost");
    await here.fill("#lock-password", MASTER);
    await here.click("#lock-submit");
    await here.waitForSelector(".vault-card");
    await menu(here, "#menu-second");
    await here.getByRole("button", { name: "Ausschalten" }).click();
    await dialog(here, "Zweiten Schritt ausschalten");
    assert.equal(await here.locator("#dialog input").count(), 1, "no code here");
    await here.fill("#dialog input", MASTER);
    await submit(here);
    await here.waitForSelector("#dialog .primary:has-text('Einschalten')");

    // Wrong again and again on a new device: the page counts down, and the
    // right password goes in by itself once the wait is over (tries.go).
    const late = await (await browser.newContext({ viewport: { width: 390, height: 844 }, locale: "de-DE", ignoreHTTPSErrors: true })).newPage();
    late.setDefaultTimeout(40000);
    await late.goto(site);
    const counts = () => /In \d+ Sekunden geht es von selbst weiter/.test(document.getElementById("lock-error").textContent);
    const settled = () => !document.getElementById("lock-submit").disabled && !document.getElementById("lock-error").hidden;
    await late.click("#lock-owner");
    for (let i = 0; !(await late.evaluate(counts)); i++) {
      assert.ok(i < 9, "nothing slows wrong passwords down");
      await late.fill("#lock-password", "wrong wrong " + i);
      await late.click("#lock-submit");
      await late.waitForFunction(settled);
    }
    await fits(late, "the countdown");
    await shot(late, "countdown");
    await late.fill("#lock-password", MASTER);
    assert.equal(await late.isVisible("#lock-error"), false, "goes on counting for the password of before");
    await late.click("#lock-submit");
    await late.waitForFunction(counts);
    await late.waitForSelector(".vault-card"); // nobody pressed anything
    console.log("second.browser: ok");
  } finally {
    await browser.close();
    caddy.close();
    caddy.closeAllConnections();
    program.kill();
    await new Promise((r) => { program.exitCode === null ? program.on("exit", r) : r(); });
    fs.rmSync(root, { recursive: true, force: true });
  }
}
run().catch((e) => { console.error(e); process.exitCode = 1; });
