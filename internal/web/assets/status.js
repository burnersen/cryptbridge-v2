// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The status of the vaults, as CryptBridge shows it: on every vault card
// the files on their way into the vault (what a program wrote into its
// drive goes up in the background), problems of the cache, the space of
// its cloud or disk and its size (counted on a click). A chip in the top
// bar tells about uploads on every page. Ending the program while files
// are on their way asks first: stay, end once they are done, or end now.
"use strict";

const Status = (() => {
  const { el, h, get, post, size, date, toast, openDialog, closeDialog } = UI;
  const BUSY_EVERY = 2000;  // ms between looks while files are on their way or a count runs
  const QUIET_EVERY = 10000; // ms between looks otherwise
  let last = null;          // the last answer of /api/status
  let timer = 0;
  let asking = false;       // the question about ending is open
  let app = null;           // { home(), active() }

  async function look() {
    clearTimeout(timer);
    if (app.admin() && document.visibilityState === "visible") { lookSpace(); return; }
    if (!app.active() || document.visibilityState !== "visible") { timer = setTimeout(look, QUIET_EVERY); return; }
    try {
      last = await get("/api/status");
    } catch (err) {
      timer = setTimeout(look, QUIET_EVERY);
      return;
    }
    paint();
    if (last.quitAsked && !asking) askQuit(last.status.uploads);
    const busy = last.status.uploads.writing + last.status.uploads.waiting > 0 || last.status.vaults.some((v) => v.counting);
    timer = setTimeout(look, busy ? BUSY_EVERY : QUIET_EVERY);
  }

  // lookSpace: an administrator on another device sees how full every
  // vault and its cloud is (0.29.12) and the files on their way into it
  // (0.50), nothing else of the status.
  let space = null; // the last answer of /api/space
  async function lookSpace() {
    try { space = (await get("/api/space")).vaults; } catch (err) { space = null; }
    paint();
    // The program asks the clouds only now: look again soon while one is
    // missing or a count runs.
    timer = setTimeout(look, space && space.some((v) => !v.space || v.counting || v.uploads.writing + v.uploads.waiting > 0) ? BUSY_EVERY : QUIET_EVERY);
  }

  // pending: files on their way as the last look saw them.
  function pending() {
    return last ? last.status.uploads.writing + last.status.uploads.waiting : 0;
  }

  function pendingText(u) {
    const n = u.writing + u.waiting;
    return n === 1 ? T("1 file on its way into a vault") : T("{n} files on their way into the vaults", { n });
  }

  // The chip in the top bar: files on their way, or the program ends after them.
  function paintChip(u = last ? last.status.uploads : null) {
    const chip = el("uploads-chip");
    const n = u ? u.writing + u.waiting : 0;
    if (last && last.quitting) {
      chip.hidden = false;
      chip.className = "tool status-chip ending";
      chip.textContent = n === 1 ? T("Ends after 1 upload") : n ? T("Ends after {n} uploads", { n }) : T("Ending …");
      chip.title = T("Click to keep the program running.");
      return;
    }
    chip.hidden = !(n > 0 || (u && (u.failed > 0 || u.cacheFull)));
    if (chip.hidden) return;
    const bad = u.failed > 0 || u.cacheFull;
    chip.className = "tool status-chip" + (bad ? " bad" : "");
    chip.textContent = "↑ " + n;
    chip.title = bad ? T("An upload has a problem. The start page shows which vault.") : pendingText(u);
  }

  function paint() {
    if (app && app.admin()) {
      paintChip(space && space.reduce((sum, { uploads: u }) => ({ writing: sum.writing + u.writing, waiting: sum.waiting + u.waiting,
        failed: sum.failed + u.failed, cacheFull: sum.cacheFull || u.cacheFull }), { writing: 0, waiting: 0, failed: 0, cacheFull: false }));
      for (const box of document.querySelectorAll(".vault-status")) {
        const v = space && space.find((x) => x.id === box.dataset.id);
        box.replaceChildren(...(v ? parts(v) : [])); // 0.33: administrators count too
      }
      return;
    }
    paintChip();
    if (!last) return;
    for (const box of document.querySelectorAll(".vault-status")) {
      const v = last.status.vaults.find((x) => x.id === box.dataset.id);
      box.replaceChildren(...(v ? parts(v) : []));
    }
  }

  // What the card of a vault shows.
  function parts(v) {
    const out = [];
    const u = v.uploads;
    const n = u.writing + u.waiting;
    if (n > 0) {
      out.push(h("div", { class: "vs-uploads", text: "↑ " + (n === 1
        ? (app.admin() ? T("1 file on its way into a vault") : T("1 file on its way into the vault. Keep the program running until it is there."))
        : (app.admin() ? T("{n} files on their way into the vault", { n }) : T("{n} files on their way into the vault. Keep the program running until they are there.", { n }))) }));
    }
    for (const t of v.transfers) {
      out.push(h("div", { class: "vs-transfer" },
        h("span", { class: "name", text: t.name.split("/").pop(), title: t.name }),
        h("span", { class: "muted", text: t.percent + " % · " + size(t.speed) + "/s" }),
        h("progress", { max: "100", value: String(t.percent) })));
    }
    if (u.cacheFull) out.push(h("div", { class: "vs-problem", text: T("The disk of the cache is full: nothing more can be written to this vault until space is freed.") }));
    if (u.failed > 0) out.push(h("div", { class: "vs-problem", text: u.failed === 1
      ? T("1 file could not be written into the vault; the program keeps trying. The log has the details.")
      : T("{n} files could not be written into the vault; the program keeps trying. The log has the details.", { n: u.failed }) }));
    out.push(...spaceRows(v));
    out.push(sizeRow(v, true));
    return out;
  }

  // The space of the cloud or disk of a vault, as a meter.
  function spaceRows(v) {
    const out = [];
    const sp = v.space;
    if (sp && sp.total > 0 && sp.used >= 0) {
      const free = sp.free >= 0 ? sp.free : sp.total - sp.used;
      out.push(h("div", { class: "vs-space" },
        h("meter", { min: "0", max: String(sp.total), value: String(sp.used), high: String(sp.total * 0.9), optimum: "0" }),
        h("span", { class: "muted", text: T("{used} used, {free} free of {total}", { used: size(sp.used), free: size(free), total: size(sp.total) }) })));
    } else if (sp && sp.free >= 0) {
      out.push(h("div", { class: "vs-space muted", text: T("{free} free", { free: size(sp.free) }) }));
    }
    return out;
  }

  // sizeRow: the counted size of a vault; canCount adds the button to
  // count it (the owner and, since 0.33, administrators).
  function sizeRow(v, canCount) {
    const stop = (fn) => (e) => { e.stopPropagation(); fn(); };
    if (v.counting) {
      return h("div", { class: "vs-size muted" },
        h("span", { text: T("Counting … {files} files, {bytes} so far", { files: v.counting.files, bytes: size(v.counting.bytes) }) }),
        h("button", { type: "button", class: "link", text: T("Stop"), onclick: stop(() => act("/api/vaults/count/stop", v.id)) }));
    }
    const text = v.size ? T("{bytes} in {files} files (counted {date})", { bytes: size(v.size.bytes), files: v.size.files, date: date(v.size.at) }) : "";
    if (!canCount) return h("div", { class: "vs-size muted" }, text ? h("span", { text }) : null);
    return h("div", { class: "vs-size muted" }, text ? h("span", { text }) : null,
      h("button", { type: "button", class: "link", text: v.size ? T("Count again") : T("Count the size"), onclick: stop(() => act("/api/vaults/count", v.id)) }));
  }

  async function act(path, id) {
    try { await post(path, { id }); } catch (err) { toast(T(err.msg, err.args), true); }
    look();
  }

  // quit ends the program; while files are on their way it asks first.
  async function quit(ended) {
    try {
      await post("/api/quit", {});
      ended();
    } catch (err) {
      if (err.status !== 409) { toast(T(err.msg, err.args), true); return; }
      askQuit(null, ended);
    }
  }

  // askQuit: stay, end once the uploads are done, or end now.
  function askQuit(u, ended) {
    asking = true;
    const n = u ? u.writing + u.waiting : (last ? last.status.uploads.writing + last.status.uploads.waiting : 0);
    let answered = false;
    const answer = async (mode) => {
      answered = true;
      closeDialog();
      try {
        const res = await post("/api/quit", { mode });
        if (mode === "now" && ended) ended();
        else if (mode === "now") document.dispatchEvent(new Event("program-ended"));
        else if (res.waiting) toast(T("The program ends once the uploads are done."));
      } catch (err) { toast(T(err.msg, err.args), true); }
      look();
    };
    openDialog([
      h("h2", { text: T("Files are still on their way") }),
      h("p", { text: n === 1 ? T("1 file is still on its way into your vaults.") : n ? T("{n} files are still on their way into your vaults.", { n }) : T("Files are still on their way into your vaults.") }),
      h("p", { class: "hint", text: T("If you end now, files from a drive go on at the next start. Those uploaded on the page must be chosen again, they then go on where they stopped.") }),
      h("div", { class: "dialog-buttons" },
        h("button", { type: "button", class: "ghost", text: T("Keep running"), onclick: () => answer("stay") }),
        h("button", { type: "button", class: "ghost danger", text: T("End now"), onclick: () => answer("now") }),
        h("button", { type: "button", class: "primary", text: T("End when they are done"), onclick: () => answer("whenDone") })),
    ], () => {
      asking = false;
      if (!answered) answer("stay");
    });
  }

  function init(opts) {
    app = opts;
    el("uploads-chip").addEventListener("click", async () => {
      if (last && last.quitting) {
        try { await post("/api/quit", { mode: "stay" }); toast(T("The program keeps running.")); } catch (err) { toast(T(err.msg, err.args), true); }
        look();
        return;
      }
      app.home();
    });
    document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") look(); });
  }

  // spaceOf: how full the cloud or disk of a vault is, as the last look saw it.
  function spaceOf(id) {
    const v = ((app && app.admin() ? space : last && last.status.vaults) || []).find((x) => x.id === id);
    return v ? v.space || null : null;
  }

  return { init, look, paint, pending, quit, space: spaceOf };
})();
