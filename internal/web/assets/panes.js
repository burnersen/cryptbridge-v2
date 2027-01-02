// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Two windows side by side (0.70, the user's wish), only after a click and
// only where there is room. Each window is this page once more in a frame
// (/?pane=left#v=...), so everything that works in one folder works in both:
// keys, menus, dragging, the search, the reports of changes. This file is
// both sides: the page around them (titles, the buttons in the middle, one
// search field, the running tasks) and, inside a frame, what it tells that
// page. The address of the page around keeps both folders, so a reload and
// "Back" bring them back.
"use strict";

const Panes = (() => {
  const { h, el, toast } = UI;
  const SIDES = ["left", "right"];
  const ROOM = 1000; // px of the window, in the pixels of the style sheet
  const other = (side) => (side === "left" ? "right" : "left");
  const ICON = { copy: "M7 7V4h9v11h-3M4 7h9v13H4zM17 12h5M20 9l3 3-3 3", move: "M12 15v5H3V4h9v5M8 12h13M17 8l4 4-4 4", swap: "M4 8h15l-4-4M20 16H5l4 4", same: "M3 19V5h6l2 3h10v11zM8.5 12h7M8.5 15h7" };
  let app = null;  // what this page lends the others: { go, route, reload, render, sendTo, search, focusList, uploading, locked, rows }
  let now = null;  // around: { frames, caps, mid, active, marked }

  // ---------- inside a frame ----------

  const inside = document.documentElement.classList.contains("pane");
  const mine = inside ? new URLSearchParams(location.search).get("pane") : "";
  // around: the page around this frame; null when it is gone just now.
  const around = () => { try { return inside && window.parent !== window ? window.parent.ccPanes : null; } catch (err) { return null; } };
  const tell = (what, ...args) => { const p = around(); if (p && p[what]) return p[what](mine, ...args); return undefined; };

  // ---------- the page around ----------

  const api = (side) => { try { return now && now.frames[side].contentWindow.ccPanes || null; } catch (err) { return null; } };
  const hashOf = (side) => { try { return now.frames[side].contentWindow.location.hash; } catch (err) { return ""; } };
  const room = () => !inside && !document.documentElement.classList.contains("phone") && Look.fromView(window.innerWidth) >= ROOM && window.matchMedia("(hover: hover)").matches;
  const address = (l, r) => "#" + new URLSearchParams({ two: "1", l: l.slice(1), r: r.slice(1) });

  // read gives both addresses when the address asks for two windows.
  function read() {
    const q = new URLSearchParams(location.hash.slice(1));
    return q.get("two") ? { l: "#" + (q.get("l") || ""), r: "#" + (q.get("r") || "") } : null;
  }

  function icon(d) {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg"), p = document.createElementNS("http://www.w3.org/2000/svg", "path");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("aria-hidden", "true");
    p.setAttribute("d", d);
    svg.append(p);
    return svg;
  }

  function open() {
    if (!room()) { toast(T("Two windows need a wider screen.")); return; }
    location.hash = address(location.hash || "#", location.hash || "#");
  }

  // show puts both windows there, or moves those that are there.
  function show(to) {
    if (now) {
      for (const [side, hash] of [["left", to.l], ["right", to.r]]) if ((hashOf(side) || "#") !== hash) send(side, hash);
      return;
    }
    now = { frames: {}, caps: {}, names: {}, marked: { left: 0, right: 0 }, active: "left" };
    const pane = (side, hash) => {
      const f = h("iframe", { title: side === "left" ? T("Left window") : T("Right window"), src: "/?pane=" + side + hash, allow: "fullscreen; picture-in-picture; autoplay; clipboard-write; clipboard-read" });
      const name = h("strong");
      const cap = h("div", { class: "pane-cap", onclick: () => focus(side) }, name);
      if (side === "right") cap.append(h("button", { type: "button", class: "win-two", id: "win-one", onclick: (ev) => { ev.stopPropagation(); close(); } }, icon("M3 4h18v16H3z"), h("span", { text: T("One window") })));
      now.frames[side] = f;
      now.caps[side] = cap;
      now.names[side] = name;
      return h("section", { class: "pane-box", "data-side": side }, cap, f);
    };
    // Symbols only (0.71, the user's wish); what they do is said by the mouse.
    const mid = (what, title, act) => h("button", { type: "button", id: "mid-" + what, title, "aria-label": title, onclick: act }, icon(ICON[what]));
    el("two").replaceChildren(pane("left", to.l), h("div", { class: "pane-mid", role: "toolbar", "aria-label": T("Between the windows") },
      mid("copy", T("Copy what is marked into the other window"), () => across(false)),
      mid("move", T("Move what is marked into the other window"), () => across(true)),
      mid("swap", T("Swap the two windows"), swap),
      mid("same", T("Open the folder of this window in the other one, too"), () => { send(other(now.active), hashOf(now.active) || "#"); focus(now.active); })), pane("right", to.r));
    document.documentElement.classList.add("two-open");
    el("two").hidden = false;
    el("two-search").hidden = false;
    paint();
  }

  // leave takes both away; the address says what comes then.
  function leave() {
    if (!now) return;
    now = null;
    el("two").hidden = true;
    el("two").replaceChildren();
    el("two-search").hidden = true;
    el("two-search").value = "";
    document.documentElement.classList.remove("two-open");
  }

  function close() {
    if (SIDES.some((s) => { const a = api(s); return a && a.busy(); })) { toast(T("Files are still being handed over. Wait until they are there."), true); return; }
    location.hash = hashOf(now.active) || "#";
  }

  const send = (side, hash) => { const a = api(side); if (a) a.to(hash); };
  function swap() { const l = hashOf("left") || "#", r = hashOf("right") || "#"; send("left", r); send("right", l); focus(now.active); }

  async function across(moving) {
    const a = api(now.active), b = api(other(now.active));
    if (!a || !b) return;
    const to = b.route();
    if (!a.count()) { toast(T("Mark files or folders first, then they go into the other window.")); return; }
    if (!to.vault) { toast(T("Open a folder in the other window first.")); return; }
    await a.sendTo(to, moving);
    focus(now.active);
  }

  function paint() {
    for (const side of SIDES) now.caps[side].parentElement.classList.toggle("on", side === now.active);
    el("two").classList.toggle("from-right", now.active === "right");
    for (const id of ["mid-copy", "mid-move"]) el(id).classList.toggle("ready", now.marked[now.active] > 0);
    const a = api(now.active);
    el("two-search").placeholder = (a && a.hint && a.hint()) || T("Search in this window");
    if (document.activeElement !== el("two-search")) el("two-search").value = a && a.searched ? a.searched() : "";
    document.title = (now.names[now.active].textContent || "CryptCentral") + " · CryptCentral";
  }

  function focus(side) {
    now.active = side;
    paint();
    now.frames[side].contentWindow.focus();
  }
  // beside opens an address in the other window, or makes it the second one.
  function beside(hash) {
    if (inside) tell("put", hash); else location.hash = address(location.hash || "#", hash);
  }
  // step goes to a window with the keys: they work in its list at once.
  function step(side) {
    focus(side);
    const a = api(side);
    if (a) a.keys();
  }

  // What the frames tell the page around.
  const heard = {
    active: (side) => { if (now && now.active !== side) { now.active = side; paint(); } },
    moved: (side, name) => {
      if (!now) return;
      now.names[side].textContent = name || T("Start page");
      history.replaceState(history.state, "", location.pathname + address(hashOf("left") || "#", hashOf("right") || "#"));
      paint();
    },
    marks: (side, n) => { if (now) { now.marked[side] = n; paint(); } },
    // A film or a picture takes the whole window, not one half of it.
    full: (side, on) => { if (now) { now.frames[side].classList.toggle("full", on); document.documentElement.classList.toggle("pane-full", on); } },
    jobs: (side, id) => app.jobs(id),
    panel: () => app.panel(),
    locked: () => app.locked(),
    find: () => el("two-search").focus(),
    step: (side) => step(other(side)),
    put: (side, hash) => send(other(side), hash),
    // A press or Esc in one window closes the menus of all three pages.
    shut: (side) => { const b = api(other(side)), here = Menus.shut(); return !!(b && b.shut()) || here; },
    // The folder in the other window, for the menu of a row.
    beyond: (side) => { const b = api(other(side)); const r = b && b.route(); return r && r.vault ? r : null; },
  };

  // ---------- both ----------

  function init(hooks) {
    app = hooks;
    // For the other side: the page around, or what is in a frame.
    window.ccPanes = inside ? {
      route: () => app.route(),
      to: (hash) => { if ((location.hash || "#") === hash) app.reload(); else location.hash = hash; },
      count: () => app.count(),
      sendTo: (to, moving) => app.sendTo(to, moving),
      busy: () => app.uploading(),
      search: (q) => app.search(q),
      searched: () => el("search").value,
      list: () => app.focusList(),
      keys: () => { if (document.activeElement === document.body) app.focusList(); },
      shut: () => Menus.shut(),
      reload: () => app.reload(),
      ended: (job) => Overview.ended(job),
      hint: () => el("search").placeholder,
    } : heard;
    if (inside) {
      for (const what of ["pointerdown", "focusin", "keydown"]) document.addEventListener(what, () => tell("active"), true);
      window.addEventListener("focus", () => tell("active"));
      new MutationObserver(() => tell("full", !el("viewer").hidden)).observe(el("viewer"), { attributes: true, attributeFilter: ["hidden"] });
      // The buttons of a search stand in the window they belong to.
      el("main-view").prepend(el("search-bar"));
      return;
    }
    el("win-two").addEventListener("click", open);
    const fit = () => {
      el("win-two").hidden = !room();
      if (now && !room() && !document.fullscreenElement) close(); // the window became too narrow for two
    };
    window.addEventListener("resize", fit);
    fit();
    const q = el("two-search");
    q.addEventListener("input", () => { const a = now && api(now.active); if (a) a.search(q.value); });
    q.addEventListener("keydown", (ev) => {
      if (!now) return;
      if (ev.key === "Escape" && q.value) { ev.stopPropagation(); q.value = ""; const a = api(now.active); if (a) a.search(""); }
      if (ev.key === "ArrowDown" || ev.key === "Enter") { ev.preventDefault(); focus(now.active); const a = api(now.active); if (a) a.list(); }
    });
  }

  return {
    init, inside, read, show, leave, open,
    on: () => !!now,
    // named, marked: the open folder of this page changed.
    named: (name) => tell("moved", name),
    marked: (n) => tell("marks", n),
    jobs: (id) => tell("jobs", id),
    ended: (job) => { if (now) for (const s of SIDES) { const a = api(s); if (a) a.ended(job); } },
    panel: () => tell("panel"),
    locked: () => tell("locked"),
    find: () => tell("find"),
    step: () => { if (inside) tell("step"); else if (now) step(document.activeElement === el("two-search") ? now.active : other(now.active)); },
    // takesTab: Tab in the page around goes to a window, but not from its buttons.
    takesTab: (t) => !!now && (t === document.body || t === el("two-search")),
    shut: () => { if (inside) return !!tell("shut"); let was = false; if (now) for (const s of SIDES) { const a = api(s); if (a && a.shut()) was = true; } return was; },
    // beside(): is there a place for another window? beside(hash): open it there.
    beside: (hash) => (hash ? beside(hash) : inside || room()),
    beyond: () => tell("beyond") || null,
    reload: () => { for (const s of SIDES) { const a = api(s); if (a) a.reload(); } },
    again: () => { if (now) for (const s of SIDES) now.frames[s].contentWindow.location.reload(); },
    route: () => { const a = now && api(now.active); return a ? a.route() : null; },
  };
})();
