// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Pictures in the viewer (0.30), as a photo viewer does it: always fitted
// to the screen; a double click or F for full screen; the mouse wheel, two
// fingers or + and - zoom where the pointer is, a drag moves the zoomed
// picture, a double click or 0 fits it again; ← and → (or a swipe) go to
// the one before or after, which is loaded ahead so it shows at once; S
// starts and stops a slideshow. The page stays at its size: the zoom is
// the picture's own (a transform), not the browser's.
"use strict";

const Picture = (() => {
  const { el, h, post, toast } = UI;
  const MAX = 8;              // the most a picture is zoomed
  const SPEEDS = [3, 5, 8];   // seconds of a slide, S goes through them, then stops

  let st = null;              // the picture on show: { c, img, scale, x, y }
  let ahead = new Map();      // path -> { url, at }: the next picture, loaded ahead
  let slides = { timer: 0, speed: 0 };

  const viewer = () => el("viewer");
  const inFullscreen = () => (document.fullscreenElement || document.webkitFullscreenElement) === viewer();

  // pseudo: the page's own full screen where the browser has none for a
  // picture (the iPhone gives it to videos only, 0.30.1): the bar and the
  // details go, the picture takes the whole screen. A tap or Esc ends it.
  let pseudo = false;
  let tapTimer = 0;
  const canFull = () => {
    const v = viewer();
    return !!(v.requestFullscreen || v.webkitRequestFullscreen) && !!(document.fullscreenEnabled || document.webkitFullscreenEnabled);
  };
  function setPseudo(on) {
    pseudo = on;
    viewer().classList.toggle("pic-full", on);
    if (st) fit();
  }

  function fullscreen() {
    if (pseudo) { setPseudo(false); return; }
    if (document.fullscreenElement || document.webkitFullscreenElement) {
      (document.exitFullscreen || document.webkitExitFullscreen).call(document);
      return;
    }
    if (!canFull()) { setPseudo(true); return; }
    const v = viewer();
    try {
      const p = v.requestFullscreen ? v.requestFullscreen() : v.webkitRequestFullscreen();
      if (p && p.catch) p.catch(() => setPseudo(true));
    } catch (e) {
      setPseudo(true);
    }
  }

  // ---------- zoom and move ----------

  function apply() {
    if (!st) return;
    st.img.style.transform = st.scale === 1 ? "" : "translate(" + st.x + "px, " + st.y + "px) scale(" + st.scale + ")";
    el("viewer-body").classList.toggle("zoomed", st.scale > 1);
  }

  // keep: the picture never leaves the screen while zoomed.
  function keep() {
    const body = el("viewer-body").getBoundingClientRect();
    const bw = Look.fromView(body.width), bh = Look.fromView(body.height);
    // The picture fills the box one way (object-fit: contain): its own size.
    const ratio = st.img.naturalWidth && st.img.naturalHeight ? st.img.naturalWidth / st.img.naturalHeight : bw / bh;
    const fw = Math.min(bw, bh * ratio), fh = Math.min(bh, bw / ratio);
    const w = fw * st.scale, hgt = fh * st.scale;
    const mx = Math.max(0, (w - bw) / 2), my = Math.max(0, (hgt - bh) / 2);
    st.x = Math.max(-mx, Math.min(mx, st.x));
    st.y = Math.max(-my, Math.min(my, st.y));
  }

  // zoomAt: by factor, so the point (cx, cy) of the screen stays where it is.
  function zoomAt(factor, cx, cy) {
    if (!st) return;
    const next = Math.max(1, Math.min(MAX, st.scale * factor));
    const r = el("viewer-body").getBoundingClientRect();
    const px = Look.fromView(cx - (r.left + r.width / 2)), py = Look.fromView(cy - (r.top + r.height / 2));
    st.x = px - (px - st.x) * (next / st.scale);
    st.y = py - (py - st.y) * (next / st.scale);
    st.scale = next;
    if (next === 1) { st.x = 0; st.y = 0; }
    keep();
    apply();
  }
  function zoomMiddle(factor) {
    const r = el("viewer-body").getBoundingClientRect();
    zoomAt(factor, r.left + r.width / 2, r.top + r.height / 2);
  }
  function fit() {
    if (!st) return;
    st.scale = 1;
    st.x = st.y = 0;
    apply();
  }

  // ---------- slideshow ----------

  function slideStop(quiet) {
    clearInterval(slides.timer);
    const was = slides.speed;
    slides = { timer: 0, speed: 0 };
    el("viewer-slides").classList.remove("on");
    if (was && !quiet) toast(T("Slideshow stopped."));
  }
  function slideNext() {
    if (!st) return; // the next picture is on its way
    const c = st.c;
    if (!c.alive()) { slideStop(true); return; }
    const pics = c.list.filter((e) => e.kind === "image");
    const next = c.after || pics[0]; // at the end it begins again
    if (!next || next.path === c.entry.path) { slideStop(); return; }
    c.go(next);
  }
  // S: 3 s, again 5 s, again 8 s, again off.
  function slideToggle() {
    const i = SPEEDS.indexOf(slides.speed);
    clearInterval(slides.timer);
    if (i === SPEEDS.length - 1) { slideStop(); return; }
    slides.speed = SPEEDS[i + 1];
    slides.timer = setInterval(slideNext, slides.speed * 1000);
    el("viewer-slides").classList.add("on");
    toast(T("Slideshow: a picture every {n} seconds. S again: slower, then off.", { n: slides.speed }));
  }

  // ---------- loading ahead ----------

  // The address of a picture opened just before, still good (stream
  // tokens live for hours; a few minutes are asked here).
  function readyURL(path) {
    const a = ahead.get(path);
    return a && Date.now() - a.at < 10 * 60000 ? a.url : "";
  }
  async function loadAhead(c) {
    for (const e of [c.after, c.before]) {
      if (!e || e.kind !== "image" || readyURL(e.path)) continue;
      try {
        const res = await post("/api/open", { vault: c.vault, path: e.path });
        if (!c.alive()) return;
        ahead.set(e.path, { url: res.url, at: Date.now() });
        const pre = new Image();
        pre.decoding = "async";
        pre.src = res.url;
      } catch (err) {
        // not loaded ahead: it loads when it is opened
      }
    }
    if (ahead.size > 40) ahead = new Map([...ahead].slice(-20));
  }

  // ---------- showing ----------

  function show(c, res) {
    const img = h("img", { src: res.url, alt: c.entry.name, draggable: "false" });
    const body = el("viewer-body");
    body.classList.add("picture");
    viewer().classList.add("pic-mode");
    body.replaceChildren(img);
    st = { c, img, scale: 1, x: 0, y: 0 };
    if (pseudo) viewer().classList.add("pic-full");
    img.addEventListener("load", () => loadAhead(c), { once: true });
    img.addEventListener("error", () => loadAhead(c), { once: true });
  }

  function stop() {
    st = null;
    const body = el("viewer-body");
    body.classList.remove("picture", "zoomed");
    viewer().classList.remove("pic-mode");
    if (!inFullscreen()) viewer().classList.remove("pic-full");
  }

  /** leave: the viewer closes, a slideshow ends with it. */
  function leave() { slideStop(true); pseudo = false; stop(); }

  // Pointers: one moves a zoomed picture (or swipes to the next with a
  // finger when not zoomed), two zoom. Wheel zooms at the pointer.
  function init() {
    const body = el("viewer-body");
    const ptrs = new Map();
    let pinch = null, drag = null, swipe = null, tap = null;
    body.addEventListener("wheel", (ev) => {
      if (!st) return;
      ev.preventDefault();
      zoomAt(Math.exp(-ev.deltaY * (ev.deltaMode === 1 ? 0.05 : 0.0018)), ev.clientX, ev.clientY);
    }, { passive: false });
    body.addEventListener("dblclick", (ev) => {
      if (!st) return;
      ev.preventDefault();
      clearTimeout(tapTimer); // a double tap is not the tap that ends the page's full screen
      if (st.scale > 1) fit(); else fullscreen();
    });
    body.addEventListener("pointerdown", (ev) => {
      if (!st || ev.button > 0) return;
      ptrs.set(ev.pointerId, { x: ev.clientX, y: ev.clientY });
      body.setPointerCapture(ev.pointerId);
      tap = ptrs.size === 1 ? { x: ev.clientX, y: ev.clientY, t: Date.now() } : null;
      if (slides.timer) slideStop();
      if (ptrs.size === 2) {
        const [a, b] = [...ptrs.values()];
        pinch = { d: Math.hypot(a.x - b.x, a.y - b.y) || 1 };
        drag = swipe = null;
      } else if (ptrs.size === 1) {
        if (st.scale > 1) drag = { x: ev.clientX, y: ev.clientY, sx: st.x, sy: st.y };
        else if (ev.pointerType !== "mouse") swipe = { x: ev.clientX, y: ev.clientY, t: Date.now() };
      }
    });
    body.addEventListener("pointermove", (ev) => {
      if (!st || !ptrs.has(ev.pointerId)) return;
      ptrs.set(ev.pointerId, { x: ev.clientX, y: ev.clientY });
      if (pinch && ptrs.size === 2) {
        const [a, b] = [...ptrs.values()];
        const d = Math.hypot(a.x - b.x, a.y - b.y) || 1;
        zoomAt(d / pinch.d, (a.x + b.x) / 2, (a.y + b.y) / 2);
        pinch.d = d;
      } else if (drag) {
        st.x = drag.sx + Look.fromView(ev.clientX - drag.x);
        st.y = drag.sy + Look.fromView(ev.clientY - drag.y);
        keep();
        apply();
      }
    });
    const up = (ev) => {
      if (!ptrs.has(ev.pointerId)) return;
      ptrs.delete(ev.pointerId);
      if (ptrs.size < 2) pinch = null;
      if (ptrs.size === 0) drag = null;
      if (swipe && ev.type === "pointerup" && st && st.scale === 1) {
        const dx = ev.clientX - swipe.x, dy = ev.clientY - swipe.y;
        const edge = swipe.x < 25 || swipe.x > window.innerWidth - 25; // system gestures
        if (!edge && Date.now() - swipe.t < 700 && Math.abs(dx) > 60 && Math.abs(dx) > 2 * Math.abs(dy)) {
          const other = dx < 0 ? st.c.after : st.c.before;
          if (other && st.c.alive()) st.c.go(other);
        }
      }
      // One short tap without moving ends the page's full screen (after
      // the time of a double tap, which keeps its own meaning).
      if (pseudo && tap && ev.type === "pointerup" && ptrs.size === 0 && st && st.scale === 1 &&
          Date.now() - tap.t < 300 && Math.hypot(ev.clientX - tap.x, ev.clientY - tap.y) < 10) {
        clearTimeout(tapTimer);
        tapTimer = setTimeout(() => setPseudo(false), 320);
      }
      tap = null;
      swipe = null;
    };
    body.addEventListener("pointerup", up);
    body.addEventListener("pointercancel", up);
    el("viewer-slides").addEventListener("click", slideToggle);
    el("viewer-full").addEventListener("click", fullscreen);
    document.addEventListener("fullscreenchange", () => { if (st) { fit(); viewer().classList.toggle("pic-full", inFullscreen()); } else viewer().classList.remove("pic-full"); });
  }

  /** key: the keys of a picture; true when used. Arrows stay with the player. */
  function key(k, e) {
    if (!st) return false;
    if (slides.timer && k !== "s" && k !== "ArrowRight" && k !== "ArrowLeft") slideStop();
    switch (k) {
      case "+": case "=": zoomMiddle(1.25); return true;
      case "-": case "_": zoomMiddle(0.8); return true;
      case "0": fit(); return true;
      case "f": fullscreen(); return true;
      case "Escape": if (pseudo) { setPseudo(false); return true; } return false;
      case "s": slideToggle(); return true;
      case "ArrowUp": case "ArrowDown":
        if (st.scale > 1) { st.y += (k === "ArrowUp" ? 60 : -60); keep(); apply(); return true; }
        return false;
    }
    if ((k === "ArrowLeft" || k === "ArrowRight") && st.scale > 1 && e && e.shiftKey) {
      st.x += (k === "ArrowLeft" ? 60 : -60);
      keep();
      apply();
      return true;
    }
    return false;
  }

  return { show, stop, leave, init, key, readyURL, active: () => !!st, slideshow: () => !!slides.timer };
})();
