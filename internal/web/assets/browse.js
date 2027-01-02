// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// How a folder is shown (0.30: one view, the table, as in a file manager):
// the order (name, type, date, size, by a click on the head of a column),
// the width of the columns (dragged at their edge) and which of them show,
// all kept on this device. Folders come first, numbers in names count as
// numbers ("Episode 2" before "Episode 10"). Plus the arrow keys of a
// file manager through the rows.
"use strict";

const Browse = (() => {
  const { h, compare, remember, recall } = UI;

  const SORTS = ["name-asc", "name-desc", "date-desc", "date-asc", "size-desc", "size-asc", "type", "type-desc"];
  // The order of "By type": folders, then what plays, then the rest.
  const KINDS = ["folder", "video", "audio", "image", "subtitle", "text", "pdf", "file"];

  // The columns beside the name: their width in CSS pixels, the least and
  // the most a drag gives them.
  const COLS = {
    type: { def: 70, min: 44, max: 220 },
    date: { def: 168, min: 90, max: 260 },
    size: { def: 84, min: 60, max: 200 },
  };

  let sort = recall("sort", SORTS, "name-asc");
  let cols = readCols();

  const byName = (a, b) => compare(a.name, b.name);
  const when = (e) => Date.parse(e.modified) || 0;
  const ext = (e) => (e.dir || e.name.lastIndexOf(".") < 1 ? "" : e.name.slice(e.name.lastIndexOf(".") + 1).toLowerCase());
  const kindAt = (e) => { const i = KINDS.indexOf(e.dir ? "folder" : e.kind); return i < 0 ? KINDS.length : i; };

  // The size of a folder is known once the server counted it (dirSize,
  // app.js askSizes); until then it sorts as the smallest.
  const sizeOf = (e) => (e.dir ? (e.dirSize ?? -1) : (e.size || 0));
  // Folders on top (the standard) or among the files (Appearance, 0.28.2).
  const foldersMixed = () => document.documentElement.dataset.folders === "mixed";
  const bySize = () => sort === "size-desc" || sort === "size-asc";

  function order(a, b) {
    if (!foldersMixed() && !!a.dir !== !!b.dir) return a.dir ? -1 : 1;
    switch (sort) {
      case "name-desc": return byName(b, a);
      case "date-desc": return when(b) - when(a) || byName(a, b);
      case "date-asc": return when(a) - when(b) || byName(a, b);
      case "size-desc": return sizeOf(b) - sizeOf(a) || byName(a, b);
      case "size-asc": return sizeOf(a) - sizeOf(b) || byName(a, b);
      case "type": return kindAt(a) - kindAt(b) || compare(ext(a), ext(b)) || byName(a, b);
      case "type-desc": return kindAt(b) - kindAt(a) || compare(ext(b), ext(a)) || byName(a, b);
      default: return byName(a, b);
    }
  }

  /** A sorted copy in the chosen order. */
  const sorted = (list) => list.slice().sort(order);

  function setSort(value) {
    if (!SORTS.includes(value)) return;
    sort = value;
    remember("sort", sort);
  }

  /** The text of the type column: the ending in capitals, "Folder" for a folder. */
  const typeOf = (e) => (e.dir ? T("Folder") : ext(e).toUpperCase() || "-");

  // ---------- columns: width and which show (kept on this device) ----------

  function readCols() {
    const out = { w: {}, hide: [] };
    let raw = null;
    try { raw = JSON.parse(localStorage.getItem("cc.cols") || "null"); } catch (err) { raw = null; }
    for (const [name, c] of Object.entries(COLS)) {
      const w = raw && raw.w ? Number(raw.w[name]) : NaN;
      out.w[name] = Number.isFinite(w) ? Math.max(c.min, Math.min(c.max, Math.round(w))) : c.def;
    }
    if (raw && Array.isArray(raw.hide)) out.hide = raw.hide.filter((n) => COLS[n]);
    return out;
  }
  function saveCols() { remember("cols", JSON.stringify(cols)); }

  // applyCols hands the widths to the style sheet (--w-type ...): every
  // table of the page (folder, hits of the start page) and its head share them.
  function applyCols() {
    const root = document.documentElement;
    for (const name of Object.keys(COLS)) {
      root.style.setProperty("--w-" + name, cols.hide.includes(name) ? "0px" : cols.w[name] + "px");
    }
    root.dataset.colsHide = cols.hide.join(" ");
  }

  function showCol(name, on) {
    cols.hide = cols.hide.filter((n) => n !== name);
    if (!on) cols.hide.push(name);
    saveCols();
    applyCols();
  }

  // A drag at the left edge of a column makes it wider (to the left) or
  // narrower; the name takes what is left. Pointer events: mouse, pen and
  // finger alike. A double click gives the column its standard width.
  function grip(name) {
    const g = h("span", { class: "col-grip", title: T("Drag to change the width") });
    g.addEventListener("click", (ev) => ev.stopPropagation());
    g.addEventListener("dblclick", (ev) => { ev.stopPropagation(); cols.w[name] = COLS[name].def; saveCols(); applyCols(); });
    g.addEventListener("pointerdown", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      g.setPointerCapture(ev.pointerId);
      const x0 = Look.fromView(ev.clientX), w0 = cols.w[name];
      document.documentElement.classList.add("col-resizing");
      const move = (m) => {
        const c = COLS[name];
        cols.w[name] = Math.max(c.min, Math.min(c.max, Math.round(w0 + x0 - Look.fromView(m.clientX))));
        applyCols();
      };
      const up = () => {
        g.removeEventListener("pointermove", move);
        g.removeEventListener("pointerup", up);
        g.removeEventListener("pointercancel", up);
        document.documentElement.classList.remove("col-resizing");
        saveCols();
      };
      g.addEventListener("pointermove", move);
      g.addEventListener("pointerup", up);
      g.addEventListener("pointercancel", up);
    });
    return g;
  }

  // The menu of the columns: which show beside the name.
  function colMenu(button, extra) {
    const old = document.querySelector(".col-menu");
    if (old) { old.remove(); return; }
    const labels = { type: T("Type"), date: T("Changed"), size: T("Size") };
    const menu = h("div", { class: "menu col-menu", role: "menu" },
      h("div", { class: "col-menu-title", text: T("Columns") }),
      Object.keys(COLS).map((name) => {
        const box = h("input", { type: "checkbox", checked: !cols.hide.includes(name) || undefined });
        box.addEventListener("change", () => showCol(name, box.checked));
        return h("label", { class: "check" }, box, h("span", { text: labels[name] }));
      }),
      h("button", { type: "button", class: "link", text: T("Standard widths"), onclick: () => {
        for (const [name, c] of Object.entries(COLS)) cols.w[name] = c.def;
        cols.hide = [];
        saveCols();
        applyCols();
        menu.remove();
      } }),
      extra ? extra() : null);
    document.body.insertBefore(menu, document.getElementById("sheet-back"));
    Menus.place(menu, button, !!button.getBoundingClientRect);
  }

  // The head of the table: a click sorts by that column, a second click
  // turns the order round. Built like a row, so the columns line up.
  let lastExtra = null; // what the head shown last adds to the menu of the columns
  function head(redraw, extra) {
    lastExtra = extra;
    const col = (name, text, first, second) => {
      const on = sort === first || sort === second;
      const b = h("button", {
        type: "button", class: "col col-" + name + (on ? " on" : ""),
        title: T("Sort by {column}", { column: text }),
        onclick: () => { setSort(sort === first ? second : first); redraw(); },
      }, h("span", { class: "col-text", text }), on ? h("span", { class: "col-arrow", text: sort === first ? (first.endsWith("desc") ? "▼" : "▲") : (second.endsWith("desc") ? "▼" : "▲") }) : null);
      if (COLS[name]) b.prepend(grip(name));
      return b;
    };
    // The box in the head selects every row (0.28), only where files change.
    const first = h("span", { class: "col-icon" });
    if (UI.mode.change) {
      const box = h("input", { type: "checkbox", class: "head-box", "aria-label": T("All"), tabindex: "-1" });
      box.addEventListener("click", (ev) => { ev.stopPropagation(); Files.selectAll(box.checked); });
      first.append(box);
    }
    const more = h("button", { type: "button", class: "col col-more", title: T("Columns"), "aria-label": T("Columns"), text: "⋮" });
    more.addEventListener("click", (ev) => { ev.stopPropagation(); colMenu(more, extra); });
    return h("div", { class: "entry-head", role: "row" },
      first,
      col("name", T("Name"), "name-asc", "name-desc"),
      col("type", T("Type"), "type", "type-desc"),
      col("date", T("Changed"), "date-desc", "date-asc"),
      col("size", T("Size"), "size-desc", "size-asc"),
      h("span", { class: "col-cell-more" }, more));
  }

  // ---------- arrow keys ----------

  // step moves the focus through the rows with an arrow key, Page Up and
  // Down, Home or End. Returns the row it went to, or null.
  function step(ev, items) {
    if (ev.altKey || ev.ctrlKey || ev.metaKey || !items.length) return null;
    const page = Math.max(1, Math.floor(window.innerHeight / ((items[0].offsetHeight || 32) * (Look.scale() / 100))) - 4);
    const by = { ArrowDown: 1, ArrowUp: -1, PageDown: page, PageUp: -page, Home: -1e9, End: 1e9 }[ev.key];
    if (!by) return null;
    const at = items.indexOf(document.activeElement);
    // Nothing in the list has the focus yet: start at the top (End: at the end).
    const next = at < 0 ? (by === 1e9 ? items.length - 1 : 0) : Math.max(0, Math.min(items.length - 1, at + by));
    items[next].focus();
    items[next].scrollIntoView({ block: "nearest" });
    return items[next];
  }

  applyCols();
  return { sorted, setSort, head, colMenu: (at) => colMenu(at, lastExtra), step, bySize, typeOf, sort: () => sort };
})();
