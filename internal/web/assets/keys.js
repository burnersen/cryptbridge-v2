// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// "Keyboard shortcuts" in the menu and on the key ? (0.67, the user's wish),
// for every account. A new key of the page gets its line here in the same
// work: the keys are handled in app.js (keys), browse.js (step), files.js
// (key, and the clipboard in clipboard.js), player.js, picture.js and cut.js.
"use strict";

const Keys = (() => {
  const { h, openDialog, closeDialog } = UI;

  // [keys, what they do, "change": only who may change files has it]. In the
  // keys " " stands between those pressed one or the other.
  const groups = () => [
    [T("In the lists"), [
      ["↑ ↓", T("one row up or down")],
      [T("Page↑ Page↓ Home End"), T("further at once, to the first or the last row")],
      ["Enter", T("open")],
      [T("Alt+↑ Backspace"), T("one folder up")],
      ["/", T("into the search field")],
      [T("Ctrl++ Ctrl+− Ctrl+0"), T("larger, smaller, as usual (also Ctrl with the mouse wheel)")],
      ["V", T("overview of the film under the mouse")],
      [T("Space"), T("mark the row or take the mark away"), "change"],
      [T("Shift+↑ Shift+↓"), T("mark several rows"), "change"],
      [T("Ctrl+A"), T("mark all"), "change"],
      ["Esc", T("take all marks away"), "change"],
    ]],
    [T("With files and folders"), [
      [T("Ctrl+C"), T("copy"), "change"],
      [T("Ctrl+X"), T("cut out"), "change"],
      [T("Ctrl+V"), T("paste into the open folder"), "change"],
      [T("Ctrl+M"), T("move to …"), "change"],
      ["F2", T("rename"), "change"],
      ["Tab F6", T("to the other of two windows")],
      [T("Del"), T("delete"), "change"],
    ]],
    [T("In the player"), [
      [T("Space K"), T("play and pause")],
      ["← →", T("10 seconds back or ahead")],
      [T("Shift+← Shift+→"), T("one minute back or ahead")],
      ["0 … 9", T("to the start, to 10 % … 90 % of the film")],
      ["↑ ↓", T("louder or quieter")],
      ["M", T("sound off and on")],
      ["F", T("full screen")],
      ["C", T("subtitles")],
      ["< >", T("slower or faster")],
      ["N P", T("next or previous file")],
      [T("Del"), T("delete (press twice)"), "change"],
      ["Esc", T("close")],
    ]],
    [T("With pictures"), [
      ["← →", T("previous or next picture")],
      ["+ − 0", T("larger, smaller, fit")],
      ["F", T("full screen")],
      ["S", T("slideshow")],
      [T("Space Esc"), T("close")],
    ]],
    [T("While cutting"), [
      ["I O", T("start or end of the part"), "change"],
      [", .", T("one picture back or ahead"), "change"],
      [T("Ctrl+← Ctrl+→"), T("one second back or ahead"), "change"],
    ]],
  ];

  function open() {
    const mine = groups().map(([title, list]) => [title, list.filter((k) => UI.mode.change || k[2] !== "change")]).filter(([, list]) => list.length);
    openDialog([h("h2", { text: T("Keyboard shortcuts") }),
      h("div", { class: "keys-groups" }, ...mine.map(([title, list]) => h("section", {}, h("h3", { text: title }),
        h("dl", {}, ...list.flatMap(([keys, text]) => [h("dt", {}, ...keys.split(" ").map((k) => (k === "…" ? h("span", { text: k }) : h("kbd", { text: k })))), h("dd", { text })]))))),
      h("p", { class: "hint", text: T("This list also opens with the key ?. Keys for files work on the marked rows, without a mark on the row under the mouse.") }),
      h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "primary", text: T("Close"), onclick: closeDialog }))]);
  }

  return { open };
})();
