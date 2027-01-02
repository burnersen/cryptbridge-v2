// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Cutting a film without loss, as in vault-player: a bar over the whole
// length of the film under the picture. Every marked part has its number and
// a colour of its own, in the bar and in the list, and handles to drag; what
// goes is hatched. A
// line shows where the film is. The marks go to the program, which cuts with FFmpeg without
// encoding anything anew (internal/server/cut.go); the new file lands
// next to the original as NAME-cut. Keys while the panel is open: I marks
// a start, O an end, comma and full stop go one picture back and ahead. The
// bar is the one time line then (0.48.1, the user's wish): style.css hides
// that of the player.
//
// Since 0.49 (the user's wish, after the Video Studio of his Suchmaschine):
// the picture follows a handle while it is dragged (follow), the bar can be
// made longer (view, + and -, the wheel), a start goes to the key frame it
// really begins at (snap, a switch), and on a wide screen the list stands
// beside the film (style.css: cut-main, cut-side).
//
// Since 0.50 (the user's wish) it looks flat, like his Video Studio: the
// time and the small steps are in the bar of the player (steps), one line
// under the bar says what to do next (told), and a start dragged by hand
// goes to its key frame like one set with the button (resting, dropped).
//
// The rules of the marks (0.48.1, a part of the user's lost the start he
// had set) are the functions of Marks, tested by internal/web/test/cut_check.js:
// what the user marked last stays exactly as marked, and a mark never moves
// by itself.
"use strict";

