// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The right button of the mouse where there is no row (0.71, the user's
// wish): on a vault or a drive (in the bar of the open folder and on the
// start page), on a part of the path, on a favorite, on a film one has begun, on the free place under
// the list. Each menu holds what makes sense right there. A row has its own
// menu (files.js), the head of the list that of the columns (browse.js);
// everywhere else the browser shows its own.
"use strict";

const Context = (() => {
  const { h, el, post, toast } = UI;
  let app = null; // { go, openAt, route, vaults, fresh, render, refresh }

  const say = (err) => toast([err.msg || "Something went wrong.", err.hint].filter(Boolean).map((x) => T(x, err.args)).join(" "), true);
  const mine = () => !UI.mode.remote; // at the computer itself
  const hashOf = (vault, path) => "#" + new URLSearchParams(path ? { v: vault, p: path } : { v: vault });

  // show draws the menu. entries: [text, symbol, what it does, class], null
  // where a line goes; what does not fit here is false and left out.
  function show(title, entries, at) {
    Menus.shut();
    const list = entries.filter((e) => e !== false).filter((e, i, all) => e || (i > 0 && i < all.length - 1 && all[i - 1]));
    if (!list.length) return;
    const menu = h("div", { id: "ctx-menu", class: "menu", role: "menu" },
      h("div", { class: "sheet-head" }, h("span", { class: "sheet-grip", "aria-hidden": "true" }), h("strong", { text: title })),
      list.map((e) => (e ? h("button", { type: "button", role: "menuitem", class: e[3] || "", onclick: () => { menu.remove(); e[2](); } }, Files.actIcon(e[1]), e[0]) : h("hr"))));
    document.body.insertBefore(menu, el("sheet-back"));
    Menus.place(menu, at);
    menu.querySelector("button").focus({ preventScroll: true });
  }

  // The entries every folder has, the top of a vault or a drive as well.
  function ways(vault, path) {
    const v = app.vaults().find((x) => x.id === vault), r = app.route(), here = r.vault === vault && r.path === path;
    const local = mine() && Places.desktop() && (Computer.is(vault) || (v && (v.plain || v.drive)));
    return [
      !here && [T("Open"), "open", () => app.go(vault, path)],
      Panes.beside() && [Panes.inside ? T("Open in the other window") : T("Open beside it, in a second window"), "beside", () => Panes.beside(hashOf(vault, path))],
      [T("Open in a new tab"), "tab", () => window.open("/" + hashOf(vault, path), "_blank", "noopener")],
      local && [Places.showText(), "away", () => Places.local("show", vault, path)],
      null,
      [Places.starred(vault, path) ? T("Remove from the favorites") : T("Add to the favorites"), "star", async () => {
        await Places.toggle(vault, path);
        const star = document.querySelector("#folder-top .star"), now = app.route();
        if (star && now.vault) star.replaceWith(Places.star(now.vault, now.path));
      }],
      Computer.is(vault) && [T("Copy the path"), "copy", () => UI.copyText(Computer.where(vault, path))],
    ];
  }

  // place: a vault, a folder without encryption or a drive.
  function place(vault, at) {
    const v = app.vaults().find((x) => x.id === vault), disk = Computer.is(vault), r = app.route();
    const drive = v && !v.plain && mine() && (v.drive
      ? [T("Disconnect the drive {point}", { point: v.drive }), "eject", async () => {
        try { await post("/api/drives/disconnect", { id: vault }); } catch (err) { say(err); return; }
        toast(T("Drive disconnected."));
        app.render();
      }]
      : [T("Connect as drive") + " …", "disk", () => Drives.dialog(v, app.render)]);
    show(v ? v.name : Computer.diskName(vault), [
      ...ways(vault, ""),
      null,
      drive || false,
      UI.mode.change && !disk && [T("Find duplicates"), "overview", () => Doubles.start(vault, "")],
      r.vault === vault && [T("Read afresh"), "fresh", app.refresh],
      null,
      v && mine() ? [T("Settings of the vault"), "gear", () => Dialogs.vaultSettings(v, app.render)] : false,
    ], at);
  }

  // folder: a part of the path.
  function folder(vault, path, at) { show(path.split("/").pop(), ways(vault, path), at); }

  // free: under the rows, in the open folder.
  function free(at) {
    const { vault, path } = app.route(), change = UI.mode.change, press = (id) => () => el(id).click();
    show(el("win-name").textContent, [
      change && Clip.held() && [T("Paste here"), "paste", Clip.paste],
      change && !!Clip.held() && null,
      change && [T("New folder"), "open", press("new-folder-button")],
      change && [T("Upload files"), "up", press("upload-button")],
      change && [T("Upload a folder"), "up", press("upload-folder-button")],
      change && [T("Load from the internet"), "download", press("fetch-button")],
      null,
      change && el("entries").children.length > 0 && [T("Mark all"), "all", () => Files.selectAll(true)],
      [T("Read afresh"), "fresh", app.refresh],
      null,
      ...ways(vault, path).filter((e, i) => i !== 0),
      change && [T("Find duplicates"), "overview", () => Doubles.start(vault, path)],
    ], at);
  }

  // favorite: one of the favorites or of the folders used last.
  function favorite(vault, path, at) {
    show(path ? path.split("/").pop() : "", [...ways(vault, path), null,
      Places.starred(vault, path) && [T("Arrange the favorites"), "rename", Places.arrange]], at);
  }

  // film: one that was begun, on the start page.
  function film(card, vault, path, at) {
    const up = path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : "";
    show(path.split("/").pop(), [
      [T("Go on watching"), "slides", () => card.click()],
      [T("Open the folder"), "open", () => app.openAt(vault, up, path)],
      null,
      [T("Remove from the list"), "close", () => card.querySelector(".drop").click()],
    ], at);
  }

  function init(hooks) {
    app = hooks;
    document.addEventListener("contextmenu", async (ev) => {
      const t = ev.target;
      if (ev.defaultPrevented || ev.shiftKey || !t.closest || !el("lock-view").hidden || UI.dialogOpen() || Player.isOpen()) return;
      if (t.closest("input, textarea, select, .entry, .win-foot, .select-bar, .transfers")) return;
      const at = { x: ev.clientX, y: ev.clientY }, on = t.closest("[data-place]");
      if (t.closest(".menu") && !on) { ev.preventDefault(); return; } // nothing of the browser over a menu
      const head = t.closest(".entry-head"), list = !el("folder-view").hidden && t.closest("#folder-view, .content");
      if (!on && !head && !list) return;
      ev.preventDefault();
      if (!on && head) { Browse.colMenu(at); return; }
      // Whether a vault is a drive now can have changed anywhere: here, in the
      // other window, in the tray. So it is asked for, not remembered.
      const id = on ? on.dataset.place : app.route().vault;
      if (mine() && !Computer.is(id)) await app.fresh();
      if (on) {
        const [vault, path, what] = [on.dataset.place, on.dataset.at || "", on.dataset.what];
        if (what === "fav") favorite(vault, path, at); else if (what === "film") film(on, vault, path, at); else if (path) folder(vault, path, at); else place(vault, at);
      } else free(at);
    });
  }

  return { init };
})();
