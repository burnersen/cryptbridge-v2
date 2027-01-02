// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The rows of a list under a finger (0.73, the user's wishes and pictures):
// two fingers make them larger or smaller without steps (the sizes come from
// look.js, pinch), and a name that is too long moves through once, slowly,
// when nobody has touched the screen for a while, or to and fro all the time,
// or not at all (Appearance). A finger that strokes over a row moves its name.
"use strict";

const Rows = (() => {
  const { el } = UI;
  const LISTS = ["entries", "home-hits"];
  const phone = () => document.documentElement.classList.contains("phone");

  // ---------- two fingers ----------

  // While the fingers move, only what depends on them changes (0.73.2, the user:
  // it flickered): the rows near the screen get height and picture of their
  // own, the letters grow as they are, without finding new lines, the page is
  // not scrolled but the list shifted, and the size follows the fingers softly
  // instead of every tremble. The list is laid out anew once, when they let go.
  const SOFTLY = 45;  // ms in which it makes up about two thirds of the way
  const LET_GO = 180; // ms it may still need after the fingers are gone
  let pinch = null;

  const gapOf = (t) => Math.hypot(t[0].clientX - t[1].clientX, t[0].clientY - t[1].clientY);

  function begin(ev) {
    if (ev.touches.length !== 2 || !phone()) return;
    if (![...ev.touches].every((t) => t.target.closest && t.target.closest(".entries, .win-foot"))) return;
    if (ev.cancelable) ev.preventDefault(); // neither scrolling nor a tap comes of it
    if (pinch) settle();
    if (held) letGo(held);
    stop();
    // What the first finger had begun (Overview.hold) ends.
    document.dispatchEvent(new PointerEvent("pointercancel", { pointerType: "touch" }));
    const x = (ev.touches[0].clientX + ev.touches[1].clientX) / 2, y = (ev.touches[0].clientY + ev.touches[1].clientY) / 2;
    const under = document.elementFromPoint(x, y);
    const list = LISTS.map(el).find((l) => l.offsetParent && (l.contains(under) || l.contains(ev.touches[0].target)));
    if (!list) return;
    const from = Look.phoneRow(), far = innerHeight * 1.2 * Math.max(1, from / Look.phoneLimits[0]);
    const near = [];
    let row = under && under.closest(".entry"), off = Infinity, next = null;
    for (const li of list.children) {
      const r = li.getBoundingClientRect();
      if (r.bottom < y - far) continue;
      if (r.top > y + far) break;
      if (!li.classList.contains("entry")) continue;
      near.push({ li, high: Look.fromRect(r.height), dir: li.classList.contains("is-dir"), fixed: !!li.querySelector(".in") });
      const d = Math.max(r.top - y, y - r.bottom, 0);
      if (d < off) { off = d; next = li; }
    }
    if (!next) return;
    if (!list.contains(row)) row = next; // beside the rows: the one that is nearest
    const r = row.getBoundingClientRect();
    pinch = { gap: Math.max(20, gapOf(ev.touches)), from, now: from, want: from, font: Look.phoneSizes(from).font, list, near, row, share: Math.min(1, Math.max(0, (y - r.top) / r.height)), y, shift: 0, last: 0, over: 0, frame: 0 };
    list.style.minHeight = list.offsetHeight + "px"; // the page does not become shorter under the fingers
    widths();
    document.documentElement.classList.add("pinching");
    for (const n of near) n.li.classList.toggle("near", !n.fixed);
    draw(pinch.from);
    pinch.frame = requestAnimationFrame(step);
  }
  // widths: the letters keep their lines, as wide as they are now.
  function widths() {
    const names = pinch.near.map((n) => n.li.querySelector(".name-text")).filter(Boolean);
    for (const n of names) n.style.width = "";
    const wide = names.map((n) => Math.ceil(Look.fromRect(n.getBoundingClientRect().width)) + 1); // a whole pixel more, or a short name is cut
    names.forEach((n, i) => { n.style.width = wide[i] + "px"; });
  }
  function move(ev) {
    if (!pinch || pinch.over || ev.touches.length !== 2) return;
    if (ev.cancelable) ev.preventDefault();
    const [low, high] = Look.phoneLimits;
    pinch.want = Math.min(high, Math.max(low, pinch.from * gapOf(ev.touches) / pinch.gap));
  }
  function step(t) {
    const ms = pinch.last ? Math.min(50, t - pinch.last) : 16;
    pinch.last = t;
    if (!pinch.row.isConnected) { settle(); return; } // the list was read anew
    const rest = pinch.want - pinch.now, there = Math.abs(rest) < 0.15;
    if (pinch.over && (there || t - pinch.over > LET_GO)) { settle(); return; }
    if (!there) draw(pinch.now + rest * (1 - Math.exp(-ms / SOFTLY)));
    pinch.frame = requestAnimationFrame(step);
  }
  // draw: the rows near the screen in this size; the row between the fingers
  // stays between them.
  function draw(r) {
    pinch.now = r;
    const root = document.documentElement.classList, s = Look.phoneSizes(r);
    // One or two lines: not to and fro when the fingers stand at the border.
    const had = root.contains("rows-two");
    const side = (name, on, off) => { if (on) root.add(name); else if (off) root.remove(name); };
    side("rows-low", r < 54, r > 58);
    side("rows-two", r > 66, r < 60);
    side("rows-big", r > 86, r < 79);
    if (had !== root.contains("rows-two")) {
      root.remove("pinching");
      widths();
      root.add("pinching");
    }
    const grown = (s.font / pinch.font).toFixed(4);
    for (const n of pinch.near) {
      if (n.fixed) continue;
      const base = (x) => n.dir ? Math.min(x, 58) : x;
      // A name in two lines made its row higher than chosen: that goes softly too.
      const more = (n.high - base(pinch.from)) * Math.max(0, 1 - Math.abs(r - pinch.from) / 12);
      const st = n.li.style;
      st.setProperty("--p-row", (base(r) + more).toFixed(2) + "px");
      st.setProperty("--p-h", s.high.toFixed(2) + "px");
      st.setProperty("--p-w", s.wide.toFixed(2) + "px");
      st.setProperty("--p-s", grown);
    }
    const at = pinch.row.getBoundingClientRect();
    // Not below the head of the list: there the list begins.
    pinch.shift = Math.min(window.scrollY, pinch.shift + pinch.y - at.top - pinch.share * at.height);
    pinch.list.style.top = Look.fromRect(pinch.shift).toFixed(2) + "px";
  }
  function end(ev) {
    if (!pinch || pinch.over || ev.touches.length > 1) return;
    pinch.over = performance.now();
  }
  // settle: the list as it is from now on. What still moves by that (a name
  // that has another number of lines now) glides into its place.
  function settle() {
    const p = pinch;
    pinch = null;
    cancelAnimationFrame(p.frame);
    const seen = p.near.map((n) => [n.li, n.li.getBoundingClientRect().top]).filter(([, y]) => y > -200 && y < innerHeight + 200);
    const was = p.row.getBoundingClientRect(), y = was.top + p.share * was.height;
    document.documentElement.classList.remove("pinching");
    for (const n of p.near) {
      n.li.classList.remove("near");
      for (const v of ["--p-row", "--p-h", "--p-w", "--p-s"]) n.li.style.removeProperty(v);
      const name = n.li.querySelector(".name-text");
      if (name) name.style.width = "";
    }
    p.list.style.top = p.list.style.minHeight = "";
    Look.setPhoneRow(p.want, true);
    if (p.row.isConnected) {
      const r = p.row.getBoundingClientRect();
      window.scrollBy(0, r.top + p.share * r.height - y);
    }
    if (!less()) {
      const moved = seen.map(([li, top]) => [li, Look.fromRect(top - li.getBoundingClientRect().top)]);
      for (const [li, by] of moved) if (li.isConnected && Math.abs(by) > 1 && Math.abs(by) < 300) li.animate([{ transform: `translateY(${by}px)` }, { transform: "none" }], { duration: 140, easing: "ease-out" });
    }
    soon();
  }

  // ---------- names that are too long ----------

  // How it runs (0.73.1, the user: smooth, never in jerks; after his LED):
  // one movement of a picture drawn once (transform only, so the browser moves
  // it beside everything else the page does), worked out from the time, with
  // a soft start and a soft end.
  const STILL = 2000;      // ms without a touch or scrolling
  const SPEED = 38;        // px a second to the left, times Look.pace()
  const LINE = 1900;       // ms for a line upwards
  const SOFT = 350;        // ms until it has its speed, and to stand again
  const STAY = 1400;       // ms at the end
  const BACK = [500, 1600]; // ms back to the beginning, as far as it is
  let timer = 0;
  let running = [];        // what moves now: [name, animation]

  const less = () => window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const wanted = () => phone() && Look.names() && !less();

  function whole(n) { n.textContent = n._text; n.classList.remove("name-run"); n.style.height = ""; }
  function stop() {
    for (const [n, a] of running) { a.cancel(); whole(n); }
    running = [];
  }
  // soon: something moved or was touched, so the wait begins anew.
  function soon() {
    if (running.length) stop();
    clearTimeout(timer);
    timer = wanted() ? setTimeout(run, STILL) : 0;
  }
  function run() {
    if (pinch || held || document.hidden || Player.isOpen() || UI.dialogOpen() || el("sheet-back").classList.contains("on")) { soon(); return; }
    const [top, bottom] = Look.inView(), head = el("folder-view").hidden ? top : Look.fromRect(el("folder-top").getBoundingClientRect().bottom);
    const found = [];
    for (const id of LISTS) {
      if (!el(id).offsetParent) continue;
      for (const row of el(id).children) {
        const r = row.getBoundingClientRect();
        if (Look.fromRect(r.top) > bottom) break;
        if (Look.fromRect(r.top) < head) continue;
        const n = row.querySelector(".name-text");
        if (n && cut(n)) found.push([n, n.clientHeight, parseFloat(getComputedStyle(n).lineHeight)]);
      }
    }
    for (const [n, high, line] of found) {
      const a = move1(n, high, line, Look.pace());
      if (!a) continue;
      const one = [n, a];
      running.push(one);
      a.onfinish = () => { whole(n); running = running.filter((x) => x !== one); };
    }
  }
  // open: a name as one piece that can be moved in its place: in one line to
  // the left, in two lines upwards, so its row stays as it is.
  const cut = (n) => n.scrollWidth > n.clientWidth + 1 || n.scrollHeight > n.clientHeight + 2;
  function open(n, high, line) {
    const inner = document.createElement("span");
    n._text = n.textContent;
    inner.textContent = n._text;
    n.style.height = high + "px";
    n.classList.add("name-run");
    n.replaceChildren(inner);
    const up = inner.offsetHeight - high, left = inner.offsetWidth - n.clientWidth;
    const two = up > 2, way = two ? up : left;
    if (way <= 0) { whole(n); return null; }
    return { n, inner, two, way, line, at: (px) => two ? `translate3d(0, ${-px}px, 0)` : `translate3d(${-px}px, 0, 0)` };
  }
  // move1: to the end, a rest, and back; "always" as slowly back as there, and
  // again and again.
  function move1(n, high, line, pace) {
    const o = open(n, high, line);
    if (!o) return null;
    const { way, two, at } = o, always = Look.names() === "loop";
    const speed = (two ? line / LINE : SPEED / 1000) * pace; // px a ms
    // The soft parts run at half the speed on average; a short way is only them.
    const soft = Math.min(SOFT, way / speed), part = soft * speed / 2, even = way / speed - soft;
    const go = soft + even + soft, back = always ? go : Math.min(BACK[1], Math.max(BACK[0], go / 4));
    const all = go + STAY + back + (always ? STAY : 0);
    const begin = "cubic-bezier(.333, 0, .667, .333)", stop = "cubic-bezier(.333, .667, .667, 1)";
    const steps = [
      { transform: at(0), offset: 0, easing: begin },
      { transform: at(part), offset: soft / all, easing: "linear" },
      { transform: at(way - part), offset: (soft + even) / all, easing: stop },
      { transform: at(way), offset: go / all, easing: "linear" },
      { transform: at(way), offset: (go + STAY) / all, easing: always ? begin : "ease-in-out" },
    ];
    if (always) {
      steps.push({ transform: at(way - part), offset: (go + STAY + soft) / all, easing: "linear" },
        { transform: at(part), offset: (go + STAY + soft + even) / all, easing: stop },
        { transform: at(0), offset: (go + STAY + go) / all });
    }
    steps.push({ transform: at(0), offset: 1 });
    return o.inner.animate(steps, { duration: all, iterations: always ? Infinity : 1 });
  }

  // ---------- a finger that strokes over a row ----------

  // The name goes along with the finger, to and fro (0.73.2, his idea), also
  // when names stay still otherwise. Nothing else comes of it: no scrolling,
  // no tap. A while after the finger it goes back to its beginning.
  const LINEWAY = 60;  // px of the finger for one line of a name in two lines
  const READ = 3000;   // ms it stays where it was left
  let held = null;     // the name a finger moved: { o, p, timer, glide }
  let stroke = null;   // the finger now

  function letGo(h, gently) {
    clearTimeout(h.timer);
    if (held === h) held = null;
    const over = () => { h.glide = null; if (h.o.n.contains(h.o.inner)) whole(h.o.n); };
    if (h.glide) h.glide.cancel();
    if (!gently || less() || !h.o.n.isConnected || h.p < 1) { over(); return; }
    h.glide = h.o.inner.animate([{ transform: h.o.at(h.p) }, { transform: h.o.at(0) }], { duration: BACK[0], easing: "ease-in-out" });
    h.glide.onfinish = over;
  }
  // now: where a name is at this moment.
  const now = (inner) => { const m = new DOMMatrix(getComputedStyle(inner).transform); return Math.abs(m.e) + Math.abs(m.f); };

  function touch(ev) {
    stroke = null;
    if (ev.touches.length !== 1 || !phone()) { if (held) letGo(held); return; }
    const t = ev.touches[0], row = t.target.closest && t.target.closest(".entry"), n = row && row.querySelector(".name-text");
    if (held && held.o.n !== n) letGo(held, true);
    if (!n || !LISTS.some((id) => el(id).contains(row))) return;
    // A name on its way is taken from where it is.
    const one = running.find(([x]) => x === n);
    stroke = { x: t.clientX, y: t.clientY, n, from: one ? now(n.firstChild) : 0, on: false, last: [] };
  }
  function along(ev) {
    if (!stroke || ev.touches.length !== 1) return;
    const t = ev.touches[0], dx = t.clientX - stroke.x, dy = t.clientY - stroke.y;
    if (!stroke.on) {
      if (Math.hypot(dx, dy) < 8) return;
      const n = stroke.n, mine = held && held.o.n === n;
      if (Math.abs(dx) < 1.3 * Math.abs(dy) || !ev.cancelable || (!mine && !cut(n))) { stroke = null; return; }
      if (!mine) {
        const o = open(n, n.clientHeight, parseFloat(getComputedStyle(n).lineHeight));
        if (!o) { stroke = null; return; }
        held = { o, p: Math.min(stroke.from, o.way), timer: 0, glide: null };
      } else {
        clearTimeout(held.timer);
        if (held.glide) { held.p = now(held.o.inner); held.glide.cancel(); held.glide = null; }
      }
      stroke.on = true;
      stroke.x = t.clientX;
      stroke.from = held.p;
    }
    ev.preventDefault();
    const o = held.o, by = Look.fromRect(stroke.x - t.clientX) * (o.two ? o.line / LINEWAY : 1);
    held.p = Math.min(o.way, Math.max(0, stroke.from + by));
    o.inner.style.transform = o.at(held.p);
    stroke.last.push([ev.timeStamp, held.p]);
    while (stroke.last.length > 2 && ev.timeStamp - stroke.last[0][0] > 90) stroke.last.shift();
  }
  function lift(ev) {
    if (!stroke) return;
    const s = stroke;
    stroke = null;
    if (!s.on || !held) return;
    const h = held, o = h.o, [t0, p0] = s.last[0], [t1, p1] = s.last[s.last.length - 1];
    // It runs on a little, as everything one pushes with a finger.
    const speed = t1 > t0 && ev.timeStamp - t1 < 60 ? (p1 - p0) / (t1 - t0) : 0;
    const to = Math.min(o.way, Math.max(0, h.p + speed * 220));
    if (Math.abs(to - h.p) > 2 && !less()) {
      h.glide = o.inner.animate([{ transform: o.at(h.p) }, { transform: o.at(to) }], { duration: 450, easing: "cubic-bezier(.15, .7, .3, 1)" });
      h.glide.onfinish = () => { h.glide = null; };
      o.inner.style.transform = o.at(to);
      h.p = to;
    }
    h.timer = setTimeout(() => letGo(h, true), READ);
  }

  // demo: the name under Appearance that shows the speed. While the slider is
  // dragged it goes on from where it is, only faster or slower.
  function demo(box, pace) {
    const n = box.firstChild;
    box._pace = pace;
    if (box._run && Look.names() && box._how === Look.names()) { box._run.updatePlaybackRate(pace / box._from); return; }
    if (box._run) { box._run.cancel(); box._run = null; whole(n); }
    clearTimeout(box._wait);
    if (!Look.names() || less()) return;
    box._wait = setTimeout(() => {
      if (!box.isConnected) return;
      const a = move1(n, n.clientHeight, parseFloat(getComputedStyle(n).lineHeight), box._pace);
      if (!a) return;
      box._run = a;
      box._how = Look.names();
      box._from = box._pace;
      a.onfinish = () => { box._run = null; whole(n); demo(box, box._pace); };
    }, 700);
  }

  function init() {
    const block = el("main-view");
    // Not passive: two fingers must not scroll the page meanwhile.
    block.addEventListener("touchstart", begin, { passive: false });
    block.addEventListener("touchmove", move, { passive: false });
    for (const what of ["touchend", "touchcancel"]) block.addEventListener(what, end);
    block.addEventListener("touchstart", touch, { passive: true });
    block.addEventListener("touchmove", along, { passive: false });
    for (const what of ["touchend", "touchcancel"]) block.addEventListener(what, lift);
    for (const what of ["scroll", "touchstart", "touchmove", "touchend", "resize", "keydown"]) window.addEventListener(what, soon, { passive: true });
    document.addEventListener("cc-names", soon);
    for (const id of LISTS) new MutationObserver(soon).observe(el(id), { childList: true });
    soon();
  }

  return { init, demo, less };
})();
