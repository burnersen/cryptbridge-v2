// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// Loading videos from the internet into a folder, as in vault-player:
// the dialog for an address, and the portal logins (the cookies of a
// cookies.txt, kept in the keyring, which the program gives to its
// downloads). The program does the loading and checks the file
// (internal/server/fetch.go); this page only asks. The job runs on with
// the page closed; the panel "Transfers" shows it.
"use strict";

const Fetch = (() => {
  const { h, get, post, toast, openDialog, closeDialog, busy, showError, date } = UI;
  const EXTENSION = "https://github.com/burnersen/cryptbridge-v2/releases/latest";
  const err2text = (err) => T(err.msg || "Something went wrong.", err.args);

  // load asks for an address and starts the job that loads it into the folder.
  function load(vault, path) {
    const url = h("input", { type: "url", placeholder: "https://", autocomplete: "off", spellcheck: "false", maxlength: "4000", required: true });
    const name = h("input", { type: "text", maxlength: "200", autocomplete: "off", placeholder: T("as the site names it") });
    const errBox = h("div", { class: "error-box", hidden: true });
    const go = h("button", { type: "submit", class: "primary", text: T("Load") });
    const form = h("form", { onsubmit: async (ev) => {
      ev.preventDefault();
      const address = url.value.trim();
      if (!/^https?:\/\/\S+$/i.test(address)) {
        showError(errBox, { msg: "This is not an address that can be loaded.", hint: "Paste an address that starts with https:// or http://." });
        url.focus();
        return;
      }
      await busy(go, null, async () => {
        showError(errBox, null);
        try {
          await Files.startJob("/api/files/fetch", { vault, path, url: address, name: name.value.trim() });
          closeDialog();
          toast(T("Loading the video. It goes on with the page closed."));
        } catch (err) { showError(errBox, err); }
      });
    } }, h("h2", { text: T("Load from the internet") }),
    h("label", { class: "field" }, h("span", { text: T("Address of the video or of its page") }), url),
    h("p", { class: "muted", text: T("A video file, or a page of a video portal. For pages the program uses yt-dlp, which it downloads and keeps up to date itself, only with its valid signature.") }),
    h("label", { class: "field" }, h("span", { text: T("File name (optional)") }), name),
    h("p", { class: "muted", text: T("Only a video of at least 5 MB reaches the folder. If loading fails, nothing is left behind.") }),
    errBox,
    h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Cancel") }), go));
    openDialog(form);
    url.focus();
  }

  // logins shows the portal logins: the sites with cookies, and a place to add a cookies.txt.
  function logins() {
    const list = h("ul", { class: "logins" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const paste = h("textarea", { class: "cookies-text", spellcheck: "false", "aria-label": T("Or paste the text of the cookies.txt here"), placeholder: T("Or paste the text of the cookies.txt here") });

    async function show() {
      let data;
      try { data = await get("/api/logins"); } catch (err) { showError(errBox, err); return; }
      list.replaceChildren();
      if (!data.logins.length) list.append(h("li", { class: "muted", text: T("No logins saved yet.") }));
      for (const l of data.logins) {
        const info = T("{n} cookies, saved on {day}", { n: l.cookies, day: date(l.saved * 1000) }) + (l.expired ? " · " + T("expired, save new ones") : "");
        list.append(h("li", {}, h("div", {}, h("strong", { class: "selectable", text: l.site }), h("div", { class: l.expired ? "bad-text" : "muted", text: info })),
          h("button", { type: "button", class: "link danger", text: T("Delete"), onclick: async () => {
            try { await post("/api/logins/delete", { site: l.site }); } catch (err) { showError(errBox, err); }
            show();
          } })));
      }
      if (!data.ytdlp.available) list.append(h("li", { class: "muted", text: T("There is no yt-dlp for this computer, so pages of video portals do not load here. Video files load all the same.") }));
    }

    async function save(text) {
      if (!text.trim()) return;
      showError(errBox, null);
      try {
        const answer = await post("/api/logins", { text });
        toast(T("Saved: {sites}", { sites: answer.sites.join(", ") }));
        paste.value = "";
        show();
      } catch (err) { showError(errBox, err); }
    }

    const file = h("input", { type: "file", accept: ".txt,text/plain", hidden: true });
    file.addEventListener("change", async () => {
      const f = file.files[0];
      file.value = "";
      if (!f) return;
      if (f.size > 2 * 1024 * 1024) { showError(errBox, { msg: "This file is too large for a cookies.txt.", hint: "Export only the cookies of the video portal." }); return; }
      save(await f.text());
    });
    openDialog([
      h("h2", { text: T("Portal logins") }),
      h("p", { class: "muted", text: T("For videos you only see when logged in. Export the cookies of the portal as cookies.txt and load the file here. They are kept in the keyring behind the master password, are given only to the downloads of this program, and are never shown again.") }),
      h("p", { class: "muted" }, T("The browser extension of CryptBridge-v2 makes the cookies.txt with one click:"), " ",
        h("a", { href: EXTENSION, target: "_blank", rel: "noopener noreferrer", text: T("download it") })),
      list, file,
      h("div", { class: "dialog-buttons start" },
        h("button", { type: "button", class: "ghost", text: T("Choose cookies.txt"), onclick: () => file.click() }),
        h("button", { type: "button", class: "ghost", text: T("Save the pasted text"), onclick: () => save(paste.value) })),
      paste, errBox,
      h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "primary", onclick: closeDialog, text: T("Close") })),
    ]);
    show();
  }

  return { load, logins, err2text };
})();
