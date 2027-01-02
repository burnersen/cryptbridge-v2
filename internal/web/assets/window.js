// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The open folder as a window (0.70, the user's wish and pictures): a frame
// that shows what is file manager and what is not, with the name of the
// folder on top, the bar of the drives, vaults and favorites under it and a
// line with what is marked and free at the bottom. On a phone the same
// window with less around it: the tools stand in its title. Also the menus
// that come from the bottom there, and the menu behind "Edit the video".
"use strict";

const Win = (() => {
  const { h, el, size } = UI;
  const AGAIN = 10000; // ms until the drives are asked for again: a stick may have come
  // look.js says what counts as a phone: one of two windows is narrow, too.
  const phone = { get matches() { return document.documentElement.classList.contains("phone"); } };
  const mouse = window.matchMedia("(hover: hover) and (pointer: fine)");
  let app = null; // { go, icon, route, vaults, vaultName, up }
  let asked = 0;
  let was = phone.matches;

  // ---------- the title ----------

  // show is called with every folder that opens; name: of its vault or drive.
  function show(name) {
    const { path } = app.route(), parts = path ? path.split("/") : [];
    el("win-name").textContent = parts.length ? parts[parts.length - 1] : name;
    el("win-where").textContent = [name, ...parts].slice(-4).join(" › ");
    place();
    bar();
    free();
    if (Computer.allowed() && Date.now() - asked > AGAIN) {
      asked = Date.now();
      Computer.load().then(() => { bar(); free(); });
    }
    Panes.named(el("win-name").textContent);
  }

  // place puts the few things that stand somewhere else on a phone there:
  // the star and "New" into the title, the count beside the path, "Select"
  // at the end of the head of the list.
  function place() {
    title();
    const small = phone.matches, slot = el("win-slot"), add = document.querySelector(".new-menu");
    // The newest star is that of the path; on a phone the one of the folder before still stands in the title.
    const star = document.querySelector("#crumbs .star") || slot.querySelector(".star");
    for (const old of slot.querySelectorAll(".star")) if (old !== star) old.remove();
    if (star) { if (small) slot.prepend(star); else el("crumbs").append(star); }
    const into = (node, parent, before) => { if (node.parentElement !== parent) parent.insertBefore(node, before || null); };
    if (small) slot.append(add); else into(add, el("folder-tools"), el("folder-tools").firstChild);
    into(el("select-button"), small ? el("win-select") : el("folder-tools"), small ? null : el("deep-label"));
    into(el("folder-info"), small ? el("win-count") : el("win-foot"), small ? null : el("win-foot").firstChild);
  }

  // ---------- the bar of the places ----------

  let drawn = "";
  function bar() {
    const { vault, path } = app.route();
    const disks = Computer.disks().filter((d) => !d.path), vaults = app.vaults();
    const now = JSON.stringify([I18N.lang(), vault, disks.map((d) => [d.id, d.name, d.space && d.space.free]), vaults.map((v) => [v.id, v.name])]);
    if (now === drawn) return;
    drawn = now;
    const button = (id, kind, text, more) => h("button", { type: "button", "data-place": id, class: id === vault ? "on" : "", "aria-current": id === vault ? "true" : undefined, title: more || text, onclick: () => { if (id !== vault || path) app.go(id, ""); } },
      app.icon(kind), h("span", { text }));
    const kinds = { stick: "stick", net: "net" };
    const list = [
      disks.map((d) => button(d.id, kinds[d.kind] || "disk", Computer.short(d), d.space ? Computer.diskName(d.id) + ", " + T("{free} free", { free: size(d.space.free) }) : Computer.diskName(d.id))),
      vaults.filter((v) => !v.plain).map((v) => button(v.id, "vault", v.name)),
      vaults.filter((v) => v.plain).map((v) => button(v.id, "dir", v.name)),
      [h("button", { type: "button", id: "bar-places", "aria-haspopup": "menu", onclick: (ev) => { ev.stopPropagation(); places(ev.currentTarget); } }, h("span", { text: "★ " + T("Favorites") }), h("span", { class: "bar-arrow", "aria-hidden": "true", text: "▾" }))],
    ].filter((x) => x.length);
    el("drive-bar").replaceChildren(...list.flatMap((x, i) => (i ? [h("i"), ...x] : x)));
    const on = el("drive-bar").querySelector(".on");
    if (on && phone.matches) el("drive-bar").scrollLeft = on.offsetLeft - 12;
  }

  // places: the favorites and the folders used last, under the button.
  function places(button) {
    const old = document.getElementById("places-menu");
    if (old) { old.remove(); return; }
    const { favorites, recent } = Places.lists();
    const item = (p, star) => h("button", { type: "button", role: "menuitem", title: p.where, "data-place": p.vault, "data-at": p.path, "data-what": "fav", onclick: () => { menu.remove(); app.go(p.vault, p.path); } },
      star ? h("span", { class: "menu-star", text: "★" }) : app.icon(p.plain ? "dir" : "vault"), h("span", { class: "menu-name" }, p.name, h("small", { text: p.where })));
    const menu = h("div", { id: "places-menu", class: "menu", role: "menu" },
      h("div", { class: "sheet-head" }, h("span", { class: "sheet-grip", "aria-hidden": "true" }), h("strong", { text: T("Favorites") })),
      favorites.length ? favorites.map((p) => item(p, true)) : h("p", { class: "menu-note", text: T("No favorites yet. The star beside the path makes one.") }),
      recent.length ? [h("div", { class: "menu-h", text: T("Used last") }), recent.map((p) => item(p, false))] : null);
    document.body.insertBefore(menu, el("sheet-back"));
    Menus.place(menu, button);
    const first = menu.querySelector("button");
    if (first) first.focus();
  }

  // above: on a phone a tap on the name of the folder shows all the folders
  // above it (0.73), the way straight there.
  function above() {
    const old = document.getElementById("above-menu");
    if (old) { old.remove(); return; }
    const { vault, path } = app.route(), parts = path ? path.split("/") : [], disk = Computer.is(vault);
    const list = [["home", T("Start page"), () => app.go("", "")]];
    if (disk) list.push(["disk", Computer.title(), () => app.go("disks", "")]);
    list.push([disk ? "disk" : (app.vaults().find((v) => v.id === vault) || {}).plain ? "dir" : "vault", app.vaultName(vault), () => app.go(vault, "")]);
    parts.forEach((name, i) => list.push(["dir", name, () => app.go(vault, parts.slice(0, i + 1).join("/"))]));
    const menu = h("div", { id: "above-menu", class: "menu", role: "menu" },
      h("div", { class: "sheet-head" }, h("span", { class: "sheet-grip", "aria-hidden": "true" }), h("strong", { text: T("Where to?") })),
      list.map(([kind, name, go], i) => {
        const here = i === list.length - 1, next = i === list.length - 2;
        return h("button", { type: "button", role: "menuitem", class: here ? "here" : "", "aria-current": here ? "true" : undefined, onclick: () => { menu.remove(); if (!here) { if (next) app.up(); else go(); } } },
          app.icon(kind), h("span", { class: "menu-name" }, name), here || next ? h("small", { text: here ? T("you are here") : T("one folder up") }) : null);
      }));
    document.body.insertBefore(menu, el("sheet-back"));
    Menus.place(menu, el("win-title"));
    menu.scrollTop = menu.scrollHeight; // the nearest ones are at the end
  }
  function title() {
    const t = el("win-title"), on = phone.matches;
    for (const [k, v] of [["role", "button"], ["tabindex", "0"], ["aria-haspopup", "menu"]]) if (on) t.setAttribute(k, v); else t.removeAttribute(k);
  }

  // ---------- the line at the bottom ----------

  // marked: the entries that are marked, with their size as far as it is known.
  function marked(list) {
    const bytes = list.reduce((sum, e) => sum + ((e.dir ? e.dirSize : e.size) || 0), 0);
    el("win-picked").textContent = !list.length ? "" : (list.length === 1 ? T("1 selected") : T("{n} selected", { n: list.length })) + (bytes ? ", " + size(bytes) : "");
    Panes.marked(list.length);
  }

  function free() {
    const { vault } = app.route();
    const sp = Computer.is(vault) ? Computer.space(vault) : Status.space(vault);
    el("win-free").textContent = sp && sp.free ? T("{free} free", { free: size(sp.free) }) : "";
  }

  // ---------- the menus ----------

  // back: on a phone a menu is a sheet, and what is behind it takes no tap.
  function back() {
    const open = [...document.querySelectorAll("body > .menu")].some((m) => !m.hidden);
    el("sheet-back").classList.toggle("on", open);
  }

  // The menu behind "Edit the video": with the mouse beside the menu, on a
  // phone its entries stand in the sheet.
  function showSub(on) {
    const sub = el("row-sub"), pop = el("row-sub-pop"), b = el("row-video");
    sub.classList.toggle("open", on);
    b.setAttribute("aria-expanded", String(on));
    if (!on || phone.matches) return;
    Menus.beside(pop, el("row-menu"), b);
  }

  // A sheet goes down with the finger.
  function drag(ev) {
    const m = ev.target.closest(".menu");
    if (!m || !phone.matches || m.scrollTop > 0 || ev.touches.length !== 1) return;
    const from = ev.touches[0].clientY;
    let by = 0;
    const move = (e) => { by = Math.max(0, e.touches[0].clientY - from); m.style.transform = by > 6 ? `translateY(${Look.fromView(by)}px)` : ""; };
    const end = () => {
      m.removeEventListener("touchmove", move);
      m.removeEventListener("touchend", end);
      m.removeEventListener("touchcancel", end);
      m.style.transform = "";
      if (by > 70) el("sheet-back").click();
    };
    m.addEventListener("touchmove", move, { passive: true });
    m.addEventListener("touchend", end);
    m.addEventListener("touchcancel", end);
  }

  function init(hooks) {
    app = hooks;
    el("win-up").addEventListener("click", app.up);
    el("win-title").addEventListener("click", () => { if (phone.matches) above(); });
    el("win-title").addEventListener("keydown", (ev) => { if (phone.matches && (ev.key === "Enter" || ev.key === " ")) { ev.preventDefault(); ev.stopPropagation(); above(); } });
    new MutationObserver(() => {
      if (phone.matches === was) return;
      was = phone.matches;
      place();
      drawn = "";
      bar();
      showSub(false);
    }).observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });
    new MutationObserver(back).observe(document.body, { childList: true }); // the menus that are made when they open
    for (const id of ["menu", "row-menu", "new-pop"]) new MutationObserver(() => { back(); if (el("row-menu").hidden) showSub(false); }).observe(el(id), { attributes: true, attributeFilter: ["hidden"] });
    document.addEventListener("touchstart", drag, { passive: true });
    el("row-video").addEventListener("click", (ev) => { ev.stopPropagation(); showSub(!el("row-sub").classList.contains("open") || (mouse.matches && !phone.matches)); });
    el("row-video").addEventListener("keydown", (ev) => { if (ev.key === "ArrowRight") { showSub(true); const b = el("row-sub-pop").querySelector("button:not([hidden])"); if (b) b.focus(); } });
    el("row-sub-pop").addEventListener("keydown", (ev) => { if (ev.key === "ArrowLeft") { showSub(false); el("row-video").focus(); } });
    el("row-menu").addEventListener("mouseover", (ev) => { if ((mouse.matches && !phone.matches) && ev.target.closest("button")) showSub(!!ev.target.closest(".sub")); });
  }

  return { init, show, place, bar, marked, free, phone: () => phone.matches };
})();
