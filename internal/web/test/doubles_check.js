// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Tests the rules of the window "Find duplicates" (assets/doubles.js) without
// a browser: node internal/web/test/doubles_check.js. Which names are the
// same is decided in Go (internal/cleanname/alike_test.go).
"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "..", "assets", "doubles.js"), "utf8");
const { sameLength, best } = vm.runInNewContext(source + "\nDoubles;", { UI: {}, document: { addEventListener() {} } });
const film = (size, seconds, lines) => ({ size, look: { known: seconds > 0, seconds, lines } });

assert.equal(sameLength([film(1, 6000), film(2, 6001.5)]), "yes", "a converted film may be a moment longer");
assert.equal(sameLength([film(1, 6000), film(2, 6029)]), "yes", "half a percent of a long one");
assert.equal(sameLength([film(1, 6000), film(2, 6040)]), "no");
assert.equal(sameLength([film(1, 20), film(2, 23)]), "no", "short ones have to be closer");
assert.equal(sameLength([film(1, 6000), film(2, 0)]), "", "one could not be read");
assert.equal(sameLength([film(1, 6000), film(2, 0), film(3, 3000)]), "no", "two that differ are enough");
assert.equal(sameLength([{ size: 1 }, { size: 2 }]), "", "not looked at yet");

const small = film(700, 60, 1080), large = film(2000, 60, 1080), tiny = film(300, 60, 720);
assert.equal(best([large, small, tiny]), small, "the best picture, of those the smallest file");
assert.equal(best([tiny, large]), large, "never the smaller picture for the space");
const a = { size: 5 }, b = { size: 5 };
assert.equal(best([a, b]), a, "equal files: the first stays");

console.log("doubles_check: ok");
