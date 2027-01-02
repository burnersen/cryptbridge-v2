// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Copy, cut and paste (0.62, the user's wish: Ctrl+C, Ctrl+X and Ctrl+V as
// in every file manager; the row menu does the same on a phone). What was
// taken waits here until it is pasted into a folder of any vault or drive,
// also in another tab. Only in memory: names of an encrypted vault do not
// belong on the disk of this device. Files copied in the file manager of
// the computer are uploaded on Ctrl+V.
"use strict";

const Clip = (() => {
  const { h, el, toast } = UI;
  let app = null;    // { targets, inVault, folder, vaultName, transfer, upload }
  let held = null;   // { vault, paths, names, moving }
  let ours = false;  // the clipboard of the computer has the names of held
  let tabs = null;   // the other tabs of this browser

  const count = (c) => (c.names.length === 1 ? c.names[0] : T("{n} items", { n: c.names.length }));
  const isCut = (vault, path) => !!held && held.moving && held.vault === vault && held.paths.includes(path);

  function set(clip, quiet) {
    held = clip;
    ours = false;
    if (!quiet && tabs) tabs.postMessage({ held });
    show();
  }

  // show marks the rows that were cut and draws the bar of the open folder.
  function show() {
    app.markCut();
    const bar = el("clip-bar");
    bar.hidden = !held;
    if (!held) return;
    const there = app.vaultName(held.vault);
    bar.replaceChildren(
      h("span", { class: "clip-what" }, h("strong", { text: held.moving ? T("To be moved") : T("Copied") }), " ", h("span", { title: held.names.slice(0, 20).join("\n"), text: count(held) }),
        there ? h("span", { class: "muted", text: " · " + there }) : null),
      h("button", { type: "button", class: "primary", id: "clip-paste", text: T("Paste here"), onclick: paste }),
      h("button", { type: "button", class: "ghost icon-only", id: "clip-drop", "aria-label": T("Cancel"), title: T("Cancel"), text: "×", onclick: () => set(null) }));
  }

  // take keeps the marked entries, or the one of the row menu.
  function take(moving, list) {
    if (!list.length) return false;
    set({ vault: app.inVault(list[0]), paths: list.map((e) => e.path), names: list.map((e) => e.name), moving });
    app.done();
    const keys = matchMedia("(hover: hover) and (pointer: fine)").matches; // a phone has none
    toast((moving ? T("{name} cut.", { name: count(held) }) : T("{name} copied.", { name: count(held) })) + " " +
      (keys ? T("Open the target folder and press Ctrl+V.") : T("Open the target folder and tap \"Paste here\".")));
    return true;
  }

  function paste() {
    const to = app.folder();
    if (!to) { toast(T("Open the folder it should go to first.")); return; }
    if (!held) return;
    const c = held;
    const paths = c.moving && c.vault === to.vault ? c.paths.filter((p) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "") !== to.path) : c.paths;
    if (!paths.length) { toast(T("It is in this folder already.")); set(null); return; }
    app.transfer(c.vault, paths, to.vault, to.path, c.moving).then((ok) => { if (ok && c.moving && held === c) set(null); });
  }

  // typing: the keys belong to a field, a dialog or text marked with the mouse.
  function typing(ev) {
    const t = ev.target;
    return !UI.mode.change || !app.active() || (t && t.closest && t.closest("input:not(.pick-box), textarea, select")) || (ev.type !== "paste" && String(window.getSelection()) !== "");
  }

  function init(hooks) {
    app = hooks;
    // The browser says copy, cut and paste itself: Ctrl+C, Cmd+C and its menu.
    for (const type of ["copy", "cut"]) {
      document.addEventListener(type, (ev) => {
        if (typing(ev) || !take(type === "cut", app.targets())) return;
        ev.preventDefault();
        // Otherwise files copied elsewhere before would be pasted next time.
        ev.clipboardData.setData("text/plain", held.names.join("\n"));
        ours = true;
      });
    }
    document.addEventListener("paste", (ev) => {
      if (typing(ev)) return;
      const types = [...ev.clipboardData.types];
      // Text from a word processor carries a picture of itself: no file.
      const files = types.includes("Files") && !types.includes("text/html") && !types.includes("text/plain");
      if (files && (!held || ours)) {
        ev.preventDefault();
        if (app.folder()) app.upload(ev.clipboardData); else toast(T("Open the folder it should go to first."));
      } else if (held) { ev.preventDefault(); paste(); }
    });
    if (typeof BroadcastChannel === "undefined") return;
    tabs = new BroadcastChannel("cc-clipboard");
    tabs.onmessage = (ev) => {
      if (ev.data.ask) { if (held) tabs.postMessage({ held }); } else set(ev.data.held, true);
    };
    tabs.postMessage({ ask: true });
  }

  // locked: whoever unlocks next need not see what was taken.
  return { init, held: () => !!held, take, paste, isCut, show, locked: () => { if (held) set(null); } };
})();
