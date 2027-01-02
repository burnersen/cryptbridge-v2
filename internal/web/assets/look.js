// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The look everyone chooses for themselves (menu > Appearance): the size
// of the whole page, the theme, an accent colour, the top bar, the
// corners and the preview pictures. The size stays with this device
// (screens differ); the rest is kept with the account, so every device a
// person signs in on looks the same, unless this device keeps a look of
// its own. This file loads before the page is painted and puts the look
// remembered on this device in place at once.
"use strict";

// What this device kept under the name the program had before 1.0.0 (sizes,
// columns, volume ...) gets the new one, once, before anything reads it.
try {
  for (const key of Object.keys(localStorage)) {
    if (!key.startsWith("cb2.")) continue;
    const now = "cc." + key.slice(4);
    if (localStorage.getItem(now) === null) localStorage.setItem(now, localStorage.getItem(key));
    localStorage.removeItem(key);
  }
} catch (e) { /* private mode: nothing was kept */ }

const Look = (() => {
  const root = document.documentElement;
  // One of two windows side by side (panes.js): this page in a frame of itself.
  const pane = window.parent !== window && /[?&]pane=(left|right)(&|$)/.test(location.search);
  root.classList.toggle("pane", pane);
  // A phone, or a window as narrow: the folder looks as on a phone (0.70).
  // A frame is no phone, however narrow it is.
  const narrow = window.matchMedia("(max-width: 700px), (pointer: coarse) and (max-height: 520px)"); // or a phone held sideways
  const showNarrow = () => root.classList.toggle("phone", !pane && narrow.matches);
  narrow.addEventListener("change", () => { showNarrow(); dense(); showCards(); });
  showNarrow();
  const FIELDS = { theme: ["", "light", "dark", "black"], bar: ["", "dark"], corners: ["", "soft", "square"], actions: ["", "left", "right"], folders: ["", "mixed"], resume: ["", "hidden"], thumbs: ["", "off"], rows: ["small", "", "large", "huge"], hidden: ["", "show"], recent: ["", "hidden"], names: ["", "loop", "still"] };
  const PACE = 10; // the speed of long names: -10 to 10, 0 is the standard (0.73.1)
  // The accent colours to click; "" is the blue the program comes with.
  const NAVY = "#1c3f78";
  const colours = () => [["", T("Blue")], ["#0f766e", T("Teal")], ["#2e7d32", T("Green")], ["#6d3fc4", T("Violet")], ["#c2185b", T("Pink")], ["#b3261e", T("Red")], ["#c2570c", T("Orange")], ["#4b5563", T("Grey")]];
  const MIN = 70, MAX = 150;
  // The height of a row in px (0.71, the user's wish: smaller, more of them,
  // and all around them with it), set at the bottom of the open folder and
  // kept on this device; 0: what "Size of the rows" says.
  const LOW = 20, HIGH = 96, ROWS = { small: 28, "": 34, large: 52, huge: 84 };

  const read = (key) => { try { return localStorage.getItem("cc." + key); } catch (e) { return null; } };
  const write = (key, value) => { try { localStorage.setItem("cc." + key, value); } catch (e) { /* private mode: only until the page closes */ } };

  // clean keeps only values this page knows (what another version or a
  // damaged entry may hold counts as the standard).
  function clean(raw) {
    const l = { theme: "", accent: "", bar: "", corners: "", actions: "", folders: "", resume: "", thumbs: "", rows: "", hidden: "", recent: "", names: "", pace: 0 };
    if (!raw || typeof raw !== "object") return l;
    for (const k of Object.keys(FIELDS)) if (FIELDS[k].includes(raw[k])) l[k] = raw[k];
    if (/^#[0-9a-f]{6}$/.test(raw.accent || "")) l.accent = raw.accent;
    if (Number.isInteger(raw.pace) && Math.abs(raw.pace) <= PACE) l.pace = raw.pace;
    return l;
  }
  function stored() { try { return JSON.parse(read("look") || "null"); } catch (e) { return null; } }

  let look = clean(stored());
  look.theme = root.dataset.theme || ""; // the cookie the program read is what this device shows
  let scale = Math.min(MAX, Math.max(MIN, parseInt(read("scale"), 10) || 100));
  const readRow = () => { const n = parseInt(read("rowh"), 10); return n >= LOW && n <= HIGH ? n : 0; };
  let rowH = readRow();
  // The same on a phone, by two fingers (0.73, rows.js); 0: "Size of the rows".
  const PLOW = 42, PHIGH = 104, PROWS = { small: 42, "": 50, large: 66, huge: 92 };
  const readPhone = () => { const n = parseInt(read("rowp"), 10); return n >= PLOW && n <= PHIGH ? n : 0; };
  let phoneH = readPhone();
  let own = read("look.own") === "1";
  let signedIn = false, pushTimer = 0;

  // ---------- colours ----------

  const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
  const hex = (c) => "#" + c.map((v) => Math.round(v).toString(16).padStart(2, "0")).join("");
  const mix = (a, b, t) => a.map((v, i) => v + (b[i] - v) * t);
  function luminance(c) {
    const [r, g, b] = c.map((v) => { v /= 255; return v <= 0.04045 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  }
  function contrast(a, b) {
    const x = luminance(a), y = luminance(b);
    return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
  }
  // toward moves colour c step by step to the colour to until it stands
  // out from against by at least ratio.
  function toward(c, to, against, ratio) {
    for (let t = 0; t <= 1; t += 0.05) {
      const m = mix(c, to, t);
      if (contrast(m, against) >= ratio) return m;
    }
    return to;
  }
  const WHITE = [255, 255, 255], BLACK = [0, 0, 0], INK = [27, 35, 51], CARD_DARK = [24, 33, 51];
  const on = (c) => (contrast(c, WHITE) >= 3 ? "#ffffff" : hex(INK));

  // The colours made of the accent: for light and dark themes, readable
  // on their ground whatever colour was picked.
  function palette(accent) {
    const a = rgb(accent);
    const light = toward(a, BLACK, WHITE, 3), dark = toward(a, WHITE, CARD_DARK, 3);
    return {
      "--a-l": hex(light), "--a-l2": hex(mix(light, BLACK, 0.15)), "--a-lt": hex(toward(a, BLACK, WHITE, 5)), "--a-on-l": on(light),
      "--a-d": hex(dark), "--a-d2": hex(mix(dark, WHITE, 0.15)), "--a-dt": hex(toward(a, WHITE, CARD_DARK, 6)), "--a-on-d": on(dark),
      "--bar-accent": hex(toward(a, BLACK, WHITE, 4.5)),
    };
  }

  // ---------- putting it in place ----------

  // zoom: a frame in a scaled page is scaled by it already, where the
  // browser does that; else it scales itself.
  function zoom() {
    if (!pane || scale === 100) return scale;
    try { const w = window.frameElement.clientWidth; return w && Math.abs(window.innerWidth / w - 1) < 0.02 ? 100 : scale; } catch (e) { return scale; }
  }

  const row = () => rowH || ROWS[look.rows];
  // dense works out everything that goes with the height of a row: picture,
  // letters, and below the normal height also the bars, buttons and menus
  // (--k for what has letters, --kp for the room between). A phone has sizes
  // of its own (style.css).
  const phoneRow = () => phoneH || PROWS[look.rows];
  function setPhoneRow(n, done) {
    phoneH = Math.min(PHIGH, Math.max(PLOW, done ? Math.round(n) : n));
    dense();
    if (!done) return;
    write("rowp", String(phoneH));
    document.dispatchEvent(new Event("cc-rows"));
  }
  // densePhone: what goes with the height of a row there. From 62 px on a
  // name has two lines, from 78 on what is left of a film has its own.
  const phoneSizes = (r) => ({ row: r, high: r - 12, wide: (r - 12) * (r < 56 ? 1.4 : r < 66 ? 1.4 + (r - 56) / 50 : 1.6), font: Math.min(16, 13.5 + (r - PLOW) / 20) });
  function densePhone() {
    const on = root.classList.contains("phone"), r = phoneRow(), s = phoneSizes(r);
    const put = (name, v) => { if (on) root.style.setProperty(name, v); else root.style.removeProperty(name); };
    put("--p-row", r.toFixed(1) + "px");
    put("--p-h", s.high.toFixed(1) + "px");
    put("--p-w", s.wide.toFixed(1) + "px");
    put("--p-f", s.font.toFixed(2) + "px");
    root.classList.toggle("rows-low", on && r < 56);
    root.classList.toggle("rows-two", on && r >= 62);
    root.classList.toggle("rows-big", on && r >= 78);
  }
  function dense() {
    densePhone();
    const phone = root.classList.contains("phone"), r = row(), set = (name, v) => { if (phone) root.style.removeProperty(name); else root.style.setProperty(name, v); };
    const t = Math.min(1, (r - LOW) / (ROWS[""] - LOW)), pad = r < 26 ? 0 : r < 32 ? 1 : r < 44 ? 3 : 4, pic = r - 2 * Math.max(1, pad) - (r < 32 ? 2 : 1);
    set("--row-h", r + "px");
    set("--row-pad", pad + "px");
    set("--thumb-h", pic + "px");
    set("--thumb-w", Math.round(pic * (1.5 + 0.25 * Math.min(1, Math.max(0, (r - 34) / 50)))) + "px");
    set("--row-f", (r <= 34 ? 12 + 2 * t : Math.min(15, 14 + (r - 34) / 18)).toFixed(2) + "px");
    set("--k", (0.86 + 0.14 * t).toFixed(3));
    set("--kp", (0.35 + 0.65 * t).toFixed(3));
    for (const s of document.querySelectorAll("#rows-range")) s.value = r;
  }
  function setRow(n, done) {
    rowH = Math.min(HIGH, Math.max(LOW, Math.round(n)));
    dense();
    if (!done) return;
    write("rowh", String(rowH));
    document.dispatchEvent(new Event("cc-folders")); // a list of hits counts with the height of its rows
  }
  // The cards of the start page and of the drives in percent (0.71.1, the
  // user's wish: the slider on every screen), kept on this device, too.
  const FEW = 50, MANY = 140;
  const readCards = () => { const n = parseInt(read("cards"), 10); return n >= FEW && n <= MANY ? n : 100; };
  let cards = readCards();
  const showCards = () => root.style.setProperty("--cards", root.classList.contains("phone") ? "1" : String(cards / 100));
  function setCards(n, done) {
    cards = Math.min(MANY, Math.max(FEW, Math.round(n)));
    showCards();
    if (done) write("cards", String(cards));
  }
  // Its slider: while the start page shows the hits of a search, it is that
  // of their rows.
  function cardSlider() {
    const s = document.getElementById("cards-range"), block = document.getElementById("home-hits-block");
    const hits = () => !block.hidden && !document.getElementById("home-view").hidden;
    const sync = () => { s.min = hits() ? LOW : FEW; s.max = hits() ? HIGH : MANY; s.value = hits() ? row() : cards; };
    const set = (n, done) => { if (hits()) setRow(n, done); else setCards(n, done); if (done) sync(); };
    s.addEventListener("input", () => set(Number(s.value)));
    s.addEventListener("change", () => { set(Number(s.value), true); s.blur(); });
    document.getElementById("cards-less").addEventListener("click", () => { if (hits()) stepRow(-1); else setCards(cards - 5, true); sync(); });
    document.getElementById("cards-more").addEventListener("click", () => { if (hits()) stepRow(1); else setCards(cards + 5, true); sync(); });
    for (const node of [block, document.getElementById("home-view")]) new MutationObserver(sync).observe(node, { attributes: true, attributeFilter: ["hidden"] });
    window.addEventListener("storage", (e) => { if (e.key === "cc.cards") { cards = readCards(); showCards(); } if (e.key === "cc.cards" || e.key === "cc.rowh") sync(); });
    sync();
  }
  const stepRow = (by) => setRow(row() + by * (row() + (by < 0 ? -1 : 0) >= 40 ? 8 : 2), true);
  // The slider in the last line of the open folder.
  function slider() {
    cardSlider();
    zoomKeys();
    const s = document.getElementById("rows-range"), step = stepRow;
    s.min = LOW; s.max = HIGH; s.step = 1; s.value = row();
    s.addEventListener("input", () => setRow(Number(s.value)));
    s.addEventListener("change", () => { setRow(Number(s.value), true); s.blur(); });
    document.getElementById("rows-less").addEventListener("click", () => step(-1));
    document.getElementById("rows-more").addEventListener("click", () => step(1));
  }

  // The zoom keys of the browser (Ctrl with the wheel, plus, minus or 0, two
  // fingers on a touchpad) move the slider of this page instead (0.73, the
  // user's wish): the rows of a folder and of hits, else the cards. In the
  // player, in a dialog and on the lock screen they stay the browser's.
  function zoomKeys() {
    const gone = (id) => document.getElementById(id).hidden;
    let at = 0, timer = 0; // where the wheel is, finer than whole pixels
    const way = () => {
      if (gone("main-view") || Player.isOpen() || UI.dialogOpen()) return null;
      if (root.classList.contains("phone")) return [phoneRow, setPhoneRow, () => { phoneH = 0; }, PLOW, PHIGH];
      if (!gone("folder-view") || root.classList.contains("two-open") || (!gone("home-view") && !gone("home-hits-block"))) return [row, setRow, () => { rowH = 0; }, LOW, HIGH];
      return [() => cards, setCards, () => { cards = 100; }, FEW, MANY];
    };
    const synced = () => { const s = document.getElementById("cards-range"), w = way(); if (w) s.value = w[0](); };
    const to = (w, n, done) => { w[1](n, done); synced(); };
    window.addEventListener("wheel", (ev) => {
      if (!ev.ctrlKey) return;
      const w = way();
      if (!w) return;
      ev.preventDefault();
      if (!timer) at = w[0]();
      const by = ev.deltaY * (ev.deltaMode === 1 ? 33 : ev.deltaMode === 2 ? 400 : 1); // lines or pages in Firefox
      at = Math.min(w[4], Math.max(w[3], at * Math.exp(-Math.max(-120, Math.min(120, by)) * 0.0012)));
      to(w, at);
      clearTimeout(timer);
      timer = setTimeout(() => { timer = 0; to(w, at, true); }, 250);
    }, { passive: false });
    window.addEventListener("keydown", (ev) => {
      if (!(ev.ctrlKey || ev.metaKey) || ev.altKey || !["+", "=", "-", "0"].includes(ev.key)) return;
      const w = way();
      if (!w) return;
      ev.preventDefault();
      if (ev.key === "0") { w[2](); to(w, w[0](), true); return; }
      const n = w[0](), step = Math.max(2, Math.round(n * 0.1));
      to(w, ev.key === "-" ? n - step : n + step, true);
    });
  }

  function apply() {
    dense();
    showCards();
    const z = zoom() / 100;
    root.style.zoom = z === 1 ? "" : String(z);
    root.style.setProperty("--zoom", String(z));
    const vars = look.accent ? palette(look.accent) : {};
    for (const name of ["--a-l", "--a-l2", "--a-lt", "--a-on-l", "--a-d", "--a-d2", "--a-dt", "--a-on-d", "--bar-accent"]) {
      if (vars[name]) root.style.setProperty(name, vars[name]); else root.style.removeProperty(name);
    }
    const set = (key, value) => { if (value) root.dataset[key] = value; else delete root.dataset[key]; };
    set("accent", look.accent ? "1" : "");
    set("bar", look.bar);
    set("corners", look.corners);
    set("thumbs", look.thumbs);
    set("rows", look.rows);
    set("actions", look.actions);
    set("folders", look.folders);
    set("resume", look.resume);
    const meta = document.querySelector('meta[name="theme-color"]');
    if (meta) meta.content = (root.dataset.theme === "black" || look.bar === "dark") ? (root.dataset.theme === "black" ? "#000000" : "#161b26") : (vars["--bar-accent"] || "#1c3f78");
  }

  function setTheme(t) {
    if (t) root.dataset.theme = t; else delete root.dataset.theme;
    document.cookie = "cc_theme=" + t + "; path=/; max-age=34560000; samesite=strict";
  }

  // ---------- keeping it ----------

  function keep() { write("look", JSON.stringify(look)); }
  function push() {
    clearTimeout(pushTimer);
    if (own || !signedIn) return;
    // A moment later: the colour picker sends many colours while it is dragged.
    pushTimer = setTimeout(() => { UI.post("/api/look", { look }).catch(() => { /* this device has it; the account gets the next change */ }); }, 700);
  }

  /** Changes parts of the look, shows them at once and keeps them. */
  function change(patch) {
    look = clean(Object.assign({}, look, patch));
    if ("rows" in patch) { rowH = phoneH = 0; write("rowh", "0"); write("rowp", "0"); document.dispatchEvent(new Event("cc-rows")); }
    if ("theme" in patch) setTheme(look.theme);
    apply();
    keep();
    push();
    if (typeof UI !== "undefined") UI.showTheme();
    if ("folders" in patch || "thumbs" in patch) document.dispatchEvent(new Event("cc-folders")); // app.js shows the list anew
    if ("names" in patch || "pace" in patch) document.dispatchEvent(new Event("cc-names"));
    if ("hidden" in patch) document.dispatchEvent(new Event("cc-hidden")); // app.js reads the folder anew
  }

  /** After the sign-in: the look kept with the account comes to this device. */
  async function load() {
    signedIn = true;
    if (own) return;
    let res;
    try { res = await UI.get("/api/look"); } catch (e) { return; } // then this device keeps what it shows
    if (!res.saved) { // nothing chosen yet: what this device shows becomes the look of the account
      if (JSON.stringify(look) !== JSON.stringify(clean(null))) push();
      return;
    }
    const theirs = clean(res.look);
    if (JSON.stringify(theirs) === JSON.stringify(look)) return;
    const other = theirs.hidden !== look.hidden;
    look = theirs;
    setTheme(look.theme);
    apply();
    keep();
    UI.showTheme();
    if (other) document.dispatchEvent(new Event("cc-hidden"));
  }
  function signedOut() { signedIn = false; }

  function setScale(n) {
    scale = Math.min(MAX, Math.max(MIN, Math.round(n)));
    write("scale", String(scale));
    apply();
  }
  function setOwn(value) {
    own = value;
    write("look.own", own ? "1" : "0");
    if (!own) push(); // this look goes to the account and its other devices
  }

  // ---------- places on the screen ----------

  // A scaled page counts in two kinds of pixels: places a browser reports
  // (the box of an element, the size of the window) and places a style
  // sets. These turn the first into the second, in every browser.
  function fromRect(v) {
    const f = root.offsetWidth ? root.getBoundingClientRect().width / root.offsetWidth : 1;
    return v / (f || 1);
  }
  // inView: where what is seen begins and ends, in the same pixels: without
  // the bars and the keyboard of a phone, which lie over the page (0.67).
  function inView() {
    const vv = window.visualViewport, from = vv ? vv.offsetTop : 0;
    return [fromView(from), fromView(from + (vv ? Math.min(vv.height, window.innerHeight) : window.innerHeight))];
  }
  const fromView = (v) => v / (zoom() / 100);

  // paceOf: every step is the same share faster, a third to three times the standard.
  const paceOf = (n) => Math.pow(3, n / PACE);

  // ---------- the dialog ----------

  function open() {
    const { h, openDialog, closeDialog } = UI;
    const select = (key, names) => {
      const s = h("select", {}, FIELDS[key].map((v, i) => h("option", { value: v, selected: look[key] === v, text: names[i] })));
      s.addEventListener("change", () => change({ [key]: s.value }));
      return s;
    };
    const field = (label, control, hint) => h("label", { class: "field" }, label, control, hint ? h("span", { class: "hint", text: hint }) : null);

    const percent = h("output", { class: "look-percent", text: scale + " %" });
    const slider = h("input", { type: "range", min: String(MIN), max: String(MAX), step: "5", value: String(scale), "aria-label": T("Size of the page") });
    slider.addEventListener("input", () => { percent.textContent = slider.value + " %"; });
    // Only when the slider is let go: a page that grows under the finger moves the slider away from it.
    slider.addEventListener("change", () => setScale(Number(slider.value)));

    const theme = select("theme", [T("Like the system"), T("Light"), T("Dark"), T("Black")]);
    const picker = h("input", { type: "color", class: "look-picker", "aria-label": T("A colour of your own"), title: T("A colour of your own") });
    const swatches = h("div", { class: "look-swatches" });
    const showAccent = () => {
      [...swatches.querySelectorAll("button")].forEach((b) => b.classList.toggle("on", b.dataset.colour === look.accent));
      picker.value = look.accent || NAVY;
      picker.classList.toggle("on", !!look.accent && !colours().some((c) => c[0] === look.accent));
    };
    for (const [value, name] of colours()) {
      const b = h("button", { type: "button", class: "look-swatch", title: name, "aria-label": name, "data-colour": value });
      b.style.setProperty("background", value || NAVY);
      b.addEventListener("click", () => { change({ accent: value }); showAccent(); });
      swatches.append(b);
    }
    picker.addEventListener("input", () => { change({ accent: picker.value.toLowerCase() }); showAccent(); });
    swatches.append(picker);
    showAccent();

    const bar = select("bar", [T("In the accent colour"), T("Dark")]);
    const corners = select("corners", [T("Round"), T("Slightly round"), T("Square")]);
    const thumbs = select("thumbs", [T("Show"), T("Off")]);
    const rows = select("rows", [T("Small"), T("Normal"), T("Large"), T("Very large")]);
    const actions = select("actions", [T("Bottom"), T("Left"), T("Right")]);
    const folders = select("folders", [T("On top"), T("Among the files")]);
    const resume = select("resume", [T("Show"), T("Hide")]);
    const recent = select("recent", [T("Show"), T("Neither keep nor show")]);
    const names = select("names", [T("Move through once"), T("To and fro all the time"), T("Stay still")]);
    // How fast they move, with a name that shows it (0.73.1).
    const demo = h("div", { class: "name-demo", "aria-hidden": "true" }, h("span", { class: "name-text", text: T("A journey through Norway, part 3, from Bergen over the Hardangervidda to Oslo, with all the stops on the way, the long version in 2160p.mp4") }));
    const paceText = h("output", { class: "look-percent" });
    const pace = h("input", { type: "range", min: String(-PACE), max: String(PACE), step: "1", value: String(look.pace), "aria-label": T("How fast long names move") });
    const paceBox = h("div", { class: "field" }, T("How fast long names move"), h("div", { class: "look-scale" }, pace, paceText), demo,
      Rows.less() ? h("span", { class: "hint", text: T("This device is set to less movement, so nothing moves here.") }) : null);
    const showPace = () => { paceText.textContent = Math.round(paceOf(Number(pace.value)) * 100) + " %"; paceBox.hidden = look.names === "still"; };
    pace.addEventListener("input", () => { showPace(); Rows.demo(demo, paceOf(Number(pace.value))); });
    pace.addEventListener("change", () => change({ pace: Number(pace.value) }));
    names.addEventListener("change", () => { showPace(); Rows.demo(demo, paceOf(Number(pace.value))); });
    showPace();
    const all = h("input", { type: "checkbox", checked: !own || undefined });
    all.addEventListener("change", () => setOwn(!all.checked));
    const reset = h("button", { type: "button", class: "ghost", text: T("Back to the standard") });
    reset.addEventListener("click", () => {
      change({ theme: "", accent: "", bar: "", corners: "", actions: "", folders: "", resume: "", thumbs: "", rows: "", recent: "", names: "", pace: 0 });
      setScale(100);
      closeDialog();
      open();
    });

    openDialog(h("div", {},
      h("h2", { text: T("Appearance") }),
      h("div", { class: "field" }, T("Size of the page"),
        h("div", { class: "look-scale" }, slider, percent),
        h("span", { class: "hint", text: T("Larger or smaller, as it suits this screen. Kept on this device only.") })),
      h("div", { class: "field" }, T("Accent colour"), swatches),
      h("div", { class: "grid2" }, field(T("Look"), theme), field(T("Top bar"), bar)),
      h("div", { class: "grid2" }, field(T("Corners"), corners), field(T("Preview pictures"), thumbs)),
      h("div", { class: "grid2" }, field(T("Actions of a selection"), actions), field(T("Folders in the list"), folders)),
      h("div", { class: "grid2" }, field(T("Size of the rows"), rows), field(T("Continue watching"), resume)),
      h("div", { class: "grid2" }, field(T("Folders used last"), recent), field(T("Long names on a phone"), names, T("A finger that strokes sideways over a row moves its name along, in every setting."))),
      paceBox,
      Thumbs.settingsItem(),
      h("label", { class: "check" }, all, h("span", { text: T("Use this look on all my devices") })),
      h("p", { class: "hint", text: T("Kept with your sign-in: every device you sign in on looks the same. Without the tick, this device keeps a look of its own.") }),
      h("div", { class: "dialog-buttons" }, reset, h("button", { type: "button", class: "primary", text: T("Done"), onclick: closeDialog }))));
    Rows.demo(demo, paceOf(look.pace));
  }

  apply();
  // The other window or the page around changed the look: the same here.
  window.addEventListener("storage", (e) => {
    if (e.key === "cc.rowh") { rowH = readRow(); dense(); document.dispatchEvent(new Event("cc-folders")); return; }
    if (!pane) return;
    if (e.key !== "cc.look" && e.key !== "cc.scale") return;
    const before = look.hidden;
    look = clean(stored());
    scale = Math.min(MAX, Math.max(MIN, parseInt(read("scale"), 10) || 100));
    if (look.theme) root.dataset.theme = look.theme; else delete root.dataset.theme;
    apply();
    document.dispatchEvent(new Event(before === look.hidden ? "cc-folders" : "cc-hidden"));
  });

  // No zooming by accident (a quick double tap on "10 s ahead"): Safari
  // asks before a pinch; the other browsers follow touch-action in the
  // style sheet. The size of the page is chosen under Appearance instead.
  document.addEventListener("gesturestart", (e) => e.preventDefault());

  return { open, slider, phoneRow, setPhoneRow, phoneSizes, phoneLimits: [PLOW, PHIGH], names: () => look.names === "still" ? "" : look.names || "once", pace: () => paceOf(look.pace), load, signedOut, change, setScale, fromRect, fromView, inView, scale: zoom, hidden: () => look.hidden === "show", recentOff: () => look.recent === "hidden" };
})();
