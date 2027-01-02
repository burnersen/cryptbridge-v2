// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// What is searched for (0.54): the text in the field and the buttons below
// it (kind, size, date, the searches one has saved). A button is nothing but
// a word of the query (internal/drive/query.go), so what the buttons say can
// be typed as well, and a saved search is one line of text. app.js asks the
// program and shows the hits.
"use strict";

const Search = (() => {
  const { el, h, get, post, toast } = UI;

  // Made anew each time: the language can change.
  const KINDS = () => [["", T("All")], ["type:video", T("Videos")], ["type:audio", T("Music")], ["type:image", T("Pictures")], ["type:subtitle", T("Subtitles")],
    ["type:text,pdf", T("Documents")], ["type:folder", T("Folders")], ["type:empty", T("Empty folders")]];
  const SIZES = () => [["", T("Any size")], ["size:<100mb", T("Up to 100 MB")], ["size:100mb..1gb", T("100 MB to 1 GB")], ["size:1gb..5gb", T("1 to 5 GB")], ["size:>5gb", T("Over 5 GB")]];
  // Which films still need one (0.63, the user's wish), to make them all at once.
  const NO_OVERVIEW = "overview:no";
  const DATES = () => [["", T("Any date")], ["date:today", T("Today")], ["date:week", T("Last 7 days")], ["date:month", T("Last month")], ["date:year", T("Last year")]];
  const has = (list, word) => word !== "" && list.some(([w]) => w === word);

  /** split takes a query apart into the text and what the buttons say. */
  function split(q) {
    const out = { text: "", kind: "", size: "", date: "", overview: "" };
    const text = [];
    for (const word of q.trim().split(/\s+/)) {
      if (!out.kind && has(KINDS(), word)) out.kind = word;
      else if (!out.size && has(SIZES(), word)) out.size = word;
      else if (!out.date && has(DATES(), word)) out.date = word;
      else if (word === NO_OVERVIEW) out.overview = word;
      else text.push(word);
    }
    out.text = text.join(" ");
    return out;
  }
  /** join is the query of a text and the buttons. */
  const join = (s) => [s.text.trim(), s.kind, s.size, s.date, s.overview].filter(Boolean).join(" ");

  let on = { kind: "", size: "", date: "", overview: "" };
  let saved = null;  // the saved searches; null: not asked yet
  let open = false;  // the field was used: the buttons show without a search too
  let app = null;    // { search, allowed }

  const query = () => join(Object.assign({ text: el("search").value }, on));

  /** set shows the query q in the field and the buttons, without searching. */
  function set(q) {
    const s = split(q);
    on = { kind: s.kind, size: s.size, date: s.date, overview: s.overview };
    el("search").value = s.text;
    open = open && q !== "";
    draw();
  }

  function choose(what) {
    Object.assign(on, what);
    draw();
    app.search();
  }

  function chip(label, active, act, extra) {
    return h("button", Object.assign({ type: "button", class: "chip" + (active ? " on" : ""), "aria-pressed": active ? "true" : "false", text: label, onclick: act }, extra || {}));
  }
  function picker(label, list, value, act) {
    const s = h("select", { class: "chip" + (value ? " on" : ""), "aria-label": label }, list.map(([w, text]) => h("option", { value: w, selected: w === value || undefined, text })));
    s.addEventListener("change", () => act(s.value));
    return s;
  }

  function draw() {
    const bar = el("search-bar");
    const q = query();
    bar.hidden = el("search").hidden || !(open || q);
    el("search-clear").hidden = !q;
    if (bar.hidden) return;
    const at = bar.scrollLeft;
    const focused = [...bar.children].indexOf(document.activeElement);
    const list = saved || [];
    const mine = list.find((s) => s.q === q);
    bar.replaceChildren(
      ...KINDS().slice(0, 7).map(([w, text]) => chip(text, on.kind === w, () => choose({ kind: on.kind === w ? "" : w }))),
      picker(T("Size"), SIZES(), on.size, (w) => choose({ size: w })),
      picker(T("Changed"), DATES(), on.date, (w) => choose({ date: w })),
      UI.mode.change || on.overview ? chip(T("Without an overview"), !!on.overview, () => choose({ overview: on.overview ? "" : NO_OVERVIEW }), { title: T("Films without an overview") }) : "",
      ...KINDS().slice(7).map(([w, text]) => chip(text, on.kind === w, () => choose({ kind: on.kind === w ? "" : w }))),
      ...list.map((s) => chip("★ " + s.name, s === mine, () => { set(s === mine ? "" : s.q); open = true; draw(); app.search(); }, { title: s.q })),
      ...(!q ? [] : mine
        ? [chip(T("Remove from the saved"), false, () => keep(list.filter((s) => s !== mine)))]
        : [chip("☆ " + T("Save this search"), false, () => save(q))]));
    bar.scrollLeft = at;
    if (focused >= 0 && bar.children[focused]) bar.children[focused].focus({ preventScroll: true });
  }

  function save(q) {
    const label = (list, w) => { const x = list.find(([word]) => w && word === w); return x ? x[1] : ""; };
    const name = [el("search").value.trim(), label(KINDS(), on.kind), label(SIZES(), on.size), label(DATES(), on.date), on.overview ? T("Without an overview") : ""].filter(Boolean).join(", ");
    Files.nameDialog(T("Save this search"), name.slice(0, 40), T("Save"), (as) =>
      post("/api/searches", { searches: [...(saved || []), { name: as.slice(0, 40), q }] }).then(() => { saved = [...(saved || []), { name: as.slice(0, 40), q }]; draw(); }));
  }

  async function keep(list) {
    try {
      await post("/api/searches", { searches: list });
      saved = list;
      draw();
    } catch (err) { toast(T(err.msg, err.args), true); }
  }

  async function load() {
    if (saved) return;
    saved = [];
    try { saved = (await get("/api/searches")).searches; } catch (err) { saved = null; return; }
    draw();
  }

  /** show opens the buttons: the field got the focus. */
  function show() {
    if (open) return;
    open = true;
    draw();
    load();
  }

  function init(opts) {
    app = opts;
    el("search").addEventListener("focus", show);
    el("search").addEventListener("input", draw);
    // Nothing is searched for and the user goes on elsewhere: they go. Only
    // after the click (0.69): on the way down the page moved up under the
    // mouse, and a card one clicked on did not open.
    document.addEventListener("click", (ev) => {
      if (open && !query() && !ev.target.closest(".topbar") && !UI.dialogOpen()) { open = false; draw(); }
    }, true);
  }

  return { init, query, set, draw, split, join, forget: () => { saved = null; open = false; } };
})();
