// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// Cutting a film without loss, as in vault-player: a bar over the whole
// length of the film under the picture. What stays is green, what goes is
// red, the marked parts have handles to drag, a line shows where the film
// is. The marks go to the program, which cuts with FFmpeg without
// encoding anything anew (internal/server/cut.go); the new file lands
// next to the original as NAME-cut. Keys while the panel is open: I marks
// a start, O an end.
"use strict";

const Cut = (() => {
  const { el, h, get, toast, size } = UI;
  const MIN = 0.5; // the shortest part, in seconds
  let cur = null;  // the film of the open panel (the viewer's c), with c.cut and c.tl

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

  // kept: the parts that stay, as the program should cut them.
  function kept(c) {
    const segs = c.cut.segments;
    if (c.cut.mode === "keep") return segs.filter(([a, b]) => b - a >= MIN);
    const out = [];
    let from = 0;
    for (const [a, b] of segs) {
      if (a - from >= MIN) out.push([from, a]);
      from = Math.max(from, b);
    }
    if (length(c) - from >= MIN) out.push([from, length(c)]);
    return out;
  }

  function makeTimeline(c) {
    const m = c.media, tl = {};
    tl.track = h("div", { class: "cut-track", tabindex: "0", role: "slider", "aria-label": T("Position in the film") });
    tl.kept = h("div", { class: "cut-layer" });
    tl.marks = h("div", { class: "cut-layer" });
    tl.pending = h("div", { class: "cut-pending", hidden: true });
    tl.playhead = h("div", { class: "cut-playhead" });
    tl.tip = h("div", { class: "cut-tip", hidden: true });
    tl.track.append(tl.kept, tl.pending, tl.marks, tl.playhead, tl.tip);
    tl.now = h("span", { class: "cut-now" });
    tl.right = h("span", {});
    tl.legend = h("span", { class: "cut-legend" });
    tl.el = h("div", { class: "cut-bar" }, tl.track, h("div", { class: "cut-scale" }, h("span", { text: stamp(0) }), tl.now, tl.legend, tl.right));

    tl.timeAt = (x) => {
      const r = tl.track.getBoundingClientRect();
      const f = Math.min(1, Math.max(0, (x - r.left) / Math.max(1, r.width)));
      return Math.round(f * length(c) * 10) / 10;
    };
    tl.seek = (t) => {
      if (typeof m.fastSeek === "function" && Math.abs(m.currentTime - t) > 5) m.fastSeek(t); else m.currentTime = t;
      drawPlayhead(c, t);
    };
    // A click or a drag on the bar: the film follows.
    tl.track.addEventListener("pointerdown", (ev) => {
      if (ev.target.closest(".cut-handle") || !length(c)) return;
      ev.preventDefault();
      tl.track.setPointerCapture(ev.pointerId);
      tl.seek(tl.timeAt(ev.clientX));
      const move = (e) => tl.seek(tl.timeAt(e.clientX));
      const up = () => {
        for (const n of ["pointermove", "pointerup", "pointercancel"]) tl.track.removeEventListener(n, n === "pointermove" ? move : up);
      };
      tl.track.addEventListener("pointermove", move);
      tl.track.addEventListener("pointerup", up);
      tl.track.addEventListener("pointercancel", up);
    });
    tl.track.addEventListener("keydown", (ev) => {
      const step = ev.shiftKey ? 30 : 5;
      if (ev.key === "ArrowLeft") tl.seek(Math.max(0, m.currentTime - step));
      else if (ev.key === "ArrowRight") tl.seek(Math.min(length(c), m.currentTime + step));
      else return;
      ev.preventDefault();
      ev.stopPropagation();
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
    const a = Math.min(cut.start, t), b = Math.max(cut.start, t);
    tl.pending.hidden = false;
    tl.pending.style.left = pct(c, a) + "%";
    tl.pending.style.width = Math.max(0.4, pct(c, b) - pct(c, a)) + "%";
    tl.pending.classList.toggle("from-start", t >= cut.start);
  }

  // drawTimeline draws what stays, what goes and the handles of the parts.
  function drawTimeline(c) {
    const tl = c.tl, cut = c.cut, segs = cut.segments;
    tl.track.classList.toggle("has-parts", segs.length > 0);
    // No hint before the first part (0.30.2, the user's wish: the buttons say it).
    tl.legend.hidden = !segs.length;
    tl.legend.textContent = segs.length ? T("Green stays, red goes.") : "";
    const stay = segs.length ? kept(c) : [];
    while (tl.kept.children.length > stay.length) tl.kept.lastChild.remove();
    while (tl.kept.children.length < stay.length) tl.kept.append(h("div", { class: "cut-kept" }));
    stay.forEach(([a, b], i) => {
      const box = tl.kept.children[i];
      box.style.left = pct(c, a) + "%";
      box.style.width = Math.max(0.3, pct(c, b) - pct(c, a)) + "%";
    });
    // The handles are built anew only when the number of parts changes: one being dragged stays the same element.
    if (tl.marks.children.length !== segs.length) {
      tl.marks.replaceChildren(...segs.map((_, i) => h("div", { class: "cut-mark" }, [0, 1].map((k) => {
        const handle = h("button", { type: "button", class: "cut-handle " + (k ? "end" : "start"),
          "aria-label": k ? T("End of part {n}", { n: i + 1 }) : T("Start of part {n}", { n: i + 1 }) });
        handleDrag(c, handle, i, k);
        return handle;
      }))));
    }
    segs.forEach(([a, b], i) => {
      const box = tl.marks.children[i];
      box.style.left = pct(c, a) + "%";
      box.style.width = Math.max(0.3, pct(c, b) - pct(c, a)) + "%";
      box.title = stamp(a) + " " + T("to") + " " + stamp(b);
    });
    drawPlayhead(c);
  }

  // Dragging the start (k = 0) or the end (k = 1) of part i; the film shows the picture there.
  function handleDrag(c, handle, i, k) {
    const set = (t) => {
      const segs = c.cut.segments, seg = segs[i];
      const lo = k === 0 ? (i > 0 ? segs[i - 1][1] : 0) : seg[0] + MIN;
      const hi = k === 0 ? seg[1] - MIN : (i < segs.length - 1 ? segs[i + 1][0] : length(c));
      const v = Math.round(Math.min(hi, Math.max(lo, t)) * 10) / 10;
      seg[k] = v;
      c.tl.seek(v);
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
      const move = (e) => set(c.tl.timeAt(e.clientX));
      const up = () => {
        handle.classList.remove("dragging");
        c.tl.tip.hidden = true;
        handle.removeEventListener("pointermove", move);
        handle.removeEventListener("pointerup", up);
        handle.removeEventListener("pointercancel", up);
        render(c); // the times in the list follow
      };
      handle.addEventListener("pointermove", move);
      handle.addEventListener("pointerup", up);
      handle.addEventListener("pointercancel", up);
    });
    handle.addEventListener("keydown", (ev) => {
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
    const end = now(c), start = c.cut.start === null ? 0 : c.cut.start;
    if (end - start < MIN) { toast(T("The end must come after the start."), true); return; }
    // A part that overlaps others swallows them: parts never overlap.
    const rest = c.cut.segments.filter(([a, b]) => b <= start || a >= end);
    const hit = c.cut.segments.filter(([a, b]) => !(b <= start || a >= end));
    const seg = [Math.min(start, ...hit.map((s) => s[0])), Math.max(end, ...hit.map((s) => s[1]))];
    c.cut.segments = [...rest, seg].sort((a, b) => a[0] - b[0]);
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

    const list = h("ol", { class: "cut-list" }, cut.segments.map((seg, i) => {
      const inputs = [0, 1].map((k) => {
        const input = h("input", { class: "time", value: stamp(seg[k]), "aria-label": k ? T("End") : T("Start") });
        input.addEventListener("change", () => {
          const v = parse(input.value);
          const lo = k === 0 ? (i > 0 ? cut.segments[i - 1][1] : 0) : seg[0] + MIN;
          const hi = k === 0 ? seg[1] - MIN : (i < cut.segments.length - 1 ? cut.segments[i + 1][0] : length(c) || v);
          if (isNaN(v) || v < lo || v > hi) toast(T("The end must come after the start, and parts must not overlap."), true);
          else seg[k] = v;
          render(c);
        });
        return input;
      });
      return h("li", { class: "cut-row" }, inputs[0], h("span", { text: T("to") }), inputs[1],
        h("button", { type: "button", class: "link", text: T("Show"), onclick: () => { c.media.currentTime = seg[0]; c.media.play().catch(() => { /* the user presses play */ }); } }),
        h("button", { type: "button", class: "link danger", text: T("Remove"), onclick: () => { cut.segments.splice(i, 1); render(c); } }));
    }));

    const stay = kept(c);
    const total = stay.reduce((s, [a, b]) => s + b - a, 0);
    const join = check(T("Join the parts into one file"), cut.join);
    join.label.hidden = stay.length < 2;
    join.input.addEventListener("change", () => { cut.join = join.input.checked; });
    const trash = check(T("Delete the original once the cut is there"), cut.trash);
    trash.input.addEventListener("change", () => { cut.trash = trash.input.checked; });
    const format = h("select", { "aria-label": T("Format") },
      h("option", { value: "mp4", text: "MP4" }), h("option", { value: "mkv", text: "MKV" }), h("option", { value: "", text: T("Same format as the original") }));
    format.value = cut.format;
    format.addEventListener("change", () => { cut.format = format.value; });

    const go = h("button", { type: "button", class: "primary", text: T("Cut") });
    go.addEventListener("click", async () => {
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

    panel.replaceChildren(c.tl.el,
      h("div", { class: "cut-row between" }, h("strong", { text: T("Cut without losing quality") }), mode),
      h("div", { class: "cut-row cut-marks" },
        h("button", { type: "button", class: "primary", text: T("Start here (I)"), onclick: () => markStart(c) }),
        h("button", { type: "button", class: "primary", text: T("End here (O)"), onclick: () => markEnd(c) }),
        h("span", { class: "muted", text: cut.start === null ? T("Play to the start of a part, then mark it.") : T("Start at {time}. Now play to its end.", { time: stamp(cut.start) }) })),
      list,
      h("div", { class: "cut-row" }, pickButton(c)),
      h("div", { class: "muted", text: stay.length && cut.segments.length ? T("Kept: {n} parts, {time} in all.", { n: stay.length, time: stamp(total) }) : "" }),
      h("div", { class: "cut-row" }, join.label, trash.label, format),
      h("div", { class: "cut-row between" },
        h("span", { class: "muted", text: T("Every part starts at the key frame before its start, so it can begin a few seconds early. Nothing is encoded anew.") }), go));
    drawTimeline(c);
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

  // pickButton: the picture of this moment becomes the preview picture of
  // the film in the list (0.30).
  function pickButton(c) {
    const b = h("button", { type: "button", class: "ghost", text: T("Use this moment as the preview picture") });
    b.addEventListener("click", () => pick(c, b));
    return b;
  }

  // pick takes the picture of this moment of the film c; b is the button
  // pressed (the one of the cutting panel, or since 0.33 the one in the
  // bar of the viewer).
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
    if (!c.cut) c.cut = { segments: [], start: null, mode: "keep", join: true, trash: false, format: "mp4" };
    if (!c.tl) c.tl = makeTimeline(c);
    render(c);
    panel.hidden = false;
  }

  // close: the viewer shows another file or closes.
  function close() {
    if (cur) clearTimeout(cur.tl && cur.tl.later);
    cur = null;
    const panel = el("viewer-cut-panel");
    panel.hidden = true;
    panel.replaceChildren();
  }

  // key: I and O while the panel is open; true when the key was used.
  function key(k) {
    if (!isOpen()) return false;
    if (k === "i") { markStart(cur); return true; }
    if (k === "o") { markEnd(cur); return true; }
    return k === "n" || k === "p"; // no step to another file by a slip of the finger while cutting
  }

  return { toggle, close, key, isOpen, stamp, parse, pick };
})();
