// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The bar under a film or a song, after vault-player: time line, 10
// seconds back and ahead, previous and next file, play, the time (played,
// left or the end, a tap switches), subtitles, sound, volume, speed,
// options, picture in picture, full screen. The same functions serve the
// keys (player.js). Volume, speed, the subtitle language and the options
// stay on this device. Also: the options panel (next file by itself,
// double tap, back after a pause, sleep timer), the offer of the next file
// at the end, and the lock screen and media keys (Media Session).
"use strict";

const PlayerBar = (() => {
  const { h, clock } = UI;
  const RATES = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2];

  // Choices of this device. Private windows may throw (kit 13 pitfall).
  const store = {
    get(key) { try { return localStorage.getItem("cc.player." + key); } catch (e) { return null; } },
    set(key, value) { try { localStorage.setItem("cc.player." + key, String(value)); } catch (e) { /* only for this film */ } },
  };
  // Options, off until switched on in the panel; only the double tap of a
  // finger is there from the start (0.71.1, the user's wish: a browser that
  // forgets its storage had him switch it on again and again).
  const ON = { doubletap: true };
  const opt = (name) => { const v = store.get(name); return v === null ? !!ON[name] : v === "1"; };

  // iPhone and iPad keep the volume to the buttons of the device: a page
  // that sets it reads 1 back. Then a volume slider would do nothing.
  let volumeFixed = null;
  function volumeIsFixed() {
    if (volumeFixed === null) {
      try {
        const a = document.createElement("audio");
        a.volume = 0.5;
        volumeFixed = a.volume !== 0.5;
      } catch (e) {
        volumeFixed = false;
      }
    }
    return volumeFixed;
  }

  // The sleep timer goes on from one file to the next, until the player closes.
  const sleep = { timer: 0, until: 0, endOfFile: false, button: null, media: null };
  function sleepStop() {
    clearTimeout(sleep.timer);
    sleep.timer = 0;
    sleep.until = 0;
    sleep.endOfFile = false;
    if (sleep.button) sleep.button.classList.remove("on");
  }
  function sleepFire() {
    const m = sleep.media;
    sleepStop();
    if (!m || m.paused) return;
    m.pause();
    UI.toast(T("Sleep timer: paused."));
  }

  // Small drawn icons (SVG through the DOM, the CSP stays strict).
  const ICONS = {
    play: "M8 5v14l11-7z",
    pause: "M7 5h4v14H7zM13 5h4v14h-4z",
    prev: "M5 5h2.5v14H5zM20 5v14L9 12z",
    next: "M16.5 5H19v14h-2.5zM4 5v14l11-7z",
    back: "M11 18V6l-8.5 6zM21 18V6l-8.5 6z",
    fwd: "M13 6v12l8.5-6zM3 6v12l8.5-6z",
    sound: "M4 9v6h4l5 4V5L8 9zM16 8.5a4.5 4.5 0 0 1 0 7M18.5 6a8 8 0 0 1 0 12",
    mute: "M4 9v6h4l5 4V5L8 9zM16.5 9.5l5 5M21.5 9.5l-5 5",
    full: "M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5",
    subs: "M3 5h18v14H3zM7 11h3M12 11h5M7 15h7M16 15h1",
    pip: "M3 5h18v14H3zM12 12h7v5h-7z",
    opts: "M4 7h9M17 7h3M4 17h3M11 17h9M15 5v4M9 15v4",
    // Cutting (cut.js): one picture back and ahead, the start and the end of a part.
    onedown: "M6 5v14M19 5v14L9.5 12z",
    oneup: "M18 5v14M5 5v14l9.5-7z",
    start: "M5 5v14M20 12H9.5M13.5 8l-4 4 4 4",
    end: "M19 5v14M4 12h10.5M10.5 8l4 4-4 4",
    trash: "M4 7h16M9.5 7V4h5v3M6.5 7l1 13h9l1-13M10.5 11v5M13.5 11v5",
    audio: "M4 10v4M8 7v10M12 4v16M16 8v8M20 11v2",
  };
  const FILLED = ["play", "pause", "back", "fwd", "prev", "next"];
  function icon(name) {
    const ns = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(ns, "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("aria-hidden", "true");
    if (FILLED.includes(name)) svg.setAttribute("class", "filled");
    const p = document.createElementNS(ns, "path");
    p.setAttribute("d", ICONS[name]);
    svg.append(p);
    return svg;
  }
  function iconButton(name, label, fn) {
    const b = h("button", { type: "button", class: "pbtn", title: label, "aria-label": label, onclick: fn });
    b.append(icon(name));
    return b;
  }
  const comma = (n) => (I18N.lang() === "de" ? String(n).replace(".", ",") : String(n));
  const hhmm = (d) => d.toLocaleTimeString(I18N.lang(), { hour: "2-digit", minute: "2-digit" });

  // Full screen: the whole viewer, so the bar stays. The iPhone lets only
  // the video itself go full screen (with the system's own player).
  function fullscreen(media) {
    const fs = document.fullscreenElement || document.webkitFullscreenElement;
    if (fs) {
      (document.exitFullscreen || document.webkitExitFullscreen).call(document);
      return;
    }
    const viewer = document.getElementById("viewer");
    const go = viewer.requestFullscreen ? () => viewer.requestFullscreen()
      : viewer.webkitRequestFullscreen ? () => viewer.webkitRequestFullscreen()
        : media.webkitEnterFullscreen ? () => media.webkitEnterFullscreen() : null;
    if (!go) return;
    try {
      const p = go();
      if (p && p.catch) p.catch(() => { /* no full screen here */ });
    } catch (e) {
      // no full screen here
    }
  }

  // In full screen the bar lies over the film (style.css) and goes, with
  // the pointer, after IDLE_MS without the mouse while the film plays. A
  // move, a tap or a key brings it back; it stays while the pointer is on
  // it, the options are open or the film is paused. A tap of a finger that
  // only brings the bar back does not also pause the film.
  const IDLE_MS = 2500;
  const idle = { media: null, timer: 0, wokeByTap: 0, ready: false };
  const viewerEl = () => document.getElementById("viewer");
  const inFullscreen = () => {
    const v = viewerEl();
    return !!v && (document.fullscreenElement || document.webkitFullscreenElement) === v;
  };
  function wake() {
    const v = viewerEl();
    if (!v) return;
    v.classList.remove("idle");
    clearTimeout(idle.timer);
    if (inFullscreen()) idle.timer = setTimeout(rest, IDLE_MS);
  }
  function rest() {
    const m = idle.media, under = document.getElementById("viewer-under");
    const busy = !m || m.tagName !== "VIDEO" || m.paused || m.ended || !inFullscreen()
      || (under && (under.matches(":hover") || under.querySelector(".popts:not([hidden])")));
    if (busy) { wake(); return; }
    viewerEl().classList.add("idle");
  }
  function watchIdle(media) {
    idle.media = media;
    ["play", "pause", "ended"].forEach((ev) => media.addEventListener(ev, wake));
    wake();
    if (idle.ready) return;
    idle.ready = true;
    const v = viewerEl();
    v.addEventListener("pointermove", (ev) => { if (ev.pointerType === "mouse") wake(); });
    v.addEventListener("pointerdown", (ev) => {
      if (ev.pointerType !== "mouse" && v.classList.contains("idle") && inFullscreen()) idle.wokeByTap = Date.now();
      wake();
    }, true);
    v.addEventListener("keydown", wake, true);
    document.addEventListener("fullscreenchange", wake);
    document.addEventListener("webkitfullscreenchange", wake);
  }

  // bare shows the film alone, without the bars above and below it. Only on a
  // phone or tablet: a computer with a touch screen is always "landscape".
  const sideways = window.matchMedia("(orientation: landscape) and (pointer: coarse)");
  function bare(on) { viewerEl().classList.toggle("bare", on); }
  window.addEventListener("resize", () => { if (!sideways.matches) bare(false); });

  // peek shows above the time line where one lands (0.63, the user's choice):
  // the nearest moment of the overview, which is there already. A film
  // without one shows nothing, and nothing is made for it.
  function peek(c, seek) {
    const pic = h("span", { class: "ppeek-pic" }), time = h("span", { class: "ppeek-time" });
    const box = h("div", { class: "ppeek", hidden: true, "aria-hidden": "true" }, pic, time);
    let o = null, asked = false, share = -1; // share: where it is wanted; -1: nowhere
    const draw = () => {
      const long = c.media.duration;
      if (share < 0 || !o || !o.cells.length || !isFinite(long)) { box.hidden = true; return; }
      const at = share * long;
      Overview.cutOut(pic, o, o.cells.reduce((a, b) => (Math.abs(b.at - at) < Math.abs(a.at - at) ? b : a)));
      time.textContent = clock(at);
      box.hidden = false;
      const half = box.offsetWidth / 2, all = box.offsetParent ? box.offsetParent.clientWidth : 0;
      box.style.left = Math.max(half + 6, Math.min(all - half - 6, seek.offsetLeft + seek.offsetWidth * share)) + "px";
    };
    const ask = () => {
      if (asked) return;
      asked = true;
      Overview.of(c.vault, c.entry, null).then((x) => { o = x; draw(); }).catch(() => { /* the film plays without it */ });
    };
    const at = (x) => { share = Math.max(0, Math.min(1, x)); ask(); draw(); };
    // Asked again the next time: another one may be made while the film is open.
    const gone = () => { share = -1; asked = false; draw(); };
    seek.addEventListener("input", () => at(seek.value / seek.max));
    seek.addEventListener("change", gone);
    for (const what of ["pointerup", "pointercancel", "pointerleave", "blur"]) seek.addEventListener(what, gone);
    seek.addEventListener("pointermove", (ev) => {
      if (ev.pointerType !== "mouse" || ev.buttons) return;
      const r = seek.getBoundingClientRect();
      if (r.width) at((ev.clientX - r.left) / r.width);
    });
    return box;
  }

  // build makes the bar for c (player.js: media, stage, under, before,
  // after, go(entry), alive()) and gives the functions the keys use.
  function build(c) {
    const media = c.media;
    const vol = parseFloat(store.get("volume"));
    if (vol >= 0 && vol <= 1 && !volumeIsFixed()) media.volume = vol;
    media.muted = store.get("muted") === "1";
    const rate = parseFloat(store.get("rate"));
    if (RATES.includes(rate)) media.defaultPlaybackRate = media.playbackRate = rate;

    const osdBox = h("div", { class: "posd", hidden: true });
    c.stage.append(osdBox);
    let osdTimer = 0;
    const osd = (text) => {
      osdBox.textContent = text;
      osdBox.hidden = false;
      clearTimeout(osdTimer);
      osdTimer = setTimeout(() => { osdBox.hidden = true; }, 900);
    };

    const play = () => {
      if (media.paused || media.ended) media.play().catch(() => { /* the browser says why in "error" */ });
      else media.pause();
    };
    const jump = (s) => {
      if (!isFinite(media.duration)) return;
      media.currentTime = Math.max(0, Math.min(media.duration - 0.1, media.currentTime + s));
      osd((s > 0 ? "+" : "−") + Math.abs(s) + " s · " + clock(media.currentTime));
    };
    const jumpTo = (share) => {
      if (!isFinite(media.duration)) return;
      media.currentTime = media.duration * share;
      osd(clock(media.currentTime));
    };
    const volume = (step) => {
      media.muted = false;
      media.volume = Math.max(0, Math.min(1, Math.round((media.volume + step) * 10) / 10));
      osd(T("Volume {n} %", { n: Math.round(media.volume * 100) }));
    };
    const mute = () => {
      media.muted = !media.muted;
      osd(media.muted ? T("Sound off") : T("Sound on"));
    };
    const speed = (step) => {
      let i = RATES.indexOf(media.playbackRate);
      if (i < 0) i = RATES.indexOf(1);
      media.playbackRate = RATES[Math.max(0, Math.min(RATES.length - 1, i + step))];
      osd(T("Speed {n}×", { n: comma(media.playbackRate) }));
    };
    // Subtitles and sound tracks: menus of their own (tracks.js); the key
    // C goes through the subtitles.
    const subtitles = () => Tracks.cycle(c);
    const audioBtn = iconButton("audio", T("Sound track"), () => Tracks.panel(c, "audio"));
    const playBtn = iconButton("play", T("Play or pause (Space)"), play);
    const muteBtn = iconButton("sound", T("Sound on or off (M)"), mute);
    const subsBtn = iconButton("subs", T("Subtitles (C)"), () => Tracks.panel(c, "subs"));
    const slider = h("input", { type: "range", min: "0", max: "1", step: "0.05", class: "pvolume", "aria-label": T("Volume") });
    slider.addEventListener("input", () => {
      media.muted = false;
      media.volume = parseFloat(slider.value);
    });
    slider.hidden = volumeIsFixed();
    const rateBtn = h("button", { type: "button", class: "pbtn prate", title: T("Speed (< and >)"), onclick: () => {
      const i = RATES.indexOf(media.playbackRate);
      media.playbackRate = RATES[(i + 1) % RATES.length];
    } });
    // The time line: drag or tap to jump.
    const seek = h("input", { type: "range", min: "0", max: "1000", value: "0", class: "pseek", "aria-label": T("Position in the film") });
    let dragging = false;
    seek.addEventListener("input", () => {
      dragging = true;
      if (isFinite(media.duration)) {
        media.currentTime = media.duration * seek.value / 1000;
        osd(clock(media.currentTime));
      }
    });
    seek.addEventListener("change", () => { dragging = false; });
    const peekBox = media.tagName === "VIDEO" ? peek(c, seek) : null;

    // A click on the film plays or pauses it, a double click goes full
    // screen. With the option "double tap" (on from the start) a finger tapping twice on the
    // left or right third skips 10 seconds; the middle stays as it is.
    // Held sideways a tap of a finger shows the film alone and brings the bars
    // back (0.63, the user's choice): there they take half of the height.
    let clickTimer = 0;
    let byFinger = false;
    const tapped = () => {
      if (viewerEl().classList.contains("bare")) bare(false);
      else if (byFinger && media.tagName === "VIDEO" && !Cut.isOpen() && !inFullscreen() && sideways.matches) bare(true);
      else play();
    };
    let tap = { at: 0, side: 0 };
    let skippedAt = 0;
    const surface = media.tagName === "VIDEO" ? media : c.stage;
    surface.addEventListener("pointerup", (ev) => {
      let side = 0;
      byFinger = ev.pointerType === "touch";
      if (ev.pointerType === "touch" && media.tagName === "VIDEO" && opt("doubletap")) {
        const r = media.getBoundingClientRect();
        const x = r.width ? (ev.clientX - r.left) / r.width : 0.5;
        side = x < 1 / 3 ? -1 : x > 2 / 3 ? 1 : 0;
      }
      const now = Date.now();
      if (side && side === tap.side && now - tap.at < 350) {
        clearTimeout(clickTimer);
        skippedAt = now;
        jump(side * 10);
      }
      tap = { at: side ? now : 0, side };
    });
    surface.addEventListener("click", (ev) => {
      if (ev.target.closest && ev.target.closest(".pnext")) return;
      if (Date.now() - idle.wokeByTap < 600) return; // the tap only brought the bar back
      clearTimeout(clickTimer);
      if (Date.now() - skippedAt < 400) return;
      clickTimer = setTimeout(tapped, tap.side ? 350 : 220);
    });
    surface.addEventListener("dblclick", () => {
      clearTimeout(clickTimer);
      if (Date.now() - skippedAt < 400 || media.tagName !== "VIDEO") return;
      fullscreen(media);
    });

    // The time: a tap switches between "played / length", the time left
    // and the time it ends.
    let timeMode = parseInt(store.get("time"), 10);
    if (!(timeMode >= 0 && timeMode <= 2)) timeMode = 0;
    const timeTap = () => {
      timeMode = (timeMode + 1) % 3;
      store.set("time", timeMode);
      sync();
    };
    const timeBtn = h("button", { type: "button", class: "ptime", title: T("Tap: time played, time left or the time it ends"), onclick: timeTap });
    // The same time for the row of "More details" on a phone (player.js,
    // style.css: ptime-side), so the time line gets the whole width.
    c.timeSide = h("button", { type: "button", class: "ptime ptime-side", title: T("Tap: time played, time left or the time it ends"), onclick: timeTap });
    const timeText = () => {
      const left = Math.max(0, media.duration - media.currentTime);
      if (timeMode === 1) return clock(media.currentTime) + " / −" + clock(left);
      if (timeMode === 2) {
        const end = new Date(Date.now() + 1000 * left / (media.playbackRate || 1));
        return clock(media.currentTime) + " · " + T("ends {time}", { time: hhmm(end) });
      }
      return clock(media.currentTime) + " / " + clock(media.duration);
    };

    const optsBtn = iconButton("opts", T("Options"), () => { optsPanel.hidden = !optsPanel.hidden; });
    sleep.button = optsBtn;
    sleep.media = media;
    optsBtn.classList.toggle("on", !!(sleep.timer || sleep.endOfFile));
    const optsPanel = optionsPanel(media, osd);

    const prev = iconButton("prev", c.before ? T("Before: {name}", { name: c.before.name }) + " (P)" : T("Previous file"), () => c.before && c.go(c.before));
    const next = iconButton("next", c.after ? T("Next: {name}", { name: c.after.name }) + " (N)" : T("Next file"), () => c.after && c.go(c.after));
    prev.disabled = !c.before;
    next.disabled = !c.after;
    const back = iconButton("back", T("10 seconds back (←, Shift: 1 minute)"), () => jump(-10));
    const fwd = iconButton("fwd", T("10 seconds ahead (→, Shift: 1 minute)"), () => jump(10));
    // On a phone these five make a row of their own (style.css: pmain).
    for (const b of [prev, back, playBtn, fwd, next]) b.classList.add("pmain");
    playBtn.classList.add("pplay");
    for (const b of [prev, next]) b.classList.add("pother"); // other files: not while cutting
    const bar = h("div", { class: "pctl" }, peekBox, seek, prev, back, playBtn, fwd,
      next, timeBtn, h("span", { class: "pgap" }),
      subsBtn, audioBtn, muteBtn, slider, rateBtn, optsBtn);
    // Picture in picture: Safari's own way first (the standard one does
    // nothing in a home screen app of the iPhone), then the standard.
    const webkitPip = media.webkitSupportsPresentationMode && media.webkitSupportsPresentationMode("picture-in-picture");
    if (media.tagName === "VIDEO" && (webkitPip || document.pictureInPictureEnabled)) {
      bar.append(iconButton("pip", T("Picture in picture"), () => {
        const failed = () => UI.toast(T("Picture in picture is not possible here."), true);
        if (webkitPip) {
          try {
            media.webkitSetPresentationMode(media.webkitPresentationMode === "picture-in-picture" ? "inline" : "picture-in-picture");
          } catch (e) {
            failed();
          }
          return;
        }
        (document.pictureInPictureElement ? document.exitPictureInPicture() : media.requestPictureInPicture()).catch(failed);
      }));
    }
    if (media.tagName === "VIDEO") bar.append(iconButton("full", T("Full screen (F)"), () => fullscreen(media)));
    bar.append(h("div", { class: "pkeys", text: T("Space pause · ← → 10 s · ↑ ↓ volume · M sound · F full screen · C subtitles · < > speed · N P next, previous · 1 to 9 jump to 10 to 90 % · Del twice delete") }));
    // No grip any more (0.30.1, the user's wish): the bar sizes itself
    // to the screen (fitBar), the picture gets the rest.
    c.under.replaceChildren(bar, optsPanel);
    fitBar(c.under);

    const sync = () => {
      playBtn.replaceChildren(icon(media.paused || media.ended ? "play" : "pause"));
      muteBtn.replaceChildren(icon(media.muted || media.volume === 0 ? "mute" : "sound"));
      slider.value = String(media.muted ? 0 : media.volume);
      rateBtn.textContent = comma(media.playbackRate) + "×";
      timeBtn.textContent = c.timeSide.textContent = isFinite(media.duration) ? timeText() : "";
      if (!dragging && isFinite(media.duration) && media.duration > 0) seek.value = String(Math.round(1000 * media.currentTime / media.duration));
      subsBtn.hidden = !Tracks.hasSubs(c);
      subsBtn.classList.toggle("on", Tracks.subsOn(c));
      audioBtn.hidden = !Tracks.hasAudio(c);
    };
    ["play", "pause", "ended", "volumechange", "ratechange", "timeupdate", "seeked", "loadedmetadata", "durationchange"].forEach((ev) => media.addEventListener(ev, sync));
    media.addEventListener("volumechange", () => {
      if (!volumeIsFixed()) store.set("volume", media.volume);
      store.set("muted", media.muted ? "1" : "0");
    });
    media.addEventListener("ratechange", () => {
      store.set("rate", media.playbackRate);
      media.defaultPlaybackRate = media.playbackRate;
    });
    // The option "back after a pause": after more than a minute, 3 seconds back.
    let pausedAt = 0;
    media.addEventListener("pause", () => { if (!media.ended) pausedAt = Date.now(); });
    media.addEventListener("play", () => {
      const long = pausedAt && Date.now() - pausedAt > 60000;
      pausedAt = 0;
      if (long && opt("rewind") && media.currentTime > 5) {
        media.currentTime -= 3;
        osd(T("3 seconds back"));
      }
    });
    sync();
    watchIdle(media);
    return { play, jump, jumpTo, volume, mute, speed, subtitles, osd, sync, fullscreen: () => fullscreen(media) };
  }

  // fitBar: on a phone the three rows of the bar take about a quarter of
  // the height of the screen, whatever its size: bigger buttons on a tall
  // screen (the app on the home screen, without Safari's bars), smaller
  // ones on a small phone or in landscape (style.css: --pz scales them; a
  // computer with a mouse keeps its one row, where --pz is not used).
  const BAR_BASE = 176; // px of the three rows at --pz 1
  function fitBar(under) {
    const h = window.visualViewport ? window.visualViewport.height : window.innerHeight;
    const zoom = typeof Look !== "undefined" ? Look.scale() / 100 : 1;
    const pz = Math.max(0.78, Math.min(1.3, (h / zoom) * 0.26 / BAR_BASE));
    under.style.setProperty("--pz", pz.toFixed(2));
  }
  window.addEventListener("resize", () => { const u = document.getElementById("viewer-under"); if (u && u.firstChild) fitBar(u); });

  // The panel "Options" under the bar: switches of this device and the sleep timer.
  function optionsPanel(media, osd) {
    const panel = h("div", { class: "popts", hidden: true });
    const toggle = (name, text) => {
      const input = h("input", { type: "checkbox" });
      input.checked = opt(name);
      input.addEventListener("change", () => store.set(name, input.checked ? "1" : "0"));
      panel.append(h("label", { class: "check" }, input, h("span", { text })));
    };
    toggle("autonext", T("Play the next file of the folder by itself"));
    if (media.tagName === "VIDEO" && window.matchMedia && matchMedia("(pointer: coarse)").matches) {
      toggle("doubletap", T("Double tap left or right on the film: 10 seconds back or ahead"));
    }
    toggle("rewind", T("After a pause of more than a minute, go on 3 seconds earlier"));

    const select = h("select", { "aria-label": T("Sleep timer") });
    const choices = [["", T("Sleep timer: off")]];
    if (sleep.timer) choices.push(["on", T("Pauses at {time}", { time: hhmm(new Date(sleep.until)) })]);
    for (const m of [15, 30, 45, 60, 90]) choices.push([String(m), T("Pause in {n} minutes", { n: m })]);
    choices.push(["end", T("Pause at the end of this file")]);
    for (const [v, label] of choices) select.append(h("option", { value: v, text: label }));
    select.value = sleep.endOfFile ? "end" : sleep.timer ? "on" : "";
    select.addEventListener("change", () => {
      if (select.value === "on") return;
      sleepStop();
      if (select.value === "end") {
        sleep.endOfFile = true;
        osd(T("Pause at the end of this file"));
      } else if (select.value) {
        const min = parseInt(select.value, 10);
        sleep.until = Date.now() + min * 60000;
        sleep.timer = setTimeout(sleepFire, min * 60000);
        osd(T("Pause in {n} minutes", { n: min }));
      }
      if (sleep.button) sleep.button.classList.toggle("on", !!(sleep.timer || sleep.endOfFile));
    });
    panel.append(h("label", { class: "psleep" }, select));
    return panel;
  }

  // At the end of a file: with "pause at the end" nothing starts by
  // itself; with the option on, the next file after 8 seconds.
  function ended(c) {
    if (sleep.endOfFile) { sleepStop(); return; }
    if (!opt("autonext") || !c.after || Cut.isOpen()) return; // while cutting one goes to the end on purpose
    const next = c.after;
    let left = 8;
    const label = h("span");
    const tick = () => { label.textContent = T("Next in {n} s: {name}", { n: left, name: next.name }); };
    let timer = 0;
    const stop = () => {
      clearInterval(timer);
      box.remove();
      c.media.removeEventListener("play", stop);
    };
    const go = () => {
      stop();
      if (c.alive()) c.go(next);
    };
    const box = h("div", { class: "pnext" }, label,
      h("button", { type: "button", class: "primary", text: T("Play now"), onclick: go }),
      h("button", { type: "button", class: "ghost", text: T("Cancel"), onclick: stop }));
    tick();
    timer = setInterval(() => {
      left--;
      if (left <= 0) go(); else tick();
    }, 1000);
    c.stopNext = stop;
    // Played again (or jumped back and played): no next file.
    c.media.addEventListener("play", stop);
    c.stage.append(box);
  }

  // Lock screen, Control Center, headphones and media keys, where the
  // browser has the Media Session API: the name, play and pause, 10
  // seconds back and ahead for films, previous and next for songs.
  function mediaSession(c, info) {
    if (!("mediaSession" in navigator)) return;
    const ms = navigator.mediaSession, media = c.media, ctl = c.controls;
    try {
      ms.metadata = new MediaMetadata({ title: c.entry.name.replace(/\.[^.]+$/, ""), artist: info.vaultName || "", album: info.folder || "" });
    } catch (e) {
      // no metadata here; the buttons may still work
    }
    const set = (action, fn) => {
      try {
        ms.setActionHandler(action, fn ? (d) => { if (c.alive()) fn(d || {}); } : null);
      } catch (e) {
        // this browser does not know the action
      }
    };
    set("play", () => media.play().catch(() => { /* not now */ }));
    set("pause", () => media.pause());
    set("seekto", (d) => { if (isFinite(d.seekTime)) media.currentTime = d.seekTime; });
    // The iPhone shows either the skip buttons or the track buttons, not both.
    const song = c.entry.kind === "audio";
    set("seekbackward", song ? null : (d) => ctl.jump(-(d.seekOffset || 10)));
    set("seekforward", song ? null : (d) => ctl.jump(d.seekOffset || 10));
    set("previoustrack", song && c.before ? () => c.go(c.before) : null);
    set("nexttrack", song && c.after ? () => c.go(c.after) : null);
    const pos = () => {
      try {
        if (c.alive() && isFinite(media.duration) && media.duration > 0) {
          ms.setPositionState({ duration: media.duration, playbackRate: media.playbackRate || 1, position: Math.min(media.currentTime, media.duration) });
        }
      } catch (e) {
        // not every browser has a position
      }
    };
    ["loadedmetadata", "seeked", "ratechange"].forEach((ev) => media.addEventListener(ev, pos));
    media.addEventListener("play", () => { if (c.alive()) { ms.playbackState = "playing"; pos(); } });
    media.addEventListener("pause", () => { if (c.alive()) ms.playbackState = "paused"; });
  }

  function mediaSessionEnd() {
    if (!("mediaSession" in navigator)) return;
    const ms = navigator.mediaSession;
    try {
      ms.metadata = null;
      ms.playbackState = "none";
    } catch (e) {
      // nothing to clean
    }
    for (const a of ["play", "pause", "seekto", "seekbackward", "seekforward", "previoustrack", "nexttrack"]) {
      try { ms.setActionHandler(a, null); } catch (e) { /* unknown action */ }
    }
  }

  return { build, ended, mediaSession, mediaSessionEnd, sleepStop, bare, store, opt, icon };
})();
