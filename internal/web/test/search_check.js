// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The buttons of the search (search.js) without a page: what they say is part
// of the query, and a query kept earlier sets them again.
"use strict";

const fs = require("fs");
const path = require("path");
const assert = require("assert");

const src = fs.readFileSync(path.join(__dirname, "..", "assets", "search.js"), "utf8");
const Search = new Function("T", "UI", src + "\nreturn Search;")((s) => s, {});

const same = (q, want) => assert.deepStrictEqual(Search.split(q), Object.assign({ text: "", kind: "", size: "", date: "", overview: "" }, want), q);
same("", {});
same("breaking bad", { text: "breaking bad" });
same("breaking type:video bad date:week", { text: "breaking bad", kind: "type:video", date: "date:week" });
same("harbour overview:no", { text: "harbour", overview: "overview:no" });
same("overview:yes", { text: "overview:yes" });
same("size:>5gb", { size: "size:>5gb" });
same("type:video type:audio", { text: "type:audio", kind: "type:video" }); // the second one stays as typed
same('"Teil 2" size:3gb', { text: '"Teil 2" size:3gb' }); // no button says that
for (const q of ["film type:video size:1gb..5gb date:today", "type:empty", "film overview:no", "a|b -c"]) assert.strictEqual(Search.join(Search.split(q)), q);
console.log("search_check: ok");
