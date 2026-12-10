// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// Subtitles and sound tracks of the player (0.29), each with a menu.
//
// Subtitles: the files next to a film (player.js addSubtitles), the ones
// the browser reads from the film itself (Safari), and, for the other
// browsers, the text subtitles inside the film, which the program reads
// with FFmpeg (internal/server/live.go: ?sub=N). The page shows them
// itself, in the middle, with the size, colour, background, distance to
// the bottom and a time shift chosen in the menu (kept on this device).
// Only the full screen of the iPhone's own player shows them its way.
//
// Sound: Safari switches the tracks of a film itself. Every other browser
// gets the film through FFmpeg ("live": ?live=1&a=N&t=SEC): the picture
// copied, the chosen sound, as AAC where the browser cannot play it
// (AC-3, E-AC-3, DTS). The same way plays a film whose sound or container
// the browser does not know at all. While it plays live, the element's
// currentTime and duration count in the time of the film (offset), so the
// bar, the saved position and the cutting see the film as usual; a jump
// outside what is loaded starts FFmpeg anew at that point.
"use strict";

const Tracks = (() => {
  const { h, get, post, toast } = UI;
  const store = () => PlayerBar.store;
  const WEBKIT = /iPhone|iPad|iPod/.test(navigator.userAgent) ||
    (/AppleWebKit/.test(navigator.userAgent) && !/Chrome\/|Chromium|Edg\/|OPR\//.test(navigator.userAgent)) ||
    (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
  const nativeTime = Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype, "currentTime");
  const nativeDuration = Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype, "duration");
  const TEXT = new Set(["subrip", "ass", "ssa", "webvtt", "mov_text", "text"]);

  // Languages by their two letters, so "ger", "deu" and "de" are one.
  const LANGS = { de: ["de", "ger", "deu", "german", "deutsch"], en: ["en", "eng", "english", "englisch"],
    fr: ["fr", "fre", "fra", "french"], es: ["es", "spa", "spanish"], it: ["it", "ita", "italian"] };
  const norm = (l) => {
    l = (l || "").toLowerCase();
    for (const [k, list] of Object.entries(LANGS)) if (list.includes(l)) return k;
    return l;
  };
  const langName = (l) => {
    const k = norm(l);
    try { return new Intl.DisplayNames([I18N.lang()], { type: "language" }).of(k) || l; } catch (e) { return l; }
  };

  // FFmpeg: asked once per page.
  let ffInfo = null;
  const ffmpeg = () => (ffInfo = ffInfo || get("/api/ffmpeg").catch(() => ({ available: false, installed: false })));
  async function ensureFFmpeg() {
    const ff = await ffmpeg();
    if (ff.installed) return true;
    if (!ff.available) { toast(T("There is no FFmpeg for this computer."), true); return false; }
    if (!UI.mode.change) { toast(T("This needs FFmpeg. Ask the owner to download it once (convert a film to MP4)."), true); return false; }
    if (!(await UI.confirmDialog(T("Download FFmpeg?"), T("For this the program downloads FFmpeg once ({size}).", { size: UI.size(ff.size) }), T("Download")))) return false;
    toast(T("Downloading FFmpeg …"));
    try {
      ffInfo = Promise.resolve(await post("/api/ffmpeg/install", {}));
      return true;
    } catch (err) {
      toast(T(err.msg || "Something went wrong.", err.args), true);
      return false;
    }
  }

  // ---- The looks of the subtitles, kept on this device.
  const LOOK = {
    size: { key: "subSize", standard: "1", title: () => T("Size"),
      choices: () => [["0.8", T("Small")], ["1", T("Normal")], ["1.3", T("Large")], ["1.7", T("Very large")]] },
    color: { key: "subColor", standard: "white", title: () => T("Colour"), choices: () => [["white", T("White")], ["yellow", T("Yellow")]] },
    bg: { key: "subBg", standard: "shadow", title: () => T("Background"),
      choices: () => [["shadow", T("Shadow")], ["box", T("Dark box")], ["none", T("Plain")]] },
    lift: { key: "subLift", standard: "6", title: () => T("Position"),
      choices: () => [["2", T("Very low")], ["6", T("Low")], ["12", T("Higher")], ["20", T("High")]] },
  };
  const look = (name) => store().get(LOOK[name].key) || LOOK[name].standard;
  function applyLook(t) {
    const b = t.box;
    b.style.setProperty("--sub-size", look("size"));
    b.style.setProperty("--sub-lift", look("lift") + "%");
    b.dataset.color = look("color");
    b.dataset.bg = look("bg");
  }
  const delay = () => parseFloat(store().get("subDelay")) || 0;

  // attach prepares the player c (player.js) before the bar is built.
  function attach(c) {
    const m = c.media;
    const t = { film: null, check: null, live: null, base: "", subs: [], sub: null, audio: 0, panel: null };
    c.tracks = t;
    t.box = h("div", { class: "psubs", hidden: true, "aria-live": "off" });
    c.stage.append(t.box);
    applyLook(t);

    Object.defineProperty(m, "currentTime", {
      configurable: true,
      get() {
        if (!t.live) return nativeTime.get.call(m);
        return t.live.target != null ? t.live.target : t.live.offset + nativeTime.get.call(m);
      },
      set(v) {
        if (!t.live) { nativeTime.set.call(m, v); return; }
        const rel = v - t.live.offset;
        if (rel >= 0 && rel <= loadedEnd(m) + 0.5) { t.live.target = null; clearTimeout(t.live.timer); nativeTime.set.call(m, rel); return; }
        // Outside what is loaded: FFmpeg starts anew there, once the time
        // line is let go (dragging asks many times).
        t.live.target = v;
        clearTimeout(t.live.timer);
        t.live.timer = setTimeout(() => { if (t.live && t.live.target != null) live(c, t.live.audio, t.live.target); }, 300);
      },
    });
    Object.defineProperty(m, "duration", {
      configurable: true,
      get() { return t.live && t.film && t.film.duration ? t.film.duration : nativeDuration.get.call(m); },
    });

    m.addEventListener("playing", () => { t.played = true; });
    const draw = () => render(c);
    ["timeupdate", "seeked", "pause", "play"].forEach((e) => m.addEventListener(e, draw));
    t.timer = setInterval(() => { if (!c.alive()) clearInterval(t.timer); else if (!m.paused) draw(); }, 150);
    m.textTracks.addEventListener("addtrack", () => { inBand(c); sync(c); });
    // The iPhone's own full screen shows only tracks it shows itself.
    m.addEventListener("webkitbeginfullscreen", () => { if (t.sub && t.sub.track) t.sub.track.mode = "showing"; });
    m.addEventListener("webkitendfullscreen", () => { if (t.sub && t.sub.track) t.sub.track.mode = "hidden"; });
  }

  const loadedEnd = (m) => (m.buffered.length ? m.buffered.end(m.buffered.length - 1) : 0);
  const sync = (c) => { if (c.controls && c.controls.sync) c.controls.sync(); };
  const liveURL = (t, a, at) => t.base + (t.base.includes("?") ? "&" : "?") + "live=1&a=" + a + "&t=" + Math.max(0, at).toFixed(2);

  // ---- Sound.

  // live plays the film through FFmpeg with sound track a from second at.
  function live(c, a, at) {
    const t = c.tracks, m = c.media;
    const playing = !m.paused || !t.played; // before the first start: autoplay
    if (t.live) clearTimeout(t.live.timer);
    t.live = { audio: a, offset: Math.max(0, at), target: null, timer: 0 };
    m.src = liveURL(t, a, at);
    if (playing) m.play().catch(() => { /* the user presses play */ });
  }

  // direct goes back to the file itself, at the same place.
  function direct(c) {
    const t = c.tracks, m = c.media;
    if (!t.live) return;
    const at = m.currentTime, playing = !m.paused;
    t.live = null;
    m.src = t.base;
    m.addEventListener("loadedmetadata", () => { m.currentTime = at; }, { once: true });
    if (playing) m.play().catch(() => { /* the user presses play */ });
  }

  const audios = (t) => (t.film ? t.film.streams.filter((s) => s.type === "audio") : []);
  const hasAudio = (c) => !!c.tracks && audios(c.tracks).length > 1;
  const soundPlays = (s) => PlayCheck.plays("audio", s.codec);

  // chooseAudio switches to sound track i.
  async function chooseAudio(c, i) {
    const t = c.tracks, m = c.media;
    const list = audios(t);
    if (!list[i]) return;
    store().set("audio", norm(list[i].lang) || "");
    if (m.audioTracks && m.audioTracks.length === list.length) {
      [...m.audioTracks].forEach((a, k) => { a.enabled = k === i; });
      t.audio = i;
      sync(c);
      return;
    }
    const needs = i !== 0 || !soundPlays(list[i]) || t.mustLive;
    if (!needs) { t.audio = i; direct(c); sync(c); return; }
    if (WEBKIT || (t.check && t.check.pictureBad)) { toast(T("This browser cannot switch the sound of this film."), true); return; }
    if (!(await ensureFFmpeg())) return;
    t.audio = i;
    live(c, i, m.currentTime);
    sync(c);
  }

  // film is called with what the film holds (player.js checkFilm). It
  // returns a line for the box under the player, or null.
  async function film(c, info, check) {
    const t = c.tracks;
    if (!t) return null;
    t.film = info;
    t.check = check;
    t.base = t.base || c.media.currentSrc || c.media.src;
    const list = audios(t);
    // The language chosen last, else the default track, else the first.
    const want = store().get("audio");
    let i = want ? list.findIndex((s) => norm(s.lang) === want) : -1;
    if (i < 0) i = Math.max(0, list.findIndex((s) => s.default));
    t.audio = i;
    const native = c.media.audioTracks;
    if (native && native.length === list.length && native.length > 1) [...native].forEach((a, k) => { a.enabled = k === i; });
    embedded(c);
    choosePreferredSub(c);
    sync(c);
    if (WEBKIT || check.pictureBad || !list.length) return null;
    const silent = !list.some(soundPlays);
    t.mustLive = silent;
    if (!silent && i === 0) return null;
    if (c.media.audioTracks && c.media.audioTracks.length > 1) return null;
    const ff = await ffmpeg();
    if (!ff.available) return null;
    if (ff.installed) {
      live(c, i, c.media.currentTime);
      sync(c);
      return silent ? h("div", { text: T("The program turns the sound into AAC while the film plays, so it plays here.") }) : null;
    }
    if (!silent) return null;
    if (!UI.mode.change) return null;
    return h("div", {}, h("button", { type: "button", class: "link", text: T("Play with sound (downloads FFmpeg once, {size})", { size: UI.size(ff.size) }),
      onclick: async (ev) => {
        if (!(await ensureFFmpeg())) return;
        ev.target.closest("div").remove();
        live(c, t.audio, c.media.currentTime);
        sync(c);
      } }));
  }

  // rescue: the browser could not play the file; play it through FFmpeg.
  async function rescue(c) {
    const t = c.tracks;
    if (!t || t.live || WEBKIT || !t.film || !t.film.known || (t.check && t.check.pictureBad)) return false;
    const ff = await ffmpeg();
    if (!ff.installed) return false;
    t.base = t.base || c.media.src;
    live(c, t.audio, 0);
    return true;
  }

  // ---- Subtitles.

  // addFile registers a subtitle file next to the film (a <track>).
  function addFile(c, el, label, lang) {
    const t = c.tracks;
    if (!t) return;
    el.track.mode = "disabled";
    el.addEventListener("load", () => render(c)); // its cues are there once it is chosen
    t.subs.push({ kind: "file", label, lang: norm(lang), track: el.track });
    sync(c);
  }

  // inBand: the subtitles Safari reads from the film itself.
  function inBand(c) {
    const t = c.tracks;
    const own = new Set([...c.media.querySelectorAll("track")].map((e) => e.track));
    for (const tt of c.media.textTracks) {
      if (own.has(tt) || t.subs.some((s) => s.track === tt)) continue;
      if (tt.kind !== "subtitles" && tt.kind !== "captions") continue;
      if (tt.mode === "showing") tt.mode = "disabled";
      t.subs = t.subs.filter((s) => s.kind !== "film"); // the browser has them: no FFmpeg needed
      t.subs.push({ kind: "native", label: tt.label || langName(tt.language) || T("Subtitles"), lang: norm(tt.language), track: tt });
    }
  }

  // embedded: the text subtitles of the film, through FFmpeg, unless the
  // browser reads them itself.
  function embedded(c) {
    const t = c.tracks;
    inBand(c);
    if (t.subs.some((s) => s.kind === "native")) return;
    const subs = t.film.streams.filter((s) => s.type === "subtitle" && !s.chapters);
    subs.forEach((s, n) => {
      if (!TEXT.has(s.codec)) return;
      const label = [langName(s.lang) || T("Subtitles {n}", { n: n + 1 }), s.title, s.forced ? T("forced") : ""].filter(Boolean).join(" · ");
      t.subs.push({ kind: "film", label, lang: norm(s.lang), n, track: null, isDefault: s.default });
    });
  }

  const hasSubs = (c) => !!c.tracks && c.tracks.subs.length > 0;
  const subsOn = (c) => !!c.tracks && !!c.tracks.sub;

  // chooseSub shows s (null: none).
  async function chooseSub(c, s, quiet) {
    const t = c.tracks;
    t.want = s; // the last choice wins, also over subtitles still loading
    for (const x of t.subs) if (x.track && x !== s) x.track.mode = "disabled";
    t.sub = null;
    t.box.hidden = true;
    if (!quiet) store().set("subs", s ? (s.lang || s.label) : "off");
    if (s && !s.track) {
      if (!(await ensureFFmpeg()) || t.want !== s) { sync(c); return; }
      if (!s.loading) {
        toast(T("Reading the subtitles from the film. With a large film this takes a while."));
        s.loading = fetch(t.base + (t.base.includes("?") ? "&" : "?") + "sub=" + s.n, { credentials: "same-origin" })
          .then((r) => { if (!r.ok) throw new Error(r.status); return r.text(); })
          .then((vtt) => {
            const el = h("track", { kind: "subtitles", label: s.label, src: URL.createObjectURL(new Blob([vtt], { type: "text/vtt" })) });
            c.media.append(el);
            el.addEventListener("load", () => render(c));
            el.track.mode = "disabled";
            s.track = el.track;
          });
      }
      try { await s.loading; } catch (err) {
        s.loading = null;
        toast(T("The subtitles could not be read."), true);
        sync(c);
        return;
      }
      if (!c.alive() || t.want !== s) return;
    }
    if (s) {
      s.track.mode = "hidden"; // its cues load, the page shows them
      t.sub = s;
    }
    render(c);
    sync(c);
  }

  // choosePreferredSub: the language chosen last on this device; without a
  // choice, a file in the language of the page. Subtitles inside the film
  // come on only when chosen before (reading them costs the whole film).
  function choosePreferredSub(c) {
    const t = c.tracks;
    if (t.sub || !t.subs.length) return;
    const pref = store().get("subs");
    if (pref === "off") return;
    let s = null;
    if (pref) s = t.subs.find((x) => x.kind !== "film" && (x.lang === norm(pref) || x.label.toLowerCase() === pref.toLowerCase())) ||
      t.subs.find((x) => x.lang === norm(pref));
    else s = t.subs.find((x) => x.kind === "file" && x.lang === norm(I18N.lang()));
    if (s) chooseSub(c, s, true);
  }

  // cycle (the key C): off, then each in turn.
  function cycle(c) {
    const t = c.tracks;
    if (!t || !t.subs.length) return;
    const i = t.sub ? t.subs.indexOf(t.sub) : -1;
    const next = i + 1 < t.subs.length ? t.subs[i + 1] : null;
    chooseSub(c, next);
    c.controls.osd(next ? T("Subtitles: {name}", { name: next.label }) : T("Subtitles off"));
  }

  // render shows the cues of now.
  function render(c) {
    const t = c.tracks;
    if (!t || !t.sub || !t.sub.track || !t.sub.track.cues) { if (t) t.box.hidden = true; return; }
    const now = c.media.currentTime - delay();
    const lines = [];
    for (const cue of t.sub.track.cues) {
      if (cue.startTime <= now && now < cue.endTime) lines.push(...clean(cue.text).split("\n"));
    }
    const text = lines.join("\n");
    if (text === t.shown && !t.box.hidden === !!text) return;
    t.shown = text;
    t.box.replaceChildren(...lines.filter((l) => l.trim()).map((l) => h("div", {}, h("span", { text: l }))));
    t.box.hidden = !text.trim();
  }
  // clean drops the tags of WebVTT and the {\an8} marks of ASS.
  const clean = (s) => s.replace(/<[^>]*>/g, "").replace(/\{\\[^}]*\}/g, "").replace(/&amp;/g, "&").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&nbsp;/g, " ");

  // ---- The menus, under the bar as the options are.

  function panel(c, which) {
    const t = c.tracks;
    if (t.panel && t.panel.dataset.which === which) { t.panel.remove(); t.panel = null; return; }
    if (t.panel) t.panel.remove();
    const p = h("div", { class: "popts ptracks", "data-which": which });
    p.append(...(which === "subs" ? subsMenu(c) : audioMenu(c)));
    t.panel = p;
    c.under.append(p);
  }

  const radio = (name, label, checked, fn) => {
    const input = h("input", { type: "radio", name, checked });
    input.addEventListener("change", () => { if (input.checked) fn(); });
    return h("label", { class: "check" }, input, h("span", { text: label }));
  };

  function subsMenu(c) {
    const t = c.tracks;
    const choices = h("div", { class: "ptrack-list" },
      radio("psub", T("Off"), !t.sub, () => chooseSub(c, null)),
      ...t.subs.map((s) => radio("psub", s.label + (s.kind === "file" ? " (" + T("file") + ")" : ""), t.sub === s, () => chooseSub(c, s))));
    const sel = (name) => {
      const L = LOOK[name];
      const s = h("select", { "aria-label": L.title() }, L.choices().map(([v, label]) => h("option", { value: v, text: L.title() + ": " + label })));
      s.value = look(name);
      s.addEventListener("change", () => { store().set(L.key, s.value); applyLook(t); render(c); });
      return s;
    };
    const shown = h("span", { class: "pdelay-value" });
    const showDelay = () => { const d = delay(); shown.textContent = (d > 0 ? "+" : d < 0 ? "−" : "±") + Math.abs(d).toFixed(1).replace(".", I18N.lang() === "de" ? "," : ".") + " s"; };
    const shift = (s) => { store().set("subDelay", String(Math.round((delay() + s) * 10) / 10)); showDelay(); render(c); };
    showDelay();
    const timing = h("div", { class: "pdelay", title: T("Subtitles too early: later; too late: earlier") },
      h("span", { text: T("Timing") }),
      h("button", { type: "button", class: "ghost", text: T("earlier"), onclick: () => shift(-0.5) }), shown,
      h("button", { type: "button", class: "ghost", text: T("later"), onclick: () => shift(0.5) }));
    return [choices, h("div", { class: "ptrack-look" }, sel("size"), sel("color"), sel("bg"), sel("lift"), timing)];
  }

  function audioMenu(c) {
    const t = c.tracks;
    const ch = (s) => ({ 1: "Mono", 2: "Stereo", 6: "5.1", 8: "7.1" }[s.channels] || "");
    return [h("div", { class: "ptrack-list" }, audios(t).map((s, i) =>
      radio("paudio", [langName(s.lang) || T("Sound {n}", { n: i + 1 }), s.title, ch(s)].filter(Boolean).join(" · "), t.audio === i, () => chooseAudio(c, i))))];
  }

  return { attach, film, rescue, addFile, filesDone: (c) => { if (c.tracks) choosePreferredSub(c); }, hasSubs, subsOn, cycle, hasAudio, panel, isLive: (c) => !!(c.tracks && c.tracks.live), liveURL: (c) => c.tracks && c.tracks.live ? liveURL(c.tracks, c.tracks.live.audio, c.media.currentTime) : null };
})();
