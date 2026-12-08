// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// How a folder is shown: the order (name, date, size, type) and the view
// (list, compact table, tiles), both kept on this device. Folders always
// come first, numbers in names count as numbers ("Episode 2" before
// "Episode 10"). Plus the arrow keys of a file manager: through the rows
// of a list, through the tiles row by row.
"use strict";

const Browse = (() => {
  const { el, h, compare, remember, recall } = UI;

  const SORTS = ["name-asc", "name-desc", "date-desc", "date-asc", "size-desc", "size-asc", "type"];
  const VIEWS = ["list", "compact", "tiles"];
  // The order of "By type": folders, then what plays, then the rest.
  const KINDS = ["folder", "video", "audio", "image", "subtitle", "text", "pdf", "file"];

  let sort = recall("sort", SORTS, "name-asc");
  let view = recall("view", VIEWS, "compact");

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
      default: return byName(a, b);
    }
  }

  /** A sorted copy in the chosen order. */
  const sorted = (list) => list.slice().sort(order);

  function setSort(value) {
    if (!SORTS.includes(value)) return;
    sort = value;
    remember("sort", sort);
    el("sort-select").value = sort;
  }
  function setView(value) {
    if (!VIEWS.includes(value)) return;
    view = value;
    remember("view", view);
    el("view-select").value = view;
  }

  // The heads of the compact table: a click sorts by that column, a second
  // click turns the order round. Built like a row, so the columns line up.
  function head(redraw) {
    const col = (name, text, first, second) => {
      const on = sort === first || sort === second;
      return h("button", {
        type: "button", class: "col col-" + name + (on ? " on" : ""),
        text: text + (on ? (sort.endsWith("asc") ? " ▲" : " ▼") : ""),
        title: T("Sort by {column}", { column: text }),
        onclick: () => { setSort(sort === first ? second : first); redraw(); },
      });
    };
    // The box in the head selects every row (0.28), only where files change.
    const first = h("span", { class: "col-icon" });
    if (UI.mode.change) {
      const box = h("input", { type: "checkbox", class: "head-box", "aria-label": T("All"), tabindex: "-1" });
      box.addEventListener("click", (ev) => { ev.stopPropagation(); Files.selectAll(box.checked); });
      first.append(box);
    }
    return h("li", { class: "entry-head", "aria-hidden": "true" },
      first,
      col("name", T("Name"), "name-asc", "name-desc"),
      col("date", T("Changed"), "date-desc", "date-asc"),
      col("size", T("Size"), "size-desc", "size-asc"),
      h("span", { class: "col-more" }));
  }

  // ---------- arrow keys ----------

  // How many items stand side by side in the list of node (1 in a list,
  // the columns of the tiles).
  function columns(node) {
    const row = [...node.parentElement.children].filter((x) => x.matches("[tabindex]") && x.offsetParent !== null);
    if (!row.length) return 1;
    const top = row[0].offsetTop;
    return Math.max(1, row.filter((x) => x.offsetTop === top).length);
  }

  // step moves the focus through items with an arrow key, Home or End.
  // Returns true when it used the key.
  function step(ev, items) {
    if (ev.altKey || ev.ctrlKey || ev.metaKey || ev.shiftKey || !items.length) return false;
    const at = items.indexOf(document.activeElement);
    const cols = at >= 0 ? columns(items[at]) : 1;
    const by = { ArrowDown: cols, ArrowUp: -cols, ArrowRight: 1, ArrowLeft: -1, Home: -1e9, End: 1e9 }[ev.key];
    if (!by) return false;
    // Nothing in the list has the focus yet: start at the top (End: at the end).
    const next = at < 0 ? (by === 1e9 ? items.length - 1 : 0) : Math.max(0, Math.min(items.length - 1, at + by));
    items[next].focus();
    items[next].scrollIntoView({ block: "nearest" });
    return true;
  }

  return { sorted, setSort, setView, head, step, bySize, sort: () => sort, view: () => view };
})();
