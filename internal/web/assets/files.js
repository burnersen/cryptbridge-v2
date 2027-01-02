// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The file manager of a folder: select (click, Ctrl, Shift, the Select
// button), new folder, rename, move and copy (also into another vault,
// also by dragging onto a folder or the path), delete for good (the same on
// every cloud, no trash), upload (files and folders, also by dropping
// them from the computer) and download (folders and several files as ZIP).
// Long changes run as jobs in the program; the panel "Transfers" shows
// them and the uploads with their progress.
"use strict";

const Files = (() => {
  const { el, h, get, post, call, showError, toast, openDialog, closeDialog, confirmDialog, busy, size, date } = UI;
  const JOBS_EVERY = 800;   // ms between looks at running jobs
  const DRAG_TYPE = "application/x-cryptcentral";
  const JOBS_WAIT = 15000;  // ms a look may take
  const PANEL_STAYS = 6000; // ms the panel stays after everything went well
  const PART = 16 * 1000 * 1000; // bytes of one piece; bigger files go in pieces (parts.go)
  const PART_TRIES = 8;          // tries of one piece before the upload pauses

  let app = null;           // { route, reload, vaults, vaultName, open }
  let shown = [];           // entries on the screen, in their order
  let selected = new Set(); // paths
  let anchor = -1;          // index for Shift+click
  let selecting = false;    // the Select button is on
  let menuEntry = null;     // entry of the open row menu
  let jobsTimer = 0;
  let knownJobs = new Map(); // id -> state, to see a job end
  let uploads = [];         // upload batches, shown in the panel
  let uploadRunning = false;
  let uploadCount = 0;

  const route = () => app.route();
  // The hits of a search through all vaults (0.54) carry their vault; they
  // are the list of the start page, and work as those of a folder.
  const inVault = (e) => (e && e.vault) || route().vault;
  const keyOf = (e) => (e.vault ? e.vault + "/" : "") + e.path;
  const listEl = () => el(route().vault ? "entries" : "home-hits");
  const base = (p) => p.slice(p.lastIndexOf("/") + 1);
  const parent = (p) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");
  const join = (dir, name) => (dir ? dir + "/" + name : name);
  const err2text = (err) => T(err.msg || "Something went wrong.", err.args);

  // ---------- selection ----------

  // setShown: list is what the page shows now; more: it is the same with
  // further entries behind (the rest of a search). Where all were selected,
  // all still are.
  function setShown(list, more) {
    const lead = more && selected.size ? picked()[0] : null;
    if (lead && selected.size === sameVault(lead).length) for (const e of list) if (inVault(e) === inVault(lead)) selected.add(keyOf(e));
    shown = list;
    const still = new Set(list.map(keyOf));
    selected = new Set([...selected].filter((p) => still.has(p)));
    anchor = -1;
    showSelection();
  }

  function clear() {
    selected.clear();
    selecting = false;
    anchor = -1;
    showSelection();
  }

  function toggle(e, on) {
    if (on === undefined) on = !selected.has(keyOf(e));
    if (on) add([e], e); else selected.delete(keyOf(e));
  }

  // add selects the entries of list. What is done with a selection is done
  // in one vault: that of lead; what is selected in another one is left out.
  function add(list, lead) {
    const vault = inVault(lead);
    const other = (e) => inVault(e) !== vault;
    const left = list.some(other) || picked().some(other);
    if (picked().some(other)) selected.clear();
    for (const e of list) if (!other(e)) selected.add(keyOf(e));
    if (left) toast(T("Only entries of one vault can be selected at a time: {name}.", { name: app.vaultName(vault) }));
  }

  function showSelection() {
    const n = selected.size;
    const active = selecting || n > 0;
    listEl().classList.toggle("selecting", active);
    el("select-button").classList.toggle("active", active);
    el("home-select").classList.toggle("active", active);
    mark(listEl().querySelectorAll(".entry"));
    el("select-bar").hidden = !active;
    const headBox = document.querySelector(route().vault ? "#entries-head .head-box" : "#home-hits-head .head-box");
    const most = n ? sameVault(picked()[0]).length : shown.length;
    if (headBox) { headBox.checked = n > 0 && n === most; headBox.indeterminate = n > 0 && n < most; }
    Win.marked(picked());
    el("select-count").textContent = n === 1 ? T("1 selected") : T("{n} selected", { n });
    for (const id of ["select-download", "select-move", "select-copy", "select-delete", "select-link", "select-clean"]) el(id).disabled = n === 0;
    el("select-mp4").disabled = el("select-shrink").disabled = el("select-repair").disabled = el("select-overview").disabled = !picked().some((e) => e.dir || e.kind === "video");
    el("select-rename").disabled = n !== 1;
    // What fits the selection: a folder opens, one entry has its info.
    const one = n === 1 ? picked()[0] : null;
    el("select-open").hidden = !(one && one.dir);
    el("select-info").hidden = n !== 1;
    el("select-all").hidden = n > 0 && n === most;
  }

  // mark shows on rows whether they are selected.
  function mark(rows) {
    for (const li of rows) {
      const on = selected.has(li.dataset.path);
      li.classList.toggle("picked", on);
      const box = li.querySelector(".pick-box");
      if (box) box.checked = on;
    }
  }

  const sameVault = (lead) => { const v = inVault(lead); return shown.filter((e) => inVault(e) === v); };
  const picked = () => shown.filter((e) => selected.has(keyOf(e)));

  // Click on a row: with Ctrl or Cmd, Shift or while selecting it selects;
  // else it opens. Returns true when it selected.
  function rowClick(ev, e) {
    if (!UI.mode.change) return false;
    const i = shown.indexOf(e);
    if (ev.shiftKey && anchor >= 0) {
      const [a, b] = anchor < i ? [anchor, i] : [i, anchor];
      add(shown.slice(a, b + 1), e);
    } else if (ev.ctrlKey || ev.metaKey || selecting || selected.size > 0) {
      toggle(e);
      anchor = i;
    } else {
      return false;
    }
    showSelection();
    return true;
  }

  // ---------- icons of the actions (0.28) ----------

  const ACT = {
    // Only in the bar of the viewer (player.js).
    left: "M15 5l-7 7 7 7",
    right: "M9 5l7 7-7 7",
    close: "M6 6l12 12M18 6L6 18",
    picture: "M4 4h16v16H4zM4 16l5-5 4 4 2-2 5 5M15 9h.01",
    slides: "M3 5h18v14H3zM10 9v6l5-3z",
    full: "M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5",
    open: "M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z",
    link: "M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7",
    download: "M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M7 10l5 5 5-5M12 15V3",
    move: "M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2zM9 13h7M13 10l3 3-3 3",
    cut: "M8 7.5L20 18M8 16.5L20 6M6 9a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM6 21a3 3 0 1 0 0-6 3 3 0 0 0 0 6z",
    star: "M12 3l2.7 5.6 6.1.8-4.5 4.3 1.1 6.1L12 16.9l-5.4 2.9 1.1-6.1L3.2 9.4l6.1-.8z",
    away: "M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5",
    copy: "M9 9h11v11H9zM5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1",
    rename: "M12 20h9M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z",
    clean: "M3 21l11-11M15 4V2M15 12v-2M11 7H9M21 7h-2M18.5 3.5l1.4-1.4M18.5 10.5l1.4 1.4M11.5 3.5L10.1 2.1",
    info: "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zM12 16v-4M12 8h.01",
    delete: "M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6M10 11v6M14 11v6",
    mp4: "M4 4h16v16H4zM8 4v16M16 4v16M4 12h16",
    overview: "M3 4h7v6H3zM14 4h7v6h-7zM3 14h7v6H3zM14 14h7v6h-7z",
    shrink: "M4 14h6v6M20 10h-6V4M14 10l7-7M3 21l7-7",
    repair: "M14.7 6.3a4 4 0 0 0-5.4 5.2L3 17.8 6.2 21l6.3-6.3a4 4 0 0 0 5.2-5.4l-2.7 2.7-2.4-.6-.6-2.4z",
    // Only in the menus of the right button (context.js).
    beside: "M3 4h18v16H3zM12 4v16M15 12h3",
    tab: "M3 20V6h7l2 4h9v10z",
    eject: "M6 14l6-8 6 8zM6 18h12",
    disk: "M4 5h16v14H4zM4 14h16M8 16.5h.01M11 16.5h5",
    fresh: "M20 12a8 8 0 1 1-2.5-5.8M20 3v4h-4",
    gear: "M4 7h9M17 7h3M4 17h3M11 17h9M15 4.5v5M9 14.5v5",
    paste: "M9 4h6v3H9zM9 5H5v16h14V5h-4M9 14l3 3 3-3M12 10v7",
    up: "M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M7 8l5-5 5 5M12 3v12",
    all: "M9 11l3 3 8-8M20 12v7a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11",
    // Only in the main menu, on a phone.
    plus: "M12 5v14M5 12h14",
    sun: "M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM12 2v2M12 20v2M2 12h2M20 12h2M5 5l1.5 1.5M17.5 17.5L19 19M5 19l1.5-1.5M17.5 6.5L19 5",
    flag: "M5 21V4h13l-3 4 3 4H5",
    cloud: "M7 18a4.5 4.5 0 0 1-.5-9 6 6 0 0 1 11.3 1.5A3.8 3.8 0 0 1 17 18z",
    transfer: "M7 20V4M3.5 7.5L7 4l3.5 3.5M17 4v16M13.5 16.5L17 20l3.5-3.5",
    people: "M9 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM2.5 20a6.5 6.5 0 0 1 13 0M16 4.5a3.5 3.5 0 0 1 0 6M18 14.5a6 6 0 0 1 3.5 5.5",
    shield: "M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z",
    key: "M8 12a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM11 13l9-9M16 8l3 3",
    servers: "M4 4h16v6H4zM4 14h16v6H4zM7.5 7h.01M7.5 17h.01",
    tasks: "M4 6h10M4 12h16M4 18h7",
    palette: "M12 3a9 9 0 1 0 0 18c1.5 0 2-1 1.5-2-.6-1.3.3-2.5 1.7-2.5H17a4 4 0 0 0 4-4c0-5-4-9.5-9-9.5zM7.5 12h.01M10 7.5h.01M15 7.5h.01",
    keys: "M3 6h18v12H3zM7 10h.01M12 10h.01M17 10h.01M8 14h8",
    lock: "M6 11h12v9H6zM8.5 11V8a3.5 3.5 0 0 1 7 0v3",
    out: "M14 4h5v16h-5M10 8l-4 4 4 4M6 12h9",
    power: "M12 3v9M6.5 6.5a8 8 0 1 0 11 0",
  };
  function actIcon(name) {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("class", "act-icon");
    svg.setAttribute("aria-hidden", "true");
    const p = document.createElementNS("http://www.w3.org/2000/svg", "path");
    p.setAttribute("d", ACT[name]);
    svg.append(p);
    return svg;
  }

  // ---------- rows: box, menu, dragging, dropping ----------

  // beside: what is shown with e and is of the same vault, for the player.
  const beside = (e) => shown.filter((x) => inVault(x) === inVault(e));

  function decorate(li, e) {
    li.dataset.path = keyOf(e);
    const film = !e.dir && e.kind === "video";
    if (film) Overview.hold(li, () => Overview.show(inVault(e), e, beside(e)));
    if (!UI.mode.change) return; // an account that only watches: no boxes, no menu, no dragging
    const box = h("input", { type: "checkbox", class: "pick-box", "aria-label": T("Select"), tabindex: "-1" });
    box.addEventListener("click", (ev) => {
      ev.stopPropagation();
      toggle(e, box.checked);
      anchor = shown.indexOf(e);
      showSelection();
    });
    const more = h("button", { type: "button", class: "more", "aria-label": T("More"), text: "⋯" });
    more.addEventListener("click", (ev) => { ev.stopPropagation(); if (!el("row-menu").hidden && menuEntry === e) hideMenu(); else rowMenu(e, more); });
    // Shown when the mouse is over the row (style.css: .quick).
    const quick = h("span", { class: "quick" });
    const act = (name, label, fn) => {
      const b = h("button", { type: "button", class: "quick-btn", title: label, "aria-label": label });
      b.append(actIcon(name));
      b.addEventListener("click", (ev) => { ev.stopPropagation(); menuEntry = e; fn(); });
      quick.append(b);
    };
    act("link", T("Copy link"), copyLink);
    act("download", T("Download"), download);
    act("move", T("Move"), () => moveOrCopy(true));
    li.prepend(box);
    li.append(quick, more);
    li.addEventListener("contextmenu", (ev) => { ev.preventDefault(); rowMenu(e, null, ev.clientX, ev.clientY); });
    // On an iPhone a finger that stays would lift the row instead.
    li.draggable = !(film && window.matchMedia("(pointer: coarse)").matches);
    li.addEventListener("dragstart", (ev) => {
      const paths = selected.has(keyOf(e)) ? picked().map((x) => x.path) : [e.path];
      ev.dataTransfer.setData(DRAG_TYPE, JSON.stringify({ vault: inVault(e), paths }));
      ev.dataTransfer.effectAllowed = "copyMove";
    });
    li.classList.toggle("cut", Clip.isCut(inVault(e), e.path));
    if (e.dir && !e.vault) dropTarget(li, () => e.path);
  }

  // A folder row or a part of the path takes dropped entries (move, with
  // Ctrl or Alt copy) and dropped files of the computer (upload). dir()
  // gives the folder, or null where nothing may be dropped now.
  function dropTarget(node, dir) {
    node.addEventListener("dragover", (ev) => {
      if (dir() === null) return;
      const types = [...ev.dataTransfer.types];
      if (!types.includes(DRAG_TYPE) && !types.includes("Files")) return;
      ev.preventDefault();
      ev.stopPropagation();
      ev.dataTransfer.dropEffect = types.includes(DRAG_TYPE) && !(ev.ctrlKey || ev.altKey) ? "move" : "copy";
      node.classList.add("drop-on");
    });
    node.addEventListener("dragleave", () => node.classList.remove("drop-on"));
    node.addEventListener("drop", (ev) => {
      if (dir() === null) return; // the folder view takes it
      node.classList.remove("drop-on");
      el("drop-hint").hidden = true;
      ev.preventDefault();
      ev.stopPropagation();
      dropped(ev, dir());
    });
  }

  let dragged = false; // what is being dragged comes from this window
  async function dropped(ev, dir) {
    if (!UI.mode.change) return;
    const raw = ev.dataTransfer.getData(DRAG_TYPE);
    if (raw) {
      let what;
      try { what = JSON.parse(raw); } catch (err) { return; }
      const moving = !(ev.ctrlKey || ev.altKey);
      const paths = what.paths.filter((p) => p !== dir && !(moving && what.vault === route().vault && parent(p) === dir));
      if (!paths.length) return;
      transfer(what.vault, paths, route().vault, dir, moving);
      return;
    }
    const items = await filesOf(ev.dataTransfer);
    if (items.files.length || items.dirs.length) upload(items, dir);
  }

  // filesOf reads what was dropped, folders with all they hold.
  async function filesOf(dt) {
    const out = { files: [], dirs: [] };
    const entries = [...(dt.items || [])].map((it) => (it.webkitGetAsEntry ? it.webkitGetAsEntry() : null)).filter(Boolean);
    if (!entries.length) {
      for (const f of dt.files || []) out.files.push({ file: f, path: f.name });
      return out;
    }
    const readAll = (reader) => new Promise((resolve, reject) => {
      const all = [];
      const more = () => reader.readEntries((batch) => { if (!batch.length) resolve(all); else { all.push(...batch); more(); } }, reject);
      more();
    });
    async function walk(entry, prefix) {
      const p = join(prefix, entry.name);
      if (entry.isFile) {
        const file = await new Promise((resolve, reject) => entry.file(resolve, reject));
        out.files.push({ file, path: p });
      } else if (entry.isDirectory) {
        out.dirs.push(p);
        for (const child of await readAll(entry.createReader())) await walk(child, p);
      }
    }
    for (const entry of entries) await walk(entry, "");
    return out;
  }

  // ---------- row menu ----------

  function rowMenu(e, button, x, y) {
    menuEntry = e;
    if (!selected.has(keyOf(e))) { selected.clear(); showSelection(); }
    const m = el("row-menu"), one = selected.size <= 1, label = (id, text) => { const b = el(id); b.replaceChildren(b.querySelector("svg"), text); };
    // First what is in the menu, then how high it is (0.67): measured the
    // other way round it was cut off at the bottom the first time.
    el("row-folder").hidden = !one || (!!route().vault && parent(e.path) === route().path);
    el("row-fav").hidden = !one || !e.dir;
    label("row-fav", Places.starred(inVault(e), e.path) ? T("Remove from the favorites") : T("Add to the favorites"));
    el("row-beside").hidden = !one || !e.dir || !Panes.beside();
    label("row-beside", Panes.inside ? T("Open in the other window") : T("Open beside it, in a second window"));
    el("row-path").hidden = !one || !Computer.is(inVault(e));
    el("row-show").hidden = !one || !Places.desktop();
    label("row-show", Places.showText());
    el("row-with").hidden = !one || e.dir || !Places.desktop();
    label("row-with", Places.openText());
    el("row-mkv").hidden = !Convert.toMKV(e) || !one;
    el("row-mp4").hidden = el("row-shrink").hidden = el("row-repair").hidden = el("row-overview").hidden = !(e.dir || e.kind === "video");
    el("row-snip").hidden = e.kind !== "video" || !one;
    el("row-doubles").hidden = !e.dir || !one;
    el("row-info").hidden = !one;
    el("row-over").hidden = el("row-across").hidden = !Panes.beyond();
    el("row-sub").hidden = ["snip", "mp4", "mkv", "shrink", "repair"].every((k) => el("row-" + k).hidden);
    // What the menu is about, on the sheet of a phone.
    const many = !one && picked().length;
    el("row-name").textContent = many ? T("{n} items", { n: many }) : e.name;
    el("row-facts").textContent = many ? "" : [e.modified ? date(e.modified) : "", e.dir ? (e.dirSize === undefined ? "" : size(e.dirSize)) : size(e.size)].filter(Boolean).join(" · ");
    m.hidden = false;
    m.scrollTop = 0;
    Menus.place(m, button || { x, y }, !!button);
    el("row-open").focus({ preventScroll: true });
  }

  // sendTo moves or copies what is marked, or the row of the menu, into a
  // folder of the other window (panes.js).
  async function sendTo(to, moving) {
    const list = targets();
    if (!list.length || !to) return;
    const vault = inVault(list[0]), paths = list.map((e) => e.path).filter((p) => !(vault === to.vault && (parent(p) === to.path || p === to.path)));
    if (!paths.length) { toast(T("It is in this folder already.")); return; }
    await transfer(vault, paths, to.vault, to.path, moving);
  }

  function menu0(id, fn) { el(id).addEventListener("click", fn); }

  function hideRowMenu() { el("row-menu").hidden = true; }
  // hideMenu: closed without a choice (menus.js).
  function hideMenu() { hideRowMenu(); menuEntry = null; }

  // The entries an action works on: the selection, or the row of the menu.
  function targets() {
    if (!el("row-menu").hidden || menuEntry) {
      const e = menuEntry;
      hideRowMenu();
      menuEntry = null;
      if (e && !selected.has(keyOf(e))) return [e];
    }
    return picked();
  }

  // ---------- actions ----------

  function nameDialog(title, value, okText, done) {
    const input = h("input", { type: "text", value, spellcheck: "false", maxlength: "150" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const ok = h("button", { type: "submit", class: "primary", text: okText });
    const form = h("form", { onsubmit: async (ev) => {
      ev.preventDefault();
      const name = input.value.trim();
      if (!name) return;
      await busy(ok, null, async () => {
        showError(errBox, null);
        try { await done(name); closeDialog(); } catch (err) { showError(errBox, err); }
      });
    } }, h("h2", { text: title }), h("label", { class: "field" }, h("span", { text: T("Name") }), input), errBox,
    h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Cancel") }), ok));
    openDialog(form);
    input.focus();
    // Select the name without its ending, as file managers do.
    const dot = value.lastIndexOf(".");
    input.setSelectionRange(0, dot > 0 ? dot : value.length);
  }

  function newFolder() {
    const r = route();
    nameDialog(T("New folder"), "", T("Make"), async (name) => {
      await post("/api/files/mkdir", { vault: r.vault, dir: r.path, name });
      app.reload();
    });
  }

  function rename() {
    const list = targets();
    if (list.length !== 1) return;
    const e = list[0];
    nameDialog(T("Rename"), e.name, T("Rename"), async (name) => {
      if (name === e.name) return;
      await post("/api/files/rename", { vault: inVault(e), path: e.path, name });
      selected.delete(keyOf(e));
      app.reload();
    });
  }

  // cleanNames: the window of clean names (cleanname.js) for the entries.
  function cleanNames() {
    const list = targets();
    if (list.length) CleanNames.start(inVault(list[0]), list, route().path);
  }

  // shrink: the window of converting (shrink.js) for the entries.
  function shrink() {
    const list = targets();
    if (list.length) Shrink.start(inVault(list[0]), list, route().path);
  }

  // toMP4: the window that makes MP4s (convert.js) of the entries.
  function toMP4() {
    const list = targets();
    if (list.length) Convert.start(inVault(list[0]), list, route().path);
  }

  // overview: the pictures of a film (overview.js); of several films or a
  // folder the window that makes them.
  function overview() {
    const list = targets();
    if (!list.length) return;
    const vault = inVault(list[0]);
    if (list.length === 1 && !list[0].dir) Overview.show(vault, list[0], beside(list[0]));
    else Overview.create(vault, list);
  }

  // repair: the window that checks and repairs videos (repair.js).
  function repair() {
    const list = targets();
    if (list.length) Repair.start(inVault(list[0]), list, route().path);
  }

  // toTrash: what is deleted there goes into the trash of the computer the
  // program runs on (a folder without encryption); in a vault it is for good.
  const vaultOf = (id) => app.place(id);
  const toTrash = (id) => !!vaultOf(id).trash;

  // removeFiles deletes with how (startJob, runNow) after the user was
  // asked. Below "/" every disk has a trash of its own, or none: where one
  // was promised and is not there, the user is asked once more.
  async function removeFiles(how, vault, paths, name) {
    const forGood = !toTrash(vault);
    try {
      return await how("/api/files/delete", { vault, paths, forGood });
    } catch (err) {
      if (forGood || err.msg !== "This disk has no trash.") throw err;
      const ok = await confirmDialog(T("Delete {name} for good?", { name }), T("This can not be undone: the disk of this folder has no trash."), T("Delete for good"), true);
      if (!ok) throw new UI.ApiError(409, { error: { msg: "Nothing was deleted." } });
      return how("/api/files/delete", { vault, paths, forGood: true });
    }
  }

  // remove deletes for good, after a question (the same on every cloud:
  // nothing goes into the trash of the vault any more, since 0.27), or
  // moves into the trash of the computer (toTrash).
  async function remove() {
    const list = targets();
    if (!list.length) return;
    const vault = inVault(list[0]);
    const what = list.length === 1 ? list[0].name : T("{n} items", { n: list.length });
    const trash = toTrash(vault);
    const ok = trash
      ? await confirmDialog(T("Move {name} into the trash?", { name: what }), T("It goes into the trash of the computer the folder is on. You can bring it back from there."), T("Into the trash"), true)
      : await confirmDialog(T("Delete {name} for good?", { name: what }), vaultOf(vault).plain
        ? T("This can not be undone: the disk of this folder has no trash.")
        : T("This can not be undone. A cloud may still keep it in its own trash for a while."), T("Delete for good"), true);
    if (!ok) return;
    const paths = list.map((e) => e.path);
    try {
      await removeFiles(startJob, vault, paths, what);
      clear();
    } catch (err) { toast(err2text(err), true); }
  }

  async function moveOrCopy(moving) {
    const list = targets();
    if (!list.length) return;
    await Computer.ready(); // the drives are targets too
    const from = inVault(list[0]);
    pickTarget(moving, list, from, route().vault ? route().path : parent(list[0].path), (vault, dir) => transfer(from, list.map((e) => e.path), vault, dir, moving));
  }

  async function transfer(fromVault, paths, toVault, toDir, moving) {
    try {
      await startJob("/api/files/transfer", { vault: fromVault, paths, toVault, toDir, move: moving });
      clear();
      return true;
    } catch (err) { toast(err2text(err), true); }
    return false;
  }

  // pickTarget lets the user choose a folder, in this or another vault.
  function pickTarget(moving, list, vault, dir, done) {
    let curVault = vault, cur = dir;
    // The vaults and folders of the list, then the drives of the computer.
    // Of a drive the entry closest to the folder open now is the one chosen.
    const places = [...Places.targets(), ...app.vaults().map((v) => ({ vault: v.id, path: "", name: v.name })), ...Computer.targets()];
    const near = places.filter((p) => !p.star && p.vault === vault && (!p.path || dir === p.path || dir.startsWith(p.path + "/"))).sort((a, b) => b.path.length - a.path.length)[0];
    const vaultSel = h("select", { "aria-label": T("Where") }, places.map((p, i) => h("option", { value: String(i), selected: p === near || undefined, text: p.name })));
    const crumbs = h("nav", { class: "crumbs" });
    const folders = h("ul", { class: "list" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const what = list.length === 1 ? list[0].name : T("{n} items", { n: list.length });
    const ok = h("button", { type: "button", class: "primary", text: moving ? T("Move here") : T("Copy here") });
    const mk = h("button", { type: "button", class: "ghost", text: T("New folder") });
    const moved = new Set(list.map((e) => e.path));

    async function load(v, p) {
      curVault = v; cur = p;
      const parts = p ? p.split("/") : [];
      const name = app.vaultName(v);
      crumbs.replaceChildren(h("button", { type: "button", text: name, onclick: () => load(v, "") }),
        ...parts.flatMap((part, i) => [h("span", { class: "sep", text: "›" }),
          h("button", { type: "button", text: part, onclick: () => load(v, parts.slice(0, i + 1).join("/")) })]));
      showError(errBox, null);
      folders.replaceChildren(h("li", {}, h("span", { class: "busy", text: T("Reading …") })));
      try {
        const res = await get("/api/list", Computer.ask(v, { vault: v, path: p }));
        const dirs = res.entries.filter((e) => e.dir && !(v === vault && moved.has(e.path)));
        folders.replaceChildren(...dirs.map((e) => h("li", { class: "pick", tabindex: "0", onclick: () => load(v, e.path), onkeydown: (k) => { if (k.key === "Enter") load(v, e.path); } },
          h("span", { text: e.name }))));
        if (!dirs.length) folders.replaceChildren(h("li", {}, h("span", { class: "muted", text: T("No folders in here.") })));
      } catch (err) {
        folders.replaceChildren();
        showError(errBox, err);
      }
      const inside = v === vault && [...moved].some((m) => p === m || p.startsWith(m + "/"));
      ok.disabled = inside;
      if (inside) showError(errBox, { msg: "A folder can not go into itself.", hint: "Choose another target folder." });
    }
    vaultSel.addEventListener("change", () => { const p = places[Number(vaultSel.value)]; load(p.vault, p.path); });
    mk.addEventListener("click", () => {
      const back = { v: curVault, p: cur };
      nameDialog(T("New folder"), "", T("Make"), async (name) => {
        const res = await post("/api/files/mkdir", { vault: back.v, dir: back.p, name });
        setTimeout(() => pickTarget(moving, list, back.v, res.path, done), 0);
      });
    });
    ok.addEventListener("click", () => { closeDialog(); done(curVault, cur); });
    openDialog([
      h("h2", { text: moving ? T("Move {name}", { name: what }) : T("Copy {name}", { name: what }) }),
      places.length > 1 ? h("label", { class: "field" }, h("span", { text: T("Where") }), vaultSel) : null,
      crumbs, errBox, folders,
      h("div", { class: "dialog-buttons" }, mk, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Cancel") }), ok),
    ].filter(Boolean));
    load(vault, dir);
  }

  // download: one file as it is, folders and several files as one ZIP
  // (UI.download: in the iPhone's home screen app through Safari).
  function download() {
    const list = targets();
    if (!list.length) return;
    const vault = inVault(list[0]);
    if (list.length === 1 && !list[0].dir) {
      const body = { vault, path: list[0].path };
      UI.download(async () => (await post("/api/open", body)).url + "?dl=1", () => post("/api/link", body), list[0].name);
      return;
    }
    const body = { vault, paths: list.map((e) => e.path) };
    const zipped = (res) => { toast(T("The ZIP file is made while it downloads.")); return res; };
    UI.download(async () => zipped(await post("/api/files/zip", body)).url,
      async () => zipped(await post("/api/files/zip", Object.assign({ link: true }, body))),
      list.length === 1 ? list[0].name + ".zip" : T("{n} items as ZIP", { n: list.length }));
  }

  // copyLink puts a short link (30 minutes; of a file longer while it is
  // being watched) of the file, or of a ZIP of folders and several entries,
  // on the clipboard.
  async function copyLink() {
    const list = targets();
    if (!list.length) return;
    const vault = inVault(list[0]);
    let res;
    try {
      res = list.length === 1 && !list[0].dir
        ? await post("/api/link", { vault, path: list[0].path })
        : await post("/api/files/zip", { vault, paths: list.map((e) => e.path), link: true });
    } catch (err) {
      toast(T(err.msg || "Something went wrong.", err.args), true);
      return;
    }
    const url = new URL(res.url, location.href).href, n = res.minutes || 30;
    const longer = res.whileUsed ? " " + T("While it is being watched it stays valid.") : "";
    try {
      await navigator.clipboard.writeText(url);
      toast((res.here ? T("Link copied. It is valid for {n} minutes, on this computer only.", { n }) : T("Link copied. It is valid for {n} minutes.", { n })) + longer);
    } catch (err) {
      // No clipboard (plain HTTP in the home network): the link to copy by hand.
      const field = h("textarea", { class: "selectable mono", readonly: true, rows: "4" });
      field.value = url;
      openDialog(h("div", {}, h("h2", { text: T("Copy link") }), h("p", { text: (res.here ? T("Valid for {n} minutes, on this computer only.", { n }) : T("Valid for {n} minutes.", { n })) + longer }), field,
        h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "primary", onclick: closeDialog, text: T("Close") }))));
      field.select();
    }
  }

  // info shows what is known of one entry; a folder is counted by the server.
  function info() {
    const list = targets();
    if (list.length !== 1) return;
    const e = list[0], id = inVault(e);
    const vault = vaultOf(id).name || "";
    const where = "/" + (e.path.includes("/") ? e.path.slice(0, e.path.lastIndexOf("/")) : "");
    const rows = h("dl", { class: "info-list" });
    const row = (k, v) => { const dd = h("dd", { class: "selectable", text: v }); rows.append(h("dt", { text: k }), dd); return dd; };
    row(T("Name"), e.name);
    row(T("Vault"), vault);
    row(T("Folder"), where);
    row(T("Changed"), UI.dateTime(e.modified));
    if (e.dir) {
      const size = row(T("Size"), T("Counting …"));
      const holds = row(T("Contents"), "");
      if (UI.mode.change) {
        post("/api/files/info", { vault: id, paths: [e.path] }).then((c) => {
          size.textContent = UI.size(c.bytes) + (c.partial ? " +" : "");
          holds.textContent = T("{files} files, {folders} folders", { files: c.files, folders: c.folders }) + (c.partial ? " +" : "");
        }).catch((err) => { size.textContent = T(err.msg || "Something went wrong.", err.args); });
      } else {
        size.textContent = "–";
      }
    } else {
      row(T("Size"), UI.size(e.size) + " (" + e.size.toLocaleString() + " B)");
      row(T("Type"), (e.name.includes(".") ? e.name.slice(e.name.lastIndexOf(".") + 1).toUpperCase() : "–"));
    }
    // A film or a song: what is inside and whether this browser plays it
    // (0.30.1: here instead of under the player).
    let film = null;
    if (!e.dir && (e.kind === "video" || e.kind === "audio")) {
      film = h("div", { class: "info-film" }, h("p", { class: "muted", text: T("Reading …") }));
      post("/api/probe", { vault: id, path: e.path }).then((res) => {
        if (res.known) film.replaceChildren(h("h3", { text: T("Picture and sound") }), PlayCheck.details(e.name, res));
        else film.replaceChildren();
      }).catch(() => film.replaceChildren());
    }
    openDialog(h("div", {}, h("h2", { text: T("Info") }), rows, film,
      h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "primary", onclick: closeDialog, text: T("Close") }))));
  }

  // runNow starts a job and waits for its end; a failed job throws. True: it
  // ends later, a running task still needs the file.
  async function runNow(path, body) {
    const id = await startJob(path, body);
    for (;;) {
      await new Promise((resolve) => setTimeout(resolve, 300));
      const j = ((await get("/api/jobs")).jobs || []).find((x) => x.id === id);
      if (!j || j.state === "done") return false;
      if (j.state === "running" && j.step === "source") return true;
      if (j.state !== "running") throw new UI.ApiError(409, { error: j.error || { msg: "Stopped." } });
    }
  }

  // ---------- jobs and the panel ----------

  async function startJob(path, body) {
    const res = await post(path, body);
    follow(res.job);
    return res.job;
  }

  // follow shows a job that was started here, or in one of two windows.
  function follow(id) {
    knownJobs.set(id, "running");
    if (Panes.inside) { Panes.jobs(id); return; } // the page around shows them, once for both windows
    dismissed = false;
    el("transfers").hidden = false;
    watchJobs();
  }

  function jobTitle(j) {
    const name = j.title;
    switch (j.kind) {
      case "move": return T("Moving {name}", { name });
      case "copy": return T("Copying {name}", { name });
      case "delete": return T("Deleting {name}", { name });
      case "rename": return T("Renaming {name}", { name });
      case "mp4": return T("MP4 of {name}", { name });
      case "mkv": return T("MKV of {name}", { name });
      case "cut": return T("Cut of {name}", { name });
      case "fetch": return T("Video: {name}", { name });
      case "shrink": return T("Converting {name}", { name });
      case "repair": return T("Repairing {name}", { name });
      case "overview": return T("Overview of {name}", { name });
      case "upload": return T("Into the vault: {name}", { name });
      default: return T("Working");
    }
  }

  // The rows are patched, not built anew (UI.patchChildren): a button has
  // data-act and data-id, and the list listens (panelClick).
  const stopRow = (act, id) => h("button", { type: "button", class: "ghost", "data-k": "stop", "data-act": act, "data-id": id, text: T("Stop") });

  async function panelClick(ev) {
    const b = ev.target.closest("[data-act]");
    if (!b) return;
    const id = b.dataset.id;
    if (b.dataset.act === "stop-job") {
      if (!await askStop(id)) return;
      try { await post("/api/jobs/cancel", { id }); } catch (err) { toast(err2text(err), true); }
      watchJobs();
    } else if (b.dataset.act === "job-pause" || b.dataset.act === "job-go") {
      try { await post("/api/jobs/pause", { id, on: b.dataset.act === "job-pause" }); } catch (err) { toast(err2text(err), true); }
      watchJobs();
    } else if (b.dataset.act === "fetch-login") {
      Fetch.logins(b.dataset.site);
    } else if (b.dataset.act === "finish-job") {
      if (!await confirmDialog(T("End the recording now?"), T("What was recorded until now is kept. It cannot go on afterwards."), T("End and keep"), false, T("Keep recording"))) return;
      b.disabled = true;
      try { await post("/api/jobs/finish", { id }); } catch (err) { b.disabled = false; toast(err2text(err), true); }
    } else if (b.dataset.act === "fetch-again") {
      const j = lastJobs.find((x) => x.id === id);
      if (j) await Fetch.again(j, b.dataset.mode || "");
      renderPanel();
    } else if (b.dataset.act === "stop-upload") {
      const u = uploads.find((x) => x.id === id);
      if (!u || !await confirmDialog(T("Really stop?"), T("Files that are there already stay. The one on its way now is not finished."), T("Yes, stop"), true, T("Keep it running"))) return;
      if (u.state === "running") { u.stopped = true; if (u.xhr) u.xhr.abort(); }
    } else if (b.dataset.act === "shrink-done") {
      Shrink.toggle(id);
      renderPanel();
    }
  }

  // askStop: a job stopped by a slip of the finger cannot go on where it was
  // (0.48, the user's wish after losing hours of converting).
  function askStop(id) {
    const j = lastJobs.find((x) => x.id === id);
    if (!j) return Promise.resolve(false);
    const name = (j.live && (j.live.name || j.live.title)) || j.title;
    const far = j.step && j.share > 0 ? " " + T("It is at {percent} %.", { percent: Math.floor(j.share * 100) }) : "";
    return confirmDialog(T("Really stop?"), (name ? jobTitle(Object.assign({}, j, { title: name })) + "." + far + " " : "") +
      T("What is finished stays. What is running now is lost and would have to start again from the beginning."), T("Yes, stop"), true, T("Keep it running"));
  }

  function jobRow(j) {
    // the video converted or loaded now, not the first one
    const now = j.live && ((["shrink", "repair", "overview", "mp4"].includes(j.kind) && j.state === "running" && j.live.name) || (j.kind === "fetch" && (j.state === "running" || j.count === 1) && j.live.title));
    let title = now ? jobTitle(Object.assign({}, j, { title: now })) : jobTitle(j);
    if (!now && j.count > 1) title += " " + T("and {n} more", { n: j.count - 1 });
    const li = h("li", { class: "transfer " + j.state + (now && j.kind === "shrink" ? " now" : ""), "data-k": "j" + j.id }, h("span", { class: "name", text: title }));
    // A live stream knows no break: it would lose what comes meanwhile.
    if (j.state === "running" && j.pauses && !(j.live && j.live.live)) {
      li.append(h("div", { class: "transfer-acts", "data-k": "acts" }, j.paused ? h("button", { type: "button", class: "ghost", "data-k": "go", "data-act": "job-go", "data-id": j.id, text: T("Go on") }) :
        h("button", { type: "button", class: "ghost", "data-k": "pause", "data-act": "job-pause", "data-id": j.id, text: T("Pause") }), stopRow("stop-job", j.id)));
    } else if (j.state === "running") li.append(stopRow("stop-job", j.id));
    if (j.by) li.append(h("small", { class: "muted", "data-k": "by", text: T("Started by {name}", { name: j.by }) }));
    if (j.kind === "shrink" && j.live) {
      li.append(...Shrink.live(j)); // the live state of converting (shrink.js)
    } else if (j.state === "running" && j.step) {
      if (["repair", "overview", "mp4"].includes(j.kind) && j.live && j.live.files > 1) li.append(h("small", { class: "muted", "data-k": "file", text: T("Video {file} of {files}", { file: j.live.file, files: j.live.files }) }));
      li.append(...stepRow(j), ...jobLines(j));
    } else if (j.state === "running") {
      const bar = h("progress", { max: String(Math.max(j.bytes, 1)), value: String(Math.min(j.moved, j.bytes)) });
      if (!j.bytes) bar.removeAttribute("value");
      li.append(bar, h("small", { class: "muted", text: j.files ? T("{done} of {files} files", { done: j.done, files: j.files }) + (j.bytes ? " · " + size(j.moved) + " / " + size(j.bytes) : "") : "" }));
    } else if (j.state === "done") {
      li.append(stayed(j) === j.count ? h("small", { class: "muted", text: T("Nothing was moved.") }) : h("small", { class: "ok", text: T("Done") }), ...jobLines(j));
    } else if (j.state === "cancelled") {
      li.append(h("small", { class: "muted", text: T("Stopped. What was done until then stays done.") }), ...(["repair", "move", "overview", "mp4"].includes(j.kind) ? jobLines(j) : []));
    } else {
      // A question is no fault: the folder has a video of this name already.
      const asks = j.kind === "fetch" && j.live && (j.live.again || []).length && j.live.again.every((v) => v.there);
      const box = h("div", { class: asks ? "error-box asks" : "error-box" });
      showError(box, j.error || { msg: "Something went wrong." });
      li.append(box, ...jobLines(j));
    }
    return li;
  }

  // stayed: how many files a move left where they were, because the target
  // has their names already; leftBox says which.
  const stayed = (j) => (j.kind === "move" && j.live && j.live.count) || 0;
  function leftBox(j) {
    const n = stayed(j), names = (n && j.live.left) || [];
    if (!n) return [];
    return [h("div", { class: "error-box", "data-k": "left" },
      h("strong", { text: n === 1 ? T("Not moved, the target has this name already:") : T("{n} not moved, the target has these names already:", { n }) }),
      h("ul", { class: "left" }, names.map((name) => h("li", { text: name }))),
      n > names.length ? h("small", { text: T("and {n} more", { n: n - names.length }) }) : null,
      h("small", { text: T("They are still where they were. Nothing was overwritten.") }))];
  }

  // jobLines: what a job of several videos says about each.
  const jobLines = (j) => (j.kind === "move" ? leftBox(j) : j.kind === "fetch" ? Fetch.jobLines(j) : j.kind === "repair" ? Repair.lines(j) : j.kind === "overview" ? Overview.lines(j) : j.kind === "mp4" ? Convert.lines(j) :
    j.kind === "cut" && j.live ? [
      j.live.mkv ? h("small", { class: "muted", "data-k": "mkv", text: T("This film does not fit into an MP4, so the cut is an MKV.") }) : null,
      j.live.stayed ? h("small", { class: "muted", "data-k": "stayed", text: T("Too short to be left out without loss, so they stayed in: {n} places between two parts.", { n: j.live.stayed }) }) : null,
    ].filter(Boolean) : []);

  // stepRow: a job of several steps (mp4) shows the step and its share.
  function stepRow(j) {
    const what = { download: T("Downloading FFmpeg"), wait: T("Waiting for the conversion before it"), convert: T("Converting"), cut: T("Cutting"), join: T("Joining the parts"),
      queue: T("Waiting for the downloads before it"), turn: T("Waiting for the upload before it"), tool: T("Getting the newest yt-dlp"), load: j.live && j.live.live ? T("Recording the live stream") : T("Loading the video"),
      source: T("Waiting until the running task no longer needs the file"),
      again: T("The connection failed, a new try follows by itself"), saveagain: T("It did not get into the vault, a new try follows by itself"), paused: T("Paused"),
      look: T("Looking into the video"), repair: T("Repairing the video"), overview: T("Making the overview"), save: T("Saving into the vault"), trash: T("Deleting the original"), delete: T("Deleting the original") }[j.step] || T("Working");
    if (j.step === "paused" || j.step === "saveagain") return [h("small", { class: "muted", text: what })];
    const bar = h("progress", { max: "1", value: String(Math.max(0, Math.min(j.share, 1))) });
    if (j.share < 0) bar.removeAttribute("value");
    return [bar, h("small", { class: "muted", text: what + (j.share >= 0 ? " · " + Math.floor(j.share * 100) + " %" : "") + (j.kind === "fetch" ? Fetch.pace(j) : "") })];
  }

  function uploadRow(u) {
    let title = u.files.length === 1 ? T("Uploading {name}", { name: u.files[0].path }) : T("Uploading {n} files", { n: u.files.length });
    const li = h("li", { class: "transfer " + u.state, "data-k": "u" + u.id }, h("span", { class: "name", text: title }));
    if (u.state === "running") {
      const doing = u.note ? " · " + u.note : "";
      li.append(h("progress", { max: String(Math.max(u.total, 1)), value: String(u.sent) }),
        h("small", { class: "muted", text: T("{done} of {files} files", { done: u.done, files: u.files.length }) + " · " + size(u.sent) + " / " + size(u.total) + doing }), stopRow("stop-upload", u.id),
        h("small", { class: "muted", "data-k": "stay", text: T("Keep this window open until the program has the files.") }));
    } else if (u.state === "done") {
      li.append(h("small", { class: "ok", text: u.skipped ? T("Done, {n} skipped", { n: u.skipped }) : u.handed ? T("The program has the files and puts them into the vault. You can close this window.") : T("Done") }));
    } else if (u.state === "cancelled") {
      li.append(h("small", { class: "muted", text: T("Stopped. What was done until then stays done.") }));
    } else {
      const box = h("div", { class: "error-box" });
      showError(box, u.error);
      li.append(box);
    }
    return li;
  }

  // rows: what runs first (converting on top), then what waits, the next one
  // first, then what has ended.
  function panelRows() {
    const waits = (j) => ["wait", "queue", "turn", "source"].includes(j.step) || rests(j);
    const running = lastJobs.filter((j) => j.state === "running");
    const active = running.filter((j) => !waits(j));
    return [
      ...active.filter((j) => j.kind === "shrink").map(jobRow),
      ...uploads.filter((u) => u.state === "running").map(uploadRow),
      ...active.filter((j) => j.kind !== "shrink").map(jobRow),
      ...running.filter(waits).reverse().map(jobRow),
      ...uploads.filter((u) => u.state !== "running").reverse().map(uploadRow),
      ...lastJobs.filter((j) => j.state !== "running").map(jobRow),
    ];
  }

  // rests: nothing happens at this job before the user or the clock says so.
  const rests = (j) => ["paused", "saveagain"].includes(j.step);

  let lastJobs = [];
  let hideTimer = 0;
  let asked = false; // opened from the menu: stays until it is closed
  let dismissed = false; // closed by hand: stays away until something new starts or the menu asks
  function renderPanel() {
    const rows = panelRows();
    if (!rows.length && asked) rows.push(h("li", { class: "transfer", "data-k": "none" }, h("small", { class: "muted", text: T("Nothing is running right now.") })));
    UI.patchChildren(el("transfers-list"), h("ul", {}, rows));
    if (!rows.length) el("transfers").hidden = true;
    // When all went well the panel goes away by itself; a failure stays,
    // and so does what could not be moved.
    const all = [...uploads, ...lastJobs];
    clearTimeout(hideTimer);
    if (!asked && all.length && all.every((x) => (x.state === "done" || x.state === "cancelled") && !stayed(x))) {
      hideTimer = setTimeout(() => { el("transfers").hidden = true; }, PANEL_STAYS);
    }
  }

  // showPanel brings the panel back (the menu: "Running tasks"), also
  // after it was closed while something runs, and when nothing runs.
  function showPanel() {
    if (Panes.inside) { Panes.panel(); return; }
    asked = true;
    dismissed = false;
    el("transfers").hidden = false;
    renderPanel();
    watchJobs();
  }

  // Only the newest look counts: a late answer of an older one must not
  // bring back an old state, and one that never comes (a phone that changed
  // its network) must not stop the watching.
  let look = 0;
  let resting = false; // all that runs rests: look seldom, and it does not count as using the page
  async function watchJobs() {
    if (Panes.inside) { Panes.jobs(); return; }
    clearTimeout(jobsTimer);
    const mine = ++look;
    let list;
    try {
      list = (await Promise.race([get("/api/jobs" + (resting ? "?quiet=1" : "")), wait(JOBS_WAIT).then(() => { throw new Error("no answer"); })])).jobs || [];
    } catch (err) {
      if (mine === look) jobsTimer = setTimeout(watchJobs, JOBS_EVERY * 4);
      return;
    }
    if (mine !== look) return;
    lastJobs = list;
    const r = route();
    let changed = false;
    for (const j of list) {
      const before = knownJobs.get(j.id);
      if (before === "running" && j.state !== "running") {
        if (r.two || !r.vault || j.vault === r.vault || j.target === r.vault) changed = true;
        if (j.by) { knownJobs.set(j.id, j.state); continue; } // someone else's: no message
        if (stayed(j)) toast(T("{n} not moved: the name is there already.", { n: stayed(j) }), true);
        if (j.state === "done" && j.kind === "mp4") toast(T("The MP4 is ready, next to the original."));
        if (j.state === "done" && j.kind === "mkv") toast(T("The MKV is ready, next to the original."));
        if (j.state === "done" && j.kind === "cut") toast(j.live && j.live.subs ? T("The cut is ready, next to the original. The subtitles lie beside it.") : T("The cut is ready, next to the original."));
        if (j.state === "done" && j.kind === "fetch") toast(j.count > 1 ? T("The videos are loaded and in their folder.") : T("The video is loaded and in its folder."));
        if (j.state === "done" && j.kind === "repair") toast(T("The repair has ended. The repaired videos are in their folder."));
        if (j.kind === "overview") { Overview.ended(j); Panes.ended(j); }
        if (j.state === "done" && j.kind === "rename") toast(T("The names are clean."));
        if (j.state === "done" && j.kind === "shrink") toast(T("Converting has ended. The results are next to the originals."));
      }
      knownJobs.set(j.id, j.state);
    }
    const running = list.filter((j) => j.state === "running");
    resting = running.length > 0 && running.every(rests);
    if (!dismissed && running.length && !resting) el("transfers").hidden = false;
    renderPanel();
    if (changed) app.reload();
    if (running.length) jobsTimer = setTimeout(watchJobs, resting ? JOBS_EVERY * 10 : JOBS_EVERY);
  }

  // ---------- upload ----------

  function upload(items, dir) {
    const r = route();
    if (!items.files.length && !items.dirs.length) return;
    const u = { id: String(++uploadCount), vault: r.vault, dir, files: items.files, dirs: items.dirs, total: items.files.reduce((n, f) => n + f.file.size, 0),
      sent: 0, done: 0, skipped: 0, handed: 0, state: "running", error: null, xhr: null, stopped: false, mode: null };
    uploads.push(u);
    while (uploads.length > 10 && uploads[0].state !== "running") uploads.shift();
    dismissed = false;
    el("transfers").hidden = false;
    renderPanel();
    if (!uploadRunning) runUploads();
  }

  async function runUploads() {
    uploadRunning = true;
    try {
      for (;;) {
        const u = uploads.find((x) => x.state === "running" && !x.started);
        if (!u) break;
        u.started = true;
        try {
          await runUpload(u);
          u.state = u.stopped ? "cancelled" : "done";
        } catch (err) {
          u.state = u.stopped ? "cancelled" : "failed";
          u.error = err;
        }
        renderPanel();
        if (u.vault === route().vault) app.reload();
      }
    } finally { uploadRunning = false; }
  }

  async function runUpload(u) {
    // Folders first, so empty ones arrive too.
    for (const d of u.dirs) {
      if (u.stopped) return;
      try { await post("/api/files/mkdir", { vault: u.vault, dir: parent(join(u.dir, d)), name: base(d) }); } catch (err) { if (err.status !== 409) throw err; }
    }
    let before = 0;
    for (const f of u.files) {
      if (u.stopped) return;
      const target = join(u.dir, f.path);
      let mode = u.mode || "";
      for (;;) {
        try {
          await put(u, f.file, target, mode, before);
          break;
        } catch (err) {
          if (err.status !== 409 || mode) throw err;
          const answer = await askConflict(f.path);
          if (answer.all) u.mode = answer.mode;
          if (answer.mode === "skip") { mode = "skip"; break; }
          mode = answer.mode;
        }
      }
      if (mode === "skip") u.skipped++;
      before += f.file.size;
      u.sent = before;
      u.done++;
      renderPanel();
    }
  }

  // put sends one file: a small one at once, a big one in pieces.
  function put(u, file, target, mode, before) {
    if (mode === "skip") return Promise.resolve();
    if (file.size > PART) return putParts(u, file, target, mode, before);
    const q = new URLSearchParams({ vault: u.vault, path: target, mode, modified: String(file.lastModified || 0) });
    return send(u, "/api/upload?" + q, file, before);
  }

  const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

  // putParts sends a big file in pieces. The program keeps them until the
  // last one is there, then puts the file into the vault as a job of its
  // own, also when this page is closed. A piece lost on
  // the way is sent again after a pause; when the page was reloaded or the
  // program started again, choosing the same file again goes on where it
  // stopped. A taken name is asked about before anything is sent.
  async function putParts(u, file, target, mode, before) {
    const key = { vault: u.vault, path: target, size: file.size, modified: file.lastModified || 0 };
    const query = (extra) => new URLSearchParams(Object.assign({}, key, extra));
    let state = await get("/api/upload/part", query());
    // Its disk is nearly full of files that go into the vault now: they make room.
    while (state.wait) {
      u.note = T("waiting until there is room on the computer …");
      renderPanel();
      await wait(3000);
      if (u.stopped) return;
      try { state = await get("/api/upload/part", query()); } catch (e) { /* asked again in 3 seconds */ }
    }
    u.note = "";
    if (state.saving) { u.handed++; return; } // the program has it already
    if (state.exists && !mode) throw new UI.ApiError(409, { error: { msg: "This name is taken in this folder.", hint: "Choose another name." } });
    let have = state.have;
    if (have > 0) u.note = T("goes on at {percent} %", { percent: Math.floor((100 * have) / file.size) });
    let tries = 0;
    try {
      while (have < file.size) {
        if (u.stopped) throw new UI.ApiError(0, { error: { msg: "Stopped.", hint: "What was done until then stays done." } });
        const end = Math.min(have + PART, file.size);
        try {
          have = (await send(u, "/api/upload/part?" + query({ offset: have }), file.slice(have, end), before + have)).have;
          if (tries) u.note = "";
          tries = 0;
        } catch (err) {
          // A refusal of the program (a bad name, no room) ends the file;
          // a lost connection or a piece in the way is tried again.
          if (u.stopped || (err.status >= 400 && err.status !== 409 && err.status !== 400 && err.status < 500) || err.status === 507) throw err;
          if (++tries > PART_TRIES) {
            throw new UI.ApiError(0, { error: { msg: "The upload was interrupted.", hint: "Choose the same file again in the same folder: it goes on where it stopped." } });
          }
          u.note = T("connection lost, trying again …");
          renderPanel();
          await wait(Math.min(30000, 1000 * 2 ** tries));
          try { have = (await get("/api/upload/part", query())).have; } catch (e) { /* asked again at the next try */ }
        }
        u.sent = before + have;
        renderPanel();
      }
      // The program has the whole file now and puts it into the vault as a
      // job of its own; the next file follows at once.
      const res = await post("/api/upload/finish", Object.assign({ mode }, key));
      u.handed++;
      knownJobs.set(res.job, "running");
      watchJobs();
    } catch (err) {
      // Stopped on purpose: the pieces are of no use any more.
      if (u.stopped) { try { await post("/api/upload/forget", key); } catch (e) { /* removed after a week anyway */ } }
      throw err;
    } finally {
      u.note = "";
    }
  }

  // send puts one body with XHR (fetch does not tell the upload progress)
  // and gives the answer of the program.
  function send(u, url, body, before) {
    return new Promise((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      u.xhr = xhr;
      xhr.open("PUT", url);
      xhr.setRequestHeader("Content-Type", "application/octet-stream");
      let last = 0;
      xhr.upload.addEventListener("progress", (ev) => {
        u.sent = before + ev.loaded;
        const now = Date.now();
        if (now - last > 250) { last = now; renderPanel(); }
      });
      xhr.addEventListener("load", () => {
        u.xhr = null;
        let data = null;
        try { data = JSON.parse(xhr.responseText); } catch (err) { data = null; }
        if (xhr.status >= 200 && xhr.status < 300) resolve(data);
        else reject(new UI.ApiError(xhr.status, data));
      });
      xhr.addEventListener("error", () => { u.xhr = null; reject(new UI.ApiError(0, { error: { msg: "The program does not answer.", hint: "Check that CryptCentral is still running, or start it again." } })); });
      xhr.addEventListener("abort", () => { u.xhr = null; reject(new UI.ApiError(0, { error: { msg: "Stopped.", hint: "What was done until then stays done." } })); });
      xhr.send(body);
    });
  }

  function askConflict(name) {
    return new Promise((resolve) => {
      let answer = { mode: "skip", all: false };
      const all = h("input", { type: "checkbox" });
      const pick = (mode) => { answer = { mode, all: all.checked }; closeDialog(); };
      openDialog([
        h("h2", { text: T("{name} is there already", { name }) }),
        h("p", { text: T("A file of this name is in the folder already. What should happen?") }),
        h("label", { class: "check" }, all, h("span", { text: T("Do the same for all the rest") })),
        h("div", { class: "dialog-buttons" },
          h("button", { type: "button", class: "ghost", onclick: () => pick("skip"), text: T("Skip") }),
          h("button", { type: "button", class: "ghost", onclick: () => pick("keep"), text: T("Keep both") }),
          h("button", { type: "button", class: "primary", onclick: () => pick("replace"), text: T("Replace") })),
      ], () => resolve(answer));
    });
  }

  function chosen(input, folder) {
    const files = [...input.files].map((f) => ({ file: f, path: folder && f.webkitRelativePath ? f.webkitRelativePath : f.name }));
    input.value = "";
    if (files.length) upload({ files, dirs: [] }, route().path);
  }

  // ---------- keys ----------

  function key(ev) {
    if (ev.key.toLowerCase() === "v" && !ev.ctrlKey && !ev.metaKey && !ev.altKey && !ev.shiftKey) return showOverview();
    if (!UI.mode.change) return false;
    if (ev.key === "Escape" && (selected.size || selecting)) { clear(); return true; }
    if (ev.key === "Delete" && selected.size) { remove(); return true; }
    if (ev.key === "F2" && selected.size === 1) { rename(); return true; }
    if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === "m" && selected.size) { moveOrCopy(true); return true; }
    // Nothing marked: the keys work on the row under the mouse (0.33, the
    // user's wish), as on a row of the menu. Delete still asks first.
    const one = !selected.size && !selecting ? underMouse() : null;
    if (one) {
      const act = (fn) => { menuEntry = one; fn(); return true; };
      if (ev.key === "Delete") return act(remove);
      if (ev.key === "F2") return act(rename);
      if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === "m") return act(() => moveOrCopy(true));
    }
    if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === "a" && shown.length) {
      add(shown, picked()[0] || shown[0]);
      showSelection();
      return true;
    }
    return false;
  }

  // showOverview: V opens the overview of the film under the mouse, else of the row
  // with the focus (0.64, the user's wish; Space marks a row).
  function showOverview() {
    const at = document.activeElement && document.activeElement.closest(".entry");
    const e = underMouse() || (at && listEl().contains(at) && shown.find((x) => keyOf(x) === at.dataset.path));
    if (!e || e.dir || e.kind !== "video") return false;
    hideRowMenu();
    menuEntry = null;
    Overview.show(inVault(e), e, beside(e));
    return true;
  }

  // underMouse: the entry of the row the mouse is over, on a computer with
  // a mouse; null on a phone (a tap leaves :hover behind).
  function underMouse() {
    if (!matchMedia("(hover: hover) and (pointer: fine)").matches) return null;
    const row = listEl().querySelector("[data-path]:hover");
    return row ? shown.find((e) => keyOf(e) === row.dataset.path) || null : null;
  }

  // ---------- start ----------

  function init(opts) {
    app = opts;
    // "New": a menu of its own (0.29); a choice or a click elsewhere closes it.
    const pop = el("new-pop"), newBtn = el("new-button");
    newBtn.addEventListener("click", () => {
      pop.hidden = !pop.hidden;
      if (!pop.hidden) { Menus.place(pop, newBtn); pop.querySelector("button").focus({ preventScroll: true }); }
    });
    new MutationObserver(() => newBtn.setAttribute("aria-expanded", String(!pop.hidden))).observe(pop, { attributes: true, attributeFilter: ["hidden"] });
    pop.addEventListener("click", (ev) => { if (ev.target.closest("button")) pop.hidden = true; });
    el("new-folder-button").addEventListener("click", newFolder);
    el("fetch-button").addEventListener("click", () => { const r = route(); Fetch.load(r.vault, r.path); });
    el("upload-button").addEventListener("click", () => el("upload-files").click());
    el("upload-folder-button").addEventListener("click", () => el("upload-folder").click());
    el("upload-files").addEventListener("change", () => chosen(el("upload-files"), false));
    el("upload-folder").addEventListener("change", () => chosen(el("upload-folder"), true));
    for (const id of ["select-button", "home-select"]) {
      el(id).addEventListener("click", () => {
        if (selecting || selected.size) clear(); else { selecting = true; showSelection(); }
      });
    }
    el("select-all").addEventListener("click", () => selectAll(true));
    el("select-clear").addEventListener("click", clear);
    el("select-x").addEventListener("click", clear);
    el("select-x").setAttribute("aria-label", T("Done"));
    el("select-open").addEventListener("click", () => { const e = picked()[0]; if (e) { clear(); app.open(e, shown); } });
    el("select-link").addEventListener("click", copyLink);
    el("select-info").addEventListener("click", info);
    menu0("row-link", copyLink);
    menu0("row-info", info);
    const icons = { open: "open", folder: "open", link: "link", download: "download", move: "move", copy: "copy", take: "copy", over: "move", across: "copy", video: "mp4", cut: "cut", snip: "cut", beside: "beside", path: "copy", rename: "rename", clean: "clean", info: "info", delete: "delete", mp4: "mp4", mkv: "mp4", shrink: "shrink", repair: "repair", overview: "overview", doubles: "copy", all: "all", fav: "star", show: "open", with: "away" };
    for (const [k, name] of Object.entries(icons)) {
      for (const id of ["select-" + k, "row-" + k]) { const b = document.getElementById(id); if (b) b.prepend(actIcon(name)); }
    }
    for (const [id, name] of [["new-folder-button", "open"], ["upload-button", "up"], ["upload-folder-button", "up"], ["fetch-button", "download"], ["new-refresh", "fresh"],
      ["menu-add", "plus"], ["menu-theme", "sun"], ["menu-first", "flag"], ["menu-clouds", "cloud"], ["menu-transfer", "transfer"], ["menu-accounts", "people"], ["menu-second", "shield"],
      ["menu-logins", "key"], ["menu-servers", "servers"], ["menu-tasks", "tasks"], ["menu-doubles", "copy"], ["menu-shrink", "shrink"], ["menu-look", "palette"], ["menu-keys", "keys"], ["menu-about", "info"],
      ["menu-settings", "gear"], ["menu-update", "fresh"], ["menu-install", "download"], ["menu-lock", "lock"], ["menu-signout", "out"], ["menu-quit", "power"]]) el(id).prepend(actIcon(name));
    const keys = { "row-delete": T("Del"), "row-rename": "F2", "row-move": T("Ctrl+M"), "row-take": T("Ctrl+C"), "row-cut": T("Ctrl+X"), "row-overview": "V" };
    for (const [id, k] of Object.entries(keys)) el(id).append(h("kbd", { class: "menu-key", text: k }));
    el("select-download").addEventListener("click", download);
    el("select-rename").addEventListener("click", rename);
    el("select-clean").addEventListener("click", cleanNames);
    el("select-mp4").addEventListener("click", toMP4);
    el("select-shrink").addEventListener("click", shrink);
    el("select-repair").addEventListener("click", repair);
    el("select-overview").addEventListener("click", overview);
    el("select-move").addEventListener("click", () => moveOrCopy(true));
    el("select-copy").addEventListener("click", () => moveOrCopy(false));
    el("select-delete").addEventListener("click", () => remove());
    const menu = (id, fn) => el(id).addEventListener("click", fn);
    menu("row-open", () => { const e = menuEntry; hideRowMenu(); menuEntry = null; if (e) app.open(e, shown); });
    const alone = (id, fn) => menu(id, () => { const e = menuEntry; hideRowMenu(); menuEntry = null; if (e) fn(e); });
    alone("row-beside", (e) => Panes.beside("#" + new URLSearchParams({ v: inVault(e), p: e.path })));
    alone("row-path", (e) => UI.copyText(Computer.where(inVault(e), e.path)));
    alone("row-snip", (e) => app.open(e, shown, { cut: true }));
    alone("row-fav", (e) => Places.toggle(inVault(e), e.path));
    alone("row-show", (e) => Places.local("show", inVault(e), e.path));
    alone("row-with", (e) => Places.local("open", inVault(e), e.path));
    menu("row-folder", () => { const e = menuEntry; hideRowMenu(); menuEntry = null; if (e) app.openAt(e); });
    menu("row-download", download);
    menu("row-mp4", toMP4);
    menu("row-mkv", () => { const e = menuEntry; hideRowMenu(); menuEntry = null; if (e) Convert.startMKV(inVault(e), e); });
    menu("row-rename", rename);
    menu("row-clean", cleanNames);
    menu("row-shrink", shrink);
    menu("row-repair", repair);
    menu("row-overview", overview);
    menu("row-doubles", () => { const e = menuEntry; hideRowMenu(); menuEntry = null; if (e) Doubles.start(inVault(e), e.path); });
    menu("row-move", () => moveOrCopy(true));
    menu("row-copy", () => moveOrCopy(false));
    menu("row-over", () => sendTo(Panes.beyond(), true));
    menu("row-across", () => sendTo(Panes.beyond(), false));
    menu("row-take", () => Clip.take(false, targets()));
    menu("row-cut", () => Clip.take(true, targets()));
    Clip.init({
      // The marked entries, else the row under the mouse or with the focus.
      targets: () => {
        if (selected.size) return picked();
        const at = document.activeElement && document.activeElement.closest(".entry");
        const one = underMouse() || (at && listEl().contains(at) && shown.find((e) => keyOf(e) === at.dataset.path));
        return one ? [one] : [];
      },
      inVault, transfer, done: clear, vaultName: app.vaultName, active: app.active,
      folder: () => (route().vault ? { vault: route().vault, path: route().path } : null),
      upload: async (dt) => { const items = await filesOf(dt); if (items.files.length || items.dirs.length) upload(items, route().path); },
      markCut: () => {
        for (const li of listEl().querySelectorAll(".entry")) {
          const e = shown.find((x) => keyOf(x) === li.dataset.path);
          li.classList.toggle("cut", !!e && Clip.isCut(inVault(e), e.path));
        }
      },
    });
    menu("row-delete", () => remove());
    el("transfers-list").addEventListener("click", panelClick);
    // A browser hands over files only while the page is open.
    window.addEventListener("beforeunload", (ev) => {
      if (!uploading()) return;
      ev.preventDefault();
      ev.returnValue = ""; // Chrome before 119
    });
    // Back on the page (a phone, another tab): the state now, at once.
    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState === "visible" && UI.mode.change && lastJobs.some((j) => j.state === "running")) watchJobs();
    });
    el("transfers-hide").addEventListener("click", () => { asked = false; dismissed = true; el("transfers").hidden = true; });
    el("transfers-clear").addEventListener("click", async () => {
      uploads = uploads.filter((u) => u.state === "running");
      try { await post("/api/jobs/clear", {}); } catch (err) { /* shown on the next look */ }
      watchJobs();
    });

    // Files of the computer dropped anywhere on the page go into the open
    // folder (0.28: the whole window, not only the list).
    const view = document;
    const open = () => !el("folder-view").hidden && el("viewer").hidden && el("overlay").hidden;
    let depth = 0;
    view.addEventListener("dragenter", (ev) => {
      if (!UI.mode.change || !open()) return;
      if (![...ev.dataTransfer.types].includes("Files")) return;
      depth++;
      el("drop-hint").hidden = false;
    });
    view.addEventListener("drop", () => { depth = 0; }, true); // also a drop on a folder row
    view.addEventListener("dragleave", () => { depth = Math.max(0, depth - 1); if (!depth) el("drop-hint").hidden = true; });
    view.addEventListener("dragover", (ev) => {
      if (UI.mode.change && open() && [...ev.dataTransfer.types].includes("Files")) { ev.preventDefault(); ev.dataTransfer.dropEffect = "copy"; }
    });
    // With two windows an entry dropped anywhere in the other one goes into
    // the folder that is open there.
    const fromBeside = (ev) => Panes.inside && UI.mode.change && open() && !dragged && !ev.defaultPrevented && [...ev.dataTransfer.types].includes(DRAG_TYPE);
    let dark = 0; // a drag that goes on over the page around says nothing any more
    const lit = (on) => {
      clearTimeout(dark);
      el("folder-view").classList.toggle("drop-in", on);
      if (on) dark = setTimeout(lit, 600, false);
    };
    view.addEventListener("dragover", (ev) => {
      if (fromBeside(ev)) { lit(true); ev.preventDefault(); ev.dataTransfer.dropEffect = ev.ctrlKey || ev.altKey ? "copy" : "move"; }
    });
    for (const what of ["dragover", "drop"]) view.addEventListener(what, () => lit(false), true); // a row that takes it says so itself
    view.addEventListener("dragstart", () => { dragged = true; });
    view.addEventListener("dragend", () => { dragged = false; lit(false); });
    view.addEventListener("drop", (ev) => {
      if (!fromBeside(ev)) return;
      ev.preventDefault();
      dropped(ev, route().path);
    });
    view.addEventListener("drop", (ev) => {
      depth = 0;
      el("drop-hint").hidden = true;
      if (!UI.mode.change || !open() || ![...ev.dataTransfer.types].includes("Files")) return;
      ev.preventDefault();
      dropped(ev, route().path);
    });
  }

  // shiftTo: Shift with an arrow key (0.30) selects the rows from where it
  // started (the anchor, else the row the focus left) to the new row.
  function shiftTo(from, to) {
    if (!UI.mode.change) return;
    const at = (p) => shown.findIndex((e) => keyOf(e) === p);
    const j = at(to);
    if (j < 0) return;
    if (anchor < 0) anchor = at(from) >= 0 ? at(from) : j;
    const [a, b] = anchor < j ? [anchor, j] : [j, anchor];
    selected.clear();
    add(shown.slice(a, b + 1), shown[j]);
    showSelection();
  }

  // selectAll(on): the box in the head of the table.
  function selectAll(on) {
    if (on && shown.length) add(shown, picked()[0] || shown[0]); else selected.clear();
    showSelection();
  }

  // uploading: this page is handing files over just now.
  const uploading = () => uploads.some((u) => u.state === "running");

  return { hideMenu, init, follow, uploading, sendTo, count: () => selected.size, setShown, mark, selectAll, shiftTo, decorate, rowClick, dropTarget, key, clear, watchJobs, runNow, startJob, toTrash, removeFiles, showPanel, nameDialog, relabel: renderPanel, actIcon };
})();
