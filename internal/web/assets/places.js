// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Favorites and the folders used last (0.67, the user's wish), of the vaults
// and of this computer: a star behind the path and in the menu of a folder,
// two rows on the start page, and the favorites as targets of "Move to" and
// "Copy to". Kept by account in the program (internal/server/places.go).
// Also what hands a file to the other programs of this computer
// (internal/server/local.go): only on the page of the computer itself.
"use strict";

const Places = (() => {
  const { h, el, get, post, toast, openDialog, closeDialog } = UI;
  const STAY = 4000; // ms in a folder until it counts as used
  let app = { go: () => {}, icon: () => null };
  let all = { favorites: [], recent: [] };
  let desktop = "";  // what other programs of this computer there are: "", ask, default
  let timer = 0;

  const say = (err) => toast([err.msg || "Something went wrong.", err.hint].filter(Boolean).map((x) => T(x, err.args)).join(" "), true);
  const at = (list, vault, path) => list.find((p) => p.vault === vault && p.path === path);
  const starred = (vault, path) => !!at(all.favorites, vault, path);

  async function load() {
    try { all = await get("/api/places"); } catch (err) { /* what was known stays */ }
    if (UI.mode.remote) desktop = "";
    else try { desktop = (await get("/api/local")).desktop; } catch (err) { desktop = ""; }
  }

  // change sends one change and takes over the lists as they are now.
  async function change(body) {
    try { all = await post("/api/places", body); } catch (err) { say(err); return false; }
    draw();
    return true;
  }

  async function toggle(vault, path) {
    const on = starred(vault, path);
    if (await change({ do: on ? "remove" : "add", vault, path })) toast(on ? T("No favorite any more.") : T("Added to the favorites, on the start page."));
  }

  // star is the button behind the path of the open folder.
  function star(vault, path) {
    const b = h("button", { type: "button", class: "star", id: "star" });
    const show = () => {
      const on = starred(vault, path), text = on ? T("Remove from the favorites") : T("Add to the favorites");
      b.textContent = on ? "★" : "☆";
      b.classList.toggle("on", on);
      b.title = text;
      b.setAttribute("aria-label", text);
      b.setAttribute("aria-pressed", String(on));
    };
    b.addEventListener("click", async () => { b.disabled = true; await toggle(vault, path); b.disabled = false; show(); });
    show();
    return b;
  }

  // entered: a folder was opened and shows; it counts once one stays. The top
  // of a vault or a drive has its card already.
  function entered(vault, path) {
    clearTimeout(timer);
    if (!path || Look.recentOff() || (all.recent[0] && at([all.recent[0]], vault, path))) return;
    timer = setTimeout(async () => {
      try { all = await post("/api/places", { do: "visit", vault, path }); } catch (err) { /* locked meanwhile: not worth a word */ }
    }, STAY);
  }
  const left = () => clearTimeout(timer);

  // gone: the folder is not there any more; a favorite stays until the user
  // takes the star away, a disk may just be away.
  function gone(vault, path) { if (at(all.recent, vault, path)) change({ do: "leave", vault, path }); }

  const openBy = (li, open) => { li.onclick = open; li.onkeydown = (e) => { if (e.target === li && e.key === "Enter") open(); }; return li; };
  const kind = (p) => (p.plain ? "dir" : "vault");

  function draw() {
    const block = el("places-block");
    const recent = Look.recentOff() ? [] : all.recent.filter((p) => !starred(p.vault, p.path)).slice(0, 8);
    el("favorites-part").hidden = !all.favorites.length;
    el("recent-part").hidden = !recent.length;
    block.classList.toggle("none", !all.favorites.length && !recent.length);
    el("favorites-list").replaceChildren(...all.favorites.map((p) => openBy(h("li", { class: "card vault-card fav-card", tabindex: "0", title: p.where, "data-place": p.vault, "data-at": p.path, "data-what": "fav", "data-path": "fav:" + p.vault + "/" + p.path },
      h("div", { class: "title" }, app.icon(kind(p)), h("span", { text: p.name }),
        h("button", { type: "button", class: "star on", text: "★", title: T("Remove from the favorites"), "aria-label": T("Remove from the favorites"), onclick: (e) => { e.stopPropagation(); toggle(p.vault, p.path); } })),
      h("div", { class: "where", text: p.where })), () => app.go(p.vault, p.path))));
    el("recent-list").replaceChildren(...recent.map((p) => h("li", {}, h("button", { type: "button", class: "ghost", title: p.where, "data-place": p.vault, "data-at": p.path, "data-what": "fav", onclick: () => app.go(p.vault, p.path) }, app.icon(kind(p)), h("span", { text: p.name })))));
  }

  async function show() { await load(); draw(); }

  // arrange: order and names of the favorites.
  function arrange() {
    const list = h("ul", { class: "list fav-order" });
    let focus = null;
    async function move(i, by) {
      const order = all.favorites.map(({ vault, path }) => ({ vault, path }));
      order.splice(i + by, 0, ...order.splice(i, 1));
      focus = [i + by, by];
      if (await change({ do: "order", list: order })) rows();
    }
    function rows() {
      if (!all.favorites.length) { closeDialog(); return; }
      list.replaceChildren(...all.favorites.map((p, i) => {
        const name = h("input", { type: "text", value: p.name, maxlength: "60", spellcheck: "false", "aria-label": T("Name of {where}", { where: p.where }) });
        name.addEventListener("change", async () => {
          const own = p.path.split("/").pop();
          await change({ do: "rename", vault: p.vault, path: p.path, name: name.value.trim() === own ? "" : name.value.trim() });
          const now = at(all.favorites, p.vault, p.path);
          if (now) name.value = now.name;
        });
        const step = (by, text, label) => h("button", { type: "button", class: "ghost icon-only", text, title: label, "aria-label": label, disabled: (by < 0 ? i === 0 : i === all.favorites.length - 1) || undefined, onclick: () => move(i, by) });
        return h("li", {}, h("div", { class: "fav-name" }, name, h("span", { class: "muted", text: p.where })), step(-1, "↑", T("Up")), step(1, "↓", T("Down")),
          h("button", { type: "button", class: "ghost icon-only", text: "×", title: T("Remove from the favorites"), "aria-label": T("Remove from the favorites"), onclick: async () => { if (await change({ do: "remove", vault: p.vault, path: p.path })) rows(); } }));
      }));
      if (focus) {
        const b = list.children[focus[0]].querySelectorAll("button");
        (b[focus[1] < 0 ? 0 : 1].disabled ? b[focus[1] < 0 ? 1 : 0] : b[focus[1] < 0 ? 0 : 1]).focus();
        focus = null;
      }
    }
    openDialog([h("h2", { text: T("Arrange the favorites") }), list,
      h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "primary", text: T("Done"), onclick: closeDialog }))]);
    rows();
  }

  // lists: for the bar of the open folder (window.js).
  const lists = () => ({ favorites: all.favorites, recent: Look.recentOff() ? [] : all.recent.filter((p) => !starred(p.vault, p.path)).slice(0, 8) });

  // targets are the favorites as places files can be moved and copied to.
  const targets = () => all.favorites.map((p) => ({ vault: p.vault, path: p.path, name: "★ " + p.name + " (" + p.where + ")", star: true }));

  // ---------- the other programs of this computer ----------

  const showText = () => (desktop === "ask" ? T("Show in Explorer") : T("Show in the file manager"));
  const openText = () => (desktop === "ask" ? T("Open with another program …") : T("Open with the program of the desktop"));
  async function local(what, vault, path) {
    try { await post("/api/local/" + what, { vault, path }); } catch (err) { say(err); }
  }

  function init(hooks) {
    app = hooks;
    el("favorites-arrange").addEventListener("click", arrange);
    el("recent-clear").addEventListener("click", () => change({ do: "clear" }));
  }

  return { init, load, show, draw, star, starred, toggle, entered, left, gone, lists, targets, desktop: () => desktop, showText, openText, local,
    arrange, forget: () => { all = { favorites: [], recent: [] }; desktop = ""; } };
})();
