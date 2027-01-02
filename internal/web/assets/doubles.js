// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Finding duplicates (0.51, the user's wish: space in a cloud is limited):
// the same film in several versions, and other files that are there twice.
// The program puts together what is called the same
// (internal/cleanname/alike.go); here the films of a group are compared by
// their length, so two films that only share a name are told apart. Nothing
// is ticked and nothing is deleted by itself: the user ticks, and a question
// comes before it.
"use strict";

const Doubles = (() => {
  const { h, el, post, toast, openDialog, closeDialog, confirmDialog, size, date, clock, showError } = UI;
  const LOOKERS = 3; // films looked into at once
  let app = { vaults: () => [], vaultName: () => "" };

  const dirOf = (p) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");

  // sameLength: are the films of a group equally long? "yes", "no", or "" as
  // long as one is not known. Two seconds or half a percent come from
  // converting, a longer cut or another film is further away.
  function sameLength(files) {
    const s = files.map((f) => (f.look && f.look.known ? f.look.seconds : 0));
    const known = s.filter((x) => x > 0);
    if (known.length > 1 && Math.max(...known) - Math.min(...known) > Math.max(2, Math.max(...known) * 0.005)) return "no";
    return known.length === s.length ? "yes" : "";
  }

  // best: the version worth keeping: most lines, of those the smallest.
  // Files that are no films are equal, the first one stays.
  function best(files) {
    return files.reduce((a, b) => {
      const la = (a.look && a.look.lines) || 0, lb = (b.look && b.look.lines) || 0;
      if (la !== lb) return lb > la ? b : a;
      return b.size < a.size ? b : a;
    });
  }

  // start opens the window. With a vault it searches there at once (path: a
  // folder in it), without one the user chooses first, if there is a choice.
  function start(vault, path) {
    const vaults = app.vaults().filter((v) => !v.error);
    const disk = vault && !vaults.some((v) => v.id === vault); // of "This computer": in no list
    if (!vaults.length && !disk) { toast(T("There is no vault yet."), true); return; }
    const chosen = vault || (vaults.length === 1 ? vaults[0].id : "");
    let groups = [];   // { title, video, files: [{ ...entry, look, box }], node }
    let where = null;  // { vault, path } of what is shown
    let run = 0;       // a newer search makes an older one stop
    let watching = false;

    const places = [];
    if (chosen && path) places.push({ vault: chosen, path, name: T("Folder {name}", { name: path }) });
    if (disk && !path) places.push({ vault, path: "", name: app.vaultName(vault) });
    for (const v of vaults) places.push({ vault: v.id, path: "", name: v.name });
    const place = h("select", { "aria-label": T("Where") }, places.map((p, i) => h("option", { value: String(i), text: p.name })));
    if (chosen && !path) place.value = String(places.findIndex((p) => p.vault === chosen));
    const search = h("button", { type: "button", class: "primary", text: T("Search") });
    const status = h("p", { class: "muted clean-status", role: "status" });
    const tools = h("p", { class: "doubles-tools", hidden: true });
    const list = h("div", { class: "doubles-list" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const go = h("button", { type: "submit", class: "primary danger-bg", disabled: true, text: T("Delete") });

    const form = h("form", { class: "doubles", onsubmit: (ev) => { ev.preventDefault(); remove(); } },
      h("h2", { text: T("Find duplicates") }),
      h("p", { text: T("Shows videos that are there in several versions, whatever resolution, codec or ending the name says, and other files that are there twice. Only what you tick is deleted.") }),
      h("div", { class: "doubles-where" }, place, search),
      status, tools, list, errBox,
      h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Close") }), go));

    search.addEventListener("click", find);
    place.addEventListener("change", find);
    // show puts the window on the screen, also after a question or a film.
    function show() {
      const at = list.dataset.top || 0;
      openDialog(form, () => { if (!watching) { run++; document.removeEventListener("viewer-closed", back); } });
      list.scrollTop = at;
    }

    async function find() {
      const mine = ++run;
      const p = places[Number(place.value)];
      where = { vault: p.vault, path: p.path };
      groups = [];
      list.replaceChildren();
      tools.hidden = true;
      showError(errBox, null);
      search.disabled = true;
      status.textContent = T("Reading all folders. In a large cloud this can take a few minutes.");
      status.classList.add("busy");
      count();
      let res;
      try {
        res = await post("/api/doubles", where);
      } catch (err) {
        if (mine === run) { status.textContent = ""; showError(errBox, err); }
        return;
      } finally {
        if (mine === run) { search.disabled = false; status.classList.remove("busy"); }
      }
      if (mine !== run) return;
      groups = res.groups.map((g) => ({ title: g.title, video: g.video, files: g.files.map((f) => Object.assign({}, f)), node: h("section", { class: "double" }) }));
      for (const g of groups) { draw(g); list.append(g.node); }
      const notes = [];
      if (res.partial) notes.push(T("The time ran out before everything was read, so some may be missing."));
      if (res.more) notes.push(T("Only what takes the most room is shown."));
      const say = () => {
        const spare = groups.reduce((n, g) => n + g.files.slice(0, -1).reduce((m, f) => m + f.size, 0), 0);
        status.textContent = [groups.length ? T("{n} are there more than once, up to {size} could be freed.", { n: groups.length, size: size(spare) }) : T("Nothing is there twice. {n} files looked at.", { n: res.files }), ...notes].join(" ");
      };
      say();
      const films = groups.filter((g) => g.video).flatMap((g) => g.files.map((f) => ({ g, f })));
      const bestButton = h("button", { type: "button", class: "ghost", disabled: films.length > 0, text: T("Tick all but the best version") });
      bestButton.title = T("The highest resolution stays, and of several the smallest file.");
      bestButton.addEventListener("click", () => {
        for (const g of groups) {
          if (g.video && sameLength(g.files) !== "yes") continue; // not proved: for the user alone
          const keep = best(g.files);
          for (const f of g.files) f.box.checked = f !== keep;
        }
        count();
      });
      const none = h("button", { type: "button", class: "ghost", text: T("Tick nothing"), onclick: () => { for (const g of groups) for (const f of g.files) f.box.checked = false; count(); } });
      const looked = h("span", { class: "muted" });
      tools.replaceChildren(bestButton, none, looked);
      tools.hidden = groups.length === 0;

      // The films, a few at a time, those that take the most room first.
      let next = 0, done = 0;
      const step = () => { looked.textContent = done < films.length ? T("Comparing the films: {done} of {n}", { done, n: films.length }) : ""; };
      step();
      await Promise.all(Array.from({ length: LOOKERS }, async () => {
        while (mine === run && next < films.length) {
          const { g, f } = films[next++];
          try { f.look = await post("/api/doubles/look", { vault: where.vault, path: f.path }); } catch (err) { f.look = { known: false }; } // says "not known"
          done++;
          if (mine !== run) return;
          draw(g);
          step();
        }
      }));
      if (mine === run) bestButton.disabled = false;
    }

    // draw shows a group; what was ticked stays ticked.
    function draw(g) {
      const same = g.video ? sameLength(g.files) : "yes";
      const looking = g.video && g.files.some((f) => !f.look);
      const note = same === "no" ? h("small", { class: "danger-text", text: T("Not equally long: maybe not the same film") })
        : g.video && !looking ? h("small", { class: same ? "doubles-same" : "muted", text: same ? T("Equally long") : T("The length of one is not known") }) : null;
      g.node.replaceChildren(h("h3", {}, h("span", { text: g.title }), note), ...g.files.map((f) => {
        const box = h("input", { type: "checkbox", checked: !!(f.box && f.box.checked), "aria-label": f.path, onchange: count });
        f.box = box;
        const facts = [size(f.size)];
        if (f.look && f.look.marks) facts.push(f.look.marks);
        if (f.look && f.look.seconds) facts.push(clock(f.look.seconds));
        facts.push(date(f.modified));
        const name = h("button", { type: "button", class: "link doubles-name", title: T("Open"), text: f.name });
        name.addEventListener("click", () => watch(g, f));
        return h("label", { class: "clean-row" }, box, h("span", { class: "clean-names" }, name,
          h("small", { class: "doubles-facts", text: facts.filter(Boolean).join(" · ") }),
          h("small", { class: "muted", text: dirOf(f.path) || T("At the top") })));
      }));
    }

    const ticked = () => groups.flatMap((g) => g.files.filter((f) => f.box.checked));

    function count() {
      const t = ticked();
      go.disabled = t.length === 0;
      go.textContent = t.length ? T("Delete {n}, frees {size}", { n: t.length, size: size(t.reduce((n, f) => n + f.size, 0)) }) : T("Delete");
      for (const g of groups) g.node.classList.toggle("nothing-left", g.files.every((f) => f.box.checked));
    }

    // watch opens one of them in the viewer; the window comes back after it.
    function watch(g, f) {
      list.dataset.top = list.scrollTop;
      watching = true;
      closeDialog();
      document.addEventListener("viewer-closed", back);
      Player.open(where.vault, f, g.files);
    }
    function back(ev) {
      document.removeEventListener("viewer-closed", back);
      watching = false;
      drop(new Set((ev.detail && ev.detail.deleted) || []));
      show();
    }

    // drop takes away what was deleted, and groups with one left.
    function drop(paths) {
      if (!paths.size) return;
      groups = groups.filter((g) => {
        g.files = g.files.filter((f) => !paths.has(f.path));
        if (g.files.length > 1) { draw(g); return true; }
        g.node.remove();
        return false;
      });
      tools.hidden = groups.length === 0;
      status.textContent = groups.length ? "" : T("Nothing is there twice any more.");
      count();
    }

    async function remove() {
      const t = ticked();
      if (!t.length) return;
      list.dataset.top = list.scrollTop;
      const trash = Files.toTrash(where.vault);
      const whole = groups.filter((g) => g.files.every((f) => f.box.checked)).length;
      const text = [whole ? T("Careful: of {n} of them no version at all would stay.", { n: whole }) : "",
        trash ? T("It goes into the trash of the computer the folder is on. You can bring it back from there.") : T("This can not be undone. A cloud may still keep it in its own trash for a while.")].filter(Boolean).join(" ");
      const ok = await confirmDialog(trash ? T("Move {name} into the trash?", { name: T("{n} items", { n: t.length }) }) : T("Delete {name} for good?", { name: T("{n} items", { n: t.length }) }),
        text, trash ? T("Into the trash") : T("Delete for good"), true);
      show();
      if (!ok) return;
      try {
        await Files.removeFiles(Files.startJob, where.vault, t.map((f) => f.path), T("{n} items", { n: t.length }));
        drop(new Set(t.map((f) => f.path)));
      } catch (err) { showError(errBox, err); }
    }

    show();
    if (chosen) find(); else status.textContent = T("Choose where to search.");
  }

  return { init: (hooks) => { app = hooks; }, start, sameLength, best };
})();
