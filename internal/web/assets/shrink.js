// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Converting videos to H.265 or AV1 (0.35, the user's wish), with
// CloudForge's core in the program (internal/shrink,
// internal/server/shrink.go). This file is the page's side: the window
// before a start (which videos are converted, which stay and why), the
// settings of the owner and the administrators (CloudForge's, the rarer ones folded away under "For
// the experienced"), and the live state of a running job in the panel of
// the running tasks (step, Auto-CQ's tries, the CRF chosen, the expected
// size, speed and time left, and what became of every video).
"use strict";

const Shrink = (() => {
  const { h, get, post, toast, openDialog, closeDialog, busy, size, showError } = UI;
  const LOOK = 2;    // videos one look asks for
  const LOOKERS = 2; // looks at once
  const dirOf = (p) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");
  const opened = new Set(); // jobs whose finished videos are shown

  // num writes a number with d decimals, with a comma in German.
  function num(x, d) {
    const s = Number(x).toFixed(d);
    return I18N.lang() === "de" ? s.replace(".", ",") : s;
  }

  // val writes a value of the settings: whole numbers without decimals.
  const val = (x) => (Number.isInteger(Number(x)) ? String(x) : num(x, 1));

  // left: seconds as the page says them.
  function left(sec) {
    if (!(sec > 0)) return "";
    if (sec < 90) return T("{n} s left", { n: Math.round(sec) });
    const m = Math.round(sec / 60);
    if (m < 90) return T("{n} min left", { n: m });
    return T("{h} h {m} min left", { h: Math.floor(m / 60), m: m % 60 });
  }

  const CODECS = { hevc: "H.265", av1: "AV1", h264: "H.264", mpeg2video: "MPEG-2", mpeg4: "MPEG-4", vc1: "VC-1", vp9: "VP9", vp8: "VP8", msmpeg4v3: "DivX", wmv3: "WMV" };
  const codecName = (c) => CODECS[c] || (c || "").toUpperCase();

  function encoderName(name) {
    switch (name) {
      case "nvenc": return T("NVENC (graphics card)");
      case "svt-av1": return T("SVT-AV1 (processor)");
      default: return T("x265 (processor)");
    }
  }

  // reasonText says why a video stays as it is (shrink.Stays...).
  function reasonText(r) {
    switch (r) {
      case "target": return T("Already in the target format.");
      case "checked": return T("Measured before: converting did not pay.");
      case "slim": return T("Already slim: there is too little to gain.");
      case "small": return T("Smaller than 720p: it stays as it is.");
      case "interlaced": return T("Interlaced: converted, the picture would stay combed.");
      case "short": return T("Under 30 seconds: too short to measure.");
      case "dolby": return T("Dolby Vision without an HDR10 base: it stays as it is.");
      case "unread": return T("Could not be read.");
      case "done": return T("A converted version lies beside it already.");
      case "pays": return T("Converting would save too little.");
      case "frames": return T("Pictures were missing after converting: the original stays.");
      default: return T("It stays as it is.");
    }
  }

  // errorText says what went wrong with one video (Outcome.Error).
  function errorText(code) {
    switch (code) {
      case "measure": return T("Measuring the quality failed.");
      case "probe": return T("The size probe failed.");
      case "convert": return T("Converting failed.");
      case "check": return T("The result did not pass the check.");
      case "frames": return T("Pictures were missing after converting.");
      case "extras": return T("The subtitles beside the result could not be saved: the original stays.");
      case "read": return T("The video could not be read.");
      case "room": return T("There is not enough room in the data folder.");
      case "fetch": return T("The video could not be fetched from the vault.");
      case "save": return T("The result could not be saved into the vault.");
      case "delete": return T("The result is there, but the original could not be deleted.");
      case "doubled": return T("The doubled pictures cannot be told for certain.");
      default: return T("Something went wrong.");
    }
  }

  // settingsLine sums the settings up in one line.
  function settingsLine(s) {
    return T("{codec}, quality VMAF {vmaf} (worst 5 %: {low}), at least {saving} % smaller, as {container}.", {
      codec: codecName(s.codec), vmaf: val(s.vmaf), low: val(s.vmafLow), saving: val(s.minSaving), container: s.container.toUpperCase(),
    });
  }

  // ---------- the window before a start ----------

  // start opens the window for the chosen entries of the folder base.
  async function start(vault, chosen, base) {
    chosen = chosen.filter((e) => e.dir || e.kind === "video");
    if (!chosen.length) { toast(T("There are no videos among them."), true); return; }
    let gen = 0;     // a newer reading of the list makes an older one stop
    let rows = [];   // { entry, v, box, node }
    let reading = false;
    let set;
    try { set = (await get("/api/shrink/settings")).settings; } catch (err) { toast(T(err.msg || "Something went wrong."), true); return; }

    const deep = h("input", { type: "checkbox" });
    const del = h("input", { type: "checkbox" });
    const convHead = h("h3", { class: "shrink-head" });
    const convList = h("div", { class: "clean-list shrink-list" });
    const stayHead = h("h3", { class: "shrink-head", hidden: true });
    const stayList = h("div", { class: "clean-list shrink-list", hidden: true });
    const status = h("p", { class: "muted shrink-status" });
    const ffBox = h("div", { class: "clean-ff", hidden: true });
    const errBox = h("div", { class: "error-box", hidden: true });
    const go = h("button", { type: "submit", class: "primary", disabled: true, text: T("Convert") });

    const form = h("form", { onsubmit: async (ev) => {
      ev.preventDefault();
      const paths = rows.filter((r) => ticked(r)).map((r) => r.entry.path);
      const force = rows.filter((r) => ticked(r) && !r.v.convert).map((r) => r.entry.path);
      if (!paths.length) return;
      await busy(go, null, async () => {
        showError(errBox, null);
        try {
          await Files.startJob("/api/shrink/start", { vault, paths, delete: del.checked, force });
          gen++;
          closeDialog();
          Files.clear();
          toast(T("Converting. It goes on with the page closed, one video at a time."));
        } catch (err) { showError(errBox, err); }
      });
    } },
    h("h2", { text: T("Convert to {codec}", { codec: codecName(set.codec) }) }),
    h("p", { class: "muted" }, settingsLine(set), " ",
      h("button", { type: "button", class: "link", text: T("Settings"), onclick: () => { gen++; settings(() => start(vault, chosen, base)); } })),
    h("p", { text: T("Each video is measured first, then converted and checked. That takes long, often longer than the film runs. It runs at the lowest priority: films you stream go first.") }),
    chosen.some((e) => e.dir) ? h("label", { class: "check" }, deep, h("span", { text: T("Also the videos in the subfolders") })) : null,
    convHead, convList, stayHead, stayList, status, ffBox,
    h("label", { class: "check" }, del, h("span", { text: T("Delete the original once the result is checked and saved") })),
    errBox,
    h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Cancel") }), go));

    deep.addEventListener("change", load);
    openDialog(form, () => { gen++; });
    load();

    // load reads the videos (a folder stands for those right in it, with
    // deep for all below it) and asks what converting would do with each,
    // a few at a time.
    async function load() {
      const mine = ++gen;
      reading = true;
      rows = [];
      convList.replaceChildren();
      stayList.replaceChildren();
      ffBox.hidden = true;
      showError(errBox, null);
      status.textContent = T("Reading …");
      count();
      let res;
      try {
        res = await post("/api/files/names/list", { vault, paths: chosen.map((e) => e.path), inside: true, deep: deep.checked });
      } catch (err) { if (mine === gen) { showError(errBox, err); reading = false; status.textContent = ""; } return; }
      if (mine !== gen) return;
      rows = (res.entries || []).filter((e) => e.video).map((entry) => ({ entry, v: null, box: null, node: null }));
      if (!rows.length) { reading = false; status.textContent = T("There are no videos among them."); count(); return; }
      for (const r of rows) convList.append(rowNode(r));
      let ff;
      try { ff = await get("/api/ffmpeg"); } catch (err) { if (mine === gen) showError(errBox, err); return; }
      if (mine !== gen) return;
      if (!ff.available) { reading = false; status.textContent = ""; showError(errBox, { msg: "There is no FFmpeg for this computer.", hint: "Converting works on Windows and on Linux with x86_64 or ARM64." }); return; }
      if (!ff.probe) { offerFFmpeg(ff, mine); return; }
      await looks(mine);
    }

    // looks asks for the verdicts, LOOK videos per request, LOOKERS at once.
    async function looks(mine) {
      const todo = rows.filter((r) => !r.v);
      let next = 0, finished = 0;
      const step = () => { status.textContent = T("Looking into the videos: {done} of {n}", { done: finished, n: todo.length }); };
      step();
      const worker = async () => {
        while (next < todo.length && mine === gen) {
          const part = todo.slice(next, next + LOOK);
          next += part.length;
          try {
            const res = await post("/api/shrink/look", { vault, paths: part.map((r) => r.entry.path) });
            if (mine !== gen) return;
            for (const r of part) { r.v = (res.looked || {})[r.entry.path] || { reason: "unread" }; show(r); }
          } catch (err) {
            if (mine !== gen) return;
            for (const r of part) { r.v = { reason: "unread" }; show(r); }
            showError(errBox, err);
          }
          finished += part.length;
          step();
          count();
        }
      };
      await Promise.all(Array.from({ length: Math.min(LOOKERS, todo.length) }, worker));
      if (mine !== gen) return;
      reading = false;
      const n = rows.filter((r) => r.v && r.v.convert).length;
      status.textContent = n ? "" : T("None of them would get smaller: they all stay as they are.");
      count();
    }

    // offerFFmpeg: converting needs FFmpeg with ffprobe, downloaded once
    // after asking (an FFmpeg of 0.34 gets its ffprobe).
    function offerFFmpeg(ff, mine) {
      reading = false;
      status.textContent = "";
      count();
      const btn = h("button", { type: "button", class: "ghost", text: T("Download FFmpeg ({size}) and look", { size: size(ff.size) }) });
      btn.addEventListener("click", () => busy(btn, T("Downloading …"), async () => {
        try {
          await post("/api/ffmpeg/install", { probe: true });
        } catch (err) { showError(errBox, err); return; }
        if (mine !== gen) return;
        ffBox.hidden = true;
        reading = true;
        count();
        await looks(mine);
      }));
      ffBox.replaceChildren(h("p", { text: T("Converting needs FFmpeg, with its ffprobe that reads what is inside a video.") }), btn);
      ffBox.hidden = false;
    }

    function rowNode(r) {
      r.box = h("input", { type: "checkbox", disabled: true });
      r.box.addEventListener("change", count);
      let rel = r.entry.path;
      if (base && rel.startsWith(base + "/")) rel = rel.slice(base.length + 1);
      const where = dirOf(rel);
      r.node = h("label", { class: "clean-row" }, r.box,
        h("span", { class: "clean-names" },
          h("span", { class: "clean-old" }, where ? h("span", { class: "muted", text: where + "/" }) : null, r.entry.name),
          h("small", { class: "muted shrink-what", text: "…" })));
      return r.node;
    }

    // show puts a row under "converted" or "stay", with what it is and
    // what it becomes, or why it stays.
    function show(r) {
      const v = r.v;
      const what = r.node.querySelector(".shrink-what");
      const facts = [v.codec ? codecName(v.codec) : "", v.width ? v.width + "×" + v.height : "", v.size ? size(v.size) : ""].filter(Boolean).join(" · ");
      if (v.convert) {
        r.box.disabled = false;
        r.box.checked = true;
        what.textContent = (facts ? facts + " → " : "→ ") + v.target + (v.always ? " · " + T("converted even when it saves little") : "");
      } else {
        // Measured before (CloudForge's mark .cf): a tick measures it anyway.
        r.box.disabled = v.reason !== "checked";
        r.box.checked = false;
        what.textContent = (facts ? facts + " · " : "") + reasonText(v.reason) + (v.reason === "checked" ? " " + T("Tick it to measure it again.") : "");
        stayList.append(r.node);
      }
    }

    // ticked: a row to convert, or one measured before that is to be
    // measured anyway.
    function ticked(r) {
      return !!(r.v && r.box.checked && (r.v.convert || r.v.reason === "checked"));
    }

    // count writes the headings and the number on the button.
    function count() {
      const conv = rows.filter((r) => r.v && r.v.convert);
      const stay = rows.filter((r) => r.v && !r.v.convert);
      const pending = rows.filter((r) => !r.v).length;
      convHead.textContent = T("To be converted ({n})", { n: conv.length + pending });
      convHead.hidden = !rows.length;
      stayHead.textContent = T("Stay as they are ({n})", { n: stay.length });
      stayHead.hidden = stayList.hidden = !stay.length;
      const n = rows.filter(ticked).length;
      go.textContent = n ? T("Convert {n}", { n }) : T("Convert");
      go.disabled = reading || !n;
    }
  }

  // ---------- the settings (owner and administrators, since 0.36.1) ----------

  const LANGUAGES = () => [["ger", T("German")], ["eng", T("English")], ["fre", T("French")], ["spa", T("Spanish")], ["ita", T("Italian")], ["jpn", T("Japanese")]];

  // settings opens the settings, also from the menu (Converting videos); after runs once they are saved
  // (or the window is left), else the window just closes.
  async function settings(after) {
    let res;
    try { res = await get("/api/shrink/settings"); } catch (err) { toast(T(err.msg || "Something went wrong."), true); return; }
    const def = res.defaults;
    const errBox = h("div", { class: "error-box", hidden: true });
    const f = {}; // the fields, by the name of the setting

    const select = (name, options) => {
      f[name] = h("select", {}, ...options.map(([value, label]) => h("option", { value: String(value), text: label })));
      return f[name];
    };
    const number = (name, min, max, stp) => (f[name] = h("input", { type: "number", min: String(min), max: String(max), step: String(stp || 1), required: true }));
    const check = (name) => (f[name] = h("input", { type: "checkbox" }));
    const field = (label, input, hint) => h("label", { class: "field" }, h("span", { text: label }), input, hint ? h("span", { class: "hint", text: hint }) : null);
    const tick = (input, label) => h("label", { class: "check" }, input, h("span", { text: label }));

    const langs = LANGUAGES();
    if (!langs.some(([code]) => code === res.settings.language)) langs.push([res.settings.language, res.settings.language]);
    const hevcOnly = h("div", {},
      field(T("Speed of x265"), select("presetHevc", res.presetsHevc.map((p) => [p, p])),
        T("Slower means smaller at the same quality, but it takes much longer.")));
    const av1Only = h("div", {},
      field(T("Speed of SVT-AV1 (0 is the slowest, 13 the fastest)"), number("presetAv1", 0, 13),
        T("Slower means smaller at the same quality, but it takes much longer.")));
    const reset = h("button", { type: "button", class: "ghost", text: T("Back to the defaults") });
    const save = h("button", { type: "submit", class: "primary", text: T("Save") });

    const form = h("form", { onsubmit: async (ev) => {
      ev.preventDefault();
      await busy(save, null, async () => {
        showError(errBox, null);
        try {
          await post("/api/shrink/settings", { settings: read() });
          toast(T("Saved."));
          if (after) after(); else closeDialog();
        } catch (err) { showError(errBox, err); }
      });
    } },
    h("h2", { text: T("Converting videos") }),
    h("p", { class: "muted", text: T("The values are CloudForge's. They apply to every conversion, also to those an administrator starts.") }),
    field(T("Format"), select("codec", [["hevc", T("H.265 (plays almost everywhere)")], ["av1", T("AV1 (smaller, needs newer devices)")]])),
    field(T("Container"), select("container", [["mp4", T("MP4 (plays in every browser)")], ["mkv", "MKV"]])),
    h("div", { class: "row" },
      field(T("Quality on average (VMAF, 100 is perfect)"), number("vmaf", 80, 99, 0.5)),
      field(T("In the worst 5 % of the pictures"), number("vmafLow", 70, 99, 0.5))),
    field(T("At least smaller by (percent)"), number("minSaving", 0, 80), T("Otherwise the original stays and nothing new is made.")),
    field(T("Resolution"), select("maxRes", res.resolutions.map((r) => [r, r ? r + "p" : T("As the source")])), T("A smaller one only makes it smaller, never larger.")),
    field(T("Main language of the sound"), select("language", langs), T("Its stereo track comes first and plays by default.")),
    field(T("Sound"), select("sound", [["beides", T("AAC stereo first, every original track copied after it (standard)")], ["kopieren", T("Only copied 1:1, as it is")], ["aac", T("Only AAC, plays in every player")]]), T("What an MP4 cannot hold becomes AAC in any case.")),
    field(T("Colour depth"), select("bitDepth", [[10, T("10 bit (recommended)")], [8, "8 bit"]])),
    tick(check("repair"), T("Repair faults on the way (wrong speed, order of the pictures, doubled pictures)")),
    field(T("Converted by"), select("encoder", [["auto", T("The NVIDIA graphics card where it works (H.265, AV1 from RTX 40 on), else the processor")], ["cpu", T("Only the processor")]])),
    hevcOnly, av1Only,
    h("details", { class: "shrink-expert" },
      h("summary", { text: T("For the experienced") }),
      h("div", { class: "row" },
        field(T("Measuring windows"), number("windows", 4, 8)),
        field(T("Seconds each"), number("windowSec", 5, 20, 0.5))),
      field(T("A key frame every (seconds)"), number("keyframe", 1, 10)),
      field(T("Stop a video after (hours)"), number("maxHours", 1, 48)),
      field(T("Speed of the graphics card"), select("presetNvenc", res.presetsNvenc.map((p) => [p, p])),
        T("p1 is the fastest, p7 the most thorough: slower means smaller at the same quality.")),
      tick(check("fullCheck"), T("Check the whole result before it is saved (slower)")),
      tick(check("sharpen"), T("Sharpen after making it smaller (much slower)")),
      field(T("AV1: film grain (0 is off)"), number("filmGrain", 0, 50)),
      tick(check("variance"), T("AV1: more bits for calm, dark areas")),
      reset),
    errBox,
    h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", text: T("Cancel"), onclick: () => (after ? after() : closeDialog()) }), save));

    // fill puts settings into the fields; read takes them out.
    function fill(s) {
      for (const [name, input] of Object.entries(f)) {
        if (input.type === "checkbox") input.checked = !!s[name];
        else input.value = String(s[name]);
      }
      codecChanged();
    }
    function read() {
      const out = {};
      for (const [name, input] of Object.entries(f)) {
        if (input.type === "checkbox") out[name] = input.checked;
        else if (input.type === "number" || ["maxRes", "bitDepth"].includes(name)) out[name] = Number(input.value);
        else out[name] = input.value;
      }
      return out;
    }
    function codecChanged() {
      hevcOnly.hidden = f.codec.value !== "hevc";
      av1Only.hidden = f.codec.value !== "av1";
    }
    f.codec.addEventListener("change", codecChanged);
    reset.addEventListener("click", () => fill(def));
    fill(res.settings);
    openDialog(form);
  }

  // ---------- the live state in the panel of the running tasks ----------

  // stepText names the step of the file now.
  function stepText(step) {
    switch (step) {
      case "ffmpeg": return T("Downloading FFmpeg");
      case "wait": return T("Waiting for the conversion before it");
      case "fetch": return T("Fetching the video from the vault");
      case "repair": return T("Repairing the video");
      case "probe": return T("Looking into the video");
      case "measure": return T("Measuring the quality");
      case "convert": return T("Converting");
      case "check": return T("Checking the result");
      case "save": return T("Saving into the vault");
      case "delete": return T("Deleting the original");
      default: return T("Working");
    }
  }

  // outcomeText says what became of one video.
  function outcomeText(o) {
    if (o.error) return errorText(o.error);
    if (o.converted) {
      // Doubled pictures go also where the result gets larger (repair.js).
      const v = { before: size(o.before), after: size(o.after), saving: num(Math.abs(o.saving || 0), 0) };
      let s = o.saving < -0.5 ? T("{before} → {after} ({saving} % larger)", v) : T("{before} → {after} ({saving} % smaller)", v);
      if (o.crf) s += ", CRF " + o.crf;
      if (o.vmaf > 0) s += ", VMAF " + num(o.vmaf, 1);
      if (o.faults && o.faults.length) s += " · " + T("repaired: {faults}", { faults: Repair.shortList(o.faults) });
      if (o.deleted) s += " · " + T("original deleted");
      return s;
    }
    let s = reasonText(o.reason);
    if (o.reason === "pays" && o.saving) s += " " + T("Only {n} % smaller.", { n: num(o.saving, 1) });
    if (o.faults && o.faults.length) s += " " + T("It has a fault: {faults}. Check and repair puts it right.", { faults: Repair.shortList(o.faults) });
    if (o.marked) s += " " + T("Marked as measured: {name}", { name: o.marked.slice(o.marked.lastIndexOf("/") + 1) });
    return s;
  }

  // balance sums the videos done up.
  function balance(done) {
    const conv = done.filter((o) => o.converted);
    const saved = conv.reduce((n, o) => n + Math.max(0, o.before - o.after), 0);
    const failed = done.filter((o) => o.error && !o.converted).length;
    let s = T("Converted: {n}", { n: conv.length }) + " · " + T("Stay: {n}", { n: done.length - conv.length - failed });
    if (failed) s += " · " + T("Failed: {n}", { n: failed });
    if (saved) s += " · " + T("Saved: {size}", { size: size(saved) });
    return s;
  }

  // live gives the nodes of a shrink job's row in the panel: everything
  // about the video converted now, without a click (0.39, the user's wish).
  // Nothing in them listens for itself (Files.panelClick does).
  function live(j) {
    const l = j.live || {};
    const done = l.done || [];
    const out = [];
    const line = (text, cls) => out.push(h("small", { class: cls || "muted", text }));
    if (j.state === "running") {
      if (l.files > 1 && l.file) line(T("Video {file} of {files}", { file: l.file, files: l.files }), "muted shrink-file");
      const bar = h("progress", { max: "1", value: String(Math.max(0, Math.min(l.share, 1))) });
      if (!(l.share >= 0)) bar.removeAttribute("value");
      const parts = [stepText(l.step || j.step)];
      if (l.share >= 0) parts.push(Math.floor(l.share * 100) + " %");
      if (l.speed > 0) parts.push(num(l.speed, 1) + "×");
      if (l.left > 0) parts.push(left(l.left));
      out.push(bar);
      line(parts.join(" · "), "shrink-step");
      if (l.crf) {
        let s = l.vmaf > 0 ? T("CRF {crf}, expected VMAF {vmaf}", { crf: l.crf, vmaf: num(l.vmaf, 1) }) : "CRF " + l.crf;
        if (l.expect > 0 && l.size > 0) s += " · " + (l.expect <= l.size ? T("about {size} ({saving} % smaller)", { size: size(l.expect), saving: num(100 - (l.expect / l.size) * 100, 0) }) : T("about {size}", { size: size(l.expect) }));
        line(s);
      } else if (l.measuring) {
        line(T("measuring CRF {crf}…", { crf: l.measuring }));
      }
      if (l.tries && l.tries.length) {
        line(T("Measured (VMAF of the worst 5 % / on average): {tries}", { tries: l.tries.map((t) => "CRF " + t.crf + " → " + num(t.vmaf, 1) + " / " + num(t.mean, 1)).join(", ") }));
      }
      if (l.predicted) line(T("The size probe expects {n} % smaller.", { n: num(l.predicted, 1) }));
      if (l.encoder && l.name) {
        const s = [T("Encoder: {name}, speed {preset}", { name: encoderName(l.encoder), preset: l.preset || "" })];
        if (l.fps > 0) s.push(T("{n} pictures a second", { n: num(l.fps, 0) }));
        line(s.join(" · "));
      }
      if (l.cardDecode) line(T("The graphics card also decodes the video."));
      if (l.hardest) line(T("Measured at the hardest scenes of the video."));
    }
    if (done.length) line(balance(done), j.state === "done" ? "ok" : "muted");
    if (j.state === "cancelled") line(T("Stopped. What was done until then stays done."));
    if (j.state === "failed" && j.error) {
      const box = h("div", { class: "error-box" });
      showError(box, j.error);
      out.push(box);
    }
    if (done.length) out.push(finished(j, done));
    return out;
  }

  // finished: every video done, the last one on top, on a click; text says
  // what became of one (repair.js has its own).
  function finished(j, done, text = outcomeText) {
    const open = opened.has(j.id);
    const wrap = h("div", { class: "shrink-details", "data-k": "finished" }, h("button", {
      type: "button", class: "link", "data-act": "shrink-done", "data-id": j.id,
      text: open ? T("Hide the finished videos") : T("Show the finished videos ({n})", { n: done.length }),
    }));
    if (open) {
      wrap.append(h("ul", { class: "shrink-done" }, ...done.map((o, i) => h("li", { class: o.error ? "danger-text" : "", "data-k": "d" + i },
        h("span", { text: o.converted !== false && o.result ? o.result.split("/").pop() : o.name }),
        h("small", { class: "muted", text: text(o) }))).reverse()));
    }
    return wrap;
  }

  function toggle(id) {
    if (opened.has(id)) opened.delete(id); else opened.add(id);
  }

  return { start, settings, live, finished, toggle };
})();
