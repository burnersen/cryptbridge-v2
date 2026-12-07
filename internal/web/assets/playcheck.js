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
    if (v && !plays("video", v.codec)) {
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
    if (out.bad) out.lines.push(T("Browsers know different formats: try another one (Settings: Open the page in), or download the film and play it with VLC."));

    const file = [{ matroska: "MKV", webm: "WebM" }[info.container] || info.container.toUpperCase()];
    if (info.duration) file.push(UI.clock(info.duration));
    if (info.size && info.duration) file.push((info.size * 8 / info.duration / 1e6).toFixed(1) + " Mbit/s");
    out.rows.push([T("File"), file.join(" · ")]);
    for (const s of video) {
      const parts = [name(s.codec)];
      if (s.width && s.height) parts.push(s.width + "×" + s.height);
      if (s.fps) parts.push(s.fps + " " + T("frames/s"));
      out.rows.push([T("Picture"), (plays("video", s.codec) ? "✓ " : "✗ ") + parts.join(" · ")]);
    }
    audio.forEach((s, i) => {
      const ch = { 1: "Mono", 2: "Stereo", 6: "5.1", 8: "7.1" }[s.channels] || (s.channels ? T("{n} channels", { n: s.channels }) : "");
      const parts = [name(s.codec), ch, s.lang, s.title, s.sample_rate ? (s.sample_rate / 1000) + " kHz" : ""].filter(Boolean);
      out.rows.push([audio.length > 1 ? T("Sound {n}", { n: i + 1 }) : T("Sound"), (plays("audio", s.codec) ? "✓ " : "✗ ") + parts.join(" · ")]);
    });
    if (subs.length) {
      out.rows.push([T("Subtitles in the file"), subs.map((s) => [s.lang || "?", s.title].filter(Boolean).join(" ")).join(", ") +
        " (" + T("the browser does not show these; .srt or .vtt files next to the film it does") + ")"]);
    }
    return out;
  }

  return { judge, plays };
})();
