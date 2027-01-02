// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// "This computer" (0.60, the user's wish: to look into every drive as in
// the file manager, with nothing to set up): one card on the start page, a
// page with the drives behind it, and from there the folders as in a vault.
// Always the computer the program runs on, never the phone in the hand. For
// the owner and administrators (internal/app/disks.go).
"use strict";

const Computer = (() => {
  const { h, el, get, size } = UI;
  const EVERY = 5000; // a stick that comes shows by itself while one looks
  let app = { go: () => {}, icon: () => null };
  let info = { disks: [], host: "", server: false };
  let asked = null;   // the request on its way
  let known = false;  // there was an answer
  let timer = 0;

  const is = (id) => id.startsWith("disk-");
  const allowed = () => !UI.mode.remote || UI.mode.change;
  const title = () => (info.server ? T("This server") : T("This computer"));

  // nameOf is what an entry of the list is called.
  function nameOf(d) {
    if (d.kind === "home") return T("Personal folder");
    if (d.kind === "system") return T("File system");
    if (!d.name.endsWith(":")) return d.name;
    const label = d.label || (d.kind === "stick" ? T("Removable disk") : d.kind === "net" ? T("Network drive") : T("Local disk"));
    return label + " (" + d.name + ")";
  }

  // load asks for the disks; several at once wait for the same answer.
  function load() {
    if (!allowed()) return Promise.resolve();
    if (!asked) asked = get("/api/disks").then((res) => { info = res; known = true; }, () => { /* what was known stays */ }).finally(() => { asked = null; });
    return asked;
  }
  const ready = () => (known ? Promise.resolve() : load());

  // whole is the entry of the disk id itself, not of a folder on it.
  const whole = (id) => info.disks.find((d) => d.id === id && !d.path);
  const diskName = (id) => { const d = whole(id); return d ? nameOf(d) : ""; };
  // place says about a disk what the list of the vaults says about a vault.
  const place = (id) => { const d = whole(id); return d ? { id, name: nameOf(d), plain: true, trash: d.trash } : null; };
  // For the window of the open folder (window.js): what the disks are called
  // in little room, and how much is free.
  const disks = () => (allowed() ? info.disks : []);
  const short = (d) => (d.kind === "system" ? T("File system") : d.name.endsWith(":") && d.kind === "stick" ? d.name + " USB" : d.name);
  const space = (id) => { const d = whole(id); return d ? d.space : null; };
  // ask is what a list or a search of the disk id is asked with: also for
  // the hidden files, if they are to be seen (Look, by account).
  const ask = (id, query) => (is(id) && Look.hidden() ? Object.assign(query, { hidden: "1" }) : query);
  // letters: the disks have letters (Windows).
  const letters = () => info.disks.some((d) => d.name.endsWith(":"));
  // where is the full path of the folder path, as the system writes it.
  const where = (id, path) => { const d = whole(id); return !d ? path : letters() ? d.where + path.replaceAll("/", "\\") : d.where.replace(/\/$/, "") + "/" + path; };
  // targets are the places files can be moved and copied to.
  const targets = () => (allowed() ? info.disks.map((d) => ({ vault: d.id, path: d.path, name: title() + ": " + nameOf(d) })) : []);

  const openBy = (card, open) => { card.onclick = open; card.onkeydown = (e) => { if (e.target === card && e.key === "Enter") open(); }; return card; };

  // card is the way in, on the start page.
  function card() {
    return openBy(h("li", { class: "card vault-card", tabindex: "0", "data-path": "computer" },
      h("div", { class: "title" }, app.icon("computer"), h("span", { text: title() })),
      h("div", { class: "where", text: info.host ? T("All drives and folders of {host}", { host: info.host }) : T("All drives and folders") })), () => app.go("disks", ""));
  }

  function diskCard(d) {
    const s = d.space;
    return openBy(h("li", { class: "card vault-card", tabindex: "0", "data-place": d.id, "data-at": d.path, "data-path": d.id + "/" + d.path },
      h("div", { class: "title" }, app.icon(d.kind === "home" ? "dir" : d.kind === "stick" ? "stick" : d.kind === "net" ? "net" : "disk"), h("span", { text: nameOf(d) })),
      h("div", { class: "where", text: d.where }),
      s ? h("div", { class: "vs-space" },
        h("meter", { min: "0", max: String(s.total), value: String(s.used), high: String(s.total * 0.9), optimum: "0", "aria-label": T("Used space") }),
        h("span", { class: "muted", text: T("{free} free of {total}", { free: size(s.free), total: size(s.total) }) })) : null), () => app.go(d.id, d.path));
  }

  // show fills the page with the drives and keeps it up to date.
  let drawn = "";
  async function show(first) {
    clearTimeout(timer);
    const here = () => !el("computer-view").hidden && !el("main-view").hidden;
    if (first) drawn = "";
    await load();
    if (first) DiskSearch.panel(true);
    if (!here()) return;
    const now = JSON.stringify([I18N.lang(), info]);
    if (now !== drawn) {
      drawn = now;
      const at = document.activeElement && document.activeElement.dataset.path;
      el("computer-title").textContent = title();
      el("computer-host").textContent = info.host ? T("All drives and folders of {host}", { host: info.host }) : "";
      el("computer-list").replaceChildren(...info.disks.map(diskCard));
      el("computer-hidden").checked = Look.hidden();
      const again = at && [...el("computer-list").children].find((x) => x.dataset.path === at);
      if (again) again.focus({ preventScroll: true });
    }
    timer = setTimeout(() => { if (here()) { if (document.hidden) timer = setTimeout(show, EVERY); else show(); } }, EVERY);
  }

  function init(hooks) {
    app = hooks;
    el("computer-hidden").addEventListener("change", (ev) => Look.change({ hidden: ev.target.checked ? "show" : "" }));
    document.addEventListener("cc-hidden", () => { el("computer-hidden").checked = Look.hidden(); });
  }

  return { init, is, allowed, title, load, ready, diskName, place, ask, letters, where, targets, disks, short, space, card, show };
})();
