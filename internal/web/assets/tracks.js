// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Subtitles and sound tracks of the player (0.29), each with a menu.
//
// Subtitles: the files next to a film (player.js addSubtitles), the ones
// the browser reads from the film itself (Safari), and, for the other
// browsers, the text subtitles inside the film, which the program reads
// with FFmpeg (internal/server/live.go: ?sub=N). The page shows them
// itself, in the middle, with the size, colour, background, distance to
// the bottom and a time shift chosen in the menu (kept on this device).
// The iPhone's own full screen, where the page cannot draw, gets the line
// of now through a track of its own (mirror), also in the middle.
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
  // A phone: stereo before 5.1 of the same language (its speakers and most
  // earphones have two channels, and Safari stumbled over 5.1 on the iPhone).
  const PHONE = /iPhone|iPod|Android/.test(navigator.userAgent) || matchMedia("(pointer: coarse) and (max-width: 900px)").matches;
  // The film's subtitles are read in pieces of WINDOW seconds, the next one
  // shortly before it is needed: reading ahead all at once took the
  // bandwidth the film needs (on a phone it stuttered and lost its sound).
  const WINDOW = 600, AHEAD = 120;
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
    if (!k || k === "und") return "";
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
    const t = { film: null, check: null, live: null, base: "", subs: [], sub: null, audio: 0, panel: null, tick: 0 };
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
    t.timer = setInterval(() => {
      if (c.alive()) {
        if (!m.paused) draw();
        if (++t.tick % 7 === 0) { inBand(c); ahead(c); } // about once a second
        return;
      }
      clearInterval(t.timer);
      for (const s of t.subs) if (s.ctl) s.ctl.abort(); // the player closed
    }, 150);
    m.textTracks.addEventListener("addtrack", () => { inBand(c); sync(c); });
    m.textTracks.addEventListener("change", () => inBand(c)); // Safari may switch its own on
    // The iPhone's own full screen shows only tracks it shows itself.
    // The class lets the browser draw again there (style.css hides its
    // drawing otherwise): without it the full screen had no subtitles.
    m.addEventListener("webkitbeginfullscreen", () => { t.full = true; t.mirrored = null; m.classList.add("native-full"); inBand(c); render(c); });
    m.addEventListener("webkitendfullscreen", () => { t.full = false; m.classList.remove("native-full"); mirror(c, ""); });
    m.addEventListener("seeked", () => { if (t.sub && t.sub.kind === "film" && t.sub.track) pull(c, t.sub, m.currentTime); });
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
    const run = { audio: a, offset: Math.max(0, at), target: null, timer: 0 };
    t.live = run;
    m.src = liveURL(t, a, at);
    // FFmpeg begins at the key frame before at, picture and sound alike;
    // the server says where that is, so the time counts right.
    if (at > 0) get(liveURL(t, a, at) + "&kf=1").then((r) => { if (t.live === run && r && typeof r.at === "number") run.offset = r.at; }).catch(() => { /* the time stays near */ });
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
      m.currentTime = m.currentTime; // Safari takes the new sound from here on cleanly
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
    if (PHONE && list[i] && list[i].channels > 2) {
      const lang = norm(list[i].lang);
      const two = list.findIndex((s) => norm(s.lang) === lang && s.channels > 0 && s.channels <= 2);
      if (two >= 0) i = two;
    }
    t.audio = i;
    const native = c.media.audioTracks;
    // Safari: the sound it chose itself stays. Switching it by script at
    // the start played, but after the first jump on the iPhone the picture
    // stuttered and the sound was gone; only a choice in the menu switches.
    const mine = () => {
      const on = native ? [...native].findIndex((a) => a.enabled) : -1;
      if (native && native.length === list.length && on >= 0) { t.audio = on; sync(c); }
    };
    if (native && native.length) mine();
    else if (native) native.addEventListener("addtrack", mine);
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

  // readable: a name a browser gives a track, unless it is a jumble of
  // control signs (Safari shows the bytes of some MP4 files as boxes).
  const readable = (l) => (l && /^[\p{L}\p{N}\p{Zs}.,:;()'"!?&+\-·_\/]+$/u.test(l) && !/^und$/i.test(l) ? l : "");

  const textSubs = (film) => film.streams.filter((s) => s.type === "subtitle" && !s.chapters);

  // inBand: the subtitles Safari reads from the film itself. Only used when
  // the program does not know the film's subtitles: otherwise it reads them
  // itself (embedded), the same way on every device, and Safari's own
  // tracks stay off (their names came as boxes, and the full screen put
  // them where the file says, often right).
  function inBand(c) {
    const t = c.tracks;
    const own = new Set([...c.media.querySelectorAll("track")].map((e) => e.track));
    const known = !!t.film && textSubs(t.film).some((s) => TEXT.has(s.codec));
    for (const tt of c.media.textTracks) {
      if (own.has(tt) || tt === t.mirror || t.subs.some((s) => s.track === tt && s.kind !== "native")) continue;
      if (tt.kind !== "subtitles" && tt.kind !== "captions") continue;
      // The page draws; Safari's own stay off (it switches a default one on
      // by itself, also later: then they showed twice).
      if (tt.mode !== "disabled" && !(t.sub && t.sub.track === tt)) tt.mode = "disabled";
      if (known || t.subs.some((s) => s.track === tt)) continue;
      t.subs = t.subs.filter((s) => s.kind !== "film");
      const k = t.subs.filter((x) => x.kind === "native").length + 1;
      t.subs.push({ kind: "native", label: readable(tt.label) || langName(tt.language) || T("Subtitles {n}", { n: k }), lang: norm(tt.language), track: tt });
    }
  }

  // embedded: the text subtitles of the film, read through FFmpeg.
  function embedded(c) {
    const t = c.tracks;
    inBand(c);
    const subs = textSubs(t.film);
    if (!subs.some((s) => TEXT.has(s.codec))) return; // Safari's own, if any, stay
    for (const s of t.subs) {
      if (s.kind !== "native") continue;
      if (t.sub === s) t.sub = null;
      s.track.mode = "disabled";
    }
    t.subs = t.subs.filter((s) => s.kind !== "native" && s.kind !== "film");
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
    for (const x of t.subs) {
      if (x === s) continue;
      if (x.track) x.track.mode = "disabled";
      if (x.ctl) x.ctl.abort(); // a read of other subtitles stops
    }
    t.sub = null;
    t.box.hidden = true;
    if (!quiet) store().set("subs", s ? (s.lang || s.label) : "off");
    if (s && !s.track) {
      if (!(await ensureFFmpeg()) || t.want !== s || !c.alive()) { sync(c); return; }
      s.track = c.media.addTextTrack("subtitles", s.label, s.lang || "");
      s.track.mode = "disabled";
      s.ranges = [];
      s.seen = new Set();
    }
    if (s) {
      s.track.mode = "hidden"; // its cues load, the page shows them
      t.sub = s;
      if (s.kind === "film") pull(c, s, c.media.currentTime);
    }
    render(c);
    sync(c);
  }

  // pull reads the subtitles of the film from second at on (FFmpeg on the
  // server, ?sub=N&t=SEC), every cue as soon as it is read: reading the
  // whole film from a cloud takes minutes, so it starts where the film is.
  // What was read stays; a jump to a place not read yet starts anew there.
  function pull(c, s, at) {
    if (s.complete || covered(s, at)) return;
    read(c, s, Math.max(0, at - 5));
  }

  // read reads one piece from second from on.
  function read(c, s, from) {
    if (s.ctl) s.ctl.abort();
    const t = c.tracks;
    const ctl = new AbortController();
    const run = { from, upto: from, to: from + WINDOW };
    s.ctl = ctl;
    s.run = run;
    s.ranges.push(run);
    const url = t.base + (t.base.includes("?") ? "&" : "?") + "sub=" + s.n + (from > 0 ? "&t=" + from.toFixed(2) : "") + "&d=" + WINDOW;
    fetch(url, { credentials: "same-origin", signal: ctl.signal }).then(async (r) => {
      if (!r.ok) throw new Error(r.status);
      const whole = r.headers.get("X-Complete") === "1"; // all of it, kept by the server
      const reader = r.body.getReader();
      const dec = new TextDecoder();
      let buf = "";
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        buf += dec.decode(value, { stream: true });
        const blocks = buf.split(/\r?\n\r?\n/);
        buf = blocks.pop();
        for (const b of blocks) addCue(c, s, b, run);
      }
      buf += dec.decode();
      if (buf.trim()) addCue(c, s, buf, run);
      const end = t.film && t.film.duration ? t.film.duration : Infinity;
      if (whole || run.to >= end) {
        run.upto = Infinity; // to the end of the film
        if (whole || from === 0) s.complete = true;
      } else run.upto = run.to;
    }).catch(() => {
      if (!ctl.signal.aborted) toast(T("The subtitles could not be read."), true);
    }).finally(() => { if (s.ctl === ctl) s.ctl = null; });
  }

  // ahead reads the next piece shortly before the film gets there.
  function ahead(c) {
    const t = c.tracks, s = t.sub;
    if (!s || s.kind !== "film" || !s.track || s.ctl || s.complete) return;
    const now = c.media.currentTime;
    const r = s.ranges.find((x) => now >= x.from && now <= x.upto);
    if (r && r.upto !== Infinity && r.upto - now < AHEAD && !covered(s, r.upto + 1)) read(c, s, r.upto);
  }

  // covered: at was read already, or the running read is about to get there.
  const covered = (s, at) => s.ranges.some((r) => at >= r.from && at <= (r === s.run && s.ctl ? r.upto + 60 : r.upto));

  const seconds = (v) => v.split(":").reduce((sum, x) => sum * 60 + parseFloat(x), 0);

  // addCue adds one block of WebVTT ("00:01.500 --> 00:03.000" and text).
  function addCue(c, s, block, run) {
    const lines = block.split(/\r?\n/);
    const i = lines.findIndex((l) => l.includes("-->"));
    const m = i < 0 ? null : lines[i].match(/([\d:.]+)\s*-->\s*([\d:.]+)/);
    if (!m) return;
    const start = seconds(m[1]), end = seconds(m[2]), text = lines.slice(i + 1).join("\n");
    run.upto = Math.max(run.upto, start);
    const key = start + "|" + text;
    if (!text.trim() || s.seen.has(key)) return;
    s.seen.add(key);
    try { s.track.addCue(new VTTCue(start, end, text)); } catch (e) { return; }
    if (c.tracks.sub === s) render(c);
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
    if (!t || !t.sub || !t.sub.track || !t.sub.track.cues) { if (t) { t.box.hidden = true; mirror(c, ""); } return; }
    const now = c.media.currentTime - delay();
    const lines = [];
    for (const cue of t.sub.track.cues) {
      if (cue.startTime <= now && now < cue.endTime) lines.push(...clean(cue.text).split("\n"));
    }
    const text = lines.join("\n");
    mirror(c, text);
    if (text === t.shown && !t.box.hidden === !!text) return;
    t.shown = text;
    t.box.replaceChildren(...lines.filter((l) => l.trim()).map((l) => h("div", {}, h("span", { text: l }))));
    t.box.hidden = !text.trim();
  }
  // mirror shows text in the iPhone's own full screen, where the page cannot
  // draw: one cue at a time in a track of its own, in the middle. (Showing
  // the film's own track there put it where the MP4 file says: often right.)
  function mirror(c, text) {
    const t = c.tracks;
    if (!t.mirror) {
      if (!t.full || !text) return;
      t.mirror = c.media.addTextTrack("subtitles", "", "");
    }
    const tr = t.mirror;
    tr.mode = t.full ? "showing" : "disabled";
    if (t.mirrored === text) return;
    t.mirrored = text;
    for (const q of [...(tr.cues || [])]) tr.removeCue(q);
    if (!text || !t.full) return;
    const now = nativeTime.get.call(c.media); // the element's own time
    const q = new VTTCue(Math.max(0, now - 0.2), now + 30, text);
    q.align = "center";
    q.position = 50;
    q.size = 100;
    tr.addCue(q);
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
    return [choices, h("details", { class: "ptrack-more" }, h("summary", { text: T("Adjust …") }),
      h("div", { class: "ptrack-look" }, sel("size"), sel("color"), sel("bg"), sel("lift"), timing))];
  }

  function audioMenu(c) {
    const t = c.tracks;
    const ch = (s) => ({ 1: "Mono", 2: "Stereo", 6: "5.1", 8: "7.1" }[s.channels] || "");
    return [h("div", { class: "ptrack-list" }, audios(t).map((s, i) =>
      radio("paudio", [langName(s.lang) || T("Sound {n}", { n: i + 1 }), s.title, ch(s)].filter(Boolean).join(" · "), t.audio === i, () => chooseAudio(c, i))))];
  }

  return { attach, film, rescue, addFile, filesDone: (c) => { if (c.tracks) choosePreferredSub(c); }, hasSubs, subsOn, cycle, hasAudio, panel, isLive: (c) => !!(c.tracks && c.tracks.live), liveURL: (c) => c.tracks && c.tracks.live ? liveURL(c.tracks, c.tracks.live.audio, c.media.currentTime) : null };
})();
