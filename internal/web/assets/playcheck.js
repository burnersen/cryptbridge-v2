// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// Can this browser play a film? The program reads which picture and which
// sound a film holds (/api/probe), the browser says which codecs it knows
// (MediaSource and canPlayType), and the page tells the user before the
// film stays black or silent. Browsers differ: Firefox, Chrome, Brave and
// Edge each know other formats, also from computer to computer. The table
// is vault-player's.
"use strict";

const PlayCheck = (() => {
  // How browsers name the codecs that ffprobe names.
  const VIDEO = {
    h264: ["avc1.640028", "avc1.4d401f", "avc1.42e01e"], hevc: ["hvc1.1.6.L120.B0", "hev1.1.6.L120.B0"],
    av1: ["av01.0.08M.08", "av01.0.05M.08"], vp9: ["vp09.00.40.08", "vp9"], vp8: ["vp8"], theora: ["theora"],
  };
  const AUDIO = {
    aac: ["mp4a.40.2"], mp3: ["mp4a.6B", "mp3"], opus: ["opus"], flac: ["flac"], vorbis: ["vorbis"],
    ac3: ["ac-3"], eac3: ["ec-3"], dts: ["dtsc"], truehd: ["mlpa"], alac: ["alac"],
  };
  const NAMES = {
    h264: "H.264", hevc: "H.265 (HEVC)", av1: "AV1", vp9: "VP9", vp8: "VP8", mpeg4: "MPEG-4 Part 2 (DivX, Xvid)",
    mpeg2video: "MPEG-2", mpeg1video: "MPEG-1", theora: "Theora", prores: "ProRes", mjpeg: "Motion JPEG", vfw: "Video for Windows",
    aac: "AAC", mp3: "MP3", mp2: "MP2", opus: "Opus", flac: "FLAC", vorbis: "Vorbis", ac3: "Dolby Digital (AC-3)",
    eac3: "Dolby Digital Plus (E-AC-3)", dts: "DTS", truehd: "Dolby TrueHD", alac: "Apple Lossless", pcm: "PCM",
    subrip: "SRT", ass: "ASS", webvtt: "WebVTT", mov_text: "Text", hdmv_pgs_subtitle: "PGS", dvd_subtitle: "VobSub",
  };
  const TEXT_SUBS = ["subrip", "ass", "ssa", "webvtt", "mov_text", "text"];
  const name = (codec) => NAMES[codec] || codec.toUpperCase();

  const known = new Map();
  // plays reports whether this browser can play codec of kind (video or audio).
  function plays(kind, codec) {
    const key = kind + ":" + codec;
    if (known.has(key)) return known.get(key);
    const names = (kind === "video" ? VIDEO : AUDIO)[codec];
    let ok = false;
    if (names) {
      const probe = document.createElement(kind === "video" ? "video" : "audio");
      ok = names.some((c) => ["mp4", "webm"].some((box) => {
        const type = kind + "/" + box + '; codecs="' + c + '"';
        try {
          if (window.MediaSource && MediaSource.isTypeSupported(type)) return true;
        } catch (e) { /* an odd codec string: ask the element */ }
        return probe.canPlayType(type) !== "";
      }));
    }
    known.set(key, ok);
    return ok;
  }

  const lang = (s) => (s.lang ? " " + s.lang : "");

  // Safari's engine (every browser of the iPhone): it shows H.265 in an
  // MP4 only when it is marked hvc1, not hev1 (FFmpeg's own mark), and
  // then plays only the sound.
  const WEBKIT = /iPhone|iPad|iPod/.test(navigator.userAgent) ||
    (/AppleWebKit/.test(navigator.userAgent) && !/Chrome\/|Chromium|Edg\/|OPR\//.test(navigator.userAgent)) ||
    (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
  const appleMark = (s) => !WEBKIT || s.codec !== "hevc" || !s.tag || s.tag === "hvc1" || s.tag === "dvh1";
  const showsPicture = (s) => plays("video", s.codec) && appleMark(s);

  // judge returns what to tell: lines, whether something will not play
  // (bad), and the rows of "More details".
  function judge(info) {
    // soundBad: a sound track does not play; pictureBad: the picture does
    // not (an MP4 can help with the first, not with the second).
    const out = { lines: [], bad: false, soundBad: false, pictureBad: false, rows: [] };
    const video = info.streams.filter((s) => s.type === "video");
    const audio = info.streams.filter((s) => s.type === "audio");
    const subs = info.streams.filter((s) => s.type === "subtitle");
    const v = video[0];
    if (v && plays("video", v.codec) && !appleMark(v)) {
      // An MP4 helps: the picture is copied and marked hvc1.
      out.bad = true;
      out.markBad = true;
      out.lines.push(T("iPhone, iPad and Mac show this film without its picture: its H.265 is marked {tag} instead of hvc1. Convert it to MP4: the picture stays as it is and is marked so it plays everywhere.", { tag: v.tag }));
    } else if (v && !plays("video", v.codec)) {
      out.bad = true;
      out.pictureBad = true;
      out.lines.push(T("This browser cannot show the picture of this film ({codec}): it stays black.", { codec: name(v.codec) }));
    }
    if (audio.length) {
      const good = audio.filter((a) => plays("audio", a.codec));
      if (!good.length) {
        out.bad = true;
        out.soundBad = true;
        out.lines.push(T("This browser cannot play the sound of this film ({codec}): it stays silent.", { codec: audio.map((a) => name(a.codec)).join(", ") }));
      } else if (good.length < audio.length) {
        out.soundBad = true;
        out.lines.push(T("Not every sound track plays in this browser: {list}.", { list: audio.filter((a) => !good.includes(a)).map((a) => name(a.codec) + lang(a)).join(", ") }));
      }
    }
    // elsewhere: this browser plays it, but not every device does (H.265
    // marked hev1, sound other than AAC or MP3, or several sound tracks
    // switched on at once, which Apple's player answers with silence:
    // MP4s of 0.29.0 to 0.29.9). An MP4 fixes all three.
    const odd = v && v.codec === "hevc" && v.tag && v.tag !== "hvc1" && v.tag !== "dvh1";
    const manyOn = audio.filter((a) => a.default).length > 1;
    out.elsewhere = !out.bad && !out.soundBad && (odd || manyOn || audio.some((a) => a.codec !== "aac" && a.codec !== "mp3"));
    if (out.pictureBad || (out.bad && !out.markBad)) out.lines.push(T("Browsers know different formats: try another one (Settings: Open the page in), or download the film and play it with VLC."));

    const file = [{ matroska: "MKV", webm: "WebM" }[info.container] || info.container.toUpperCase()];
    if (info.duration) file.push(UI.clock(info.duration));
    if (info.size && info.duration) file.push((info.size * 8 / info.duration / 1e6).toFixed(1) + " Mbit/s");
    out.rows.push([T("File"), file.join(" · ")]);
    for (const s of video) {
      const parts = [name(s.codec)];
      if (s.width && s.height) parts.push(s.width + "×" + s.height);
      if (s.fps) parts.push(s.fps + " " + T("frames/s"));
      if (s.tag && s.codec === "hevc") parts[0] += " (" + s.tag + ")";
      out.rows.push([T("Picture"), (showsPicture(s) ? "✓ " : "✗ ") + parts.join(" · ")]);
    }
    audio.forEach((s, i) => {
      const ch = { 1: "Mono", 2: "Stereo", 6: "5.1", 8: "7.1" }[s.channels] || (s.channels ? T("{n} channels", { n: s.channels }) : "");
      const parts = [name(s.codec), ch, s.lang, s.title, s.sample_rate ? (s.sample_rate / 1000) + " kHz" : ""].filter(Boolean);
      out.rows.push([audio.length > 1 ? T("Sound {n}", { n: i + 1 }) : T("Sound"), (plays("audio", s.codec) ? "✓ " : "✗ ") + parts.join(" · ")]);
    });
    if (subs.length) {
      const pictures = subs.some((s) => !TEXT_SUBS.includes(s.codec));
      out.rows.push([T("Subtitles in the file"), subs.map((s) => [s.lang || "?", s.title].filter(Boolean).join(" ")).join(", ") +
        (pictures ? " (" + T("picture subtitles (PGS, VobSub) cannot be shown, text subtitles in the subtitles menu") + ")" : " (" + T("in the subtitles menu") + ")")]);
    }
    return out;
  }

  // ---- All details: what "More details" shows under the rows of judge.
  // Each group is a title and its rows; a row without a value is left out.

  const comma = (n) => (I18N.lang() === "de" ? String(n).replace(".", ",") : String(n));
  const rate = (bps) => (bps >= 1e6 ? comma((bps / 1e6).toFixed(1)) + " Mbit/s" : Math.round(bps / 1e3) + " kbit/s");
  const number = (n) => Number(n).toLocaleString(I18N.lang());
  // ISO 639-2/B (what Matroska and MP4 write) to the codes browsers name.
  const LANG_B = { ger: "deu", fre: "fra", dut: "nld", chi: "zho", cze: "ces", gre: "ell", per: "fas", rum: "ron",
    slo: "slk", ice: "isl", alb: "sqi", arm: "hye", baq: "eus", bur: "mya", geo: "kat", mac: "mkd", may: "msa", wel: "cym", tib: "bod" };
  function language(code) {
    if (!code) return "";
    try {
      const names = new Intl.DisplayNames([I18N.lang()], { type: "language" });
      const name = names.of(LANG_B[code] || code);
      return name && name !== code ? name + " (" + code + ")" : code;
    } catch (e) {
      return code; // a code the browser does not know
    }
  }
  // The name of a size of picture, from the longer and the shorter side.
  function resolution(w, h) {
    const long = Math.max(w, h), short = Math.min(w, h);
    if (long >= 7000 || short >= 4000) return "8K";
    if (long >= 3800 || short >= 2100) return "4K";
    if (long >= 2500 || short >= 1400) return "1440p";
    if (long >= 1900 || short >= 1000) return "1080p";
    if (long >= 1200 || short >= 700) return "720p";
    if (short >= 560) return "576p";
    if (short >= 470) return "480p";
    return "";
  }
  function aspect(w, h) {
    if (!(w > 0 && h > 0)) return "";
    const r = w / h;
    // The formats of cinema first: 2.35:1 is close to 21:9.
    const known = [[2.39, "2.39:1"], [2.35, "2.35:1"], [1.85, "1.85:1"], [16 / 9, "16:9"], [4 / 3, "4:3"], [21 / 9, "21:9"], [3 / 2, "3:2"], [1, "1:1"], [9 / 16, "9:16"], [3 / 4, "3:4"]];
    for (const [v, label] of known) if (Math.abs(r / v - 1) < 0.006) return comma(label);
    return comma(r >= 1 ? r.toFixed(2) + ":1" : "1:" + (1 / r).toFixed(2));
  }
  const channels = (n) => ({ 1: "Mono", 2: "Stereo", 3: "2.1", 6: "5.1", 7: "6.1", 8: "7.1" }[n] || "") + (n ? " (" + T("{n} channels", { n }) + ")" : "");
  const joined = (...parts) => parts.filter(Boolean).join(" · ");

  function groups(info) {
    const out = [];
    const rows = (title, list) => {
      const kept = list.filter(([, v]) => v !== "" && v !== undefined && v !== null && v !== false);
      if (kept.length) out.push({ title, rows: kept });
    };
    const container = { matroska: "Matroska (MKV)", webm: "WebM", mp4: "MP4", mov: "QuickTime (MOV)" }[info.container] || info.container.toUpperCase();
    rows(T("File"), [
      [T("Size"), info.size ? UI.size(info.size) + " (" + number(info.size) + " B)" : ""],
      [T("Container"), joined(container, info.brand && info.brand !== "qt" ? T("brand {name}", { name: info.brand }) : "")],
      [T("Length"), info.duration ? UI.clock(info.duration) : ""],
      [T("Overall bit rate"), info.size && info.duration ? rate(info.size * 8 / info.duration) : ""],
      [T("Title"), info.title],
      [T("Written with"), info.app],
      [T("Made on"), info.created ? UI.dateTime(info.created) : ""],
      [T("Chapters"), info.chapters ? String(info.chapters) : ""],
      [T("Starts at once"), info.faststart === true ? T("yes: it plays while it loads")
        : info.faststart === false ? T("no: the browser first fetches the end of the file") : ""],
    ]);
    const video = info.streams.filter((s) => s.type === "video");
    const audio = info.streams.filter((s) => s.type === "audio");
    const subs = info.streams.filter((s) => s.type === "subtitle" && !s.chapters);
    video.forEach((s, i) => {
      const turned = s.rotation === 90 || s.rotation === 270;
      const w = s.display_width || s.width, h = s.display_height || s.height;
      const shownW = turned ? h : w, shownH = turned ? w : h;
      rows(video.length > 1 ? T("Picture {n}", { n: i + 1 }) : T("Picture"), [
        [T("Codec"), joined(name(s.codec), s.profile, s.level ? T("Level {n}", { n: s.level }) : "")],
        [T("Resolution"), s.width && s.height ? joined(s.width + "×" + s.height + (resolution(s.width, s.height) ? " (" + resolution(s.width, s.height) + ")" : ""),
          s.display_width ? T("shown as {size}", { size: s.display_width + "×" + s.display_height }) : "") : ""],
        [T("Aspect ratio"), aspect(shownW, shownH)],
        [T("Frame rate"), s.fps ? comma(s.fps) + " " + T("frames/s") + " (" + (s.vfr ? T("variable, on average") : T("constant")) + ")" : ""],
        [T("Frames"), s.frames ? number(s.frames) : ""],
        [T("Colour"), joined(s.bit_depth ? s.bit_depth + " bit" : "", s.chroma, s.primaries, s.full_range ? T("full range") : "")],
        [T("HDR"), s.hdr ? joined(s.hdr, s.dv_compat ? T("without Dolby Vision: {kind}", { kind: s.dv_compat }) : "") : (s.profile || s.primaries ? "SDR" : "")],
        [T("Brightness"), joined(s.max_cll ? "MaxCLL " + s.max_cll + " nits" : "", s.max_fall ? "MaxFALL " + s.max_fall + " nits" : "")],
        [T("Bit rate"), s.bitrate ? rate(s.bitrate) : ""],
        [T("Key frames"), s.keyframe_interval ? T("every {n} s", { n: comma(s.keyframe_interval) }) : ""],
        [T("Turned"), s.rotation ? s.rotation + "°" : ""],
        [T("Plays here"), plays("video", s.codec) ? T("yes") : T("no")],
      ]);
    });
    audio.forEach((s, i) => {
      rows(audio.length > 1 ? T("Sound {n}", { n: i + 1 }) : T("Sound"), [
        [T("Codec"), joined(name(s.codec), s.profile, s.atmos ? "Dolby Atmos" : "")],
        [T("Channels"), s.channels ? channels(s.channels) : ""],
        [T("Sample rate"), s.sample_rate ? comma(s.sample_rate / 1000) + " kHz" : ""],
        [T("Bit depth"), s.bit_depth ? s.bit_depth + " bit" : ""],
        [T("Bit rate"), s.bitrate ? rate(s.bitrate) : ""],
        [T("Language"), language(s.lang)],
        [T("Title"), s.title],
        [T("Default track"), audio.length > 1 && s.default ? T("yes") : ""],
        [T("Plays here"), plays("audio", s.codec) ? T("yes") : T("no")],
      ]);
    });
    subs.forEach((s, i) => {
      rows(subs.length > 1 ? T("Subtitles {n}", { n: i + 1 }) : T("Subtitles in the file"), [
        [T("Format"), name(s.codec)],
        [T("Language"), language(s.lang)],
        [T("Title"), s.title],
        [T("Marked"), joined(s.default ? T("default") : "", s.forced ? T("forced") : "")],
      ]);
    });
    return out;
  }

  // details: what is inside a film and whether this browser plays it, for
  // Info in the menu of a file (0.30.1: the player itself shows only a
  // warning). The short rows, the warnings, every group, and Copy.
  function details(name, info) {
    const { h } = UI;
    const j = judge(info);
    const all = groups(info);
    const pairs = (rows) => rows.flatMap(([k, v]) => [h("dt", { text: k }), h("dd", { class: "selectable", text: v })]);
    const box = h("div", { class: "pinfo-file" });
    if (j.lines.length) box.append(h("div", { class: "pwarn" + (j.bad ? " bad" : "") }, j.lines.map((l) => h("div", { text: l }))));
    box.append(h("dl", { class: "pdetails" }, pairs(j.rows)));
    const more = h("details", {}, h("summary", { text: T("More details") }),
      h("div", { class: "pgroups" }, all.map((g) => h("div", { class: "pgroup" }, h("div", { class: "pgroup-title", text: g.title }), h("dl", { class: "pdetails" }, pairs(g.rows))))));
    const copy = h("button", { type: "button", class: "link", text: T("Copy all details") });
    copy.addEventListener("click", () => copyText([name, ...j.rows.map(([k, v]) => k + ": " + v),
      ...all.flatMap((g) => ["", g.title, ...g.rows.map(([k, v]) => "  " + k + ": " + v)])].join("\n"), box));
    box.append(more, h("div", { class: "pcopy" }, copy));
    return box;
  }

  // copyText puts text into the clipboard. Without the clipboard of the
  // browser (plain HTTP in the home network) through a hidden text field;
  // failing that the details are selected.
  async function copyText(text, shown) {
    try {
      await navigator.clipboard.writeText(text);
      UI.toast(T("Copied."));
      return;
    } catch (err) {
      // no clipboard here: the old way
    }
    const area = UI.h("textarea", { class: "offscreen", readonly: true });
    area.value = text;
    document.body.append(area);
    area.select();
    let done = false;
    try { done = document.execCommand("copy"); } catch (err) { done = false; }
    area.remove();
    if (done) {
      UI.toast(T("Copied."));
      return;
    }
    const range = document.createRange();
    range.selectNodeContents(shown);
    const sel = window.getSelection();
    sel.removeAllRanges();
    sel.addRange(range);
    UI.toast(T("Selected. Copy it with Ctrl+C."), true);
  }

  return { judge, plays, groups, details };
})();
