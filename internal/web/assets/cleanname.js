// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Clean names (0.34, the user's wish): the chosen files and folders, with
// everything inside the folders if asked, get names as CloudForge gives
// them: one dot between the parts, the ending in small letters, a video
// named after what is in it (resolution, codec, HDR, the ending of its
// real container). The program works the names out
// (internal/server/cleanname.go), this window shows old and new, and only
// what stays ticked is renamed, as a job. A name that is taken already is
// never written over.
"use strict";

const CleanNames = (() => {
  const { h, get, post, toast, openDialog, closeDialog, busy, size, showError } = UI;
  const BATCH = 200; // entries that are no video, asked in one request
  const VIDEOS = 4;  // videos asked for in one request, which looks into them side by side (0.40)
  const LOOKERS = 2; // such requests at once
  const dirOf = (p) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");

  // start opens the window for the chosen entries of the folder base.
  function start(vault, chosen, base) {
    if (!chosen.length) return;
    let gen = 0;      // a newer reading of the list makes an older one stop
    let rows = [];    // { entry, name, look, taken, twin, box, node }
    let reading = false;
    let truncated = false; // the list stopped at the program's limit
    let ff = null;    // GET /api/ffmpeg, asked once a video needs it

    const deep = h("input", { type: "checkbox" });
    const all = h("input", { type: "checkbox", checked: true });
    const list = h("div", { class: "clean-list" });
    const status = h("p", { class: "muted clean-status" });
    const ffBox = h("div", { class: "clean-ff", hidden: true });
    const errBox = h("div", { class: "error-box", hidden: true });
    const go = h("button", { type: "submit", class: "primary", disabled: true, text: T("Rename") });

    const form = h("form", { onsubmit: async (ev) => {
      ev.preventDefault();
      const renames = rows.filter(ready).filter((r) => r.box.checked).map((r) => ({ path: r.entry.path, name: r.name }));
      if (!renames.length) return;
      await busy(go, null, async () => {
        showError(errBox, null);
        try {
          await Files.startJob("/api/files/names/apply", { vault, renames });
          gen++;
          closeDialog();
          Files.clear();
          toast(T("Renaming. It goes on with the page closed."));
        } catch (err) { showError(errBox, err); }
      });
    } },
    h("h2", { text: T("Clean up names") }),
    h("p", { text: T("Spaces and odd characters become dots, the ending small letters. A video gets its resolution and codec from what is in it. A name that is taken already stays as it is.") }),
    chosen.some((e) => e.dir) ? h("label", { class: "check" }, deep, h("span", { text: T("Also everything inside the folders") })) : null,
    h("label", { class: "check clean-all" }, all, h("span", { text: T("All") })),
    list, status, ffBox, errBox,
    h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Cancel") }), go));

    // The words that go behind the title (0.50: also for administrators),
    // right here: after saving, the names are worked out anew.
    const words = h("details", { class: "clean-words" }, h("summary", { text: T("Clean names: words to leave out") }));
    words.addEventListener("toggle", async () => {
      if (!words.open || words.children.length > 1) return;
      let kept;
      try { kept = await get("/api/files/names/words"); } catch (err) { showError(errBox, err); words.open = false; return; }
      if (words.children.length > 1) return; // opened twice while it loaded
      const text = h("textarea", { rows: "3", spellcheck: "false", class: "mono", "aria-label": T("Clean names: words to leave out") });
      text.value = kept.text;
      const save = h("button", { type: "button", class: "ghost", text: T("Save") });
      save.addEventListener("click", () => busy(save, T("Saving …"), async () => {
        showError(errBox, null);
        try {
          text.value = (await post("/api/files/names/words", { text: text.value })).text;
          toast(T("Saved."));
          load();
        } catch (err) { showError(errBox, err); }
      }));
      words.append(h("p", { class: "hint", text: T("Clean names keep the title with year or episode, then resolution, hdr and codec. These words go when they stand behind the title, never inside it. Separate them by commas.") }),
        h("p", { class: "hint", text: T("The list applies to everyone, also to the names of converted videos.") }), text,
        h("div", { class: "dialog-buttons start" }, save, h("button", { type: "button", class: "ghost", text: T("Back to the standard"), onclick: () => { text.value = kept.default; } })));
    });
    errBox.before(words);

    deep.addEventListener("change", load);
    all.addEventListener("change", () => {
      for (const r of rows) if (ready(r)) r.box.checked = all.checked;
      count();
    });
    openDialog(form, () => { gen++; });
    load();

    // ready: a row that would be renamed when ticked.
    function ready(r) { return r.name !== null && r.name !== r.entry.name && !r.taken && !r.twin; }

    // load reads the list (the chosen entries, with deep all inside) and
    // asks for the clean names: the plain ones in batches, the videos a
    // few at a time.
    async function load() {
      const mine = ++gen;
      reading = true;
      rows = [];
      list.replaceChildren();
      ffBox.hidden = true;
      showError(errBox, null);
      status.textContent = T("Reading …");
      count();
      let res;
      try {
        res = await post("/api/files/names/list", { vault, paths: chosen.map((e) => e.path), deep: deep.checked });
      } catch (err) { if (mine === gen) { showError(errBox, err); reading = false; status.textContent = ""; } return; }
      if (mine !== gen) return;
      truncated = !!res.truncated;
      rows = (res.entries || []).map((entry) => ({ entry, name: null, look: "", taken: false, twin: false, box: null, node: null }));
      for (const r of rows) list.append(rowNode(r));
      const plain = rows.filter((r) => !r.entry.video);
      for (let i = 0; i < plain.length && mine === gen; i += BATCH) await ask(plain.slice(i, i + BATCH), mine);
      await videos(rows.filter((r) => r.entry.video), mine);
      if (mine !== gen) return;
      reading = false;
      done();
    }

    // ask asks the program for the clean names of some rows.
    async function ask(part, mine) {
      try {
        const res = await post("/api/files/names/look", { vault, entries: part.map((r) => r.entry) });
        if (mine !== gen) return;
        for (const r of part) {
          const c = (res.names || {})[r.entry.path];
          if (!c) continue;
          r.name = c.name;
          r.look = c.look || "";
          r.taken = !!c.taken;
          show(r);
        }
      } catch (err) {
        if (mine !== gen) return;
        for (const r of part) { r.name = r.entry.name; show(r); } // kept as it is
        showError(errBox, err);
      }
      count();
    }

    // videos looks into the videos, a few at a time.
    async function videos(part, mine) {
      let next = 0, finished = 0;
      const step = () => { status.textContent = T("Looking into the videos: {done} of {n}", { done: finished, n: part.length }); };
      if (part.length) step();
      const worker = async () => {
        while (next < part.length && mine === gen) {
          const some = part.slice(next, next + VIDEOS);
          next += some.length;
          await ask(some, mine);
          finished += some.length;
          if (mine === gen) step();
        }
      };
      await Promise.all(Array.from({ length: Math.min(LOOKERS, part.length) }, worker));
    }

    // done marks names that two entries would get, and says what is left.
    async function done() {
      const claimed = new Set();
      for (const r of rows) {
        const was = r.twin;
        r.twin = false;
        if (r.name !== null && r.name !== r.entry.name && !r.taken) {
          const key = dirOf(r.entry.path) + "/" + r.name.toLowerCase();
          r.twin = claimed.has(key);
          claimed.add(key);
        }
        if (r.twin !== was) show(r);
      }
      const changing = rows.filter(ready).length;
      const missing = rows.filter((r) => r.look === "ffmpeg");
      status.textContent = changing ? T("{n} of {all} names change.", { n: changing, all: rows.length }) : missing.length ? "" : T("All names are clean already.");
      if (truncated) status.textContent += " " + T("Only the first {n} entries are shown.", { n: rows.length });
      count();
      if (missing.length) await offerFFmpeg(missing);
    }

    // offerFFmpeg: videos the program's own reader does not know (.ts,
    // .avi, ...) need FFmpeg, downloaded once after asking.
    async function offerFFmpeg(missing) {
      const mine = gen;
      try { ff = ff || await get("/api/ffmpeg"); } catch (err) { return; }
      if (mine !== gen || !ff.available) return;
      const btn = h("button", { type: "button", class: "ghost", text: T("Download FFmpeg ({size}) and look again", { size: size(ff.size) }) });
      btn.addEventListener("click", () => busy(btn, T("Downloading …"), async () => {
        try {
          ff = await post("/api/ffmpeg/install", {});
        } catch (err) { showError(errBox, err); return; }
        if (mine !== gen) return;
        ffBox.hidden = true;
        reading = true;
        count();
        for (const r of missing) { r.name = null; show(r); }
        await videos(missing, mine);
        if (mine !== gen) return;
        reading = false;
        done();
      }));
      const why = missing.length === 1 ? T("One video is named only by its name: the program needs FFmpeg to look into it.")
        : T("{n} videos are named only by their names: the program needs FFmpeg to look into them.", { n: missing.length });
      ffBox.replaceChildren(h("p", { text: why }), btn);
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
          h("span", { class: "clean-old" }, where ? h("span", { class: "muted", text: where + "/" }) : null, r.entry.name + (r.entry.dir ? "/" : "")),
          h("span", { class: "clean-new", text: "…" }),
          h("small", { class: "clean-note", hidden: true })));
      return r.node;
    }

    // show puts the row's name and note on the screen; a name that stays
    // hides the row, unless a video could not be looked into.
    function show(r) {
      const [, names] = r.node.children;
      const [, fresh, note] = names.children;
      if (r.name === null) { fresh.textContent = "…"; r.box.disabled = true; return; }
      r.node.hidden = r.name === r.entry.name && !r.look.match(/^(ffmpeg|unread)$/);
      fresh.textContent = "→ " + r.name + (r.entry.dir ? "/" : "");
      const ok = ready(r);
      if (ok && r.box.disabled) r.box.checked = all.checked; // it just became one to rename
      if (!ok) r.box.checked = false;
      r.box.disabled = !ok;
      let text = "", bad = false;
      if (r.taken) { text = T("The name is taken already: it stays as it is."); bad = true; }
      else if (r.twin) { text = T("Another entry gets this name: it stays as it is."); bad = true; }
      else if (r.look === "ffmpeg") text = T("Named by its name: FFmpeg is missing to look into it.");
      else if (r.look === "unread") text = T("Named by its name: the program could not read what is in it.");
      note.textContent = text;
      note.hidden = !text;
      note.className = "clean-note " + (bad ? "danger-text" : "muted");
    }

    // count writes the number on the button and the state of "All".
    function count() {
      const can = rows.filter(ready).length;
      const n = rows.filter((r) => ready(r) && r.box.checked).length;
      go.textContent = n ? T("Rename {n}", { n }) : T("Rename");
      go.disabled = reading || !n;
      if (!reading && can) { all.checked = n === can; all.indeterminate = n > 0 && n < can; }
    }
  }

  return { start };
})();
