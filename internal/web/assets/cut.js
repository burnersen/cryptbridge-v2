// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// Cutting a film without loss, as in vault-player: a bar over the whole
// length of the film under the picture. Every marked part has its number and
// a colour of its own, in the bar and in the list, and handles to drag; what
// goes is plain, or hatched when the marked parts are the ones to remove. A
// line shows where the film is. The marks go to the program, which cuts with FFmpeg without
// encoding anything anew (internal/server/cut.go); the new file lands
// next to the original as NAME-cut. Keys while the panel is open: I marks
// a start, O an end, comma and full stop go one picture back and ahead. The
// bar is the one time line then (0.48.1, the user's wish): style.css hides
// that of the player.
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
  const pct = (c, t) => { const d = length(c); return d ? Math.min(100, Math.max(0, (t / d) * 100)) : 0; };
  const isOpen = () => !!cur && !el("viewer-cut-panel").hidden;

  const kept = (c) => Marks.kept(c.cut.segments, c.cut.mode, length(c));

  function makeTimeline(c) {
    const m = c.media, tl = {};
    tl.track = h("div", { class: "cut-track", tabindex: "0", role: "slider", "aria-label": T("Position in the film") });
    tl.kept = h("div", { class: "cut-layer" });
    tl.early = h("div", { class: "cut-layer" });
    tl.marks = h("div", { class: "cut-layer" });
    tl.pending = h("div", { class: "cut-pending", hidden: true });
    tl.playhead = h("div", { class: "cut-playhead" });
    tl.tip = h("div", { class: "cut-tip", hidden: true });
    tl.track.append(tl.kept, tl.early, tl.pending, tl.marks, tl.playhead, tl.tip);
    tl.now = h("span", { class: "cut-now" });
    tl.right = h("span", {});
    tl.legend = h("span", { class: "cut-legend" });
    tl.el = h("div", { class: "cut-bar" }, tl.track, h("div", { class: "cut-scale" }, h("span", { text: stamp(0) }), tl.now, tl.legend, tl.right));

    // at: the time at the place x of the screen, also beyond the ends.
    tl.at = (x) => {
      const r = tl.track.getBoundingClientRect();
      return (x - r.left) / Math.max(1, r.width) * length(c);
    };
    tl.timeAt = (x) => Marks.fit(tl.at(x), [0, length(c)]);
    // seek goes to t. rough is for the way there while dragging: Safari and
    // Firefox then show the key frame near it at once. Where one lets go it
    // must be exact, or the next mark lands seconds beside it. A film played
    // live counts its time itself (tracks.js), which fastSeek knows nothing of.
    tl.seek = (t, rough) => {
      tl.near = !!rough && typeof m.fastSeek === "function" && !Tracks.isLive(c) && Math.abs(m.currentTime - t) > 5;
      if (tl.near) m.fastSeek(t); else m.currentTime = t;
      drawPlayhead(c, t);
    };
    // A click or a drag on the bar: the film follows.
    tl.track.addEventListener("pointerdown", (ev) => {
      if (ev.target.closest(".cut-handle") || !length(c)) return;
      ev.preventDefault();
      tl.track.setPointerCapture(ev.pointerId);
      tl.track.focus({ preventScroll: true }); // not a handle any more: the arrow keys go through the film again
      let at = tl.timeAt(ev.clientX);
      tl.seek(at, true);
      const move = (e) => { at = tl.timeAt(e.clientX); tl.seek(at, true); };
      const up = () => {
        if (tl.near) tl.seek(at);
        for (const n of ["pointermove", "pointerup", "pointercancel"]) tl.track.removeEventListener(n, n === "pointermove" ? move : up);
      };
      tl.track.addEventListener("pointermove", move);
      tl.track.addEventListener("pointerup", up);
      tl.track.addEventListener("pointercancel", up);
    });
    for (const n of ["timeupdate", "seeking", "loadedmetadata", "durationchange"]) {
      m.addEventListener(n, () => { if (cur === c && isOpen()) (n === "durationchange" || n === "loadedmetadata" ? drawTimeline : drawPlayhead)(c); });
    }
    return tl;
  }

  function drawPlayhead(c, at) {
    const tl = c.tl, cut = c.cut;
    const t = at === undefined ? c.media.currentTime : at;
    tl.playhead.style.left = pct(c, t) + "%";
    tl.track.setAttribute("aria-valuetext", stamp(t));
    tl.now.textContent = stamp(t);
    tl.right.textContent = stamp(length(c));
    // A start is set: the part grows from there to where the film is now.
    if (cut.start === null) { tl.pending.hidden = true; return; }
    // Before the start only its line shows: the start stays where it was set.
    tl.pending.hidden = false;
    tl.pending.style.left = pct(c, cut.start) + "%";
    tl.pending.style.width = Math.max(0, pct(c, t) - pct(c, cut.start)) + "%";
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
    // No hint before the first part (0.30.2, the user's wish: the buttons say it).
    tl.legend.hidden = !segs.length;
    tl.legend.textContent = segs.length ? (drop ? T("The hatched parts go, the rest stays.") : T("The coloured parts stay.")) : "";
    const stay = drop && segs.length ? kept(c) : []; // else the parts themselves show it
    while (tl.kept.children.length > stay.length) tl.kept.lastChild.remove();
    while (tl.kept.children.length < stay.length) tl.kept.append(h("div", { class: "cut-kept" }));
    stay.forEach(([a, b], i) => {
      const box = tl.kept.children[i];
      box.style.left = pct(c, a) + "%";
      box.style.width = Math.max(0.3, pct(c, b) - pct(c, a)) + "%";
    });
    // What comes along before a part, from the key frame on.
    tl.early.replaceChildren(...(drop ? stay : segs).filter(([a]) => early(c, a)).map(([a]) => {
      const from = pct(c, early(c, a).begin), box = h("div", { class: "cut-early" });
      box.style.left = from + "%";
      box.style.width = pct(c, a) - from + "%";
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
      box.style.left = pct(c, a) + "%";
      box.style.width = Math.max(0.3, pct(c, b) - pct(c, a)) + "%";
      box.firstChild.hidden = tl.track.offsetWidth * (b - a) / Math.max(1, length(c)) < 22; // no room for the number
      box.title = stamp(a) + " " + T("to") + " " + stamp(b);
    });
    drawPlayhead(c);
  }

  // A copied picture can begin only at a key frame, so a part begins at the
  // one before its start. The program is asked where that is (0.48.1, the
  // user's wish: to see where the cut really begins); what it said is kept
  // by start in cut.keys.
  const early = (c, start) => { const k = c.cut.keys.get(start); return k && start - k.begin > 0.05 ? k : null; };
  function askKeys(c) {
    clearTimeout(c.tl.asking);
    c.tl.asking = setTimeout(async () => {
      const starts = [...new Set([...kept(c).map(([a]) => a), ...(c.cut.start === null ? [] : [c.cut.start])])].filter((t) => t > 0 && !c.cut.keys.has(t));
      if (!c.cut.segments.length && c.cut.start === null) return;
      if (!starts.length || c.tl.busy) return; // busy: asked again after the answer
      c.tl.busy = true;
      let known = false;
      try {
        const { keys } = await UI.post("/api/files/cut/keys", { vault: c.vault, path: c.entry.path, starts });
        (keys || []).forEach((k, i) => c.cut.keys.set(starts[i], k));
        known = !!keys;
      } catch (err) {
        console.warn("key frames", err); // the cut works without
      }
      c.tl.busy = false;
      if (!known || cur !== c || !isOpen()) return;
      drawTimeline(c);
      c.tl.notes();
      askKeys(c);
    }, 400);
  }

  // note says beside a mark at start where the film really begins there, and
  // offers the next key frame; move gets it, last is the latest it may be.
  function note(c, box, start, text, move, last) {
    const k = early(c, start);
    box.replaceChildren(...(k ? [h("span", { class: "muted", text: text(stamp(k.begin)) }),
      k.next && k.next <= last ? h("button", { type: "button", class: "link", text: T("Only from {time}", { time: stamp(k.next) }),
        title: T("The next place where a cut without loss can begin: nothing comes along before it."), onclick: () => { move(k.next); render(c); } }) : ""] : []));
  }

  // Dragging the start (k = 0) or the end (k = 1) of part i; the film shows the picture there.
  const SLIP = 3; // px a click may move without moving the handle
  function handleDrag(c, handle, i, k) {
    const set = (t, rough) => {
      const segs = c.cut.segments;
      const v = segs[i][k] = Marks.fit(t, Marks.room(segs, i, k, length(c)));
      c.tl.seek(v, rough);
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
        if (moved) set(c.tl.at(e.clientX) - beside, true);
      };
      const up = () => {
        if (!moved || c.tl.near) c.tl.seek(c.cut.segments[i][k]);
        handle.classList.remove("dragging");
        c.tl.tip.hidden = true;
        handle.removeEventListener("pointermove", move);
        handle.removeEventListener("pointerup", up);
        handle.removeEventListener("pointercancel", up);
        // A click takes the handle for the arrow keys. After a drag they go
        // through the film: a mark never moves unasked.
        if (moved) c.tl.track.focus({ preventScroll: true }); else handle.focus({ preventScroll: true });
        render(c); // the times in the list follow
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
      set(c.cut.segments[i][k] + (ev.key === "ArrowLeft" ? -1 : 1) * (ev.shiftKey ? 1 : 0.1));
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

  function render(c) {
    const cut = c.cut, panel = el("viewer-cut-panel");
    const mode = h("select", { "aria-label": T("What the marks mean") },
      h("option", { value: "keep", text: T("Keep the marked parts") }),
      h("option", { value: "drop", text: T("Remove the marked parts (adverts, say)") }));
    mode.value = cut.mode;
    mode.addEventListener("change", () => { cut.mode = mode.value; render(c); });

    const notes = []; // of the rows, filled once the key frames are known
    c.tl.notes = () => notes.forEach((fill) => fill());
    const list = h("ol", { class: "cut-list" }, cut.segments.map((seg, i) => {
      const really = h("span", { class: "cut-really" });
      const k = cut.mode === "keep" ? 0 : 1; // removing parts, the film goes on where they end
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
          c.tl.notes();
          askKeys(c);
        });
        input.addEventListener("keydown", (ev) => { if (ev.key === "Enter") input.blur(); });
        return input;
      });
      const no = paint(h("button", { type: "button", class: "cut-no", text: String(i + 1), title: T("Go to its start"),
        onclick: () => { c.media.pause(); c.tl.seek(seg[0]); no.blur(); } }), i);
      const long = h("span", { class: "muted cut-long" });
      notes.push(() => { long.textContent = stamp(seg[1] - seg[0]); });
      return h("li", { class: "cut-row" }, no, inputs[0], h("span", { text: T("to") }), inputs[1], long,
        h("button", { type: "button", class: "link", text: T("Show"), onclick: (ev) => { ev.currentTarget.blur(); c.media.currentTime = seg[0]; c.media.play().catch(() => { /* the user presses play */ }); } }),
        h("button", { type: "button", class: "link danger", text: T("Remove"), onclick: () => { cut.segments.splice(i, 1); render(c); } }), really);
    }));

    const join = check(T("Join the parts into one file"), cut.join);
    const kepts = h("div", { class: "muted cut-sum" });
    const sum = () => {
      const stay = kept(c);
      join.label.hidden = stay.length < 2;
      kepts.textContent = stay.length && cut.segments.length ? T("Kept: {n} parts, {time} in all.", { n: stay.length, time: stamp(stay.reduce((s, [a, b]) => s + b - a, 0)) }) : "";
    };
    sum();
    join.input.addEventListener("change", () => { cut.join = join.input.checked; });
    const trash = check(T("Delete the original once the cut is there"), cut.trash);
    trash.input.addEventListener("change", () => { cut.trash = trash.input.checked; });
    const format = h("select", { "aria-label": T("Format") },
      h("option", { value: "mp4", text: "MP4" }), h("option", { value: "mkv", text: "MKV" }), h("option", { value: "", text: T("Same format as the original") }));
    format.value = cut.format;
    format.addEventListener("change", () => { cut.format = format.value; });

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
        if (cur === c) render(c);
      } catch (err) {
        toast(T(err.msg || "Something went wrong.", err.args), true);
      } finally {
        go.disabled = false;
      }
    });

    const startNote = h("span", { class: "cut-really" });
    if (cut.start !== null && cut.mode === "keep") notes.push(() => note(c, startNote, cut.start, (time) => T("Really begins at {time}.", { time }), (t) => { cut.start = t; }, length(c)));
    // The time line stays in the page: taken out for a moment, a handle would
    // lose the focus, and the next arrow key move the film instead.
    if (panel.firstChild !== c.tl.el) panel.replaceChildren(c.tl.el);
    while (panel.lastChild !== c.tl.el) panel.lastChild.remove();
    panel.append(
      // A finger has no keys: buttons for the small steps (style.css shows them).
      h("div", { class: "cut-row cut-steps" }, [["−1 s", T("One second back"), -1], [T("−1 picture"), T("One picture back"), -PICTURE],
        [T("+1 picture"), T("One picture ahead"), PICTURE], ["+1 s", T("One second ahead"), 1]].map(([text, title, by]) =>
        h("button", { type: "button", class: "ghost", text, title, "aria-label": title, onclick: () => step(c, by) }))),
      h("div", { class: "cut-row cut-marks" },
        h("button", { type: "button", class: "primary", text: touch ? T("Start here") : T("Start here (I)"), onclick: () => markStart(c) }),
        h("button", { type: "button", class: "primary", text: touch ? T("End here") : T("End here (O)"), onclick: () => markEnd(c) }),
        h("span", { class: "muted", text: cut.start === null ? T("Play to the start of a part, then mark it.") : T("Start at {time}. Now play to its end.", { time: stamp(cut.start) }) }),
        startNote,
        cut.start === null ? "" : h("button", { type: "button", class: "link danger", text: T("Take the start away"), onclick: () => { cut.start = null; render(c); } }), mode),
      list,
      h("div", { class: "cut-row cut-go" }, kepts, join.label, trash.label, format, go),
      h("div", { class: "muted" }, h("div", { text: T("Every part starts at the key frame before its start, so it can begin a few seconds early. Nothing is encoded anew.") }),
        h("div", { class: "cut-keys", text: T("Space pause · ← → 10 s, with Shift 1 minute · , . one picture back or ahead · I start · O end · a click on a handle, then the arrow keys move it") })));
    c.tl.notes();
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
      document.dispatchEvent(new Event("cb2-folders"));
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
    if (cur && cur.tl) { clearTimeout(cur.tl.later); clearTimeout(cur.tl.asking); }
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

  return { toggle, close, key, isOpen, stamp, parse, pick, Marks };
})();
