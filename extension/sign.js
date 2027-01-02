// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Has Mozilla sign the Firefox form of the extension (after build.js):
//
//   node extension/sign.js cryptcentral-cookies-firefox.xpi
//
// web-ext does it, but gives up at the first answer that fails while it
// waits for the signature (0.47.0: "Bad Gateway" after six minutes, and the
// release was gone). Mozilla has the version by then and takes it only once,
// so another "sign" fails too. So: ask Mozilla for the signed file of this
// version, patiently, and send it again only when Mozilla does not know it.
//
// The keys come from AMO_JWT_ISSUER and AMO_JWT_SECRET.
"use strict";
const crypto = require("crypto");
const fs = require("fs");
const path = require("path");
const { spawnSync } = require("child_process");

const WEB_EXT = "web-ext@10.8.0";
const wait = (ms) => new Promise((r) => setTimeout(r, ms));

// token is a key for one request, valid for a minute.
function token(issuer, secret) {
  const part = (o) => Buffer.from(JSON.stringify(o)).toString("base64url");
  const now = Math.floor(Date.now() / 1000);
  const body = part({ alg: "HS256", typ: "JWT" }) + "." + part({ iss: issuer, jti: crypto.randomUUID(), iat: now, exp: now + 60 });
  return body + "." + crypto.createHmac("sha256", secret).update(body).digest("base64url");
}

// signedFile waits for the signed file of a version Mozilla has already and
// gives its bytes, or null when Mozilla does not know the version. A failed
// answer is asked again until the time is over.
async function signedFile({ api, id, version, issuer, secret, every = 10000, atMost = 20 * 60000 }) {
  const get = (url) => fetch(url, { headers: { Authorization: "JWT " + token(issuer, secret) }, signal: AbortSignal.timeout(60000) });
  const end = Date.now() + atMost;
  for (let last = "no answer"; ; await wait(every)) {
    if (Date.now() > end) throw new Error(`Mozilla did not hand out the signed ${version} in time: ${last}`);
    try {
      const res = await get(`${api}addons/addon/${encodeURIComponent(id)}/versions/v${version}/`);
      if (res.status === 404) return null;
      last = `status ${res.status}`;
      if (!res.ok) continue;
      const { file } = await res.json();
      last = `the file is ${file && file.status}`;
      if (!file || file.status !== "public") continue;
      const body = await get(file.url);
      last = `the download gave ${body.status}`;
      if (!body.ok) continue;
      const bytes = Buffer.from(await body.arrayBuffer());
      const sum = "sha256:" + crypto.createHash("sha256").update(bytes).digest("hex");
      if (file.hash && file.hash !== sum) { last = "the download is damaged"; continue; }
      return bytes;
    } catch (err) {
      last = err.message;
    }
  }
}

async function main(out) {
  const issuer = process.env.AMO_JWT_ISSUER, secret = process.env.AMO_JWT_SECRET;
  if (!out || !issuer || !secret) throw new Error("usage: AMO_JWT_ISSUER=... AMO_JWT_SECRET=... node extension/sign.js FILE.xpi");
  const src = path.join(__dirname, "dist", "firefox");
  const manifest = JSON.parse(fs.readFileSync(path.join(src, "manifest.json"), "utf8"));
  const ask = { api: "https://addons.mozilla.org/api/v5/", id: manifest.browser_specific_settings.gecko.id, version: manifest.version, issuer, secret };
  for (let go = 1; go <= 3; go++) {
    // Sent by an earlier try of this release: only fetched.
    let bytes = await signedFile(ask);
    if (!bytes) {
      const dir = fs.mkdtempSync(path.join(process.env.RUNNER_TEMP || require("os").tmpdir(), "xpi-"));
      spawnSync("npx", ["--yes", WEB_EXT, "sign", "--source-dir", src, "--channel", "unlisted", "--artifacts-dir", dir],
        { stdio: "inherit", env: { ...process.env, WEB_EXT_API_KEY: issuer, WEB_EXT_API_SECRET: secret } });
      const xpi = fs.readdirSync(dir).find((f) => f.endsWith(".xpi"));
      bytes = xpi ? fs.readFileSync(path.join(dir, xpi)) : await signedFile(ask);
    }
    if (bytes) {
      fs.writeFileSync(out, bytes);
      console.log(`${out}: ${bytes.length} bytes, signed by Mozilla`);
      return;
    }
    console.log(`Mozilla does not have ${manifest.version} yet (try ${go}).`);
    await wait(30000);
  }
  throw new Error("Mozilla did not take the extension.");
}

module.exports = { signedFile, token };
if (require.main === module) main(process.argv[2]).catch((err) => { console.error(err.message); process.exit(1); });
