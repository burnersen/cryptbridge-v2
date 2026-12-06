// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// The viewer: films and music with the browser's own player, pictures,
// text. Remembers where a film stopped, goes to the file before or after
// in the folder, finds subtitles next to a film.
"use strict";

const Player = (() => {
  const { el, h, post, get, showError, toast, clock } = UI;
  const SAVE_EVERY = 10000; // ms between saved positions while playing
  let current = null;       // { vault, entry, list, media, timer }

  // Files the viewer can step through: same kind family as the opened one.
  const steppable = (kind) => kind === "video" || kind === "audio" ? ["video", "audio"] : kind === "image" ? ["image"] : [kind];

  function isOpen() { return !el("viewer").hidden; }

  async function open(vault, entry, list) {
    if (current) savePosition();
    stopMedia();
    current = { vault, entry, list: (list || []).filter((e) => !e.dir), media: null, timer: 0 };
    el("viewer").hidden = false;
    el("viewer-title").textContent = entry.name;
    showError(el("viewer-error"), null);
    const body = el("viewer-body");
    body.replaceChildren(h("p", { class: "message", text: T("Opening …") }));
    body.classList.remove("light");
    const kinds = steppable(entry.kind);
    const same = current.list.filter((e) => kinds.includes(e.kind));
    const i = same.findIndex((e) => e.path === entry.path);
    el("viewer-prev").disabled = i <= 0;
    el("viewer-next").disabled = i < 0 || i >= same.length - 1;
    let info;
    try {
      info = await post("/api/open", { vault, path: entry.path });
    } catch (err) {
      body.replaceChildren();
      showError(el("viewer-error"), err);
      return;
    }
    if (!current || current.entry !== entry) return; // another file was opened meanwhile
    el("viewer-download").href = info.url + "?dl=1";
    el("viewer-download").setAttribute("download", entry.name);
    switch (entry.kind) {
      case "video": case "audio": showMedia(entry, info); break;
      case "image": body.replaceChildren(h("img", { src: info.url, alt: entry.name })); break;
      case "text": case "subtitle": showText(vault, entry); break;
      case "pdf": body.replaceChildren(h("iframe", { src: info.url, title: entry.name, class: "pdf" })); break;
      default:
        body.classList.add("light");
        body.replaceChildren(h("div", { class: "message" },
          h("p", { text: T("This kind of file cannot be shown here.") }),
          h("a", { class: "primary", href: info.url + "?dl=1", download: entry.name, text: T("Download") })));
    }
  }

  function showMedia(entry, info) {
    const m = h(entry.kind === "video" ? "video" : "audio", { controls: true, autoplay: true, playsinline: true, preload: "metadata", src: info.url });
    current.media = m;
    m.addEventListener("loadedmetadata", () => {
      if (info.position > 0 && info.position < m.duration - 5) {
        m.currentTime = info.position;
        toast(T("Continues at {time}", { time: clock(info.position) }));
      }
    }, { once: true });
    m.addEventListener("pause", savePosition);
    m.addEventListener("ended", () => { savePosition(); });
    m.addEventListener("error", () => {
      showError(el("viewer-error"), { msg: "This file does not play in this browser.",
        hint: "The browser cannot read its format (often MKV with AC-3 or DTS sound, AVI or WMV). Download it and play it with VLC." });
    });
    current.timer = setInterval(() => { if (!m.paused) savePosition(); }, SAVE_EVERY);
    el("viewer-body").replaceChildren(m);
    if (entry.kind === "video") addSubtitles(m, entry);
    m.focus();
  }

  // Subtitles next to a film: Film.srt, Film.vtt, Film.de.srt ...
  async function addSubtitles(video, entry) {
    const base = entry.name.replace(/\.[^.]+$/, "").toLowerCase();
    const subs = current.list.filter((e) => e.kind === "subtitle" && e.name.toLowerCase().startsWith(base + "."));
    for (const s of subs) {
      try {
        const info = await post("/api/open", { vault: current.vault, path: s.path });
        let url = info.url;
        if (/\.srt$/i.test(s.name)) {
          const text = await (await fetch(info.url, { credentials: "same-origin" })).text();
          url = URL.createObjectURL(new Blob([srtToVtt(text)], { type: "text/vtt" }));
        }
        const lang = (s.name.slice(base.length + 1).match(/^([a-z]{2,3})\./i) || [])[1] || "";
        const track = h("track", { kind: "subtitles", src: url, srclang: lang || undefined, label: lang ? lang.toUpperCase() : s.name });
        if (video.textTracks.length === 0) track.default = true;
        video.append(track);
      } catch (err) {
        console.warn("subtitle", s.name, err);
      }
    }
  }

  // SRT and VTT differ in the header and the comma of the milliseconds.
  function srtToVtt(srt) {
    return "WEBVTT\n\n" + srt.replace(/\r/g, "").replace(/(\d\d:\d\d:\d\d),(\d\d\d)/g, "$1.$2");
  }

  async function showText(vault, entry) {
    try {
      const res = await get("/api/text", { vault, path: entry.path });
      const pre = h("pre", { class: "selectable", text: res.text });
      el("viewer-body").replaceChildren(pre);
      if (res.truncated) toast(T("Only the first megabyte is shown."));
    } catch (err) {
      el("viewer-body").replaceChildren();
      showError(el("viewer-error"), err);
    }
  }

  function savePosition() {
    const c = current;
    if (!c || !c.media || !(c.media.duration > 0)) return;
    const body = { vault: c.vault, path: c.entry.path, position: c.media.currentTime, duration: c.media.duration };
    // keepalive: the request survives a closing page (kit 13 pitfall).
    fetch("/api/position", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), keepalive: true, credentials: "same-origin" })
      .catch(() => { /* the next save tries again */ });
  }

  function stopMedia() {
    if (!current) return;
    clearInterval(current.timer);
    if (current.media) {
      current.media.pause();
      current.media.removeAttribute("src");
      current.media.load();
    }
  }

  function close() {
    if (!current) return;
    savePosition();
    stopMedia();
    current = null;
    el("viewer").hidden = true;
    el("viewer-body").replaceChildren();
    document.dispatchEvent(new Event("viewer-closed"));
  }

  function step(dir) {
    if (!current) return;
    const kinds = steppable(current.entry.kind);
    const same = current.list.filter((e) => kinds.includes(e.kind));
    const i = same.findIndex((e) => e.path === current.entry.path);
    const next = same[i + dir];
    if (next) open(current.vault, next, current.list);
  }

  function key(e) {
    if (!current) return false;
    const m = current.media;
    if (e.key === "Escape") { close(); return true; }
    if (e.target && (e.target.tagName === "INPUT" || e.target.tagName === "TEXTAREA")) return false;
    switch (e.key) {
      case " ": case "k": if (m) { m.paused ? m.play() : m.pause(); return true; } return false;
      case "ArrowLeft": if (m) { m.currentTime = Math.max(0, m.currentTime - 10); return true; } step(-1); return true;
      case "ArrowRight": if (m) { m.currentTime = Math.min(m.duration || 0, m.currentTime + 10); return true; } step(1); return true;
      case "f": if (m && m.requestFullscreen) { document.fullscreenElement ? document.exitFullscreen() : m.requestFullscreen(); return true; } return false;
      case "m": if (m) { m.muted = !m.muted; return true; } return false;
      case "n": case "PageDown": step(1); return true;
      case "p": case "PageUp": step(-1); return true;
    }
    return false;
  }

  function init() {
    el("viewer-close").addEventListener("click", close);
    el("viewer-prev").addEventListener("click", () => step(-1));
    el("viewer-next").addEventListener("click", () => step(1));
    window.addEventListener("pagehide", savePosition);
    document.addEventListener("visibilitychange", () => { if (document.visibilityState === "hidden") savePosition(); });
  }

  return { init, open, close, isOpen, key };
})();
