// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Tests the rules of the marks of the cut (Marks in assets/cut.js) without
// a browser: node internal/web/test/cut_check.js. The panel itself is tested
// by cut.browser.js beside it.
"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "..", "assets", "cut.js"), "utf8");
const { Marks, stamp, parse } = vm.runInNewContext(source + "\nCut;", { UI: {}, document: { addEventListener() {} } });
const same = (got, want, why) => assert.deepEqual(JSON.parse(JSON.stringify(got)), want, why);

const part = [[100, 200]];
same(Marks.end([], 100, 200), part, "start and end");
same(Marks.end(part, null, 210), [[100, 210]], "a second end corrects the end, the start stays (the user's bug of 26.12.2026)");
same(Marks.end(part, null, 150), [[100, 150]], "also to an earlier one");
same(Marks.end(part, null, 200), part, "a double click changes nothing");
same(Marks.end([[10, 20], [30, 40]], null, 25), [[10, 25], [30, 40]], "the part before is the one corrected");
same(Marks.end([[10, 20], [30, 40]], null, 50), [[10, 20], [30, 50]]);
same(Marks.end([], null, 50), [[0, 50]], "without any start: from the beginning of the film");
same(Marks.end(part, null, 50), [[0, 50], [100, 200]], "also before the first part");
same(Marks.end(part, null, 100.2), null, "too short");
same(Marks.end(part, 200, 150), null, "the end before the start");
same(Marks.end([[0, 60]], 30, 50), [[30, 50]], "the newest marks count as they were set, not the old start");
same(Marks.end([[0, 60], [70, 80]], 30, 75), [[30, 75]], "all it overlaps go");
same(Marks.end([[10, 20], [30, 40]], 20, 30), [[10, 20], [20, 30], [30, 40]], "touching is not overlapping");
same(Marks.end([[50, 60]], 10, 20), [[10, 20], [50, 60]], "in order");
same(part, [[100, 200]], "the parts given are not changed");

const two = [[10, 20], [30.04, 40]];
same(Marks.room(two, 0, 0, 100), [0, 19.5]);
same(Marks.room(two, 0, 1, 100), [10.5, 30.04]);
same(Marks.room(two, 1, 0, 100), [20, 39.5]);
same(Marks.room(two, 1, 1, 99.96), [30.54, 99.96]);
assert.equal(Marks.fit(30.06, [10.5, 30.04]), 30.04, "rounding never makes parts overlap");
assert.equal(Marks.fit(99.98, [30.54, 99.96]), 99.96, "nor longer than the film");
assert.equal(Marks.fit(12.34, [10.5, 30]), 12.3);

same(Marks.view(1000, 4, 500, 0.5), { from: 375, span: 250 }, "a longer bar: the time stays at its place");
same(Marks.view(1000, 4, 10, 0.5), { from: 0, span: 250 }, "not before the beginning");
same(Marks.view(1000, 4, 990, 0.5), { from: 750, span: 250 }, "nor beyond the end");
assert.equal(Marks.most(15), 1, "a short film needs none");
assert.equal(Marks.most(600), 32);
assert.equal(Marks.most(36000), 256);

same(Marks.kept(two, "keep", 100), two);
same(Marks.kept([[4.1, 4.6]], "keep", 100), [[4.1, 4.6]], "the shortest part, whatever the computer makes of tenths");
same(Marks.kept(two, "drop", 100), [[0, 10], [20, 30.04], [40, 100]]);
same(Marks.kept([[0, 10], [10, 20]], "drop", 20), []);

assert.equal(stamp(3723.44), "1:02:03.4");
assert.equal(stamp(59.96), "1:00.0");
assert.equal(parse("1:02:03,4"), 3723.4);
assert.equal(parse("75.5"), 75.5);
assert.ok(Number.isNaN(parse("abc")));
console.log("cut_check: ok");
