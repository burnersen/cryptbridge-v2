// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// The rows of a list under a finger (0.73, the user's wishes and pictures):
// two fingers make them larger or smaller without steps (the sizes come from
// look.js, pinch), and a name that is too long moves through once, slowly,
// when nobody has touched the screen for a while. It can be switched off
// under Appearance.
"use strict";

const Rows = (() => {
  const { el } = UI;
  const LISTS = ["entries", "home-hits"];
  const phone = () => document.documentElement.classList.contains("phone");

  // ---------- two fingers ----------

  let pinch = null; // the fingers and the row between them when it began
  let frame = 0, want = 0;

  const gapOf = (t) => Math.hypot(t[0].clientX - t[1].clientX, t[0].clientY - t[1].clientY);

  function begin(ev) {
    if (ev.touches.length !== 2 || !phone()) return;
    if (![...ev.touches].every((t) => t.target.closest && t.target.closest(".entries, .win-foot"))) return;
    if (ev.cancelable) ev.preventDefault(); // neither scrolling nor a tap comes of it
    // What the first finger had begun (Overview.hold) ends.
    document.dispatchEvent(new PointerEvent("pointercancel", { pointerType: "touch" }));
    const x = (ev.touches[0].clientX + ev.touches[1].clientX) / 2, y = (ev.touches[0].clientY + ev.touches[1].clientY) / 2;
    const under = document.elementFromPoint(x, y), row = under && under.closest(".entry");
    const r = row ? row.getBoundingClientRect() : null;
    pinch = { gap: Math.max(20, gapOf(ev.touches)), from: Look.phoneRow(), row, share: r ? (y - r.top) / r.height : 0, y };
    want = pinch.from;
  }
  function move(ev) {
    if (!pinch || ev.touches.length !== 2) return;
    if (ev.cancelable) ev.preventDefault();
    want = pinch.from * gapOf(ev.touches) / pinch.gap;
    if (!frame) frame = requestAnimationFrame(draw);
  }
  // draw: the row between the fingers stays between them.
  function draw() {
    frame = 0;
    if (!pinch) return;
    Look.setPhoneRow(want);
    if (!pinch.row || !pinch.row.isConnected) return;
    const r = pinch.row.getBoundingClientRect();
    window.scrollBy(0, r.top + pinch.share * r.height - pinch.y);
  }
  function end(ev) {
    if (!pinch || ev.touches.length > 1) return;
    if (frame) { cancelAnimationFrame(frame); draw(); }
    pinch = null;
    Look.setPhoneRow(want, true);
  }

  // ---------- names that are too long ----------

  const STILL = 2000;      // ms without a touch or scrolling
  const SPEED = 38;        // px a second
  const LINE = 1900;       // ms for a line upwards
  const STAY = 1400;       // ms at the end
  let timer = 0;
  let running = [];        // what moves now

  const wanted = () => phone() && Look.names() && !window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  function stop() {
    for (const a of running) a.cancel();
    running = [];
    for (const n of document.querySelectorAll(".name-run")) { n.textContent = n._text; n.classList.remove("name-run"); n.style.height = ""; }
  }
  // soon: something moved or was touched, so the wait begins anew.
  function soon() {
    if (running.length) stop();
    clearTimeout(timer);
    timer = wanted() ? setTimeout(run, STILL) : 0;
  }
  function run() {
    if (pinch || document.hidden || Player.isOpen() || UI.dialogOpen() || el("sheet-back").classList.contains("on")) { soon(); return; }
    const [top, bottom] = Look.inView(), head = el("folder-view").hidden ? top : Look.fromRect(el("folder-top").getBoundingClientRect().bottom);
    const found = [];
    for (const id of LISTS) {
      if (!el(id).offsetParent) continue;
      for (const row of el(id).children) {
        const r = row.getBoundingClientRect();
        if (Look.fromRect(r.top) > bottom) break;
        if (Look.fromRect(r.top) < head) continue;
        const n = row.querySelector(".name-text");
        if (n && (n.scrollWidth > n.clientWidth + 1 || n.scrollHeight > n.clientHeight + 2)) found.push([n, n.clientHeight, parseFloat(getComputedStyle(n).lineHeight)]);
      }
    }
    for (const [n, high, line] of found) move1(n, high, line);
  }
  // move1: a name in one line goes to the left, one in two lines upwards, so
  // its row stays as it is.
  function move1(n, high, line) {
    const inner = document.createElement("span");
    n._text = n.textContent;
    inner.textContent = n._text;
    n.style.height = high + "px";
    n.classList.add("name-run");
    n.replaceChildren(inner);
    const up = inner.offsetHeight - high, left = inner.offsetWidth - n.clientWidth;
    const two = up > 2, way = two ? up : left;
    if (way <= 0) { n.textContent = n._text; n.classList.remove("name-run"); n.style.height = ""; return; }
    const go = two ? up / line * LINE : way / SPEED * 1000, all = go + STAY;
    const to = two ? `translateY(${-way}px)` : `translateX(${-way}px)`;
    const a = inner.animate([{ transform: "none" }, { transform: to, offset: go / all }, { transform: to }], { duration: all, easing: "linear" });
    running.push(a);
    a.onfinish = () => { n.textContent = n._text; n.classList.remove("name-run"); n.style.height = ""; running = running.filter((x) => x !== a); };
  }

  function init() {
    const block = el("main-view");
    // Not passive: two fingers must not scroll the page meanwhile.
    block.addEventListener("touchstart", begin, { passive: false });
    block.addEventListener("touchmove", move, { passive: false });
    for (const what of ["touchend", "touchcancel"]) block.addEventListener(what, end);
    for (const what of ["scroll", "touchstart", "touchmove", "touchend", "resize", "keydown"]) window.addEventListener(what, soon, { passive: true });
    document.addEventListener("cb2-names", soon);
    for (const id of LISTS) new MutationObserver(soon).observe(el(id), { childList: true });
    soon();
  }

  return { init };
})();
