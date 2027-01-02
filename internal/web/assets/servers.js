// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Several servers in one page, as a switcher: the other places where
// CryptCentral runs (the PC at home, a server) stand at the top of the
// menu, a click goes to the page there, which asks for its own sign-in.
// The owner keeps the list (Menu > Other servers); everyone who uses this
// page sees it. Nothing but the name and the address is kept, and this
// page never talks to the other server.
"use strict";

const Servers = (() => {
  const { el, h, get, post, openDialog, closeDialog, showError, busy } = UI;
  let list = [];

  function draw() {
    const box = el("menu-server-list");
    box.replaceChildren(h("small", { text: T("Go to") }),
      ...list.map((s) => h("a", { href: s.url, role: "menuitem", rel: "noopener", title: s.url, text: s.name })));
    box.hidden = !list.length;
  }

  // show reads the list afresh when the menu opens.
  async function show() {
    draw();
    try { list = (await get("/api/servers")).servers || []; } catch (err) { return; } // locked or signed out: the list stays as it was
    draw();
  }

  // manage: the owner adds and removes servers.
  function manage() {
    const rows = h("ul", { class: "server-rows" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const name = h("input", { type: "text", maxlength: "60", autocomplete: "off", placeholder: T("for example Server or PC at home") });
    const url = h("input", { type: "url", maxlength: "300", autocomplete: "off", spellcheck: "false", placeholder: "https://", required: true });
    const add = h("button", { type: "submit", class: "primary", text: T("Add") });

    async function save(next) {
      showError(errBox, null);
      try {
        list = (await post("/api/servers", { servers: next })).servers;
        return true;
      } catch (err) { showError(errBox, err); return false; } finally { rowsDraw(); draw(); }
    }
    function rowsDraw() {
      rows.replaceChildren(...(list.length ? list.map((s, i) => h("li", {},
        h("div", {}, h("strong", { text: s.name }), h("div", { class: "muted selectable", text: s.url })),
        h("button", { type: "button", class: "link danger", text: T("Remove"), onclick: () => save(list.filter((_, k) => k !== i)) })))
        : [h("li", { class: "muted", text: T("No other servers yet.") })]));
    }
    const form = h("form", { onsubmit: async (ev) => {
      ev.preventDefault();
      await busy(add, null, async () => {
        if (await save([...list, { name: name.value, url: url.value.trim() }])) { name.value = ""; url.value = ""; }
      });
    } },
    h("h2", { text: T("Other servers") }),
    h("p", { class: "muted", text: T("The other places where your CryptCentral runs, for example a server or the PC at home. They appear at the top of the menu, for you and for every account of this page. A click goes to the page there; it asks for its own sign-in, and nothing of it is kept here.") }),
    rows,
    h("label", { class: "field" }, h("span", { text: T("Address of the page") }), url),
    h("label", { class: "field" }, h("span", { text: T("Name (optional)") }), name),
    errBox,
    h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Close") }), add));
    rowsDraw();
    openDialog(form);
    get("/api/servers").then((r) => { list = r.servers || []; rowsDraw(); draw(); }).catch((err) => showError(errBox, err));
  }

  return { show, manage };
})();
