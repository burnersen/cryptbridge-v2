// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// What every menu of the page has in common (0.71, the user's wish: each of
// them can be closed, and each is seen whole). A press anywhere beside an
// open menu closes it, and so does Esc, also when that press or key lands in
// the other one of two windows or in the page around them (panes.js). place
// puts a menu where all of it shows: below its button or above, first with
// its entries closer together, then in two columns where the window is low.
// A new menu gets its line in LIST, nothing else.
"use strict";

const Menus = (() => {
  const { el } = UI;
  const GAP = 8; // px left free at the edges of the window
  // The menus: how to find them, the button that opens them, how they close.
  const hide = (m) => { m.hidden = true; }, drop = (m) => m.remove();
  const LIST = [
    ["#menu", "#menu-button", hide],
    ["#row-menu", ".entry .more", () => Files.hideMenu()],
    ["#new-pop", "#new-button", hide],
    ["#places-menu", "#bar-places", drop],
    ["#above-menu", "#win-title", drop],
    [".col-menu", ".col-more", drop],
    ["#ctx-menu", ".none", drop],
  ];
  let from = null;     // what the open menu came from: gets the keys back
  let swallow = false; // the click of a press that only closed a menu

  const open = () => LIST.map(([sel, button, close]) => ({ node: document.querySelector(sel), button, close })).filter((m) => m.node && !m.node.hidden);

  // shut closes every menu of this page but the one of the button keep; true: there was one.
  function shut(keep) {
    const list = open().filter((m) => !keep || !keep.closest(m.button));
    for (const m of list) m.close(m.node);
    return list.length > 0;
  }

  // place shows node (already in the page and not hidden) whole. at: a
  // button, or { x, y } of the mouse. right: the right edges line up. On a
  // phone it is a sheet, which the style sheet places.
  function place(node, at, right) {
    from = at.getBoundingClientRect ? at : document.activeElement;
    node.classList.remove("tight", "wide");
    for (const k of ["top", "left", "right", "maxHeight"]) node.style[k] = "";
    if (Win.phone()) return;
    const [top, end] = Look.inView(), low = top + GAP, high = end - GAP, room = high - low;
    node.style.left = node.style.top = "0";
    node.style.right = "auto";
    for (const c of ["tight", "wide"]) if (node.scrollHeight + 2 > room) node.classList.add(c);
    node.style.maxHeight = Math.max(120, room) + "px"; // only a list without an end still scrolls
    const r = at.getBoundingClientRect ? at.getBoundingClientRect() : { left: at.x, right: at.x, top: at.y, bottom: at.y };
    const w = node.offsetWidth, tall = node.offsetHeight, wide = Look.fromView(document.documentElement.clientWidth) - GAP;
    const under = Look.fromRect(r.bottom) + (r.top === r.bottom ? 2 : 4), over = Look.fromRect(r.top) - tall - 4;
    const y = under + tall <= high ? under : over >= low ? over : high - tall;
    const a = Look.fromRect(r.left), b = Look.fromRect(r.right) - w;
    const x = right ? b : a + w <= wide ? a : b;
    node.style.top = Math.max(low, y) + "px";
    node.style.left = Math.max(GAP, Math.min(x, wide - w)) + "px";
  }

  // beside puts the menu behind an entry next to the menu it belongs to, or
  // over it where there is no room on either side.
  function beside(node, menu, entry) {
    const [top, end] = Look.inView(), wide = Look.fromView(document.documentElement.clientWidth) - GAP;
    const m = menu.getBoundingClientRect(), e = entry.getBoundingClientRect(), w = node.offsetWidth, tall = node.offsetHeight;
    const right = Look.fromRect(m.right) + 2, left = Look.fromRect(m.left) - w - 2;
    const fits = right + w <= wide ? right : left >= GAP ? left : null;
    let y = Look.fromRect(e.top) - 6;
    if (fits === null) y = Look.fromRect(e.bottom) + tall <= end - GAP ? Look.fromRect(e.bottom) : Look.fromRect(e.top) - tall;
    node.style.left = (fits === null ? Math.max(GAP, Math.min(Look.fromRect(e.left) + 20, wide - w)) : fits) + "px";
    node.style.top = Math.max(top + GAP, Math.min(y, end - tall - GAP)) + "px";
  }

  function init() {
    document.addEventListener("pointerdown", (ev) => {
      swallow = false;
      Panes.shut();
      const list = open(), t = ev.target;
      if (!list.length || !t.closest || t === el("sheet-back") || list.some((m) => m.node.contains(t))) return;
      // A press on a film beside the menu closes the menu, it does not start the film.
      swallow = shut(t) && ev.button === 0 && !!t.closest(".entry, .vault-card") && !t.closest("button");
    }, true);
    document.addEventListener("click", (ev) => {
      if (!swallow) return;
      swallow = false;
      ev.stopPropagation();
      ev.preventDefault();
    }, true);
    el("sheet-back").addEventListener("click", () => shut());
    document.addEventListener("keydown", (ev) => {
      if (ev.key !== "Escape") return;
      const here = shut(), there = Panes.shut();
      if (!here && !there) return;
      ev.preventDefault();
      ev.stopImmediatePropagation();
      if (here && from && from.isConnected) from.focus({ preventScroll: true });
    }, true);
  }

  return { init, place, beside, shut: () => shut() };
})();
