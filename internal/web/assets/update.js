// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// The update, only on a click (Menu > Updates): the program never looks by
// itself. "Look for updates" asks for the newest release; "Install" loads
// it, checks it, keeps the old version and starts the new one; "Bring back
// the version before" swaps the two again. A server's program is updated
// by its setup, so there the window only says what is new.
"use strict";

const Update = (() => {
  const { h, get, post, openDialog, closeDialog, showError, busy } = UI;
  const releases = "https://github.com/burnersen/cryptbridge-v2/releases/latest";

  function open() {
    const errBox = h("p", { class: "error", hidden: true });
    const result = h("p", { hidden: true });
    const how = h("p", { class: "muted", hidden: true });
    const look = h("button", { type: "submit", text: T("Look for updates") });
    const install = h("button", { type: "button", hidden: true });
    const back = h("button", { type: "button", class: "link", hidden: true, text: T("Bring back the version before") });
    const have = h("p", { class: "muted" });
    let way = "hand";

    function say(text) { result.textContent = text; result.hidden = false; }

    // The program ends and the new one starts: wait until it answers, then
    // load the page anew (it asks for the master password again).
    function comeBack() {
      look.hidden = install.hidden = back.hidden = true;
      how.hidden = true;
      const timer = setInterval(async () => {
        try { await get("/api/update"); } catch (err) { return; }
        clearInterval(timer);
        location.reload();
      }, 2000);
    }

    async function change(button, path, working, done) {
      showError(errBox, null);
      let timer = null;
      try {
        await busy(button, working, async () => {
          timer = setInterval(async () => {
            try {
              const st = await get("/api/update");
              if (st.busy && st.share > 0) button.textContent = working + " " + Math.round(st.share * 100) + " %";
            } catch (err) { /* the next round asks again */ }
          }, 1000);
          await post(path, {});
        });
        say(done);
        comeBack();
      } catch (err) { showError(errBox, err); } finally { clearInterval(timer); }
    }

    install.addEventListener("click", () => change(install, "/api/update/install", T("Loading the new version…"),
      T("The new version starts. The page comes back by itself and asks for the master password again.")));
    back.addEventListener("click", () => change(back, "/api/update/back", T("One moment…"),
      T("The version before starts. The page comes back by itself and asks for the master password again.")));

    const form = h("form", { onsubmit: async (ev) => {
      ev.preventDefault();
      showError(errBox, null);
      install.hidden = how.hidden = true;
      try {
        const r = await busy(look, T("Looking…"), () => post("/api/update/check", {}));
        way = r.way;
        if (r.state === "newest") return say(T("You have the newest version ({version}).", { version: r.latest }));
        if (r.state === "noversion") return say(T("This build has no version number, so it is not updated. The newest release is {version}.", { version: r.latest }));
        say(T("Version {version} is available.", { version: r.latest }));
        if (way === "self") {
          install.textContent = T("Install version {version}", { version: r.latest });
          install.hidden = false;
          how.textContent = T("The download is checked against the checksums of the release, the old version is kept. Vaults close for the restart; nothing may be running.");
        } else if (way === "setup") {
          how.textContent = T("On a server the setup updates the program. In its terminal: sudo cryptbridge-v2-setup update");
        } else {
          how.replaceChildren(T("This copy of the program cannot replace its own file. Download the new version and put it in place of the old one:") + " ",
            h("a", { href: releases, target: "_blank", rel: "noopener", text: T("the releases page") }));
        }
        how.hidden = false;
      } catch (err) { showError(errBox, err); }
    } },
    h("h2", { text: T("Updates") }),
    have,
    h("p", { class: "muted", text: T("The program never looks for updates by itself. It asks only when you click here.") }),
    result, how, errBox,
    h("div", { class: "dialog-buttons" }, back, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Close") }), install, look));
    openDialog(form);
    get("/api/update").then((st) => {
      have.textContent = T("You have version {version}.", { version: st.version });
      way = st.way;
      back.hidden = !(st.backup && st.way === "self");
    }).catch((err) => showError(errBox, err));
  }

  return { open };
})();