const Cut = (() => {
  const { el, h, get, toast, size } = UI;
  const touch = typeof matchMedia === "function" && matchMedia("(pointer: coarse)").matches; // no keys to name
  const MIN = 0.5; // the shortest part, in seconds
  let cur = null;  // the film of the open panel (the viewer's c), with c.cut and c.tl
  const marksOf = new Map(); // the marks of every film cut since the page was loaded: another film in between, or a closed player, takes none away

  // Marks: the parts of a film as [start, end], in order, never overlapping.
  const tenth = (t) => Math.round(t * 10) / 10;
  const Marks = {
    // end marks an end at t. start is the start set before, or null. Then it
    // corrects the end of the part before t (or the one t is in); only
    // without such a part it goes from the beginning of the film. null: the
    // end is not after the start. The new part takes the place of the parts
    // it overlaps.
    end(segs, start, t) {
      if (start === null) {
        const i = segs.findLastIndex(([a]) => a < t);
        if (i >= 0) return t - segs[i][0] < MIN ? null : segs.map((s, k) => (k === i ? [s[0], t] : s));
        start = 0;
      }
      if (t - start < MIN) return null;
      return [...segs.filter(([a, b]) => b <= start || a >= t), [start, t]].sort((x, y) => x[0] - y[0]);
    },
    // room: how far the start (k = 0) or the end (k = 1) of part i can go in
    // a film of this length.
    room(segs, i, k, length) {
      return k === 0 ? [i > 0 ? segs[i - 1][1] : 0, segs[i][1] - MIN]
        : [segs[i][0] + MIN, i < segs.length - 1 ? segs[i + 1][0] : length];
    },
    // fit is t in tenths of a second, kept within the room.
    fit: (t, [lo, hi]) => Math.min(hi, Math.max(lo, tenth(t))),
    // view: the stretch of the film the bar shows, zoom times shorter than
    // the film, with the time at in it at the share place of its width.
    view(length, zoom, at, place) {
      const span = length / zoom;
      return { from: Math.min(length - span, Math.max(0, at - span * place)), span };
    },
    // most: how far the bar can be zoomed, down to about 20 s of the film.
    most: (length) => Math.min(256, 2 ** Math.max(0, Math.ceil(Math.log2(length / 20)))),
    // kept: the parts that stay, as the program should cut them.
    kept(segs, mode, length) {
      if (mode === "keep") return segs.filter(([a, b]) => b - a >= MIN - 1e-6);
      const out = [];
      let from = 0;
      for (const [a, b] of segs) {
        if (a - from >= MIN) out.push([from, a]);
        from = Math.max(from, b);
      }
      if (length - from >= MIN) out.push([from, length]);
      return out;
    },
  };

  // stamp writes seconds as 1:02:03.4; parse reads it back (also 75.5 or 1:15).
  function stamp(t) {
    t = Math.max(0, Math.round(t * 10) / 10);
    const hh = Math.floor(t / 3600), mm = Math.floor((t % 3600) / 60), ss = (t % 60).toFixed(1).padStart(4, "0");
    return (hh ? hh + ":" + String(mm).padStart(2, "0") : String(mm)) + ":" + ss;
  }
  function parse(text) {
    const bits = String(text).trim().replace(",", ".").split(":");
    if (!bits.length || bits.length > 3 || bits.some((b) => !/^\d+(\.\d+)?$/.test(b))) return NaN;
    return bits.reduce((sum, b) => sum * 60 + Number(b), 0);
  }

  const length = (c) => (isFinite(c.media.duration) && c.media.duration) || 0;
  const now = (c) => Math.round(c.media.currentTime * 1000) / 1000;
  // pct: where the time t is on the bar, in percent; beside it below 0 or over 100.
  const viewOf = (c) => (c.tl.zoom > 1 ? c.tl.view : { from: 0, span: length(c) });
  const pct = (c, t) => { const v = viewOf(c); return v.span ? ((t - v.from) / v.span) * 100 : 0; };
  // lay puts a box on the bar from a to b, as far as the bar shows it.
  function lay(c, box, a, b, min = 0) {
    const from = Math.max(0, pct(c, a)), to = Math.min(100, pct(c, b));
    box.hidden = to < 0 || from > 100;
    box.style.left = from + "%";
    box.style.width = Math.max(min, to - from) + "%";
  }
  const snap = {
    get on() { return PlayerBar.store.get("cutsnap") !== "0"; },
    set on(v) { PlayerBar.store.set("cutsnap", v ? "1" : "0"); },
  };
  const isOpen = () => !!cur && !el("viewer-cut-panel").hidden;

  const kept = (c) => Marks.kept(c.cut.segments, c.cut.mode, length(c));

  function makeTimeline(c) {
    const m = c.media, tl = { zoom: 1, view: null, held: null, aim: null, next: null, going: false, near: false, fine: false, dropped: null };
    tl.track = h("div", { class: "cut-track", tabindex: "0", role: "slider", "aria-label": T("Position in the film") });
    tl.kept = h("div", { class: "cut-layer" });
    tl.early = h("div", { class: "cut-layer" });
    tl.marks = h("div", { class: "cut-layer" });
    tl.pending = h("div", { class: "cut-pending", hidden: true });
    tl.playhead = h("div", { class: "cut-playhead" });
    tl.tip = h("div", { class: "cut-tip", hidden: true });
    tl.track.append(tl.kept, tl.early, tl.pending, tl.marks, tl.playhead, tl.tip);
    tl.now = h("span", { class: "cut-now" });
    tl.whole = h("span", { class: "muted" });
    tl.scale = h("div", { class: "cut-scale", "aria-hidden": "true" }, [0, 1, 2, 3, 4].map(() => h("span", {})));
    tl.told = h("div", { class: "cut-told" });
    tl.less = h("button", { type: "button", class: "ghost", text: "−", title: T("Show more of the film on the bar"), "aria-label": T("Show more of the film on the bar"), onclick: () => tl.setZoom(tl.zoom / 2) });
    tl.more = h("button", { type: "button", class: "ghost", text: "+", title: T("Show less of the film on the bar, for finer marks (mouse wheel)"), "aria-label": T("Show less of the film on the bar, for finer marks (mouse wheel)"), onclick: () => tl.setZoom(tl.zoom * 2) });
    tl.times = h("span", { class: "cut-times" });
    tl.zoomBox = h("span", { class: "cut-zoom" }, tl.less, tl.times, tl.more);
    tl.thumb = h("div", { class: "cut-thumb" });
    tl.scroll = h("div", { class: "cut-scroll", hidden: true }, tl.thumb);
    tl.el = h("div", { class: "cut-bar" }, tl.scale, tl.track, tl.scroll);
    tl.main = h("div", { class: "cut-main" }, tl.el);
    tl.side = h("div", { class: "cut-side" });
    steps(c, tl);

    // setZoom shows a stretch of the film zoom times shorter than all of it;
    // the time at stays where it is on the bar (without it: where the film is).
    tl.setZoom = (zoom, at) => {
      const most = Marks.most(length(c));
      zoom = Math.min(most, Math.max(1, zoom));
      if (!length(c) || zoom === tl.zoom) return;
      let place = at === undefined ? 0.5 : pct(c, at) / 100;
      if (at === undefined) {
        at = m.currentTime;
        const now = pct(c, at) / 100;
        if (now >= 0 && now <= 1) place = now;
      }
      tl.zoom = zoom;
      tl.view = Marks.view(length(c), zoom, at, place);
      drawTimeline(c);
    };
    tl.show = (at, place) => { tl.view = Marks.view(length(c), tl.zoom, at, place); drawTimeline(c); };
    // The wheel over the bar: longer and shorter where the mouse is; with
    // Shift, or a wheel that goes sideways, along the film.
    tl.track.addEventListener("wheel", (ev) => {
      if (tl.held !== null || !length(c)) return;
      ev.preventDefault();
      const along = ev.deltaX || (ev.shiftKey ? ev.deltaY : 0);
      if (along) {
        if (tl.zoom > 1) tl.show(tl.view.from + Math.sign(along) * tl.view.span / 8, 0);
        return;
      }
      tl.wheel = (tl.wheel || 0) + ev.deltaY * (ev.deltaMode ? 33 : 1); // a touchpad sends many small ones
      if (Math.abs(tl.wheel) < 60) return;
      tl.setZoom(tl.wheel < 0 ? tl.zoom * 2 : tl.zoom / 2, tl.at(ev.clientX));
      tl.wheel = 0;
    }, { passive: false });
    // The slim line under a zoomed bar: the whole film, its thumb what the bar shows.
    tl.scroll.addEventListener("pointerdown", (ev) => {
      ev.preventDefault();
      tl.scroll.setPointerCapture(ev.pointerId);
      const r = tl.scroll.getBoundingClientRect(), t = (e) => (e.clientX - r.left) / Math.max(1, r.width) * length(c);
      const grip = (t(ev) - tl.view.from) / tl.view.span, place = grip >= 0 && grip <= 1 ? grip : 0.5;
      const move = (e) => tl.show(t(e), place);
      move(ev);
      const up = () => { tl.scroll.removeEventListener("pointermove", move); tl.scroll.removeEventListener("pointerup", up); tl.scroll.removeEventListener("pointercancel", up); };
      tl.scroll.addEventListener("pointermove", move);
      tl.scroll.addEventListener("pointerup", up);
      tl.scroll.addEventListener("pointercancel", up);
    });

    // at: the time at the place x of the screen, also beyond the ends.
    tl.at = (x) => {
      const r = tl.track.getBoundingClientRect();
      const v = viewOf(c);
      return v.from + (x - r.left) / Math.max(1, r.width) * v.span;
    };
    // timeAt keeps to what the bar shows.
    tl.timeAt = (x) => { const v = viewOf(c); return Marks.fit(tl.at(x), [v.from, v.from + v.span]); };
    // seek goes to t, exactly.
    tl.seek = (t) => {
      clearTimeout(tl.late);
      tl.next = tl.aim = null;
      tl.going = tl.near = tl.fine = false;
      m.currentTime = t;
      drawPlayhead(c, t);
    };
    // follow goes to t while something is dragged. A new place asked for
    // before the picture of the last one is there throws that away, and the
    // film stood still until one let go (0.49, the user: "I do not see where
    // I am"). So the next place waits for the picture, and only the newest
    // counts. Safari and Firefox go to the key frame near it at once
    // (fastSeek); as soon as the hand rests, to the place itself.
    tl.follow = (t) => {
      tl.held = t;
      tl.aim = null;
      drawPlayhead(c, t);
      if (Tracks.isLive(c)) { m.currentTime = t; return; } // played live, the film waits by itself (tracks.js)
      tl.next = t;
      if (!tl.going || tl.fine) go(); // the exact place of a moment ago is not worth waiting for
    };
    // letGo ends the dragging at t: the film goes exactly there, but the
    // picture of the key frame comes first where the browser has it quicker.
    // 0.48.1 threw it away: from a cloud every click then took three times
    // as long until one saw anything.
    tl.letGo = (t) => {
      tl.held = null;
      if (!tl.near || Tracks.isLive(c)) { tl.seek(t); return; }
      tl.aim = t;
      drawPlayhead(c, t);
      if (!tl.going) go();
    };
    // settle: the user does something else before the exact place is there.
    // It must count from there, a mark above all.
    tl.settle = () => { if (tl.aim !== null) tl.seek(tl.aim); };
    function go() {
      clearTimeout(tl.late);
      const t = tl.next;
      tl.next = null;
      tl.fine = false;
      if (t !== null) {
        tl.near = typeof m.fastSeek === "function" && Math.abs(m.currentTime - t) > 5;
        if (tl.near) m.fastSeek(t); else m.currentTime = t;
        wait();
        return;
      }
      tl.going = false;
      if (tl.near) tl.late = setTimeout(() => {
        if (tl.aim !== null) { tl.seek(tl.aim); return; }
        if (tl.held === null) return;
        tl.near = false;
        tl.fine = true;
        m.currentTime = tl.held;
        wait();
      }, tl.aim === null ? 120 : 40);
    }
    // wait: for the picture. A cloud may take long for a place: then the
    // newest is worth more, but only if there is a newer one.
    function wait() {
      tl.going = true;
      tl.late = setTimeout(function look() { if (tl.next !== null) go(); else tl.late = setTimeout(look, 200); }, 700);
    }
    m.addEventListener("seeked", () => { if (tl.going) requestAnimationFrame(() => { if (tl.going && !m.seeking) go(); }); });
    // A click or a drag on the bar: the film follows.
    tl.track.addEventListener("pointerdown", (ev) => {
      if (ev.target.closest(".cut-handle") || !length(c)) return;
      ev.preventDefault();
      tl.track.setPointerCapture(ev.pointerId);
      tl.track.focus({ preventScroll: true }); // not a handle any more: the arrow keys go through the film again
      let at = tl.timeAt(ev.clientX);
      tl.follow(at);
      const move = (e) => { at = tl.timeAt(e.clientX); tl.follow(at); };
      const up = () => {
        tl.letGo(at);
        for (const n of ["pointermove", "pointerup", "pointercancel"]) tl.track.removeEventListener(n, n === "pointermove" ? move : up);
      };
      tl.track.addEventListener("pointermove", move);
      tl.track.addEventListener("pointerup", up);
      tl.track.addEventListener("pointercancel", up);
    });
    for (const n of ["timeupdate", "seeking", "loadedmetadata", "durationchange"]) {
      m.addEventListener(n, () => {
        if (cur !== c || !isOpen()) return;
        if (n === "durationchange" || n === "loadedmetadata") { drawTimeline(c); return; }
        // The film went out of the stretch the bar shows: the bar follows.
        const at = pct(c, m.currentTime);
        if (tl.zoom > 1 && tl.held === null && tl.aim === null && (n === "seeking" || !m.paused) && (at < 0 || at > 100)) tl.show(m.currentTime, 0.1); else drawPlayhead(c);
      });
    }
    // "Show" plays one part and stops at its end; another place or a pause by hand ends that.
    m.addEventListener("timeupdate", () => { if (tl.stop && m.currentTime >= tl.stop[1]) { const [, end] = tl.stop; tl.stop = null; m.pause(); tl.seek(end); } });
    m.addEventListener("seeking", () => { if (tl.stop && Math.abs(m.currentTime - tl.stop[0]) > 0.3) tl.stop = null; });
    return tl;
  }

  // steps puts the time and the small steps into the bar of the player: it is
  // the one bar for moving about while cutting (style.css shows them only then).
  function steps(c, tl) {
    const bar = c.under.querySelector(".pctl"), by = (seconds) => () => { tl.settle(); step(c, seconds); };
    const button = (name, title, fn) => iconButton(name, title, fn, "pbtn pmain pcut");
    const word = (text, title, fn) => h("button", { type: "button", class: "pbtn pmain pcut", text, title, "aria-label": title, onclick: fn });
    const play = bar.querySelector(".pplay");
    play.before(word("−1 s", T("One second back"), by(-1)), button("onedown", T("One picture back"), by(-PICTURE)));
    play.after(button("oneup", T("One picture ahead"), by(PICTURE)), word("+1 s", T("One second ahead"), by(1)));
    bar.querySelector(".ptime").after(h("span", { class: "pcut cut-time" }, tl.now, " / ", tl.whole));
  }
  function iconButton(name, title, onclick, cls = "cut-icon") {
    const b = h("button", { type: "button", class: cls, title, "aria-label": title, onclick });
    b.append(PlayerBar.icon(name));
    return b;
  }

  function drawPlayhead(c, at) {
    const tl = c.tl, cut = c.cut;
    const t = at !== undefined ? at : tl.held !== null ? tl.held : tl.aim !== null ? tl.aim : c.media.currentTime, x = pct(c, t);
    tl.playhead.style.left = x + "%";
    tl.playhead.hidden = x < -0.01 || x > 100.01;
    tl.track.setAttribute("aria-valuetext", stamp(t));
    tl.now.textContent = stamp(t);
    const v = viewOf(c);
    tl.whole.textContent = stamp(length(c));
    [...tl.scale.children].forEach((mark, i) => { mark.textContent = stamp(v.from + v.span * i / 4); });
    // A start is set: the part grows from there to where the film is now.
    if (cut.start === null) { tl.pending.hidden = true; return; }
    // Before the start only its line shows: the start stays where it was set.
    lay(c, tl.pending, cut.start, Math.max(cut.start, t));
  }

  // paint gives a box the colour of part i (style.css: --part).
  const COLOURS = ["#c8643c", "#2f8f83", "#7b5cc4", "#b9852a", "#3f7fd0", "#c04d86", "#5b9a3f", "#8a6d5a"];
  function paint(box, i) {
    box.style.setProperty("--part", COLOURS[i % COLOURS.length]);
    return box;
  }

  // drawTimeline draws what stays, what goes and the handles of the parts.
  function drawTimeline(c) {
    const tl = c.tl, cut = c.cut, segs = cut.segments;
    const drop = cut.mode === "drop";
    tl.track.classList.toggle("drop", drop);
    tl.track.classList.toggle("marked", segs.length > 0);
    const most = Marks.most(length(c));
    tl.zoomBox.hidden = most === 1;
    tl.less.disabled = tl.zoom === 1;
    tl.more.disabled = tl.zoom >= most;
    tl.times.textContent = tl.zoom + "×";
    tl.scroll.hidden = tl.zoom === 1;
    if (tl.zoom > 1) {
      tl.thumb.style.left = tl.view.from / length(c) * 100 + "%";
      tl.thumb.style.width = 100 / tl.zoom + "%";
    }
    const stay = drop && segs.length ? kept(c) : []; // else the parts themselves show it
    while (tl.kept.children.length > stay.length) tl.kept.lastChild.remove();
    while (tl.kept.children.length < stay.length) tl.kept.append(h("div", { class: "cut-kept" }));
    stay.forEach(([a, b], i) => lay(c, tl.kept.children[i], a, b, 0.3));
    // What comes along before a part, from the key frame on.
    tl.early.replaceChildren(...(drop ? stay : segs).filter(([a]) => early(c, a)).map(([a]) => {
      const box = h("div", { class: "cut-early" });
      lay(c, box, early(c, a).begin, a);
      if (!drop) paint(box, segs.findIndex((s) => s[0] === a));
      return box;
    }));
    // The handles are built anew only when the number of parts changes: one being dragged stays the same element.
    if (tl.marks.children.length !== segs.length) {
      tl.marks.replaceChildren(...segs.map((_, i) => paint(h("div", { class: "cut-mark" }, h("span", { class: "cut-no", text: String(i + 1) }), [0, 1].map((k) => {
        const handle = h("button", { type: "button", class: "cut-handle " + (k ? "end" : "start"),
          "aria-label": k ? T("End of part {n}", { n: i + 1 }) : T("Start of part {n}", { n: i + 1 }) });
        handleDrag(c, handle, i, k);
        return handle;
      })), i)));
    }
    segs.forEach(([a, b], i) => {
      const box = tl.marks.children[i];
      lay(c, box, a, b, 0.3);
      const [no, start, end] = box.children;
      start.hidden = pct(c, a) < 0; // beside what the bar shows
      end.hidden = pct(c, b) > 100;
      no.hidden = tl.track.offsetWidth * parseFloat(box.style.width) / 100 < 22; // no room for the number
      box.title = stamp(a) + " " + T("to") + " " + stamp(b);
    });
    drawPlayhead(c);
  }

  // A copied picture can begin only at a key frame, so a part begins at the
  // one before its start. The program is asked where that is (0.48.1, the
  // user's wish: to see where the cut really begins); what it said is kept
  // by start in cut.keys. It counts for the whole stretch up to the next
  // key frame, so most places near a mark are known without asking.
  function keyOf(c, t) {
    const keys = c.cut.keys;
    if (!keys.has(t)) {
      const known = [...keys.values()].find((k) => k.begin <= t && t < k.next - 0.01); // next 0: unknown; right before it only the program knows
      if (known) keys.set(t, known);
    }
    return keys.get(t);
  }
  const early = (c, start) => { const k = keyOf(c, start); return k && start - k.begin > 0.05 ? k : null; };
  // The edge that has to stand at a key frame: the start of a part that
  // stays, the end of one that goes, because there the film goes on.
  const keyEdge = (c) => (c.cut.mode === "keep" ? 0 : 1);

  // fetchKeys asks for the key frames of these places; one request at a time.
  async function fetchKeys(c, starts) {
    c.tl.busy = true;
    try {
      const { keys } = await UI.post("/api/files/cut/keys", { vault: c.vault, path: c.entry.path, starts });
      (keys || []).forEach((k, i) => c.cut.keys.set(starts[i], k));
      return !!keys;
    } catch (err) {
      console.warn("key frames", err); // the cut works without
      return false;
    } finally {
      c.tl.busy = false;
    }
  }

  // askKeys settles the marks once their key frames are known, after a
  // moment: several marks in a row are one question.
  function askKeys(c, wait = 400) {
    clearTimeout(c.tl.asking);
    c.tl.asking = setTimeout(async () => {
      // The picture comes first: both want the line to the cloud.
      if (cur === c && isOpen() && (c.tl.busy || c.media.seeking || c.tl.held !== null || c.tl.aim !== null)) { askKeys(c, 100); return; }
      const edge = keyEdge(c);
      const starts = [...new Set([...kept(c).map(([a]) => a), ...(c.cut.start === null || edge ? [] : [c.cut.start])])].filter((t) => t > 0 && !keyOf(c, t));
      if (!c.cut.segments.length && c.cut.start === null) return;
      settle(); // of starts the answer is known for already
      if (!starts.length || !(await fetchKeys(c, starts)) || cur !== c || !isOpen()) return;
      settle();
      askKeys(c);
    }, wait);
    const settle = () => {
      if (cur !== c || !isOpen()) return;
      if (snap.on && c.tl.held === null) snapAll(c);
      drawTimeline(c);
      c.tl.refresh();
    };
  }

  // resting: a handle that has to stand at a key frame is held still. Its
  // key frame is asked for now, after the picture, so it is there when one
  // lets go (0.50, the user's wish: dragged by hand it snaps like a mark set
  // with the button).
  function resting(c, t) {
    clearTimeout(c.tl.rest);
    if (!snap.on || keyOf(c, t)) return;
    c.tl.rest = setTimeout(() => {
      if (cur !== c || !isOpen() || c.tl.held !== t) return;
      if (c.media.seeking || c.tl.busy) { resting(c, t); return; }
      fetchKeys(c, [t]);
    }, 200);
  }

  // snapAll puts every start to the key frame it begins at anyway (0.49, as
  // in the Video Studio): what the bar shows is what the cut becomes. Of
  // parts to remove it is the end, where the film goes on.
  function snapAll(c) {
    const cut = c.cut, segs = cut.segments, k = keyEdge(c), tl = c.tl;
    const to = (t, lo) => {
      const key = early(c, t);
      if (!key || key.begin < lo) return t; // not into the part before
      cut.keys.set(key.begin, key);
      return key.begin;
    };
    segs.forEach((seg, i) => {
      const was = seg[k];
      seg[k] = to(was, Marks.room(segs, i, k, length(c))[0]);
      // Dragged there just now, and the film still shows that place: it goes along.
      if (tl.dropped === was && seg[k] !== was && c.media.paused && tl.aim === null && Math.abs(c.media.currentTime - was) < 0.06) tl.seek(seg[k]);
    });
    if (tl.dropped !== null && keyOf(c, tl.dropped)) tl.dropped = null;
    if (cut.start !== null && k === 0) cut.start = to(cut.start, 0);
  }

  // note says beside a mark at start where the film really begins there, and
  // offers the next key frame; move gets it, last is the latest it may be.
  function note(c, box, start, text, move, last) {
    let k = early(c, start);
    const at = !k && snap.on && start > 0 ? keyOf(c, start) : null; // it stands at one
    if (at) k = at;
    box.replaceChildren(...(k ? [at ? "" : h("span", { class: "muted", text: text(stamp(k.begin)) }),
      k.next && k.next <= last ? h("button", { type: "button", class: "link", text: T("Only from {time}", { time: stamp(k.next) }),
        title: T("The next place where a cut without loss can begin: nothing comes along before it."), onclick: () => { move(k.next); render(c); } }) : ""] : []));
  }

  // Dragging the start (k = 0) or the end (k = 1) of part i; the film shows the picture there.
  const SLIP = 3; // px a click may move without moving the handle
  function handleDrag(c, handle, i, k) {
    const set = (t, dragged) => {
      const segs = c.cut.segments;
      const v = segs[i][k] = Marks.fit(t, Marks.room(segs, i, k, length(c)));
      if (dragged) c.tl.follow(v); else c.tl.seek(v);
      if (dragged && k === keyEdge(c)) resting(c, v);
      c.tl.tip.hidden = false;
      c.tl.tip.textContent = stamp(v);
      c.tl.tip.style.left = pct(c, v) + "%";
      drawTimeline(c);
    };
    handle.addEventListener("pointerdown", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      handle.setPointerCapture(ev.pointerId);
      handle.classList.add("dragging");
      c.media.pause();
      // The handle goes with the pointer from where it was taken: a click
      // beside its middle must not move the mark, on a long film by a minute.
      const from = ev.clientX, beside = c.tl.at(from) - c.cut.segments[i][k];
      let moved = false;
      const move = (e) => {
        moved = moved || Math.abs(e.clientX - from) >= SLIP;
        if (!moved) return;
        const v = viewOf(c); // no further than the bar shows
        set(Math.min(v.from + v.span, Math.max(v.from, c.tl.at(e.clientX) - beside)), true);
      };
      const up = () => {
        const at = c.cut.segments[i][k];
        c.tl.letGo(at);
        c.tl.dropped = moved && k === keyEdge(c) ? at : null;
        handle.classList.remove("dragging");
        c.tl.tip.hidden = true;
        handle.removeEventListener("pointermove", move);
        handle.removeEventListener("pointerup", up);
        handle.removeEventListener("pointercancel", up);
        // A click takes the handle for the arrow keys. After a drag they go
        // through the film: a mark never moves unasked.
        if (moved) c.tl.track.focus({ preventScroll: true }); else handle.focus({ preventScroll: true });
        render(c); // the times in the list follow
        if (moved) askKeys(c, 0);
      };
      handle.addEventListener("pointermove", move);
      handle.addEventListener("pointerup", up);
      handle.addEventListener("pointercancel", up);
    });
    handle.addEventListener("keydown", (ev) => {
      if (ev.key === " ") { // plays, as everywhere else: a handle cannot be pressed
        ev.preventDefault();
        ev.stopPropagation();
        c.controls.play();
        return;
      }
      if (ev.key !== "ArrowLeft" && ev.key !== "ArrowRight") return;
      ev.preventDefault();
      ev.stopPropagation();
      // A start that keeps to the key frames goes to the next one: a
      // smaller step would only bring it back. (To the one before it goes
      // by itself.)
      const at = c.cut.segments[i][k], key = snap.on && k === keyEdge(c) && keyOf(c, at);
      if (key && key.next && ev.key === "ArrowRight") { set(key.next); c.cut.segments[i][k] = Math.min(key.next, Marks.room(c.cut.segments, i, k, length(c))[1]); }
      else set(at + (ev.key === "ArrowLeft" ? -1 : 1) * (ev.shiftKey ? 1 : 0.1));
      c.tl.tip.hidden = true;
      // The times in the list follow once the keys rest (the handle keeps the focus).
      clearTimeout(c.tl.later);
      c.tl.later = setTimeout(() => { if (cur === c && isOpen()) render(c); }, 400);
    });
  }

  function markStart(c) {
    c.cut.start = now(c);
    render(c);
  }

  function markEnd(c) {
    const segs = Marks.end(c.cut.segments, c.cut.start, now(c));
    if (!segs) { toast(T("The end must come after the start."), true); return; }
    c.cut.segments = segs;
    c.cut.start = null;
    render(c);
  }

  function check(text, checked) {
    const input = h("input", { type: "checkbox" });
    input.checked = checked;
    return { input, label: h("label", { class: "check" }, input, h("span", { text })) };
  }

  // choice: one of a few, side by side.
  function choice(label, options, value, set) {
    return h("div", { class: "cut-choice", role: "group", "aria-label": label }, options.map(([v, text]) =>
      h("button", { type: "button", "data-v": v, "aria-pressed": String(v === value), text, onclick: () => set(v) })));
  }

  function render(c) {
    const cut = c.cut, panel = el("viewer-cut-panel");
    const mode = choice(T("What the marks mean"), [["keep", T("Keep what is marked")], ["drop", T("Remove what is marked")]], cut.mode, (v) => { cut.mode = v; render(c); });

    const notes = []; // of the rows, filled once the key frames are known
    c.tl.refresh = () => notes.forEach((fill) => fill());
    const list = h("ol", { class: "cut-list" }, cut.segments.map((seg, i) => {
      const really = h("span", { class: "cut-really" });
      const k = keyEdge(c); // removing parts, the film goes on where they end
      notes.push(() => note(c, really, seg[k], (time) => (k ? T("Goes on from {time}.", { time }) : T("Really begins at {time}.", { time })),
        (t) => { seg[k] = t; }, Marks.room(cut.segments, i, k, length(c))[1]));
      const inputs = [0, 1].map((k) => {
        const input = h("input", { class: "time", value: stamp(seg[k]), "aria-label": k ? T("End of part {n}", { n: i + 1 }) : T("Start of part {n}", { n: i + 1 }) });
        input.addEventListener("change", () => {
          const v = parse(input.value);
          const [lo, hi] = Marks.room(cut.segments, i, k, length(c) || v);
          // The page shows tenths, so what it shows for a neighbour must do.
          if (!(v >= lo - 0.06 && v <= hi + 0.06)) toast(T("The end must come after the start, and parts must not overlap."), true);
          else seg[k] = Math.min(hi, Math.max(lo, v));
          // The panel stays as it is: built anew, it would swallow the click
          // that left the field, on "Cut" for example.
          input.value = stamp(seg[k]);
          drawTimeline(c);
          sum();
          c.tl.refresh();
          askKeys(c);
        });
        input.addEventListener("keydown", (ev) => { if (ev.key === "Enter") input.blur(); });
        notes.push(() => { if (document.activeElement !== input) input.value = stamp(seg[k]); });
        return input;
      });
      const no = paint(h("button", { type: "button", class: "cut-no", text: String(i + 1), title: T("Go to its start"),
        onclick: () => { c.media.pause(); c.tl.seek(seg[0]); no.blur(); } }), i);
      const long = h("span", { class: "muted cut-long" });
      notes.push(() => { long.textContent = stamp(seg[1] - seg[0]); });
      // here puts the start or the end of this part to where the film is.
      const here = (k) => iconButton(k ? "end" : "start", k ? T("End of this part where the film is") : T("Start of this part where the film is"), () => {
        const v = now(c), [lo, hi] = Marks.room(cut.segments, i, k, length(c));
        if (v < lo || v > hi) { toast(T("The end must come after the start, and parts must not overlap."), true); return; }
        seg[k] = v;
        render(c);
      }, "cut-icon cut-here");
      const show = (ev) => {
        ev.currentTarget.blur();
        c.tl.stop = null;
        c.media.currentTime = seg[0];
        c.tl.stop = [seg[0], seg[1]];
        c.media.play().catch(() => { /* the user presses play */ });
      };
      return paint(h("li", {}, h("div", { class: "cut-head" }, no, long, really,
        iconButton("play", T("Plays this part and stops at its end"), show, "cut-icon cut-show"),
        iconButton("trash", T("Remove this part"), () => { cut.segments.splice(i, 1); render(c); }, "cut-icon cut-remove")),
      h("div", { class: "cut-span" }, here(0), inputs[0], h("span", { class: "muted", text: T("to") }), inputs[1], here(1))), i);
    }));

    const join = check(T("Join the parts into one file"), cut.join);
    const kepts = h("div", { class: "muted cut-sum" });
    const sum = () => {
      const stay = kept(c);
      join.label.hidden = stay.length < 2;
      kepts.textContent = stay.length && cut.segments.length ? T("Kept: {n} parts, {time} in all.", { n: stay.length, time: stamp(stay.reduce((s, [a, b]) => s + b - a, 0)) }) : "";
    };
    notes.push(sum);
    join.input.addEventListener("change", () => { cut.join = join.input.checked; });
    const trash = check(T("Delete the original once the cut is there"), cut.trash);
    trash.input.addEventListener("change", () => { cut.trash = trash.input.checked; });
    const format = choice(T("Format"), [["mp4", "MP4"], ["mkv", "MKV"], ["", T("Like the original")]], cut.format, (v) => { cut.format = v; render(c); });

    const go = h("button", { type: "button", class: "primary", text: T("Cut") });
    go.addEventListener("click", async () => {
      if (cut.start !== null) { toast(T("The part from {time} has no end yet. Mark its end, or take the start away.", { time: stamp(cut.start) }), true); return; }
      const parts = kept(c);
      if (!parts.length) { toast(T("Mark at least one part first."), true); return; }
      go.disabled = true;
      try {
        const ff = await get("/api/ffmpeg");
        if (!ff.available) throw { msg: "There is no FFmpeg for this computer." };
        if (!ff.installed && !(await UI.confirmDialog(T("Cut"), T("For this the program downloads FFmpeg once ({size}).", { size: size(ff.size) }), T("Download and cut")))) return;
        const wanted = await askSubtitles(c, parts);
        if (wanted === null) return;
        await Files.startJob("/api/files/cut", { vault: c.vault, path: c.entry.path, format: wanted, join: cut.join, trash: cut.trash,
          parts: spans(parts) });
        toast(T("Cutting. The new file ends in -cut and lands next to the original."));
        cut.segments = [];
        cut.start = null;
        if (cur === c) Player.close(); // nothing left to do here (0.49.1, the user's wish)
      } catch (err) {
        toast(T(err.msg || "Something went wrong.", err.args), true);
      } finally {
        go.disabled = false;
      }
    });

    const snapping = check(T("Snap to key frames"), snap.on);
    snapping.label.title = T("Without encoding anew a part can only begin at a key frame. With this the start goes there, so you see exactly what you get.");
    snapping.input.addEventListener("change", () => {
      snap.on = snapping.input.checked;
      if (snap.on) snapAll(c);
      render(c);
    });
    // One line under the bar: what to do next, or what the colours mean.
    const told = h("span", {});
    notes.push(() => {
      told.textContent = cut.start !== null ? T("Start at {time}. Now play to its end.", { time: stamp(cut.start) }) :
        !cut.segments.length ? T("Play to the start of a part, then mark it.") : cut.mode === "drop" ? T("The hatched parts go, the rest stays.") : T("Coloured stays, hatched goes.");
    });
    const startNote = h("span", { class: "cut-really" });
    if (cut.start !== null && cut.mode === "keep") notes.push(() => cut.start !== null && note(c, startNote, cut.start, (time) => T("Really begins at {time}.", { time }), (t) => { cut.start = t; }, length(c)));
    c.tl.told.replaceChildren(told, startNote,
      cut.start === null ? "" : h("button", { type: "button", class: "link danger", text: T("Take the start away"), onclick: () => { cut.start = null; render(c); } }));
    // The time line stays in the page: taken out for a moment, a handle would
    // lose the focus, and the next arrow key move the film instead.
    const { main, side } = c.tl;
    if (panel.firstChild !== main) panel.replaceChildren(main, side);
    if (!c.tl.marksRow) {
      const mark = (name, text, title, fn) => { const b = iconButton(name, title, () => fn(c), "cut-soft"); b.append(h("span", { text })); return b; };
      c.tl.marksRow = h("div", { class: "cut-marks" }, mark("start", T("Part start"), T("Start here (I)"), markStart), mark("end", T("Part end"), T("End here (O)"), markEnd));
      c.tl.tools = h("div", { class: "cut-tools" });
      main.prepend(h("div", { class: "cut-top" }, c.tl.marksRow, c.tl.tools));
      main.append(c.tl.told);
    }
    c.tl.tools.replaceChildren(snapping.label, c.tl.zoomBox);
    side.replaceChildren(
      mode, list,
      h("div", { class: "cut-go" }, kepts, join.label, trash.label, format, go),
      h("div", { class: "muted cut-help" }, h("div", { text: snap.on ? T("Every start goes to the key frame before it, because a part can begin nowhere else. Nothing is encoded anew.") :
        T("Every part starts at the key frame before its start, so it can begin a few seconds early. Nothing is encoded anew.") }),
        h("div", { class: "cut-keys", text: T("Space pause · ← → 10 s, with Shift 1 minute, with Ctrl 1 s · , . one picture back or ahead · I start · O end · a click on a handle, then the arrow keys move it") })));
    c.tl.refresh();
    drawTimeline(c);
    askKeys(c);
  }

  const spans = (parts) => parts.map(([a, b]) => ({ start: a, end: b }));

  // askSubtitles says before the cut what becomes of the subtitles (0.48,
  // the user's wish): an MP4 is saved without them, they come beside it
  // under the same name. The answer is the format to cut into, null to
  // leave it.
  async function askSubtitles(c, parts) {
    const format = c.cut.format;
    const plan = await UI.post("/api/files/cut", { vault: c.vault, path: c.entry.path, format, parts: spans(parts), look: true });
    const lines = [];
    if (plan.format !== format && format === "mp4") lines.push(T("The picture of this film does not fit into an MP4, so the cut becomes an MKV."));
    if (plan.text) lines.push(plan.text === 1 ? T("The subtitles are taken out of the film and saved as an SRT file beside it, with the same name. Most players find them by themselves.") :
      T("The {n} subtitle tracks are taken out of the film and saved as SRT files beside it. The first has exactly the same name as the film, the others also their language. Most players find them by themselves.", { n: plan.text }));
    if (plan.picture) lines.push(T("Subtitles that are pictures (Blu-ray, DVD) cannot become an SRT file. They come beside the film unchanged, as .sup or .mks: {n}. Infuse and VLC can show them.", { n: plan.picture }));
    if (plan.lost) lines.push(T("Subtitle tracks that cannot be kept: {n}.", { n: plan.lost }));
    if (plan.unknown) lines.push(T("If the film has subtitles, they are saved as files of their own beside it, with the same name."));
    if (!lines.length) return format;
    const mkv = plan.format !== "mkv";
    if (mkv) lines.push(T("In an MKV they would stay inside the film."));
    return new Promise((resolve) => {
      let answer = null;
      const pick = (v) => { answer = v; UI.closeDialog(); };
      UI.openDialog([
        h("h2", { text: mkv ? T("The subtitles leave the film") : T("The cut becomes an MKV") }),
        ...lines.map((text) => h("p", { text })),
        h("div", { class: "dialog-buttons" },
          h("button", { type: "button", class: "ghost", onclick: () => pick(null), text: T("Cancel") }),
          mkv ? h("button", { type: "button", class: "ghost", onclick: () => pick("mkv"), text: T("Cut as MKV") }) : null,
          h("button", { type: "button", class: "primary", onclick: () => pick(format), text: mkv ? T("Go on") : T("Cut") })),
      ], () => resolve(answer));
    });
  }

  // pick: the picture of this moment of the film c becomes its preview
  // picture in the list (0.30); b is the button of the viewer's bar.
  async function pick(c, b) {
    if (!c || !c.media || b.disabled) return;
    b.disabled = true;
    try {
      const ff = await get("/api/ffmpeg");
      if (!ff.available) throw { msg: "There is no FFmpeg for this computer." };
      if (!ff.installed) throw { msg: "FFmpeg is needed for the picture of a film." };
      const at = now(c);
      await UI.post("/api/thumbs/pick", { vault: c.vault, path: c.entry.path, at });
      const dir = c.entry.path.includes("/") ? c.entry.path.slice(0, c.entry.path.lastIndexOf("/")) : "";
      Thumbs.forget(c.vault, dir);
      document.dispatchEvent(new Event("cc-folders"));
      toast(T("Preview picture taken at {time}.", { time: stamp(at) }));
    } catch (err) {
      toast(T(err.msg || "Something went wrong.", err.args), true);
    } finally {
      b.disabled = false;
    }
  }

  // toggle opens or closes the panel for the film c of the viewer.
  function toggle(c) {
    const panel = el("viewer-cut-panel");
    if (isOpen() && cur === c) { panel.hidden = true; return; }
    if (!c || !c.media || c.entry.kind !== "video" || !UI.mode.change) return;
    cur = c;
    const key = c.vault + "\n" + c.entry.path;
    if (!marksOf.has(key)) marksOf.set(key, { segments: [], start: null, mode: "keep", join: true, trash: false, format: "mp4", keys: new Map() });
    c.cut = marksOf.get(key);
    if (!c.tl) c.tl = makeTimeline(c);
    render(c);
    panel.hidden = false;
  }

  // close: the viewer shows another file or closes.
  function close() {
    if (cur && cur.tl) for (const t of ["later", "asking", "late", "rest"]) clearTimeout(cur.tl[t]);
    cur = null;
    const panel = el("viewer-cut-panel");
    panel.hidden = true;
    panel.replaceChildren();
  }

  // step goes one picture back or ahead; at another rate than 25 pictures a
  // second it is about one.
  const PICTURE = 0.04;
  function step(c, seconds) {
    c.media.pause();
    c.tl.seek(Math.min(length(c), Math.max(0, now(c) + seconds)));
  }

  // key: I, O, comma and full stop while the panel is open; true when the key was used.
  function key(k) {
    if (!isOpen()) return false;
    cur.tl.settle();
    // In full screen the panel is hidden: the picture says what was marked.
    if (k === "i") { markStart(cur); cur.controls.osd(T("Start marked: {time}", { time: stamp(now(cur)) })); return true; }
    if (k === "o") {
      const before = cur.cut.segments;
      markEnd(cur);
      if (cur.cut.segments !== before) cur.controls.osd(T("End marked: {time}", { time: stamp(now(cur)) }));
      return true;
    }
    if (k === "," || k === ".") { step(cur, k === "," ? -PICTURE : PICTURE); return true; }
    return k === "n" || k === "p"; // no step to another file by a slip of the finger while cutting
  }

  // second goes one second back or ahead (Ctrl and an arrow key).
  const second = (by) => { if (isOpen()) { cur.tl.settle(); step(cur, by); } };

  document.addEventListener("pointerdown", (ev) => {
    if (isOpen() && !(ev.target.closest && ev.target.closest(".cut-track"))) cur.tl.settle();
  }, true);

  return { toggle, close, key, second, isOpen, stamp, parse, pick, Marks };
})();
