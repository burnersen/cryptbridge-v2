// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Service worker: makes the page installable as an app, and says what to do
// when the program is not running. It caches nothing of the vaults and
// never answers /api/ or /stream/ itself.
"use strict";

const OFFLINE = `<!DOCTYPE html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>CryptCentral</title></head><body>
<h1>CryptCentral</h1>
<p>The program is not running. Start CryptCentral: it opens this page again.</p>
<p>Das Programm läuft nicht. Starte CryptCentral: Es öffnet diese Seite wieder.</p>
</body></html>`;

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (e) => e.waitUntil(self.clients.claim()));

self.addEventListener("fetch", (e) => {
  if (e.request.mode !== "navigate") return; // everything else goes straight to the program
  e.respondWith(fetch(e.request).catch(() => new Response(OFFLINE, { headers: { "Content-Type": "text/html; charset=utf-8" } })));
});
