// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The preview pictures of the rows (0.30): a photo or a film shows a small
// picture instead of its symbol. Only rows on the screen ask (and those
// just below it), a few at a time, so a folder of a thousand films does not
// keep the program busy; a row scrolled away before its turn asks nothing.
// The pictures stay in this page's memory only (no cache of the browser on
// disk, server.go: no-store); the program keeps them sealed. With the
// pointer resting on a picture, a larger one shows beside it, for a film
// its overview (0.61, overview.js), which is made when the pointer stays.
// Appearance > Preview pictures switches them off (data-thumbs="off").
"use strict";

const Thumbs = (() => {
  const { h } = UI;
  const AT_ONCE = 4;     // rows in view asked for at once (the browser has six connections)
  const REST_AT_ONCE = 3; // the same for the rest of the list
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

  // Only what is on the screen (0.30.1, the user's wish: with thousands
  // of files the pictures of rows scrolled past must not come first). A row
  // asks while it is in view (and a little below it); a row that leaves the
  // view drops out of the queue, and its request still on its way is
  // stopped, so the program works for the rows that are seen. Rows in view
  // come from the top down.
  const inView = new Set(); // jobs whose row is in view now
  const loading = new Map(); // key -> { ctrl, boxes: Set } of requests on their way

  function watch(box) {
    if (!observer) {
      observer = new IntersectionObserver((seen) => {
        for (const s of seen) {
          const job = s.target._thumb;
          if (!job) continue;
          if (s.isIntersecting) {
            inView.add(job);
            queue.push(job);
          } else {
            inView.delete(job);
            leave(job);
          }
        }
        pump();
      }, { rootMargin: "120px 0px" });
    }
    observer.observe(box);
  }

  // leave: the row of job is out of view: out of the queue, and its request
  // stopped when no other row in view waits for the same picture.
  function leave(job) {
    const i = queue.indexOf(job);
    if (i >= 0) queue.splice(i, 1);
    const l = loading.get(job.key);
    if (!l) return;
    l.boxes.delete(job.box);
    if (![...l.boxes].some((b) => b.isConnected && inView.has(b._thumb))) l.ctrl.abort();
  }

  function done(job) {
    inView.delete(job);
    if (observer) observer.unobserve(job.box);
    job.box._thumb = null;
  }

  // A row that got no answer (the cloud had a hiccup, the program was busy)
  // is asked again after a while, longer each time. Until 0.39 it kept its
  // symbol until the page was loaded anew.
  const WAITS = [2, 5, 15, 30, 60]; // seconds
  let againTimer = 0;

  function again(job, gaveWay) {
    if (gaveWay) job.after = Date.now() + 500; // no fault: only its turn went to another row
    else if (job.tries >= WAITS.length && !inView.has(job)) job.after = Infinity; // not again until it is seen
    else job.after = Date.now() + 1000 * WAITS[Math.min(job.tries++, WAITS.length - 1)];
    clearTimeout(againTimer);
    againTimer = setTimeout(retry, 500);
  }

  // retry puts the rows in view whose wait is over back into the queue.
  function retry() {
    let next = Infinity;
    for (const job of inView) {
      if (!job.box.isConnected) { inView.delete(job); continue; }
      if (queue.includes(job) || loading.has(job.key)) continue;
      if (job.after > Date.now()) next = Math.min(next, job.after);
      else queue.push(job);
    }
    clearTimeout(againTimer);
    if (next < Infinity) againTimer = setTimeout(retry, next - Date.now() + 50);
    pump();
  }

  // When nothing in view waits any more, the rest of the folder follows by
  // itself, a few at a time, the rows nearest to the view first (the user's
  // wish: leave it alone and every row gets its picture). A row coming into
  // view stops that at once (bg requests are stopped and asked again later).
  const quietly = new Set(); // the jobs of the quiet requests on their way
  let bgTimer = 0;
  const QUIET = 800;    // ms without anything in view to do before the rest starts

  function restLater(ms) {
    clearTimeout(bgTimer);
    bgTimer = setTimeout(rest, ms === undefined ? QUIET : ms);
  }

  function rest() {
    if (!on() || running > 0 || queue.length) return;
    const mid = window.innerHeight / 2, now = Date.now();
    let wait = Infinity;
    const open = [];
    for (const box of document.querySelectorAll(".thumb:not(.has-pic)")) {
      const job = box._thumb;
      if (!job || loading.has(job.key) || inView.has(job)) continue;
      const r = box.getBoundingClientRect();
      if (!r.height) continue; // hidden (another view of the page)
      if (job.after > now) { wait = Math.min(wait, job.after - now); continue; }
      open.push({ job, d: Math.abs(r.top - mid) });
    }
    open.sort((a, b) => a.d - b.d);
    for (const { job } of open) {
      if (quietly.size >= REST_AT_ONCE) return;
      if (kept.has(job.key)) { const u = kept.get(job.key); if (u) show(job.box, u); done(job); continue; }
      if (loading.has(job.key)) continue; // the same file in another row
      quietly.add(job);
      // The next one right after, as long as nothing in view came meanwhile.
      // bg=1: the program puts it behind the rows in view of every page and
      // device, and answers 503 when it gave way; the row is asked again.
      load(job, true).finally(() => { quietly.delete(job); restLater(queue.length || running ? QUIET : 30); });
    }
    if (!quietly.size && wait < Infinity) restLater(wait + 50);
  }

  function pump() {
    // Drop what went away (a list shown anew), then the rows from the top.
    for (let i = queue.length - 1; i >= 0; i--) if (!queue[i].box.isConnected || !inView.has(queue[i])) queue.splice(i, 1);
    queue.sort((a, b) => b.box.getBoundingClientRect().top - a.box.getBoundingClientRect().top);
    // The quiet requests give way to the rows in view (unless one is for them).
    if (queue.length) {
      for (const job of quietly) {
        if (queue.some((j) => j.key === job.key)) continue;
        const l = loading.get(job.key);
        if (l) l.ctrl.abort();
      }
    }
    if (!queue.length && running === 0) restLater();
    while (running < AT_ONCE && queue.length) {
      const job = queue.pop(); // the highest row
      if (kept.has(job.key)) { const u = kept.get(job.key); if (u) show(job.box, u); done(job); continue; }
      const l = loading.get(job.key);
      if (l) { l.boxes.add(job.box); continue; } // the same picture is on its way for another row
      running++;
      load(job).finally(() => { running--; pump(); });
    }
  }

  // Back in view: what this page asked quietly while hidden is asked again
  // in front.
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) return;
    for (const l of loading.values()) l.ctrl.abort();
    for (const job of inView) { job.after = 0; if (!queue.includes(job)) queue.push(job); }
    pump();
  });

  async function load(job, quiet) {
    const l = { ctrl: new AbortController(), boxes: new Set([job.box]) };
    loading.set(job.key, l);
    let resp, blob;
    try {
      // A page in a tab nobody looks at asks only quietly too: it must not
      // hold up the rows another page or device shows (0.30.2).
      resp = await fetch(quiet || document.hidden ? job.url + "&bg=1" : job.url, { credentials: "same-origin", cache: "no-store", signal: l.ctrl.signal });
      if (resp.ok && resp.status !== 204) blob = await resp.blob();
    } catch (err) {
      resp = null; // stopped because the row left the view, or no answer now
      blob = null;
    } finally {
      loading.delete(job.key);
    }
    if (!resp || (!blob && resp.status !== 204)) {
      // The symbol stays for now. A row out of view asks again when it is seen.
      const gaveWay = l.ctrl.signal.aborted || (resp && resp.headers.get("Retry-After") === "1");
      for (const b of l.boxes) if (b._thumb && b.isConnected) again(b._thumb, gaveWay);
      return;
    }
    if (resp.status === 204) {
      remember(job.key, "");
      for (const b of l.boxes) if (b._thumb) done(b._thumb);
      return;
    }
    const url = URL.createObjectURL(blob);
    remember(job.key, url);
    // The same file may stand in several rows (a search, the start page).
    for (const b of l.boxes) {
      if (b.isConnected) show(b, url);
      if (b._thumb) done(b._thumb);
    }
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
    if (e.kind === "video") box._film = { vault, e };
    if (known) { show(box, known); return box; }
    box._thumb = { key, box, tries: 0, after: 0, url: "/api/thumb?" + new URLSearchParams({ vault, path: e.path }) };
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
    const STAY = 900; // ms more until a film without an overview gets one
    let timer = 0, asking = null;
    const hide = () => {
      clearTimeout(timer);
      if (asking) asking.abort();
      asking = null;
      if (pop) pop.hidden = true;
    };
    function place(box) {
      const r = box.getBoundingClientRect();
      const w = pop.offsetWidth, hgt = pop.offsetHeight;
      const left = Look.fromRect(r.right) + 12, top = Look.fromRect(r.top + r.height / 2) - hgt / 2;
      pop.style.left = Math.max(8, Math.min(left, Look.fromView(window.innerWidth) - w - 8)) + "px";
      pop.style.top = Math.max(8, Math.min(top, Look.fromView(window.innerHeight) - hgt - 8)) + "px";
    }
    function fill(box, src, note, shape) {
      if (!pop) { pop = h("div", { class: "thumb-pop", hidden: true }, h("img", { alt: "" }), h("small", {})); document.body.append(pop); }
      pop.classList.toggle("ov", !!shape);
      pop.style.setProperty("--shape", String(shape || 1));
      pop.firstChild.src = src;
      pop.lastChild.textContent = note;
      pop.hidden = false;
      place(box);
    }
    async function film(box, src) {
      const { vault, e } = box._film, ctl = asking = new AbortController();
      try {
        let o = await Overview.of(vault, e, null, ctl.signal);
        if (!o) {
          await new Promise((r) => { timer = setTimeout(r, STAY); });
          if (ctl.signal.aborted) return;
          fill(box, src, T("Making the overview …"));
          o = await Overview.of(vault, e, { make: true }, ctl.signal);
        }
        if (!ctl.signal.aborted && box.isConnected) fill(box, o.url, "", o.w / o.h);
      } catch (err) {
        if (!ctl.signal.aborted) fill(box, src, ""); // no overview to be had: the larger picture stays
      }
    }
    document.addEventListener("pointerover", (ev) => {
      if (ev.pointerType !== "mouse") return;
      const box = ev.target.closest && ev.target.closest(".thumb.has-pic");
      if (!box) return;
      hide();
      timer = setTimeout(() => {
        const img = box.querySelector("img");
        if (!img || !box.isConnected) return;
        fill(box, img.src, "");
        if (box._film) film(box, img.src);
      }, 350);
    });
    document.addEventListener("pointerout", (ev) => { if (ev.target.closest && ev.target.closest(".thumb")) hide(); });
    document.addEventListener("scroll", hide, { passive: true, capture: true });
    document.addEventListener("pointerdown", hide, true);
  }
  hover();

  /** clear removes the kept pictures of one folder (the program's sealed
   *  copies too), or of every vault with vault ""; sheets: the overviews of
   *  all films instead. */
  async function clear(vault, dir, sheets) {
    try {
      await UI.post("/api/thumbs/clear", { vault, path: dir || "", sheets: !!sheets });
    } catch (err) {
      UI.toast(T(err.msg || "Something went wrong.", err.args), true);
      return false;
    }
    if (sheets) { Overview.forget(); UI.toast(T("Overviews removed.")); document.dispatchEvent(new Event("cc-reload")); return true; }
    forget(vault, dir || "");
    UI.toast(T("Preview pictures removed."));
    document.dispatchEvent(new Event("cc-folders")); // app.js shows the list anew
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
    const part = (title, text, sheets) => {
      const note = h("span", { class: "hint", text: T("Reading …") });
      const button = h("button", { type: "button", class: "ghost", text });
      button.addEventListener("click", async () => {
        button.disabled = true;
        if (await clear("", "", sheets)) look();
        button.disabled = false;
      });
      return { note, node: h("div", { class: "field" }, title, h("div", { class: "thumb-store" }, button), note) };
    };
    const small = part(T("Kept preview pictures"), T("Delete all preview pictures"), false);
    const large = part(T("Kept overviews of films"), T("Delete all overviews"), true);
    const look = () => UI.get("/api/thumbs").then((r) => {
      small.note.textContent = T("Kept sealed on this computer: {size}.", { size: UI.size(r.used || 0) });
      large.note.textContent = T("Kept sealed on this computer: {size}.", { size: UI.size(r.sheets || 0) });
    }).catch(() => { small.note.textContent = large.note.textContent = ""; });
    look();
    return h("div", {}, small.node, large.node);
  }

  return { cell, forget, clear, folderItem, settingsItem };
})();
