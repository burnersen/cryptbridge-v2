// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// The preview pictures of the rows (0.30): a photo or a film shows a small
// picture instead of its symbol. Only rows on the screen ask (and those
// just below it), three at a time, so a folder of a thousand films does not
// keep the program busy; a row scrolled away before its turn asks nothing.
// The pictures stay in this page's memory only (no cache of the browser on
// disk, server.go: no-store); the program keeps them sealed. With the
// pointer resting on a picture, a larger one shows beside it.
// Appearance > Preview pictures switches them off (data-thumbs="off").
"use strict";

const Thumbs = (() => {
  const { h } = UI;
  const AT_ONCE = 3;
  const MAX_KEPT = 1500; // pictures kept in memory (object URLs), the oldest go

  const kept = new Map(); // key -> object URL, or "" when there is none
  const queue = [];       // { key, url, box }
  let running = 0;
  let observer = null;
  let pop = null;

  const on = () => document.documentElement.dataset.thumbs !== "off";
  const wanted = (e) => !e.dir && (e.kind === "video" || e.kind === "image");
  const keyOf = (vault, e) => vault + "\u0000" + e.path + "\u0000" + e.size + "\u0000" + e.modified;

  function remember(key, url) {
    kept.set(key, url);
    if (kept.size <= MAX_KEPT) return;
    for (const [k, u] of kept) {
      if (kept.size <= MAX_KEPT * 0.9) break;
      if (document.querySelector('img[src="' + CSS.escape(u) + '"]')) continue; // still on the page
      if (u) URL.revokeObjectURL(u);
      kept.delete(k);
    }
  }

  function show(box, url) {
    const img = h("img", { src: url, alt: "", draggable: "false", decoding: "async" });
    box.replaceChildren(img);
    box.classList.add("has-pic");
  }

  function watch(box) {
    if (!observer) {
      observer = new IntersectionObserver((seen) => {
        for (const s of seen) {
          if (!s.isIntersecting) continue;
          observer.unobserve(s.target);
          const job = s.target._thumb;
          if (job) { queue.push(job); pump(); }
        }
      }, { rootMargin: "300px 0px" });
    }
    observer.observe(box);
  }

  async function pump() {
    while (running < AT_ONCE && queue.length) {
      // The newest wish first: the rows just scrolled to.
      const job = queue.pop();
      if (!job.box.isConnected) continue;
      if (kept.has(job.key)) { const u = kept.get(job.key); if (u) show(job.box, u); continue; }
      running++;
      load(job).finally(() => { running--; pump(); });
    }
  }

  async function load(job) {
    let resp;
    try {
      resp = await fetch(job.url, { credentials: "same-origin", cache: "no-store" });
    } catch (err) {
      return; // the program does not answer now: the symbol stays, the next look asks again
    }
    if (resp.status === 204) { remember(job.key, ""); return; }
    if (!resp.ok) return;
    const url = URL.createObjectURL(await resp.blob());
    remember(job.key, url);
    // The same file may stand in several rows (a search, the start page).
    if (job.box.isConnected) show(job.box, url);
  }

  /**
   * cell gives what stands first in the row of e: its preview picture when
   * there is one (the symbol until it came), else the symbol itself.
   */
  function cell(vault, e, symbol) {
    if (!on() || !wanted(e) || !vault) return symbol;
    const key = keyOf(vault, e);
    const known = kept.get(key);
    if (known === "") return symbol;
    const box = h("span", { class: "thumb", "aria-hidden": "true" }, symbol);
    if (known) { show(box, known); return box; }
    box._thumb = { key, box, url: "/api/thumb?" + new URLSearchParams({ vault, path: e.path }) };
    watch(box);
    return box;
  }

  /** forget drops what is kept of a folder (or everything), so it is asked again. */
  function forget(vault, dir) {
    for (const [k, u] of kept) {
      const [v, p] = k.split("\u0000");
      const parent = p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "";
      if (!vault || (v === vault && parent === dir)) {
        if (u) URL.revokeObjectURL(u);
        kept.delete(k);
      }
    }
  }

  // The larger picture while the pointer rests on a small one (a computer
  // with a mouse; a finger opens the file instead).
  function hover() {
    let timer = 0;
    const hide = () => { clearTimeout(timer); if (pop) pop.hidden = true; };
    document.addEventListener("pointerover", (ev) => {
      if (ev.pointerType !== "mouse") return;
      const box = ev.target.closest && ev.target.closest(".thumb.has-pic");
      if (!box) return;
      clearTimeout(timer);
      timer = setTimeout(() => {
        const img = box.querySelector("img");
        if (!img || !box.isConnected) return;
        if (!pop) { pop = h("div", { class: "thumb-pop", hidden: true }, h("img", { alt: "" })); document.body.append(pop); }
        pop.firstChild.src = img.src;
        pop.hidden = false;
        const r = box.getBoundingClientRect();
        const w = pop.offsetWidth, hgt = pop.offsetHeight;
        const left = Look.fromRect(r.right) + 12, top = Look.fromRect(r.top + r.height / 2) - hgt / 2;
        pop.style.left = Math.min(left, Look.fromView(window.innerWidth) - w - 8) + "px";
        pop.style.top = Math.max(8, Math.min(top, Look.fromView(window.innerHeight) - hgt - 8)) + "px";
      }, 350);
    });
    document.addEventListener("pointerout", (ev) => { if (ev.target.closest && ev.target.closest(".thumb")) hide(); });
    document.addEventListener("scroll", hide, { passive: true, capture: true });
    document.addEventListener("pointerdown", hide, true);
  }
  hover();

  /** clear removes the kept pictures of one folder (the program's sealed
   *  copies too), or of every vault with vault "". */
  async function clear(vault, dir) {
    try {
      await UI.post("/api/thumbs/clear", { vault, path: dir || "" });
    } catch (err) {
      UI.toast(T(err.msg || "Something went wrong.", err.args), true);
      return false;
    }
    forget(vault, dir || "");
    UI.toast(T("Preview pictures removed."));
    document.dispatchEvent(new Event("cb2-folders")); // app.js shows the list anew
    return true;
  }

  /** folderItem: the entry of the column menu for the open folder. */
  function folderItem(vault, dir) {
    if (!on() || !UI.mode.change || !vault) return null;
    return h("button", { type: "button", class: "link", text: T("Make the preview pictures of this folder anew"),
      onclick: () => { document.querySelector(".col-menu")?.remove(); clear(vault, dir); } });
  }

  /** settingsItem: Appearance shows the space of all preview pictures and
   *  the button that deletes them (the owner only). */
  function settingsItem() {
    if (UI.mode.remote) return null;
    const note = h("span", { class: "hint", text: T("Reading …") });
    const button = h("button", { type: "button", class: "ghost", text: T("Delete all preview pictures") });
    const look = () => UI.get("/api/thumbs").then((r) => {
      note.textContent = T("Kept sealed on this computer: {size}.", { size: UI.size(r.used || 0) });
    }).catch(() => { note.textContent = ""; });
    button.addEventListener("click", async () => {
      button.disabled = true;
      if (await clear("", "")) look();
      button.disabled = false;
    });
    look();
    return h("div", { class: "field" }, T("Kept preview pictures"), h("div", { class: "thumb-store" }, button), note);
  }

  return { cell, forget, clear, folderItem, settingsItem };
})();
