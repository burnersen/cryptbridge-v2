// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The update, only on a click (Menu > Updates): the program never looks by
// itself. "Look for updates" asks for the newest release; "Install" loads
// it, checks it, keeps the old version and starts the new one; "Bring back
// the version before" swaps the two again. On a server the program asks
// its setup to do the same (way "helper"); a server set up before that
// only says what is new and names the command for its terminal.
"use strict";

const Update = (() => {
  const { h, get, post, openDialog, closeDialog, showError, busy } = UI;
  const releases = "https://github.com/burnersen/CryptCentral/releases/latest";
  // An older setup script does not renew itself: the new program once, by
  // hand; it carries the new setup and installs itself (setupscript.go).
  const setupCommand = "curl -fsSLo cryptcentral " + releases + "/download/cryptcentral-linux-$(uname -m) && chmod +x cryptcentral && ./cryptcentral setup update";

  function open() {
    const errBox = h("p", { class: "error", hidden: true });
    const result = h("p", { hidden: true });
    const how = h("p", { class: "muted", hidden: true });
    const look = h("button", { type: "submit", text: T("Look for updates") });
    const install = h("button", { type: "button", hidden: true });
    const back = h("button", { type: "button", class: "link", hidden: true, text: T("Bring back the version before") });
    const have = h("p", { class: "muted" });
    const go = h("button", { type: "button", class: "ghost danger-text", hidden: true, text: T("Go on anyway") });
    let way = "hand";
    let started = ""; // tells this run of the program from the next

    function say(text) { result.textContent = text; result.hidden = false; }

    // The program ends and the new one starts: wait until it answers, then
    // load the page anew (it asks for the master password again).
    // On a server the setup loads and checks first, so the program of now
    // answers a while longer: only another run of the program is the new
    // one. If the setup gives up, it says why.
    function comeBack() {
      look.hidden = install.hidden = back.hidden = true;
      how.hidden = true;
      const since = Date.now();
      const stop = (err) => { clearInterval(timer); result.hidden = true; look.hidden = false; showError(errBox, err); };
      const timer = setInterval(async () => {
        let st;
        try { st = await get("/api/update"); } catch (err) { return; }
        if (st.failed) { stop({ msg: "The update did not work. The version of before runs on.", hint: st.failed === "unknown" ? "On the server, the log of the setup has the details: /var/log/cryptcentral-setup.log" : st.failed }); return; }
        if (st.started !== started) { clearInterval(timer); location.reload(); return; }
        if (Date.now() - since > 15 * 60 * 1000) stop({ msg: "The update takes longer than it should.", hint: "On the server, the log of the setup has the details: /var/log/cryptcentral-setup.log" });
      }, 2000);
    }

    async function change(button, path, working, done, anyway) {
      showError(errBox, null);
      go.hidden = true;
      let timer = null;
      try {
        await busy(button, working, async () => {
          timer = setInterval(async () => {
            try {
              const st = await get("/api/update");
              if (st.busy && st.share > 0) button.textContent = working + " " + Math.round(st.share * 100) + " %";
            } catch (err) { /* the next round asks again */ }
          }, 1000);
          await post(path, { anyway: !!anyway });
        });
        say(done);
        comeBack();
      } catch (err) {
        showError(errBox, err);
        if (err.args && err.args.anyway) { // something runs: the user decides
          go.hidden = false;
          go.onclick = () => change(button, path, working, done, true);
        }
      } finally { clearInterval(timer); }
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
        if (way === "self" || way === "helper") {
          install.textContent = T("Install version {version}", { version: r.latest });
          install.hidden = false;
          how.textContent = T("The download is checked against the checksums of the release, the old version is kept. Vaults close for the restart; files from a drive go on uploading afterwards.");
        } else if (way === "setup") {
          how.textContent = T("This server was set up before updates from the page. Once, in its terminal: {command}. After that, this window installs them.", { command: setupCommand });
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
    result, how, errBox, go,
    h("h3", { text: T("Something does not work?") }),
    h("p", { class: "muted", text: T("A problem report shows the developer what the program was doing: the version, the end of the log and what each of its parts waits for. Names of files, folders, clouds and accounts, addresses and paths are taken out. Read it, then attach it to an issue on GitHub. The program sends nothing by itself.") }),
    h("p", {}, h("a", { class: "ghost", href: "/api/report", download: "", text: T("Save a problem report") })),
    h("div", { class: "dialog-buttons" }, back, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Close") }), install, look));
    openDialog(form);
    get("/api/update").then((st) => {
      have.textContent = T("You have version {version}.", { version: st.version });
      way = st.way;
      started = st.started;
      back.hidden = !(st.backup && (st.way === "self" || st.way === "helper"));
    }).catch((err) => showError(errBox, err));
  }

  return { open };
})();
