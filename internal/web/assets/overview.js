// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The overviews of films (0.61, the user's wish): one picture with moments
// of the whole film in a grid. Drawn by the program
// (internal/server/overview.go). This file is the page's side: the window
// that shows the one of a film, where a tap on a moment starts the film
// there; the window that makes them, with a preview that follows every
// click; the picture beside the pointer (thumbs.js asks) and the rows of
// the job in the panel of the running tasks.
"use strict";

const Overview = (() => {
  const { h, get, post, toast, openDialog, closeDialog, busy, size, clock, showError } = UI;
  const MAX_KEPT = 40; // pictures of this page, in memory only

  // ---------- fetching one ----------

  const kept = new Map(); // key -> { url, blob, w, h, cells, lines }
  const keyOf = (vault, e) => [vault, e.path, e.size, e.modified].join("\u0000");

  function unpack(res) {
    const raw = atob(res.image), bytes = new Uint8Array(raw.length);
    for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i);
    const blob = new Blob([bytes], { type: "image/webp" });
    return { url: URL.createObjectURL(blob), blob, stamp: res.stamp || "", w: res.w, h: res.h, cells: res.cells || [], lines: res.lines || [] };
  }

  function keep(key, o) {
    const old = kept.get(key);
    if (old) URL.revokeObjectURL(old.url);
    kept.delete(key);
    kept.set(key, o);
    for (const [k, x] of kept) {
      if (kept.size <= MAX_KEPT) break;
      URL.revokeObjectURL(x.url);
      kept.delete(k);
    }
    return o;
  }

  /** forget drops what this page keeps, so it is asked for again. */
  function forget() {
    for (const o of kept.values()) URL.revokeObjectURL(o.url);
    kept.clear();
  }

  /** of gives the overview of a film; null: there is none. how: make it
   *  when there is none, anew also when there is one. The program is always
   *  asked whether the one kept here is still the one: another page or a job
   *  may have made it with another grid. */
  async function of(vault, e, how, signal) {
    const key = keyOf(vault, e), mine = kept.get(key);
    const res = await post("/api/overview", Object.assign({ vault, path: e.path, lang: I18N.lang(), have: mine ? mine.stamp : "" }, how), signal);
    if (res.same && kept.get(key) === mine) {
      kept.delete(key);
      kept.set(key, mine); // looked at last, so it goes last
      return mine;
    }
    if (res.same) return of(vault, e, how, signal); // dropped meanwhile
    if (res.none) return null;
    document.dispatchEvent(new CustomEvent("cc-overview", { detail: { vault, path: e.path } })); // the dot in its row (app.js)
    return keep(key, unpack(res));
  }

  // ---------- the picture with its moments ----------

  // picture shows an overview as it is, every moment a button.
  function picture(o, onpick, long) {
    const box = h("div", { class: "ov-pic" }, h("img", { src: o.url, alt: T("Overview"), width: o.w, height: o.h, draggable: "false" }));
    box.style.setProperty("--shape", String(o.w / o.h));
    if (!onpick) return box;
    for (const c of o.cells) {
      const at = long(c.at);
      const b = h("button", { type: "button", class: "ov-at", title: T("Play from {time}", { time: at }), "aria-label": T("Play from {time}", { time: at }), onclick: () => onpick(c.at) });
      b.style.left = 100 * c.x / o.w + "%";
      b.style.top = 100 * c.y / o.h + "%";
      b.style.width = 100 * c.w / o.w + "%";
      b.style.height = 100 * c.h / o.h + "%";
      box.append(b);
    }
    return box;
  }

  // cutOut gives the box img the moment c of the overview o as its picture.
  const pct = (at, part, whole) => (whole > part ? 100 * at / (whole - part) : 0) + "%";
  function cutOut(img, o, c) {
    img.style.aspectRatio = c.w + " / " + c.h;
    img.style.backgroundImage = "url(\"" + o.url + "\")";
    img.style.backgroundSize = 100 * o.w / c.w + "% " + 100 * o.h / c.h + "%";
    img.style.backgroundPosition = pct(c.x, c.w, o.w) + " " + pct(c.y, c.h, o.h);
    return img;
  }

  // tiles shows the same on a phone, with times one can read and the facts as
  // text: in the grid that was chosen (0.62.1; before, always two side by
  // side, so another grid seemed to do nothing), or large, by choice.
  function tiles(o, onpick, long) {
    const cols = o.cells.filter((c) => c.y === o.cells[0].y).length;
    const grid = h("div", { class: "ov-tiles" });
    grid.style.setProperty("--cols", String(cols));
    const size = h("div", { class: "seg ov-size", hidden: cols <= 2 });
    const way = (large) => {
      grid.classList.toggle("large", large);
      size.replaceChildren(...[[false, T("Grid")], [true, T("Large pictures")]].map(([v, text]) =>
        h("button", { type: "button", class: v === large ? "active" : "", "aria-pressed": String(v === large), onclick: () => { UI.remember("overviewLarge", v ? "1" : ""); way(v); }, text })));
    };
    way(cols > 2 && UI.recall("overviewLarge", ["1", ""], "") === "1");
    return h("div", { class: "ov-phone" },
      h("div", { class: "ov-side" }, o.lines.length ? h("div", { class: "ov-facts" }, o.lines.map((l) => h("p", {}, l.head ? h("span", { class: "muted", text: l.head + " " }) : null, l.items.join(" · ")))) : null, size),
      (grid.append(...o.cells.map((c) => {
        const img = cutOut(h("span", { class: "ov-tile-pic" }), o, c);
        return h("button", { type: "button", class: "ov-tile", "aria-label": T("Play from {time}", { time: long(c.at) }), onclick: () => onpick(c.at) }, img, h("span", { class: "ov-tile-at", text: long(c.at) }));
      })), grid));
  }

  // times of a film of an hour and more all with the hour, as in the picture.
  function timesOf(o) {
    const long = o.cells.some((c) => c.at >= 3600);
    return (s) => (long && s < 3600 ? "0:" + clock(s).padStart(5, "0") : clock(s));
  }

  // ---------- the window that shows one ----------

  /** show opens the overview of a film and makes it when there is none.
   *  list are the files beside it, for the player and for going on: a swipe
   *  or an arrow key shows the film before or after (0.64, the user's wish:
   *  to look through one's films for the one one is after). */
  async function show(vault, e, list, opts, how) {
    let films = (list || []).filter((x) => !x.dir && x.kind === "video"), at = films.findIndex((x) => x.path === e.path);
    if (at < 0) { films = [e]; at = 0; }
    let turn = 0, dir = 1, swiped = 0; // turn: which film the answers are for
    const title = h("h2"), place = h("p", { class: "muted ov-place" });
    const body = h("div", { class: "ov-body" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const more = h("div", { class: "ov-more" });
    const close = h("button", { type: "button", class: "primary", text: T("Close"), onclick: closeDialog });
    const win = h("div", { class: "ov ov-one" }, title, place, body, errBox, h("div", { class: "dialog-buttons" }, more, close));
    const under = new Map(); // key -> { ctl, making, done }: what is on its way, for this film and those beside it
    openDialog(win, () => { turn++; for (const f of under.values()) f.ctl.abort(); });
    document.addEventListener("keydown", onkey);
    swipes(win, (by) => { swiped = Date.now(); go(by); });
    close.focus();
    await film(how);

    function onkey(ev) {
      if (!win.isConnected) { document.removeEventListener("keydown", onkey); return; }
      if (ev.altKey || ev.ctrlKey || ev.metaKey || ev.shiftKey) return;
      if (ev.key === "ArrowRight" || ev.key === "ArrowLeft") { ev.preventDefault(); go(ev.key === "ArrowRight" ? 1 : -1); }
      else if (ev.key.toLowerCase() === "v" && !ev.repeat) closeDialog(); // the key that opened it (files.js)
    }

    function go(by) {
      if (!films[at + by]) return; // the first and the last one are the end
      at += by;
      dir = by;
      film();
    }

    // load fetches the overview of a film, or joins the one who does already.
    function load(x, make) {
      const key = keyOf(vault, x), on = under.get(key);
      if (on) return on;
      const f = { ctl: new AbortController(), making: false, told: null };
      f.done = (async () => {
        try {
          let o = make && make.anew ? null : await of(vault, x, null, f.ctl.signal);
          if (o || !make) return o;
          f.making = true;
          if (f.told) f.told();
          return await of(vault, x, Object.assign({ make: true }, make), f.ctl.signal);
        } finally { under.delete(key); }
      })();
      under.set(key, f);
      return f;
    }

    // film shows the film at at.
    async function film(make) {
      const mine = ++turn, x = films[at];
      const here = () => mine === turn;
      const near = films.slice(Math.max(0, at - 1), at + 2).map((y) => keyOf(vault, y));
      for (const [key, f] of under) if (!near.includes(key)) f.ctl.abort();
      title.textContent = x.name;
      place.textContent = films.length > 1 ? T("Film {n} of {count}", { n: at + 1, count: films.length }) : "";
      showError(errBox, null);
      // Going on, one of an earlier look is there at once; it is asked for all the same.
      const have = mine > 1 && !make ? kept.get(keyOf(vault, x)) : null;
      if (have) draw(x, have);
      else {
        body.style.minHeight = body.offsetHeight + "px"; // the window does not jump
        body.replaceChildren(h("p", { class: "muted ov-wait", role: "status", text: T("Reading …") }));
        more.replaceChildren();
      }
      let ready = true;
      try {
        let f = load(x, make || {});
        const told = () => { if (here() && !have) body.replaceChildren(h("p", { class: "muted ov-wait", role: "status" }, h("span", { class: "ov-spin", "aria-hidden": "true" }), T("Making the overview …"))); };
        f.told = told;
        if (f.making) told();
        let o = await f.done;
        if (!o && here()) { f = load(x, {}); f.told = told; o = await f.done; } // only looked for before, without making it
        if (here() && o !== have) draw(x, o); // new, or another grid by now
      } catch (err) {
        if (!here() || have) return;
        body.replaceChildren();
        more.replaceChildren();
        ready = err.status !== 409;
        if (ready || !await offer(body, () => film(make), errBox)) showError(errBox, err);
      } finally {
        if (here()) body.style.minHeight = "";
      }
      if (here() && ready) ahead(here);
    }

    // ahead has the films beside this one ready before one goes there. The
    // next one is also made when it has none yet (the user's wish).
    async function ahead(here) {
      for (const [by, make] of [[dir, {}], [-dir, null], [2 * dir, null]]) {
        const x = films[at + by];
        if (!x || !make && kept.has(keyOf(vault, x))) continue;
        try { await load(x, make).done; } catch (err) { /* said when one gets there */ }
        if (!here()) return;
      }
    }

    // quality is the choice of how good, and so how large, the picture is that
    // one saves (1.0.5, the user's wish), kept on this device.
    function quality() {
      return h("select", { class: "ov-quality", "aria-label": T("Quality of the saved picture"), onchange: (ev) => UI.remember("overviewQuality", ev.target.value) },
        [["small", T("Quality: small file")], ["medium", T("Quality: medium")], ["high", T("Quality: high")]].map(([value, text]) => h("option", { value, text, selected: value === savedQuality() })));
    }

    // beside is the button that puts the picture next to the film (1.0.2).
    function beside(x) {
      const b = h("button", { type: "button", class: "ghost", text: T("Save beside the video") });
      b.addEventListener("click", () => busy(b, T("Making a sharp picture …"), async () => {
        try {
          const res = await post("/api/overview/save", { vault, path: x.path, quality: savedQuality() });
          toast(T("Saved beside the video: {name}", { name: res.name + " (" + size(res.size) + ")" }));
        } catch (err) { showError(errBox, err); }
      }));
      return b;
    }

    function draw(x, o) {
      const long = timesOf(o);
      const play = (sec) => {
        if (Date.now() - swiped < 300) return; // the finger that swiped, no tap
        closeDialog();
        Player.playAt(vault, x, list || [x], opts, sec);
      };
      const hint = films.length < 2 ? T("A tap on a picture starts the film there.")
        : window.matchMedia("(pointer: coarse)").matches ? T("Tap a picture: the film starts there. Swipe: the next film.")
          : T("Click a picture: the film starts there. ← and →: the film before and the next one.");
      body.replaceChildren(h("p", { class: "muted ov-hint", text: hint }), picture(o, play, long), tiles(o, play, long));
      more.replaceChildren(...[
        UI.mode.change ? h("button", { type: "button", class: "ghost", text: T("Other grid"), onclick: () => create(vault, [x], list, opts) }) : null,
        UI.mode.change ? beside(x) : null,
        h("button", { type: "button", class: "ghost", text: UI.mode.change ? T("Save to this device") : T("Save the picture"), onclick: (ev) => save(ev.currentTarget, vault, x) }),
        quality(),
      ].filter(Boolean));
      win.parentNode.scrollTop = 0;
    }
  }

  // swipes calls go with 1 (to the left: the next one) or -1.
  function swipes(win, go) {
    let from = null;
    win.addEventListener("pointerdown", (ev) => {
      const edge = ev.clientX < 25 || ev.clientX > window.innerWidth - 25; // gestures of the system
      from = ev.pointerType === "mouse" || !ev.isPrimary || edge ? null : { x: ev.clientX, y: ev.clientY, t: Date.now() };
    });
    win.addEventListener("pointercancel", () => { from = null; });
    win.addEventListener("pointerup", (ev) => {
      if (!from || !ev.isPrimary) return;
      const dx = ev.clientX - from.x, dy = ev.clientY - from.y, t = Date.now() - from.t;
      from = null;
      if (t < 700 && Math.abs(dx) > 50 && Math.abs(dx) > 1.5 * Math.abs(dy)) go(dx < 0 ? 1 : -1);
    });
  }

  // save hands the picture to the device: on a phone through its own menu
  // (a home screen app of an iPhone has no downloads), else as a file. It is
  // the large JPEG (1.0.4), which the program draws anew out of the film.
  const savedQuality = () => UI.recall("overviewQuality", ["small", "medium", "high"], "medium");
  const waiting = new WeakMap(); // button -> the picture that waits for its second tap
  async function save(btn, vault, e) {
    const quality = savedQuality();
    let large = waiting.get(btn);
    waiting.delete(btn);
    try {
      if (!large || large.quality !== quality) await busy(btn, T("Making a sharp picture …"), async () => { large = Object.assign(await post("/api/overview/picture", { vault, path: e.path, quality }), { quality }); });
    } catch (err) { toast(T(err.msg), true); return; }
    if (!btn.isConnected) return; // closed meanwhile, or another film
    const blob = new Blob([Uint8Array.from(atob(large.image), (c) => c.charCodeAt(0))], { type: "image/jpeg" });
    const file = new File([blob], large.name, { type: "image/jpeg" });
    if (window.matchMedia("(pointer: coarse)").matches && navigator.canShare && navigator.canShare({ files: [file] })) {
      try { await navigator.share({ files: [file] }); } catch (err) {
        // A browser opens its menu only right after a tap, and the picture
        // took longer than that: one more tap, then it is there at once.
        if (err.name === "NotAllowedError") { waiting.set(btn, large); btn.textContent = T("Ready: tap to save"); }
      }
      return;
    }
    const url = URL.createObjectURL(blob);
    const a = h("a", { href: url, download: large.name });
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 60000); // the browser still reads it
  }

  // offer: no FFmpeg yet. Its download after a click, for those who may.
  async function offer(box, then, errBox) {
    if (!UI.mode.change) return false;
    let ff;
    try { ff = await get("/api/ffmpeg"); } catch (err) { return false; }
    if (!ff.available || ff.installed) return false;
    const btn = h("button", { type: "button", class: "primary", text: T("Download FFmpeg ({size})", { size: size(ff.size) }) });
    btn.addEventListener("click", () => busy(btn, T("Downloading …"), async () => {
      try { await post("/api/ffmpeg/install", {}); } catch (err) { showError(errBox, err); return; }
      if (btn.isConnected) then();
    }));
    box.replaceChildren(h("p", { text: T("The pictures come out of the video with FFmpeg. It is downloaded once.") }), btn);
    return true;
  }

  // ---------- a finger that stays on a film ----------

  /** hold: a finger resting on the row of a film opens its overview (0.62.1,
   *  the user's wish: not through the menu every time). A finger that moves
   *  scrolls, a short tap plays, as ever. */
  function hold(row, open) {
    const STAY = 500, MOVED = 10; // ms, px
    let timer = 0, x = 0, y = 0, touching = false;
    // On the document: a list that is drawn anew under the finger takes the row away.
    const ends = ["pointerup", "pointercancel"];
    const move = (ev) => { if (Math.hypot(ev.clientX - x, ev.clientY - y) > MOVED) stop(); };
    const stop = () => {
      clearTimeout(timer);
      timer = 0;
      touching = false;
      row.classList.remove("held");
      for (const what of ends) document.removeEventListener(what, stop, true);
      document.removeEventListener("pointermove", move, true);
    };
    const fire = () => {
      stop();
      // The finger still lies there: letting go is no tap on the film.
      const swallow = (ev) => { ev.preventDefault(); ev.stopPropagation(); };
      const over = () => { document.removeEventListener("click", swallow, true); document.removeEventListener("pointerdown", over, true); };
      document.addEventListener("click", swallow, true);
      document.addEventListener("pointerdown", over, true);
      if (navigator.vibrate) navigator.vibrate(15);
      open();
    };
    row.addEventListener("pointerdown", (ev) => {
      stop();
      if (ev.pointerType !== "touch" || !ev.isPrimary || ev.target.closest("button, input, a")) return;
      touching = true;
      x = ev.clientX;
      y = ev.clientY;
      row.classList.add("held");
      timer = setTimeout(fire, STAY);
      for (const what of ends) document.addEventListener(what, stop, true);
      document.addEventListener("pointermove", move, true);
    });
    // Android calls the menu for the same gesture, sooner or later than we do.
    row.addEventListener("contextmenu", (ev) => {
      if (!touching && ev.pointerType !== "touch") return;
      ev.preventDefault();
      ev.stopImmediatePropagation();
      if (timer) fire();
    });
  }

  // ---------- the window that makes them ----------

  const GRIDS = [[3, 5], [4, 5], [5, 6], [6, 10]];
  const EVERY = [30, 60, 120, 300, 600];
  function factName(f) {
    switch (f) {
      case "name": return T("Name");
      case "length": return T("Length");
      case "size": return T("Size");
      case "bitrate": return T("Bit rate");
      case "container": return T("Container");
      case "date": return T("Date");
      case "chapters": return T("Chapters");
      case "codec": return T("Codec");
      case "resolution": return T("Resolution");
      case "fps": return T("Frames per second");
      case "colour": return T("Colour depth, HDR");
      case "sound": return T("Sound");
      case "subtitles": return T("Subtitles");
      case "folder": return T("Folder");
      default: return f;
    }
  }
  const everyName = (s) => (s < 60 ? T("every {n} seconds", { n: s }) : s === 60 ? T("every minute") : T("every {n} minutes", { n: s / 60 }));

  /** create opens the window that makes overviews of the chosen entries. */
  async function create(vault, chosen, list, opts) {
    chosen = chosen.filter((e) => e.dir || e.kind === "video");
    if (!chosen.length) { toast(T("There are no videos among them."), true); return; }
    let set, limits, videos = [], trying = null, timer = 0, listing = 0, ready = false;
    const single = chosen.length === 1 && !chosen[0].dir;

    const view = h("div", { class: "ov-view" }, h("p", { class: "muted ov-wait", text: T("Reading …") }));
    const note = h("p", { class: "muted ov-note", role: "status" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const panel = h("div", { class: "ov-set" });
    const deep = h("input", { type: "checkbox" });
    const skip = h("input", { type: "checkbox", checked: true });
    const go = h("button", { type: "submit", class: "primary", disabled: true, text: T("Make overviews") });
    deep.addEventListener("change", load);

    const form = h("form", { class: "ov", onsubmit: async (ev) => {
      ev.preventDefault();
      if (!ready) return;
      await busy(go, null, async () => {
        showError(errBox, null);
        try {
          if (single) await post("/api/overview/settings", { settings: set });
          else await Files.startJob("/api/overview/start", { vault, paths: videos.map((v) => v.path), settings: set, again: !skip.checked });
        } catch (err) { showError(errBox, err); return; }
        closeDialog();
        Files.clear();
        if (single) show(vault, chosen[0], list, opts, { make: true, anew: true }); // what was asked for is what opens
        else toast(T("Making the overviews. It goes on with the page closed."));
      });
      count();
    } },
    h("h2", { text: single ? T("Overview of the video") : T("Overviews of videos") }),
    h("div", { class: "ov-make" }, h("div", {}, view, note), panel), errBox,
    h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Cancel") }), go));
    openDialog(form, () => { listing++; stop(); });

    try {
      const res = await get("/api/overview/settings");
      set = res.settings;
      limits = res;
      set.lang = I18N.lang();
    } catch (err) { showError(errBox, err); return; }
    if (!form.isConnected) return;
    controls();
    load();

    function stop() {
      clearTimeout(timer);
      if (trying) trying.abort();
      trying = null;
    }

    function count() {
      const n = videos.length;
      go.disabled = !ready || !n;
      go.textContent = single ? T("Make the overview") : n === 1 ? T("Make 1 overview") : n ? T("Make {n} overviews", { n }) : T("Make overviews");
    }

    // load reads which videos there are; a folder stands for those in it.
    async function load() {
      const mine = ++listing;
      stop();
      ready = false;
      videos = [];
      count();
      note.textContent = "";
      let res, ff;
      try {
        [res, ff] = await Promise.all([
          single ? { entries: [Object.assign({ video: true }, chosen[0])] } : post("/api/files/names/list", { vault, paths: chosen.map((e) => e.path), inside: true, deep: deep.checked }),
          get("/api/ffmpeg")]);
      } catch (err) { if (mine === listing) { showError(errBox, err); view.replaceChildren(); } return; }
      if (mine !== listing) return;
      videos = (res.entries || []).filter((e) => e.video);
      if (!videos.length) { view.replaceChildren(h("p", { class: "muted ov-wait", text: T("There are no videos among them.") })); return; }
      if (!ff.available) { view.replaceChildren(); showError(errBox, { msg: "There is no FFmpeg for this computer." }); return; }
      if (!ff.installed) { await offer(view, load, errBox); return; }
      ready = true;
      count();
      preview(0);
    }

    // preview draws the first video as set now, a moment after the last click.
    function preview(wait) {
      stop();
      if (!ready) return;
      const ctl = trying = new AbortController();
      view.classList.add("busy");
      timer = setTimeout(async () => {
        try {
          const o = unpack(await post("/api/overview/preview", { vault, path: videos[0].path, settings: set }, ctl.signal));
          if (ctl.signal.aborted) { URL.revokeObjectURL(o.url); return; }
          const old = view.querySelector("img");
          view.replaceChildren(picture(o));
          if (old) URL.revokeObjectURL(old.src);
          showError(errBox, null);
          note.textContent = (single ? "" : T("Preview: {name}", { name: videos[0].name }) + " · ") + T("{n} pictures, {size}", { n: o.cells.length, size: size(o.blob.size) });
        } catch (err) {
          if (ctl.signal.aborted) return;
          view.replaceChildren();
          note.textContent = "";
          showError(errBox, err);
        } finally {
          if (trying === ctl) view.classList.remove("busy");
        }
      }, wait === undefined ? 250 : wait);
    }

    function change(what) {
      Object.assign(set, what);
      set.rows = Math.min(set.rows, Math.floor(limits.maxCells / set.cols));
      controls();
      preview();
    }

    // controls draws the settings as they are; the one just used keeps the focus.
    function controls() {
      const had = document.activeElement && panel.contains(document.activeElement) ? document.activeElement.dataset.id : "";
      const chip = (id, text, on, fn) => h("button", { type: "button", class: "ov-chip" + (on ? " on" : ""), "aria-pressed": String(!!on), "data-id": id, onclick: fn, text });
      const step = (id, label, value, most, fn) => h("span", { class: "ov-step", role: "group", "aria-label": label }, label,
        h("span", {}, h("button", { type: "button", "data-id": id + "-", "aria-label": T("less"), disabled: value <= 1, onclick: () => fn(value - 1), text: "−" }), h("b", { text: String(value) }),
          h("button", { type: "button", "data-id": id + "+", "aria-label": T("more"), disabled: value >= most, onclick: () => fn(value + 1), text: "+" })));
      const seg = (id, options, value, fn) => h("div", { class: "seg" }, options.map(([v, text]) => h("button", { type: "button", class: v === value ? "active" : "", "aria-pressed": String(v === value), "data-id": id + v, onclick: () => fn(v), text })));
      const tick = (id, text, on, fn) => h("label", { class: "check" }, h("input", { type: "checkbox", checked: on, "data-id": id, onchange: (ev) => fn(ev.target.checked) }), h("span", { text }));
      const every = h("select", { "data-id": "every", "aria-label": T("Distance of the pictures"), onchange: (ev) => change({ every: Number(ev.target.value) }) },
        h("option", { value: "0", text: T("spread over the film") }), EVERY.map((s) => h("option", { value: String(s), text: everyName(s) })));
      if (set.every && !EVERY.includes(set.every)) every.append(h("option", { value: String(set.every), text: everyName(set.every) }));
      every.value = String(set.every);
      panel.replaceChildren(...[
        h("h3", { text: T("Grid") }),
        h("div", { class: "ov-chips" }, GRIDS.map(([c, r]) => chip("g" + c + r, c + " × " + r, !set.every && set.cols === c && set.rows === r, () => change({ cols: c, rows: r, every: 0 })))),
        h("div", { class: "ov-steps" }, step("c", T("Columns"), set.cols, limits.maxCols, (cols) => change({ cols })),
          set.every ? null : step("r", T("Rows"), set.rows, Math.min(limits.maxRows, Math.floor(limits.maxCells / set.cols)), (rows) => change({ rows }))),
        h("label", { class: "field" }, h("span", { text: T("Pictures") }), every),
        single ? null : h("p", { class: "muted ov-note", text: T("With many videos it counts: a 4 × 3 grid is done much sooner than 6 × 5.") }),
        h("h3", { text: T("What stands above") }),
        h("div", { class: "ov-chips" }, limits.facts.map((f) => chip("f" + f, factName(f), set.show.includes(f), () => change({ show: set.show.includes(f) ? set.show.filter((x) => x !== f) : [...set.show, f] })))),
        h("h3", { text: T("Look") }),
        seg("l", [[false, T("Dark")], [true, T("Light")]], set.light, (light) => change({ light })),
        tick("times", T("Time under each picture"), set.times, (times) => change({ times })),
        tick("black", T("Skip black pictures"), !set.black, (on) => change({ black: !on })),
        tick("exact", T("To the second (takes longer)"), set.exact, (exact) => change({ exact })),
        h("h3", { text: T("Quality") }),
        seg("q", [["", T("Small and quick")], ["better", T("Better")], ["high", T("High")]], set.quality || "", (quality) => change({ quality })),
        h("p", { class: "muted ov-note", text: T("Overviews that are there already stay as they are until you make them anew.") }),
        h("h3", { text: T("Keep") }),
        h("select", { class: "ov-save", "data-id": "save", "aria-label": T("Keep"), onchange: (ev) => { set.save = ev.target.value; } },
          [["", T("Only in the program")], ["beside", T("Also as a file beside the video")], ["folder", T("Also as files in a folder of their own")]].map(([value, text]) => h("option", { value, text, selected: value === set.save }))),
        single ? null : h("h3", { text: T("Which videos") }),
        chosen.some((e) => e.dir) ? h("label", { class: "check" }, deep, h("span", { text: T("Also the videos in the subfolders") })) : null,
        single ? null : h("label", { class: "check" }, skip, h("span", { text: T("Leave out videos that have just this one already") })),
      ].filter(Boolean));
      if (had) { const b = panel.querySelector("[data-id=\"" + CSS.escape(had) + "\"]"); if (b) b.focus(); }
    }
  }

  // ---------- the job in the panel of the running tasks ----------

  function ended(j) {
    forget();
    if (j.state !== "done") return;
    toast(j.count > 1 ? T("The overviews are ready.") : T("The overview is ready."));
  }

  // lines gives what the row of the job shows besides its step.
  function lines(j) {
    const l = j.live;
    if (!l || !(l.made || l.skipped || l.bad)) return [];
    const parts = [T("Made: {n}", { n: l.made || 0 })];
    if (l.skipped) parts.push(T("Had one already: {n}", { n: l.skipped }));
    if (l.bad) parts.push(T("Failed: {n}", { n: l.bad }));
    return [h("small", { class: j.state === "done" ? "ok" : "muted", "data-k": "balance", text: parts.join(" · ") }),
      l.bad ? h("ul", { class: "left", "data-k": "failed" }, l.failed.map((f) => h("li", { text: f.name + ": " + T(f.msg) }))) : null].filter(Boolean);
  }

  return { show, hold, create, of, cutOut, forget, ended, lines };
})();
