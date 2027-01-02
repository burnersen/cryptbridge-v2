// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Checking and repairing videos (0.46, the user's wish), for single files
// and whole folders. The faults, how they are proved and how they are put
// right without converting: internal/repair; the way from the vault and
// back: internal/server/repair.go. This file is the page's side: the window
// that looks at the videos two at a time and says what is wrong with each,
// and the rows of the job in the panel of the running tasks.
"use strict";

const Repair = (() => {
  const { h, get, post, toast, openDialog, closeDialog, busy, size, showError } = UI;
  const LOOKERS = 2; // looks at once, as many as the program allows
  const dirOf = (p) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");

  // rate writes pictures a second: 25, 23.976 (a comma in German).
  function rate(x) {
    const s = String(Math.round((x || 0) * 1000) / 1000);
    return I18N.lang() === "de" ? s.replace(".", ",") : s;
  }

  // faultText says what is wrong with a video (repair.Finding).
  function faultText(x) {
    const s = say(x);
    return x.sure ? s : T("probably: {fault}", { fault: s });
  }
  function say(x) {
    switch (x.fault) {
      case "order": return T("Pictures in the wrong order, it stutters everywhere");
      case "speed": return T("Wrong speed: runs with {a} instead of {b} pictures a second, away from the sound", { a: rate(x.from), b: rate(x.to) });
      case "uneven": return T("Pictures come at uneven times, it stutters");
      case "tag": return T("Shows no picture on iPhone, iPad and Mac");
      case "sounds": return T("Several sound tracks switched on at once, silent on Apple devices");
      case "length": return T("Does not say how long it is, players cannot jump in it");
      case "index": return T("Starts late over a network (otherwise fine)");
      case "doubled": return T("Every {n}th picture is there twice, it judders. This needs converting and takes longer", { n: x.cycle || 0 });
      case "missing": return T("Pictures are missing, it stops and jumps. They are gone: only another copy of the video helps");
      default: return x.fault;
    }
  }

  // shortText names a fault in few words, for the running tasks.
  function shortText(fault) {
    switch (fault) {
      case "order": return T("pictures in the wrong order");
      case "speed": return T("wrong speed");
      case "uneven": return T("uneven pictures");
      case "tag": return T("no picture on Apple devices");
      case "sounds": return T("silent on Apple devices");
      case "length": return T("length unknown");
      case "index": return T("slow start");
      case "doubled": return T("doubled pictures");
      default: return fault;
    }
  }
  const shortList = (faults) => (faults || []).map(shortText).join(", ");

  const fixable = (v) => (v && v.findings ? v.findings.filter((x) => !x.hopeless) : []);

  // verdict says at a glance what can be done with a faulty video.
  function verdict(v) {
    if (v.unreadable) return ["danger-text", T("Cannot be read, the file is broken")];
    const list = fixable(v);
    if (!list.length) return ["danger-text", T("Cannot be repaired")];
    if (list.some((x) => x.convert)) return ["repair-yes", T("Only by converting")];
    if (list.every((x) => x.slight)) return ["muted", T("Minor, can be repaired")];
    return ["repair-yes", T("Can be repaired")];
  }

  // wanted: ticked from the start is only what is proved, disturbs and goes
  // without converting, unless a repaired version lies beside it already.
  function wanted(v) {
    const list = fixable(v);
    return !v.beside && list.length > 0 && list.every((x) => x.sure && !x.convert) && list.some((x) => !x.slight);
  }

  // start opens the window for the chosen entries of the folder base.
  function start(vault, chosen, base) {
    chosen = chosen.filter((e) => e.dir || e.kind === "video");
    if (!chosen.length) { toast(T("There are no videos among them."), true); return; }
    let rows = [];      // { entry, v, err, box, node }
    let looking = null; // the AbortController of the looks that run
    let listing = 0;    // a newer reading of the list makes an older one stop

    const deep = h("input", { type: "checkbox" });
    const del = h("input", { type: "checkbox" });
    const section = () => ({ head: h("h3", { class: "shrink-head", hidden: true }), list: h("div", { class: "clean-list", hidden: true }) });
    const bad = section(), open = section(), fine = section();
    const status = h("span", {});
    const again = h("button", { type: "button", class: "link", hidden: true, onclick: () => (looking ? halt() : looks()) });
    const ffBox = h("div", { class: "clean-ff", hidden: true });
    const convNote = h("p", { class: "muted", hidden: true, text: T("Doubled pictures go only by converting, with the settings under Converting videos.") });
    const errBox = h("div", { class: "error-box", hidden: true });
    const go = h("button", { type: "submit", class: "primary", disabled: true, text: T("Repair") });

    const form = h("form", { onsubmit: async (ev) => {
      ev.preventDefault();
      const files = rows.filter(ticked).map((r) => ({ path: r.entry.path, faults: fixable(r.v).map((x) => x.fault) }));
      if (!files.length) return;
      await busy(go, null, async () => {
        showError(errBox, null);
        try {
          await Files.startJob("/api/repair/start", { vault, files, delete: del.checked, word: I18N.lang() === "de" ? "repariert" : "repaired" });
          closeDialog();
          Files.clear();
          toast(T("Repairing. It goes on with the page closed."));
        } catch (err) { showError(errBox, err); }
      });
      count();
    } },
    h("h2", { text: T("Check and repair videos") }),
    h("p", { text: T("Looks for faults, such as stuttering or picture and sound that drift apart, and repairs them without converting: no quality is lost, and it is quick.") }),
    chosen.some((e) => e.dir) ? h("label", { class: "check" }, deep, h("span", { text: T("Also the videos in the subfolders") })) : null,
    h("p", { class: "muted clean-status", role: "status" }, status, " ", again),
    bad.head, bad.list, open.head, open.list, fine.head, fine.list, ffBox, convNote,
    h("label", { class: "check" }, del, h("span", { text: T("Delete the original once the repaired video is checked and saved") })),
    h("p", { class: "muted", text: T("Without the tick everything stays as it is: the repaired video is a new file beside it.") }),
    errBox,
    h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Cancel") }), go));

    deep.addEventListener("change", load);
    openDialog(form, () => { listing++; halt(); });
    load();

    // load reads which videos there are: a folder stands for those right in
    // it, with deep for all below it.
    async function load() {
      const mine = ++listing;
      halt();
      rows = [];
      for (const s of [bad, open, fine]) s.list.replaceChildren();
      ffBox.hidden = true;
      showError(errBox, null);
      count();
      status.textContent = T("Reading …");
      let res, ff;
      try {
        [res, ff] = await Promise.all([post("/api/files/names/list", { vault, paths: chosen.map((e) => e.path), inside: true, deep: deep.checked }), get("/api/ffmpeg")]);
      } catch (err) { if (mine === listing) { showError(errBox, err); status.textContent = ""; } return; }
      if (mine !== listing) return;
      rows = (res.entries || []).filter((e) => e.video).map((entry) => ({ entry, v: null, err: null, box: null, node: null }));
      for (const r of rows) open.list.append(rowNode(r));
      count();
      if (!rows.length) status.textContent = T("There are no videos among them.");
      else if (!ff.available) showError(errBox, { msg: "There is no FFmpeg for this computer.", hint: "Checking works on Windows and on Linux with x86_64 or ARM64." });
      else if (!ff.probe) offerFFmpeg(ff, mine);
      else looks();
    }

    // looks asks for what has no answer yet, LOOKERS at once; a row whose
    // look failed stays open and is asked again on a click.
    async function looks() {
      const ctl = new AbortController();
      looking = ctl;
      const todo = rows.filter((r) => !r.v);
      for (const r of todo) r.err = null;
      let next = 0;
      count();
      const worker = async () => {
        while (next < todo.length && !ctl.signal.aborted) {
          const r = todo[next++];
          facts(r, T("is looked at …"));
          try {
            const v = await post("/api/repair/look", { vault, path: r.entry.path }, ctl.signal);
            if (ctl.signal.aborted) return;
            r.v = v;
          } catch (err) {
            if (ctl.signal.aborted) return;
            r.err = err;
          }
          show(r);
          count();
        }
      };
      await Promise.all(Array.from({ length: Math.min(LOOKERS, todo.length) }, worker));
      if (looking !== ctl) return;
      looking = null;
      count();
    }

    function halt() {
      if (!looking) return;
      looking.abort();
      looking = null;
      for (const r of rows) if (!r.v && !r.err) facts(r, "…");
      count();
    }

    // offerFFmpeg: looking needs FFmpeg with ffprobe, downloaded once after
    // asking.
    function offerFFmpeg(ff, mine) {
      status.textContent = "";
      const btn = h("button", { type: "button", class: "ghost", text: T("Download FFmpeg ({size}) and look", { size: size(ff.size) }) });
      btn.addEventListener("click", () => busy(btn, T("Downloading …"), async () => {
        try {
          await post("/api/ffmpeg/install", { probe: true });
        } catch (err) { showError(errBox, err); return; }
        if (mine !== listing) return;
        ffBox.hidden = true;
        looks();
      }));
      ffBox.replaceChildren(h("p", { text: T("Checking needs FFmpeg, with its ffprobe that reads what is inside a video.") }), btn);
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
          h("span", { class: "repair-name" }, where ? h("span", { class: "muted", text: where + "/" }) : null, r.entry.name),
          h("span", { class: "repair-facts" }, h("small", { class: "muted", text: "…" }))));
      return r.node;
    }

    // facts writes the lines under the name: a text, or [class, text] each.
    function facts(r, ...lines) {
      r.node.querySelector(".repair-facts").replaceChildren(...lines.map((l) => (Array.isArray(l) ? h("small", { class: l[0], text: l[1] }) : h("small", { class: "muted", text: l }))));
    }

    // show puts a row where it belongs and says what was found.
    function show(r) {
      const v = r.v;
      if (r.err) { facts(r, ["danger-text", T(r.err.msg || "Something went wrong.", r.err.args)]); return; }
      const list = v.findings || [];
      if (v.unknown || (!v.unreadable && !list.length)) {
        facts(r, ...(v.unknown ? [T("This kind of file cannot be looked at.")] : []));
        fine.list.append(r.node);
        return;
      }
      r.box.disabled = !fixable(v).length;
      r.box.checked = wanted(v);
      facts(r, verdict(v), ...list.map((x) => faultText(x)), ...(v.beside ? [T("A repaired version lies beside it already.")] : []));
      bad.list.append(r.node);
    }

    function ticked(r) { return !!(r.v && !r.box.disabled && r.box.checked); }

    // count writes the headings, the state and the number on the button.
    function count() {
      const answered = rows.filter((r) => r.v);
      const faulty = answered.filter((r) => r.node.parentNode === bad.list).length;
      const left = rows.length - answered.length;
      const heads = [[bad, faulty, T("With a fault ({n})", { n: faulty })], [open, left, T("Still to look at ({n})", { n: left })],
        [fine, answered.length - faulty, T("In order ({n})", { n: answered.length - faulty })]];
      for (const [s, n, text] of heads) { s.head.textContent = text; s.head.hidden = s.list.hidden = !n; }
      if (rows.length) {
        status.textContent = looking ? T("Looking into the videos: {done} of {n}", { done: answered.length, n: rows.length })
          : left && rows.some((r) => r.err) ? T("{n} videos could not be looked at.", { n: rows.filter((r) => r.err).length })
          : !left && !faulty ? T("No faults found.") : "";
      }
      again.hidden = !looking && (!left || !ffBox.hidden || !rows.some((r) => r.v || r.err));
      again.textContent = looking ? T("Stop looking") : T("Go on looking");
      if (looking && rows.length === 1) again.hidden = true;
      const chosenNow = rows.filter(ticked);
      convNote.hidden = !chosenNow.some((r) => fixable(r.v).some((x) => x.convert));
      go.textContent = chosenNow.length ? T("Repair {n}", { n: chosenNow.length }) : T("Repair");
      go.disabled = !!looking || !chosenNow.length;
    }
  }

  // ---------- the job in the panel of the running tasks ----------

  // outcomeText says what became of one video (repairOutcome).
  function outcomeText(o) {
    switch (o.error) {
      case "look": return T("The video could not be looked at.");
      case "room": return T("There is not enough room in the data folder.");
      case "repair": return T("The repair did not work, the original is unchanged.");
      case "save": return T("The repaired video could not be saved into the vault.");
      case "delete": return T("The repaired video is there, but the original could not be deleted.");
      default:
    }
    if (!o.result) return T("Nothing to repair any more.");
    return T("repaired: {faults}", { faults: shortList(o.faults) }) + (o.deleted ? " · " + T("original deleted") : "");
  }

  // balance sums the videos done up.
  function balance(done) {
    const failed = done.filter((o) => o.error && !o.result).length;
    return T("Repaired: {n}", { n: done.filter((o) => o.result).length }) + (failed ? " · " + T("Failed: {n}", { n: failed }) : "");
  }

  // lines gives what the row of a repair job shows besides its step.
  function lines(j) {
    const done = (j.live && j.live.done) || [];
    if (!done.length) return [];
    return [h("small", { class: j.state === "done" ? "ok" : "muted", "data-k": "balance", text: balance(done) }), Shrink.finished(j, done, outcomeText)];
  }

  return { start, lines, shortList };
})();
