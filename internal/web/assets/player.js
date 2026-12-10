// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// The viewer, after vault-player: films and songs with the bar of
// playerbar.js, pictures (a swipe goes to the one before or after), text
// and PDF. Remembers where a film stopped, goes to the file before or
// after in the folder, finds subtitles next to a film, deletes for good
// with a second, deliberate tap and goes on with the next file, and says
// plainly when a file cannot play in this browser. The back button closes
// it and leaves the page as it was.
"use strict";

const Player = (() => {
  const { el, h, post, get, showError, toast, clock } = UI;
  const SAVE_EVERY = 15000; // ms between saved positions while playing
  let current = null;       // the open file, see open()
  let changed = false;      // a file was deleted: the folder reads afresh on close
  let app = { vaultName: () => "" };

  // Files the viewer can step through: the same kind family as the opened one.
  const steppable = (kind) => (kind === "video" || kind === "audio" ? ["video", "audio"] : [kind]);
  const isMedia = (kind) => kind === "video" || kind === "audio";

  // Safari's engine, which every browser on the iPhone and iPad uses. It
  // plays no MKV, AVI or WMV at all, whatever is inside.
  const WEBKIT = /iPhone|iPad|iPod/.test(navigator.userAgent) ||
    (/AppleWebKit/.test(navigator.userAgent) && !/Chrome\/|Chromium|Edg\/|OPR\//.test(navigator.userAgent)) ||
    (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1); // an iPad that says it is a Mac
  const NO_WEBKIT_CONTAINER = /\.(mkv|avi|wmv|flv|mpe?g|ts|m2ts|mts|ogv|3gp)$/i;
  const containerFails = (name) => WEBKIT && NO_WEBKIT_CONTAINER.test(name);
  const extension = (name) => (name.match(/\.([^.]+)$/) || ["", ""])[1].toUpperCase();

  function isOpen() { return !el("viewer").hidden; }

  // open shows entry of vault; list is its folder (or the hits of a
  // search), opts.folder a function that opens its folder when the file
  // came from elsewhere.
  async function open(vault, entry, list, opts) {
    const first = !isOpen();
    finish();
    if (first && !(history.state && history.state.cb2Viewer)) history.pushState({ cb2Viewer: true }, "");
    const c = { vault, entry, list: (list || []).filter((e) => !e.dir), opts: opts || {}, media: null, controls: null,
      saved: 0, ended: false, closed: false };
    const kinds = steppable(entry.kind);
    const same = c.list.filter((e) => kinds.includes(e.kind));
    const i = same.findIndex((e) => e.path === entry.path);
    c.before = i > 0 ? same[i - 1] : null;
    c.after = i >= 0 && i < same.length - 1 ? same[i + 1] : null;
    c.alive = () => current === c;
    c.go = (e) => open(c.vault, e, c.list, c.opts);
    current = c;

    el("viewer").hidden = false;
    el("viewer-title").textContent = entry.name;
    el("viewer-title").title = entry.name;
    showError(el("viewer-error"), null);
    info(null);
    el("viewer-check").hidden = true;
    el("viewer-check").replaceChildren();
    el("viewer-under").replaceChildren();
    const body = el("viewer-body");
    body.className = "viewer-body";
    body.replaceChildren(h("p", { class: "message", text: T("Opening …") }));
    const prev = el("viewer-prev"), next = el("viewer-next");
    prev.hidden = next.hidden = isMedia(entry.kind); // films and songs have them in their bar
    prev.disabled = !c.before;
    next.disabled = !c.after;
    prev.title = c.before ? T("Before: {name}", { name: c.before.name }) : "";
    next.title = c.after ? T("Next: {name}", { name: c.after.name }) : "";
    el("viewer-folder").hidden = !c.opts.folder;
    el("viewer-cut").hidden = true; // shown once a film is there (showMedia)
    disarm();
    el("viewer").focus({ preventScroll: true });

    let res;
    try {
      res = await post("/api/open", { vault, path: entry.path });
    } catch (err) {
      body.replaceChildren();
      showError(el("viewer-error"), err);
      return;
    }
    if (!c.alive()) return; // another file was opened meanwhile
    el("viewer-download").href = res.url + "?dl=1";
    el("viewer-download").setAttribute("download", entry.name);
    switch (entry.kind) {
      case "video": case "audio": showMedia(c, res); break;
      case "image": showImage(c, res); break;
      case "text": case "subtitle": showText(c); break;
      case "pdf": body.replaceChildren(h("iframe", { src: res.url, title: entry.name, class: "pdf" })); break;
      default:
        body.classList.add("light");
        body.replaceChildren(h("div", { class: "message" },
          h("p", { text: T("This kind of file cannot be shown here.") }),
          h("a", { class: "primary", href: res.url + "?dl=1", download: entry.name, text: T("Download"), onclick: (e) => viaSafari(e, c) })));
    }
  }

  // A download link of the viewer: in the home screen app of an iPhone a
  // short link for Safari instead (UI.download), everywhere else the link
  // as it is.
  function viaSafari(e, c) {
    if (!UI.appleApp() || !c) return;
    e.preventDefault();
    UI.download(null, () => post("/api/link", { vault: c.vault, path: c.entry.path }), c.entry.name);
  }

  // The line under the stage: notes and warnings about the file.
  function info(lines, bad) {
    const box = el("viewer-info");
    if (!lines) { box.hidden = true; box.replaceChildren(); return; }
    box.replaceChildren(...lines.map((l) => (l instanceof Node ? l : h("div", { text: l }))));
    box.classList.toggle("bad", !!bad);
    box.hidden = false;
  }

  function iphoneLine(name) {
    return T("Safari, and every browser on the iPhone and iPad, cannot open {ext} files. Play it on a computer, or with a player such as VLC or Infuse.", { ext: extension(name) });
  }

  function showMedia(c, res) {
    const body = el("viewer-body");
    const video = c.entry.kind === "video";
    const m = h(video ? "video" : "audio", { autoplay: true, playsinline: true, preload: "auto", class: "pmedia" });
    c.media = m;
    c.stage = body;
    c.under = el("viewer-under");
    body.replaceChildren(m);
    if (!video) {
      body.classList.add("song");
      body.append(h("div", { class: "psong" }, h("div", { class: "psong-name", text: c.entry.name.replace(/\.[^.]+$/, "") })));
    }
    Tracks.attach(c); // before the bar: it counts the time of the film
    c.controls = PlayerBar.build(c);
    const parent = c.entry.path.includes("/") ? c.entry.path.slice(0, c.entry.path.lastIndexOf("/")) : "";
    PlayerBar.mediaSession(c, { vaultName: app.vaultName(c.vault), folder: parent.split("/").pop() || "" });

    m.addEventListener("loadedmetadata", () => {
      const pos = res.position;
      if (!(pos > 0 && pos < m.duration - 5)) return;
      m.currentTime = PlayerBar.opt("rewind") ? Math.max(0, pos - 3) : pos;
      const again = h("button", { type: "button", class: "link", text: T("Start from the beginning"), onclick: () => {
        m.currentTime = 0;
        info(null);
      } });
      info([h("div", {}, T("Continued at {time}.", { time: clock(pos) }) + " ", again)]);
    }, { once: true });
    m.addEventListener("timeupdate", () => {
      if (Date.now() - c.saved > SAVE_EVERY && m.currentTime > 5) savePosition(c);
    });
    m.addEventListener("pause", () => savePosition(c));
    m.addEventListener("ended", () => {
      savePosition(c); // at the end: counts as seen, leaves "Continue watching"
      c.ended = true;
      if (c.alive()) PlayerBar.ended(c);
    });
    // After the program started again an address is gone: get a new one
    // and go on at the same place.
    let retried = 0;
    m.addEventListener("error", async () => {
      if (!c.alive()) return;
      const err = m.error;
      const failed = m.currentSrc || m.src;
      if (err && err.code === err.MEDIA_ERR_NETWORK && retried < 2) {
        retried++;
        const at = m.currentTime;
        try {
          const again = await post("/api/open", { vault: c.vault, path: c.entry.path });
          if (!c.alive()) return;
          c.tracks.base = again.url;
          m.src = Tracks.isLive(c) ? Tracks.liveURL(c) : again.url;
          m.currentTime = at;
          m.play().catch(() => { /* the user presses play */ });
          return;
        } catch (e) {
          // explained below
        }
      }
      if (c.checking) await c.checking; // the check of the film says why, if it can
      if (!c.alive() || (m.currentSrc || m.src) !== failed) return; // it plays another way meanwhile (tracks.js)
      // The browser does not know the file (MKV, AVI, its sound): the
      // program plays it through FFmpeg, if the picture is one it shows.
      if (await Tracks.rescue(c)) { info([T("The program plays this film converted while it plays.")]); return; }
      if (containerFails(c.entry.name)) {
        showError(el("viewer-error"), { msg: "This file does not play in this browser.", hint: iphoneLine(c.entry.name) });
      } else if (c.check && c.check.bad) {
        showError(el("viewer-error"), { msg: "This file does not play in this browser.", hint: "The line under the player says why." });
      } else {
        showError(el("viewer-error"), { msg: "This file does not play in this browser.",
          hint: "The browser cannot read its format (often MKV with AC-3 or DTS sound, AVI or WMV). Download it and play it with VLC." });
      }
    });
    if (containerFails(c.entry.name)) info([iphoneLine(c.entry.name)], true);
    m.src = res.url;
    c.tracks.base = res.url;
    c.checking = checkFilm(c);
    if (video) addSubtitles(c);
    el("viewer-cut").hidden = !video;
    m.play().catch(() => { /* autoplay refused: the user presses play */ });
  }

  // What is inside the film, and whether this browser plays it
  // (playcheck.js): a warning when the picture or the sound will not
  // play, and "More details" for every film.
  async function checkFilm(c) {
    let res;
    try {
      res = await post("/api/probe", { vault: c.vault, path: c.entry.path });
    } catch (err) {
      return; // the film may still play; the browser says so if not
    }
    if (!c.alive()) return;
    const box = el("viewer-check");
    if (!res.known) {
      // An AVI, for example: what is inside is not known, an MP4 may help.
      const offer = convertLine(c, null);
      if (offer) { box.replaceChildren(offer); box.classList.remove("bad"); box.hidden = false; }
      return;
    }
    const j = PlayCheck.judge(res);
    c.check = j;
    // Always closed when a film opens (0.26.2): the details are there on a
    // click, they are not kept open from one film to the next.
    const shown = false;
    const pairs = (rows) => rows.flatMap(([k, v]) => [h("dt", { text: k }), h("dd", { text: v })]);
    // Always in view (0.29, asked by the user): the short rows (file,
    // picture, every sound). Open: everything the header says in groups
    // (playcheck.js), what the browser does right now, and Copy.
    const table = h("dl", { class: "pdetails" }, pairs(j.rows));
    const groups = PlayCheck.groups(res);
    const live = c.media ? PlayCheck.live(c.media, res) : null;
    const group = (title, dl) => h("div", { class: "pgroup" }, h("div", { class: "pgroup-title", text: title }), dl);
    const copy = h("button", { type: "button", class: "link", text: T("Copy all details"), onclick: () => copyDetails(c, j, groups, live, all) });
    const all = h("div", { class: "pinfo", hidden: !shown },
      h("div", { class: "pgroups" }, groups.map((g) => group(g.title, h("dl", { class: "pdetails" }, pairs(g.rows)))),
        live ? group(live.title, live.dl) : null), h("div", { class: "pcopy" }, copy));
    const toggle = h("button", { type: "button", class: "link", text: shown ? T("Fewer details") : T("More details") });
    toggle.addEventListener("click", () => {
      all.hidden = !all.hidden;
      toggle.textContent = all.hidden ? T("More details") : T("Fewer details");
      if (!all.hidden && live) live.update();
    });
    if (live) {
      const timer = setInterval(() => {
        if (!c.alive()) clearInterval(timer);
        else if (!all.hidden) live.update();
      }, 1000);
      if (shown) live.update();
    }
    const liveLine = await Tracks.film(c, res, j);
    if (!c.alive()) return;
    const offer = convertLine(c, j);
    const lines = liveLine && j.soundBad && !j.pictureBad ? [liveLine] : [...j.lines.map((l) => h("div", { text: l })), ...(liveLine ? [liveLine] : [])];
    box.replaceChildren(...lines, ...(offer ? [offer] : []), table, h("div", { class: "pcheck-row" }, toggle, c.timeSide || null), all);
    box.classList.toggle("bad", j.bad);
    box.hidden = false;
  }

  // copyDetails puts all details as text into the clipboard. Without the
  // clipboard of the browser (plain HTTP in the home network) through a
  // hidden text field; failing that the details are selected.
  async function copyDetails(c, j, groups, live, all) {
    const lines = [c.entry.name, ...j.rows.map(([k, v]) => k + ": " + v)];
    for (const g of groups) lines.push("", g.title, ...g.rows.map(([k, v]) => "  " + k + ": " + v));
    if (live) {
      lines.push("", live.title);
      const cells = [...live.dl.children];
      for (let i = 0; i + 1 < cells.length; i += 2) if (!cells[i].hidden) lines.push("  " + cells[i].textContent + ": " + cells[i + 1].textContent);
    }
    const text = lines.join("\n");
    try {
      await navigator.clipboard.writeText(text);
      toast(T("Copied."));
      return;
    } catch (err) {
      // no clipboard here: the old way
    }
    const area = h("textarea", { class: "offscreen", readonly: true });
    area.value = text;
    document.body.append(area);
    area.select();
    let done = false;
    try { done = document.execCommand("copy"); } catch (err) { done = false; }
    area.remove();
    if (done) {
      toast(T("Copied."));
      return;
    }
    const range = document.createRange();
    range.selectNodeContents(all);
    const sel = window.getSelection();
    sel.removeAllRanges();
    sel.addRange(range);
    toast(T("Selected. Copy it with Ctrl+C."), true);
  }

  // convertLine offers an MP4 of the film (convert.js), unless the picture
  // is what does not play: an MP4 keeps the picture as it is.
  function convertLine(c, j) {
    if (!Convert.useful(c.entry, j) || (j && j.pictureBad)) return null;
    const text = j && j.markBad ? T("Make an MP4 that shows the picture here") : j && j.soundBad ? T("Make an MP4 whose sound plays here")
      : j && j.elsewhere ? T("Make an MP4 that plays on every device (iPhone too)") : T("Convert to MP4");
    return h("div", {}, Convert.button(c.vault, c.entry, text));
  }

  // Subtitles next to a film: Film.srt, Film.vtt, Film.de.srt, Film.en.vtt.
  // Which one shows: tracks.js (the language chosen last on this device,
  // or none after "off"; without a choice, the language of the page).
  async function addSubtitles(c) {
    const stem = c.entry.name.replace(/\.[^.]+$/, "");
    const subs = c.list.filter((e) => e.kind === "subtitle" && /\.(srt|vtt)$/i.test(e.name) &&
      e.name.toLowerCase().startsWith(stem.toLowerCase() + ".")).slice(0, 12);
    const langOf = (s) => s.name.slice(stem.length + 1).replace(/\.(srt|vtt)$/i, "");
    const labelOf = (s) => langOf(s) || T("Subtitles");
    for (const s of subs) {
      try {
        const res = await post("/api/open", { vault: c.vault, path: s.path });
        let url = res.url;
        if (/\.srt$/i.test(s.name)) {
          const text = await (await fetch(res.url, { credentials: "same-origin" })).text();
          url = URL.createObjectURL(new Blob([srtToVtt(text)], { type: "text/vtt" }));
        }
        if (!c.alive()) return;
        const lang = langOf(s);
        const track = h("track", { kind: "subtitles", src: url, label: labelOf(s), srclang: /^[a-z]{2,3}$/i.test(lang) ? lang.toLowerCase() : undefined });
        c.media.append(track);
        Tracks.addFile(c, track, labelOf(s), lang);
      } catch (err) {
        console.warn("subtitle", s.name, err);
      }
    }
    // The tracks load meanwhile; tracks.js chooses and shows them.
    Tracks.filesDone(c);
  }

  // SRT and VTT differ in the header and the comma of the milliseconds.
  function srtToVtt(srt) {
    return "WEBVTT\n\n" + srt.replace(/^\uFEFF/, "").replace(/\r\n?/g, "\n").replace(/(\d\d:\d\d:\d\d),(\d\d\d)/g, "$1.$2");
  }

  // A picture; a swipe with one finger goes to the one before or after.
  // Two fingers (zoom), a zoomed page and the edges of the screen (system
  // gestures) stay untouched.
  function showImage(c, res) {
    const img = h("img", { src: res.url, alt: c.entry.name });
    el("viewer-body").replaceChildren(img);
    let sx = 0, sy = 0, st = 0, multi = false;
    img.addEventListener("touchstart", (ev) => {
      multi = multi || ev.touches.length > 1;
      if (ev.touches.length === 1 && !multi) {
        sx = ev.touches[0].clientX;
        sy = ev.touches[0].clientY;
        st = Date.now();
      }
    }, { passive: true });
    img.addEventListener("touchend", (ev) => {
      if (ev.touches.length) return;
      const was = multi;
      multi = false;
      const t = ev.changedTouches[0];
      if (was || !t || Date.now() - st > 700 || sx < 25 || sx > window.innerWidth - 25) return;
      if (window.visualViewport && window.visualViewport.scale > 1.01) return;
      const dx = t.clientX - sx, dy = t.clientY - sy;
      if (Math.abs(dx) < 60 || Math.abs(dx) < 2 * Math.abs(dy)) return;
      const other = dx < 0 ? c.after : c.before;
      if (other && c.alive()) c.go(other);
    }, { passive: true });
  }

  async function showText(c) {
    try {
      const res = await get("/api/text", { vault: c.vault, path: c.entry.path });
      if (!c.alive()) return;
      el("viewer-body").replaceChildren(h("pre", { class: "selectable", text: res.text }));
      if (res.truncated) toast(T("Only the first megabyte is shown."));
    } catch (err) {
      el("viewer-body").replaceChildren();
      showError(el("viewer-error"), err);
    }
  }

  function savePosition(c) {
    const m = c && c.media;
    if (!m || c.ended || !(m.duration > 0) || m.currentTime < 5) return;
    c.saved = Date.now();
    const body = { vault: c.vault, path: c.entry.path, position: m.ended ? m.duration : m.currentTime, duration: m.duration };
    // keepalive: the request survives a closing page (kit 13 pitfall).
    fetch("/api/position", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), keepalive: true, credentials: "same-origin" })
      .catch(() => { /* the next save tries again */ });
  }

  // finish ends the open file: its place is kept, the media stops.
  function finish() {
    const c = current;
    if (!c) return;
    savePosition(c);
    Cut.close();
    current = null;
    c.closed = true;
    if (c.stopNext) c.stopNext();
    if (c.media) {
      c.media.pause();
      c.media.querySelectorAll("track").forEach((t) => { if (t.src.startsWith("blob:")) URL.revokeObjectURL(t.src); });
      c.media.removeAttribute("src");
      c.media.load();
    }
    PlayerBar.mediaSessionEnd();
    disarm();
  }

  // how: "back" when the back button closed it, "stay" when the page goes
  // on elsewhere by itself; else the extra step in the history goes.
  function close(how) {
    if (!current && el("viewer").hidden) return;
    finish();
    PlayerBar.sleepStop();
    if (how !== "back" && history.state && history.state.cb2Viewer) {
      if (how === "stay") history.replaceState(null, ""); else history.back();
    }
    if (document.fullscreenElement) document.exitFullscreen().catch(() => { /* already out */ });
    el("viewer").hidden = true;
    el("viewer-body").replaceChildren();
    el("viewer-under").replaceChildren();
    info(null);
    const detail = { changed };
    changed = false;
    document.dispatchEvent(new CustomEvent("viewer-closed", { detail }));
  }

  function step(dir) {
    const c = current;
    if (!c) return;
    const other = dir < 0 ? c.before : c.after;
    if (other) c.go(other);
  }

  // Delete: twice (button or the Delete key), the second time between
  // armPause and 3 seconds after the first: a quick double tap or a held
  // key does not count, the second tap must be meant. The file is deleted
  // for good (no trash), then the next file opens.
  const armPause = 800;
  let armedFrom = 0;
  let armedUntil = 0;
  let armTimer = 0;
  function disarm() {
    armedFrom = 0;
    armedUntil = 0;
    clearTimeout(armTimer);
    const b = el("viewer-delete");
    b.classList.remove("armed");
    b.textContent = T("Delete");
    b.title = T("Delete for good: tap twice, with a short pause (or press Delete twice).");
  }
  function arm() {
    const c = current, b = el("viewer-delete");
    if (!c || b.disabled || !UI.mode.change) return;
    const now = Date.now();
    if (now < armedFrom) return; // too quick: a slip, not a second tap
    if (now < armedUntil) {
      disarm();
      deleteNow(c);
      return;
    }
    armedFrom = now + armPause;
    armedUntil = now + 3000;
    b.classList.add("armed");
    b.textContent = T("Really delete?");
    clearTimeout(armTimer);
    armTimer = setTimeout(disarm, 3050);
  }
  async function deleteNow(c) {
    const b = el("viewer-delete");
    const then = c.after || c.before;
    const list = c.list.filter((e) => e.path !== c.entry.path);
    b.disabled = true;
    finish(); // the file is let go before it is deleted
    try {
      await Files.runNow("/api/files/delete", { vault: c.vault, paths: [c.entry.path] });
    } catch (err) {
      showError(el("viewer-error"), err);
      return;
    } finally {
      b.disabled = false;
    }
    changed = true;
    toast(T("Deleted: {name}", { name: c.entry.name }));
    if (current) return; // another file was opened meanwhile
    if (then) open(c.vault, then, list, c.opts); else close();
  }

  // key handles a key while the viewer is open; true when it was used.
  function key(e) {
    const c = current;
    if (!isOpen()) return false;
    if (e.key === "Escape") {
      if (document.fullscreenElement) return false; // the browser leaves full screen first
      close();
      return true;
    }
    const t = e.target;
    if (t && t.matches && t.matches("textarea, select, input:not([type=range]):not([type=checkbox])")) return false;
    if (e.altKey || e.ctrlKey || e.metaKey || !c) return false;
    const k = e.key.length === 1 ? e.key.toLowerCase() : e.key;
    if (Cut.key(k)) return true;
    if (k === "PageDown" || k === "n") { step(1); return true; }
    if (k === "PageUp" || k === "p") { step(-1); return true; }
    if (k === "Delete") { if (!e.repeat) arm(); return true; }
    const ctl = c.controls;
    if (!ctl) {
      if (k === "ArrowLeft") { step(-1); return true; }
      if (k === "ArrowRight") { step(1); return true; }
      return false;
    }
    switch (k) {
      case " ": case "k":
        if (t && t.closest && t.closest("button")) return false; // Space on a button presses it
        ctl.play(); return true;
      case "ArrowLeft": case "j": ctl.jump(e.shiftKey ? -60 : -10); return true;
      case "ArrowRight": case "l": ctl.jump(e.shiftKey ? 60 : 10); return true;
      case "ArrowUp": ctl.volume(0.1); return true;
      case "ArrowDown": ctl.volume(-0.1); return true;
      case "m": ctl.mute(); return true;
      case "f": ctl.fullscreen(); return true;
      case "c": ctl.subtitles(); return true;
      case ">": ctl.speed(1); return true;
      case "<": ctl.speed(-1); return true;
    }
    if (/^[0-9]$/.test(k)) { ctl.jumpTo(Number(k) / 10); return true; }
    return false;
  }

  function init(opts) {
    app = Object.assign(app, opts || {});
    el("viewer-close").addEventListener("click", () => close());
    el("viewer-prev").addEventListener("click", () => step(-1));
    el("viewer-next").addEventListener("click", () => step(1));
    el("viewer-delete").addEventListener("click", arm);
    el("viewer-cut").addEventListener("click", () => Cut.toggle(current));
    el("viewer-download").addEventListener("click", (e) => viaSafari(e, current));
    el("viewer-folder").addEventListener("click", () => {
      const c = current;
      if (!c || !c.opts.folder) return;
      close("stay");
      c.opts.folder();
    });
    // The back button (phone, mouse, browser) closes the viewer.
    window.addEventListener("popstate", () => { if (isOpen()) close("back"); });
    // The iPhone ends a page without warning when it is swiped away: keep the place first.
    window.addEventListener("pagehide", () => savePosition(current));
    document.addEventListener("visibilitychange", () => { if (document.visibilityState === "hidden") savePosition(current); });
  }

  return { init, open, close, isOpen, key, srtToVtt };
})();
