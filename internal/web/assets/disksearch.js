// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The search over the whole computer (0.69, the user's wish: as fast as
// "Everything"): what the search of the start page looks through, how old
// the index of the disks is, the button that compares it now, and the
// switches on the page "This computer". The index itself:
// internal/drive/diskindex.go, internal/app/diskindex.go.
"use strict";

const DiskSearch = (() => {
  const { h, el, get, post, toast } = UI;
  const WHERE = ["all", "vaults", "computer"];
  let state = null; // the last answer of the program
  let app = { search: () => {}, home: () => {} };
  let where = UI.recall("where", WHERE, "all"); // kept on this device
  let timer = 0;

  const ready = () => !!state && state.ready && Computer.allowed();
  const owner = () => !UI.mode.remote;
  const number = (n) => n.toLocaleString(I18N.lang());

  async function load() {
    if (!Computer.allowed()) { state = null; return; }
    try { [state] = await Promise.all([get("/api/disks/search"), Computer.ready()]); } catch (err) { /* what was known stays */ }
  }

  /** ids are the disks the search of the start page looks through. */
  const ids = () => (ready() && where !== "vaults" ? state.disks.filter((d) => !d.skip).map((d) => d.id) : []);
  /** vaults are those of list it looks through. */
  const vaults = (list) => (ready() && where === "computer" ? [] : list);

  const placeholder = () => (!ready() ? T("Search in all vaults") : where === "computer" ? T("Search on this computer") : where === "vaults" ? T("Search in all vaults") : T("Search in vaults and on this computer"));
  const title = () => (!ready() || where === "vaults" ? T("Found in all vaults") : where === "computer" ? T("Found on this computer") : T("Found in vaults and on this computer"));

  /** ago says how long the time at (Unix seconds) is over. */
  function ago(at) {
    const min = Math.floor((Date.now() / 1000 - at) / 60);
    if (min < 1) return T("checked just now");
    if (min < 2) return T("checked a minute ago");
    if (min < 60) return T("checked {n} minutes ago", { n: min });
    if (min < 120) return T("checked an hour ago");
    if (min < 48 * 60) return T("checked {n} hours ago", { n: Math.floor(min / 60) });
    return T("checked {n} days ago", { n: Math.floor(min / 1440) });
  }

  /** about is the line on the index, from the answers of a search (one for
      each disk) or from the state. */
  function about(list) {
    if (!list.length) return "";
    const files = list.reduce((n, x) => n + x.files, 0), old = list.every((x) => x.checked) ? Math.min(...list.map((x) => x.checked)) : 0;
    return T("Index: {n} entries", { n: number(files) }) + (old ? ", " + ago(old) : "") + (list.some((x) => x.leftOut) ? " · " + T("without system folders") : "");
  }

  /** draw puts the choice of the place and the button beside the hits. */
  function draw() {
    const box = el("home-hits-where");
    box.hidden = !ready();
    el("home-hits-title").textContent = title();
    if (box.hidden || box.contains(document.activeElement)) return;
    const pick = h("select", { "aria-label": T("Where to search") },
      [["all", T("Vaults and computer")], ["vaults", T("Only vaults")], ["computer", T("Only this computer")]].map(([v, text]) => h("option", { value: v, selected: v === where || undefined, text })));
    pick.addEventListener("change", () => { choose(pick.value); pick.blur(); app.search(); });
    box.replaceChildren(pick, where === "vaults" ? "" : h("button", { type: "button", class: "ghost", id: "disks-check", "aria-label": T("Check now"), title: T("Compares all drives with the index now."), onclick: check }, h("span", { "aria-hidden": "true", text: "⟳" }), h("span", { class: "long", text: " " + T("Check now") })));
  }

  function choose(v) {
    where = v;
    UI.remember("where", v);
    draw();
  }

  async function check() {
    try {
      state = await post("/api/disks/check", {});
      toast(T("The drives are being checked. New files show by themselves."));
      if (!el("computer-view").hidden) panel(); else app.search();
    } catch (err) { toast(T(err.msg, err.args), true); }
  }

  /** panel is the part of the page "This computer". */
  let drawn = "";
  async function panel(first) {
    clearTimeout(timer);
    const box = el("computer-search"), here = () => !el("computer-view").hidden && !el("main-view").hidden;
    if (first) { drawn = ""; await load(); }
    if (!here()) return;
    box.hidden = !state || (!owner() && !state.ready);
    if (box.hidden) return;
    const now = JSON.stringify([I18N.lang(), state.on, state.system, state.network, state.ready]);
    if (now !== drawn) {
      drawn = now;
      const windows = Computer.letters();
      const line = (key, text, hint) => h("label", { class: "check" }, h("input", { type: "checkbox", checked: state[key] || undefined, "data-key": key, onchange: set }), h("span", {}, text, hint ? h("span", { class: "hint", text: hint }) : null));
      box.replaceChildren(
        h("h3", { text: T("Search the whole computer") }),
        owner() ? line("on", T("Find files on all drives"), T("Only names, sizes and dates are read, never what is in the files. They are kept encrypted. A million files take about 100 MB of memory.")) : "",
        owner() && state.on ? line("system", windows ? T("Also Windows and installed programs") : T("Also the folders of the system")) : "",
        owner() && state.on ? line("network", T("Also network drives and the drives of clouds"), T("Reading them can take long.")) : "",
        state.on ? h("div", { class: "disk-search-line" }, h("span", { class: "muted", id: "disks-state" }),
          h("button", { type: "button", class: "ghost", id: "disks-check-here", onclick: check }, h("span", { "aria-hidden": "true", text: "⟳ " }), T("Check now")),
          state.ready ? h("button", { type: "button", class: "ghost", id: "disks-search", text: T("Search"), onclick: () => { choose("computer"); app.home(); } }) : null) : "");
    }
    const text = box.querySelector("#disks-state");
    if (text) text.textContent = state.ready ? about([state]) + (state.reading ? " · " + T("still reading …") : "") : T("It begins in a moment …");
    timer = setTimeout(async () => { if (!here()) return; if (!document.hidden) await load(); panel(); }, state.on && (state.reading || !state.ready) ? 1500 : 15000);
  }

  async function set() {
    const c = {};
    for (const key of ["on", "system", "network"]) {
      const box = el("computer-search").querySelector(`[data-key="${key}"]`);
      c[key] = box ? box.checked : state[key];
    }
    try { state = await post("/api/disks/search", c); } catch (err) { toast(T(err.msg, err.args), true); drawn = ""; }
    panel();
  }

  function init(opts) { app = opts; }

  return { init, load, ready, ids, vaults, placeholder, about, draw, panel };
})();
