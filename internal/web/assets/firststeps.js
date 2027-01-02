// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The card "First steps" on the owner's start page (0.32): a new user sees
// what to do first. Without a vault it asks where the vault is and opens
// the dialog that exists for it; with one it is a short list that ticks
// itself off (emergency sheet, own cloud app, drive, other devices). The
// X closes it for good, the menu brings it back (firststeps.go).
"use strict";

const FirstSteps = (() => {
  const { h, get, post, openDialog, closeDialog, toast } = UI;

  // where asks where the vault is or shall go, then opens the dialog.
  function where(mode, remotes, done) {
    const creating = mode === "create";
    const choice = (title, hint, onclick) => h("button", { type: "button", class: "choice", onclick },
      h("strong", { text: title }), h("span", { class: "hint", text: hint }));
    const add = (w) => { closeDialog(); Dialogs.addVault(done, mode, w); };
    openDialog([
      h("h2", { text: creating ? T("Where shall the new vault go?") : T("Where is your vault?") }),
      h("div", { class: "choices" },
        choice(T("On this computer or a USB stick"), T("A folder on a disk of this computer."), () => add("local")),
        choice(T("In the folder of a cloud app"), T("pCloud Drive, MEGA, Google Drive for desktop, Dropbox or OneDrive: the app keeps the folder in sync, you choose it like a folder on this computer."), () => add("local")),
        choice(T("Directly in a cloud"), remotes.length
          ? T("Without a cloud app, through a cloud connection you already have.")
          : T("Without a cloud app. First you connect the cloud once. Google Drive needs your own Google app (about 15 minutes, the guide shows every step); pCloud and Dropbox work at once, your own app is recommended."),
        () => { if (remotes.length) add("remote"); else { closeDialog(); Dialogs.newRemote(); } })),
      h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", text: T("Cancel"), onclick: closeDialog })),
    ]);
  }

  // A line of the list: done or not, what, why, and a button.
  function step(done, title, why, button, optional) {
    return h("li", { class: done ? "done" : "" },
      h("span", { class: "tick", "aria-hidden": "true", text: done ? "✓" : "" }),
      h("span", { class: "grow" },
        h("span", {}, h("strong", { text: title }), optional ? h("span", { class: "muted", text: " " + T("(optional)") }) : null),
        done ? null : h("span", { class: "hint", text: why })),
      done ? null : button);
  }

  const button = (text, onclick) => h("button", { type: "button", class: "ghost", text, onclick });

  // show fills box for the owner and reports whether the card shows.
  // vaults are those of the start page, refresh draws the page again.
  async function show(box, vaults, refresh, service) {
    let st, remotes = [], first = { found: false };
    try {
      [st, remotes, first] = await Promise.all([get("/api/firststeps"), get("/api/remotes").then((r) => r.remotes),
        vaults.length ? Promise.resolve({ found: false }) : get("/api/import/first").catch(() => ({ found: false }))]);
    } catch (err) { box.hidden = true; return false; }
    if (st.hidden) { box.hidden = true; return false; }
    const hide = h("button", { type: "button", class: "drop", "aria-label": T("Close"), title: T("Close: the menu brings it back under First steps"), text: "×", onclick: async () => {
      try { await post("/api/firststeps", { hidden: true }); } catch (err) { toast(T(err.msg, err.args), true); }
      refresh();
    } });

    if (!vaults.length) {
      box.replaceChildren(h("div", { class: "card first-steps" }, hide,
        h("h2", { text: T("Welcome to CryptCentral") }),
        h("p", { class: "muted", text: T("It opens your encrypted vaults (rclone crypt, as the first CryptBridge made them) from a folder or straight from a cloud, here in the browser and as a drive. Start with your first vault:") }),
        remotes.length ? h("p", { class: "note", text: T("Your cloud is connected. Now add the vault in it: choose \"Directly in a cloud\".") }) : null,
        h("div", { class: "first-buttons" },
          h("button", { type: "button", class: "primary big", text: T("I already have a vault"), onclick: () => where("add", remotes, refresh) }),
          h("button", { type: "button", class: "ghost big", text: T("Create a new vault"), onclick: () => where("create", remotes, refresh) }),
          first.found ? h("button", { type: "button", class: "ghost big", text: T("From the first CryptBridge"), onclick: () => Dialogs.importFirst(first) }) : null),
        h("p", { class: "hint", text: T("Your keys stay on this computer, in the keyring that the master password locks. Nothing is written into a folder that already holds files.") })));
      box.hidden = false;
      return true;
    }

    const apps = remotes.filter((r) => r.app === "optional" || r.app === "required");
    const ownApps = apps.every((r) => r.ownApp && r.signedInWithOwnApp);
    const drive = vaults.some((v) => v.drive);
    const others = st.accounts > 0;
    const steps = [
      step(true, T("Add a vault"), "", null),
      step(st.sheet, T("Keep the emergency sheet"),
        T("Password and salt on paper, and the rescue file. Without them nobody can open the vault again, not even you. Every vault has it under ⋯."),
        button(T("Show it"), () => Dialogs.sheetAsk(vaults[0]))),
    ];
    if (apps.length) {
      steps.push(step(ownApps, T("Use your own cloud app"),
        T("Your cloud works with rclone's shared access, which others can get blocked for hours. Your own app has only advantages: no blocks of others, no shared limits. The guide shows every step."),
        button(T("Cloud connections"), Dialogs.clouds), !apps.some((r) => r.app === "required")));
    }
    if (!service) {
      steps.push(step(drive, T("Connect a vault as a drive"),
        T("Then every program opens and saves your files as on a normal disk. The button is on the card of the vault."), null, true));
    }
    steps.push(step(others, T("Watch on other devices"),
      T("Phone, tablet or TV (for example Infuse): every person gets an account and sees only the folders you tick."),
      button(T("Accounts"), Dialogs.accounts), true));
    const all = st.sheet && (!apps.length || ownApps) && (service || drive) && others;
    box.replaceChildren(h("div", { class: "card first-steps" }, hide,
      h("h2", { text: all ? T("All set") : T("First steps") }),
      all ? h("p", { class: "muted", text: T("Everything is done. Close this card with ×.") }) : null,
      h("ul", { class: "steps-list" }, ...steps)));
    box.hidden = false;
    return true;
  }

  // reopen: the menu entry. The card comes back on the start page.
  async function reopen(refresh) {
    try { await post("/api/firststeps", { hidden: false }); } catch (err) { toast(T(err.msg, err.args), true); return; }
    refresh();
  }

  return { show, reopen };
})();
