// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// "MP4 in one click", as in vault-player: a film that a browser cannot
// play (MKV, AVI, AC-3 or DTS sound) becomes an MP4 next to it. The
// picture stays as it is, without loss; sound the browsers cannot play
// becomes AAC. Since 0.68 (the user's wish) for many films and whole folders
// in one go, with a list of what each needs (internal/server/tomp4.go).
// The other way (0.47): an MKV, which keeps every sound track
// and all subtitles. The program does it with FFmpeg (internal/ffmpeg), which
// it downloads the first time after asking here. The job runs on in the
// program with the page closed; the panel "Transfers" shows it.
"use strict";

const Convert = (() => {
  const { h, get, post, toast, openDialog, closeDialog, busy, size, showError } = UI;
  const err2text = (err) => T(err.msg || "Something went wrong.", err.args);

  const MP4 = /\.(mp4|m4v)$/i;
  const MKV = /\.mkv$/i;
  const nameAs = (name, ending) => name.replace(/\.[^.]+$/, "") + ending;

  // useful says whether to offer it for entry: a film that is not an MP4
  // already, or one whose sound this browser cannot play (check, from
  // PlayCheck.judge). Only who may change files gets it.
  function useful(entry, check) {
    if (!UI.mode.change || entry.kind !== "video") return false;
    return !MP4.test(entry.name) || !!(check && (check.soundBad || check.markBad || check.elsewhere || check.orderLost));
  }

  // toMKV says whether to offer an MKV: every film that is not one.
  const toMKV = (entry) => UI.mode.change && entry.kind === "video" && !MKV.test(entry.name);

  const CODECS = { h264: "H.264", hevc: "H.265", av1: "AV1", vp9: "VP9", vp8: "VP8", mpeg1video: "MPEG-1", mpeg2video: "MPEG-2", mpeg4: "MPEG-4 (DivX, Xvid)", msmpeg4v1: "DivX", msmpeg4v2: "DivX", msmpeg4v3: "DivX", wmv1: "WMV", wmv2: "WMV", wmv3: "WMV", vc1: "VC-1",
    ac3: "Dolby Digital", eac3: "Dolby Digital Plus", dts: "DTS", truehd: "Dolby TrueHD", mp3: "MP3", mp2: "MP2", opus: "Opus", vorbis: "Vorbis", flac: "FLAC", wmav2: "WMA" };
  const codecName = (c) => CODECS[c] || (c || "").toUpperCase();
  const endingOf = (name) => (/\.[^.\/]+$/.exec(name) || [""])[0].slice(1).toUpperCase();
  const LOOK = 4, LOOKERS = 2; // videos one look asks for, looks at once

  // start opens the window for the chosen entries (0.68: one film, many, or
  // whole folders): every video with what it needs, then one job for all.
  // base is the open folder. A film chosen alone is ticked whatever it is.
  async function start(vault, chosen, base) {
    chosen = [].concat(chosen).filter((e) => e.dir || e.kind === "video");
    if (!chosen.length) { toast(T("There are no videos among them."), true); return; }
    const alone = chosen.length === 1 && !chosen[0].dir;
    let gen = 0;     // a newer reading of the list makes an older one stop
    let rows = [];   // { entry, v, box, node }
    let reading = false;
    const off = new Set(); // endings that are left out
    const inKinds = (r) => !off.has(endingOf(r.entry.name));
    const ticked = (r) => !!(r.v && r.box.checked && inKinds(r));

    const deep = h("input", { type: "checkbox", checked: true });
    const del = h("input", { type: "checkbox" });
    const kinds = h("div", { class: "row mp4-kinds", hidden: true });
    const part = (note) => ({ head: h("h3", { class: "shrink-head", hidden: true }), note: note ? h("p", { class: "muted mp4-note", hidden: true, text: note }) : null, list: h("div", { class: "clean-list shrink-list", hidden: true }) });
    const conv = part(), old = part(T("No browser plays their picture. They can become H.264: that takes long, and the picture is encoded anew. Tick the ones you want.")), stay = part();
    const status = h("p", { class: "muted shrink-status" });
    const ffBox = h("div", { class: "clean-ff", hidden: true });
    const errBox = h("div", { class: "error-box", hidden: true });
    const go = h("button", { type: "submit", class: "primary", disabled: true, text: T("Convert") });
    const choice = (value, label, checked) => h("label", { class: "check" }, h("input", { type: "radio", name: "cvsound", value, checked }), h("span", { text: label }));
    const sounds = h("fieldset", { class: "cvsound", hidden: true }, h("legend", { text: T("Sound") }),
      choice("both", T("AAC 5.1 and AAC stereo (recommended: plays on every player)"), true),
      choice("surround", T("AAC 5.1 only"), false),
      choice("stereo", T("AAC stereo only"), false));
    const beside = h("p", { class: "muted", hidden: true, text: T("Subtitles that are pictures do not fit into an MP4: they are saved beside it as files of their own.") });

    const form = h("form", { onsubmit: async (ev) => {
      ev.preventDefault();
      const todo = rows.filter(ticked);
      if (!todo.length) return;
      await busy(go, null, async () => {
        showError(errBox, null);
        try {
          await Files.startJob("/api/mp4/start", {
            vault, paths: todo.map((r) => r.entry.path), encode: todo.filter((r) => r.v.what === "encode").map((r) => r.entry.path),
            sound: sounds.querySelector("input:checked").value, delete: del.checked,
          });
          gen++;
          closeDialog();
          Files.clear();
          toast(todo.length > 1 ? T("Converting. It goes on with the page closed, one video at a time.") : T("Converting. It goes on with the page closed."));
        } catch (err) { showError(errBox, err); }
      });
    } },
    h("h2", { text: T("Convert to MP4") }),
    h("p", { text: T("An MP4 plays in every browser. The picture stays as it is, without loss, the sound becomes AAC, and subtitles that are text stay in it. The MP4 goes next to the original, nothing is overwritten.") }),
    chosen.some((e) => e.dir) ? h("label", { class: "check" }, deep, h("span", { text: T("Also the videos in the subfolders") })) : null,
    kinds, conv.head, conv.list, old.head, old.note, old.list, stay.head, stay.list, status, ffBox, sounds, beside,
    h("label", { class: "check" }, del, h("span", { text: T("Delete each original once its MP4 is checked and saved") })),
    errBox,
    h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Cancel") }), go));

    deep.addEventListener("change", load);
    openDialog(form, () => { gen++; });
    load();

    async function load() {
      const mine = ++gen;
      reading = true;
      rows = [];
      for (const p of [conv, old, stay]) p.list.replaceChildren();
      ffBox.hidden = true;
      showError(errBox, null);
      status.textContent = T("Reading …");
      count();
      try {
        let list = chosen;
        if (!alone) list = ((await post("/api/files/names/list", { vault, paths: chosen.map((e) => e.path), inside: true, deep: deep.checked })).entries || []).filter((e) => e.video);
        if (mine !== gen) return;
        rows = list.map((entry) => ({ entry, v: null, box: null, node: null }));
        if (!rows.length) { reading = false; status.textContent = T("There are no videos among them."); count(); return; }
        conv.list.append(...rows.map(rowNode));
        drawKinds();
        const ff = await get("/api/ffmpeg");
        if (mine !== gen) return;
        if (!ff.available) { reading = false; status.textContent = ""; count(); showError(errBox, { msg: "There is no FFmpeg for this computer.", hint: "Converting works on Windows and on Linux with x86_64 or ARM64." }); return; }
        if (!ff.installed) { offerFFmpeg(ff, mine); return; }
      } catch (err) {
        if (mine === gen) { showError(errBox, err); reading = false; status.textContent = ""; count(); }
        return;
      }
      await looks(mine);
    }

    async function looks(mine) {
      const todo = rows.filter((r) => !r.v);
      let next = 0, finished = 0;
      const step = () => { status.textContent = T("Looking into the videos: {done} of {n}", { done: finished, n: todo.length }); };
      step();
      const worker = async () => {
        while (next < todo.length && mine === gen) {
          const some = todo.slice(next, next + LOOK);
          next += some.length;
          let looked = {};
          try { looked = (await post("/api/mp4/look", { vault, paths: some.map((r) => r.entry.path) })).looked || {}; } catch (err) { if (mine === gen) showError(errBox, err); }
          if (mine !== gen) return;
          for (const r of some) { r.v = looked[r.entry.path] || { what: "unread" }; show(r); }
          finished += some.length;
          step();
          count();
        }
      };
      await Promise.all(Array.from({ length: Math.min(LOOKERS, todo.length) }, worker));
      if (mine !== gen) return;
      reading = false;
      status.textContent = "";
      count();
    }

    function offerFFmpeg(ff, mine) {
      reading = false;
      status.textContent = "";
      count();
      const btn = h("button", { type: "button", class: "ghost", text: T("Download FFmpeg ({size}) and look", { size: size(ff.size) }) });
      btn.addEventListener("click", () => busy(btn, T("Downloading …"), async () => {
        try { await post("/api/ffmpeg/install", {}); } catch (err) { showError(errBox, err); return; }
        if (mine !== gen) return;
        ffBox.hidden = true;
        reading = true;
        count();
        await looks(mine);
      }));
      ffBox.replaceChildren(h("p", { text: T("For this the program needs FFmpeg. It downloads it once.") }), btn);
      ffBox.hidden = false;
    }

    function rowNode(r) {
      r.box = h("input", { type: "checkbox", disabled: true });
      r.box.addEventListener("change", count);
      let rel = r.entry.path;
      if (base && rel.startsWith(base + "/")) rel = rel.slice(base.length + 1);
      const where = rel.includes("/") ? rel.slice(0, rel.lastIndexOf("/") + 1) : "";
      r.node = h("label", { class: "clean-row" }, r.box,
        h("span", { class: "clean-names" },
          h("span", { class: "clean-old" }, where ? h("span", { class: "muted", text: where }) : null, r.entry.name),
          h("small", { class: "muted shrink-what", text: "…" })));
      return r.node;
    }

    // whatText: what becomes of a film, or why it stays.
    function whatText(v) {
      if (v.taken) return T("{name} is there already: it is left alone.", { name: v.target });
      const from = (v.sound || []).map(codecName).join(", ");
      switch (v.what) {
        case "repack": return from ? T("only packed anew, sound {from} → AAC", { from }) : T("only packed anew");
        case "sound": return from ? T("only the sound: {from} → AAC", { from }) : T("only the sound tracks put in order");
        case "encode": return T("encoded anew as H.264");
        case "fits": return T("Plays in every browser already.");
        default: return T("Could not be read.");
      }
    }

    function show(r) {
      const v = r.v;
      const facts = [v.codec ? codecName(v.codec) : "", v.size ? size(v.size) : ""].filter(Boolean).join(" · ");
      r.node.querySelector(".shrink-what").textContent = (facts ? facts + " · " : "") + whatText(v);
      const can = !v.taken && v.what !== "unread";
      r.box.disabled = !can;
      r.box.checked = can && (alone || v.what === "repack" || v.what === "sound");
      const to = !can || v.what === "fits" ? stay : v.what === "encode" ? old : conv;
      if (to !== conv) to.list.append(r.node);
      r.part = to;
    }

    // drawKinds: with films of several kinds one leaves some of them out.
    function drawKinds() {
      const n = new Map();
      for (const r of rows) { const k = endingOf(r.entry.name); n.set(k, (n.get(k) || 0) + 1); }
      kinds.hidden = n.size < 2;
      kinds.replaceChildren(...[...n].sort().map(([k, many]) => {
        const box = h("input", { type: "checkbox", checked: !off.has(k) });
        box.addEventListener("change", () => { if (box.checked) off.delete(k); else off.add(k); count(); });
        return h("label", { class: "check" }, box, h("span", { text: k + " (" + many + ")" }));
      }));
    }

    function count() {
      for (const r of rows) r.node.hidden = !inKinds(r);
      const seen = rows.filter(inKinds);
      for (const p of [conv, old, stay]) {
        const n = seen.filter((r) => (r.part || conv) === p).length;
        p.head.textContent = p === conv ? T("To be converted ({n})", { n }) : p === old ? T("Old formats ({n})", { n }) : T("Stay as they are ({n})", { n });
        p.head.hidden = p.list.hidden = !n;
        if (p.note) p.note.hidden = !n;
      }
      const todo = rows.filter(ticked);
      sounds.hidden = !todo.some((r) => r.v.surround);
      beside.hidden = !todo.some((r) => r.v.beside);
      go.textContent = todo.length > 1 ? T("Convert {n}", { n: todo.length }) : T("Convert");
      go.disabled = reading || !todo.length;
      if (!reading && rows.length && ffBox.hidden && errBox.hidden) status.textContent = todo.length || seen.some((r) => !r.box.disabled) ? "" : T("There is nothing to convert among them.");
    }
  }

  // ---------- the job in the panel of the running tasks ----------

  function outcomeText(o) {
    switch (o.error) {
      case "look": return T("Could not be read.");
      case "room": return T("There is not enough room in the data folder.");
      case "convert": return T("FFmpeg could not make an MP4 of this film.");
      case "check": return T("The MP4 was not the whole film: it was thrown away, the original stays.");
      case "save": return T("The result could not be saved into the vault.");
      case "subs": return T("The MP4 is there, but a subtitle beside it could not be saved: the original stays.");
      case "delete": return T("The result is there, but the original could not be deleted.");
      default:
    }
    if (o.skipped === "taken") return T("Left alone: there is an MP4 of this name already.");
    if (o.skipped) return T("Left alone: its picture would have to be encoded anew.");
    return [o.what === "encode" ? T("encoded anew as H.264") : o.what === "sound" ? T("only the sound made anew") : T("only packed anew"),
      o.beside ? T("subtitles beside it: {n}", { n: o.beside }) : "",
      o.deleted ? T("original deleted") : o.kept ? T("the original stays, it has subtitles that could not be taken along") : ""].filter(Boolean).join(" · ");
  }

  // lines gives what the row of a job shows besides its step; the ones that
  // failed stand there without a click.
  function lines(j) {
    const done = (j.live && j.live.done) || [];
    if (!done.length) return [];
    const made = done.filter((o) => o.result).length, left = done.filter((o) => o.skipped).length, failed = done.filter((o) => o.error && !o.result);
    const text = [T("Converted: {n}", { n: made }), left ? T("Left alone: {n}", { n: left }) : "", failed.length ? T("Failed: {n}", { n: failed.length }) : ""].filter(Boolean).join(" · ");
    return [h("small", { class: j.state === "done" ? "ok" : "muted", "data-k": "balance", text }),
      j.state !== "running" && failed.length ? h("ul", { class: "mp4-failed", "data-k": "failed" }, failed.map((o) => h("li", {}, h("span", { text: o.name }), h("small", { class: "muted", text: outcomeText(o) })))) : null,
      Shrink.finished(j, done, outcomeText)].filter(Boolean);
  }

  // startMKV is start for an MKV: nothing to choose, everything stays.
  async function startMKV(vault, entry) {
    let ff;
    try { ff = await get("/api/ffmpeg"); } catch (err) { toast(err2text(err), true); return; }
    if (!ff.available) { toast(T("There is no FFmpeg for this computer."), true); return; }
    ask(vault, entry, ff, T("Convert to MKV"), [
      h("p", { text: T("Picture, every sound track and the subtitles stay as they are, without loss. The MKV goes next to the original as {name}.", { name: nameAs(entry.name, ".mkv") }) }),
      h("p", { class: "muted", text: T("Not every browser and device plays an MKV; an MP4 plays everywhere.") }),
    ], T("Delete the original once the MKV is there"), () => ({ format: "mkv" }));
  }

  // ask shows the dialog and starts the job with what more() adds.
  function ask(vault, entry, ff, title, lines, trashText, more, done) {
    const trash = h("input", { type: "checkbox" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const go = h("button", { type: "submit", class: "primary", text: T("Convert") });
    if (!ff.installed) {
      lines.push(h("p", { class: "muted", text: T("For this the program downloads FFmpeg once ({size}).", { size: size(ff.size) }) }));
    }
    const form = h("form", { onsubmit: async (ev) => {
      ev.preventDefault();
      await busy(go, null, async () => {
        showError(errBox, null);
        try {
          await Files.startJob("/api/files/mp4", { vault, path: entry.path, trash: trash.checked, ...more() });
          closeDialog();
          toast(T("Converting. It goes on with the page closed."));
          if (done) done();
        } catch (err) { showError(errBox, err); }
      });
    } }, h("h2", { text: title }), ...lines,
    h("label", { class: "check" }, trash, h("span", { text: trashText })), errBox,
    h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Cancel") }), go));
    openDialog(form);
    go.focus();
  }

  // button is a button that offers it, for the viewer.
  function button(vault, entry, text) {
    return h("button", { type: "button", class: "link", text: text || T("Convert to MP4"), onclick: () => start(vault, entry) });
  }

  return { useful, toMKV, start, startMKV, button, lines };
})();
