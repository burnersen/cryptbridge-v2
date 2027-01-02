// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// A vault as a drive: a drive letter on Windows (WinFsp), a folder on
// Linux (FUSE). The chip on the vault card and the dialog behind it.
"use strict";

const Drives = (() => {
  const { h, get, post, showError, toast, openDialog, closeDialog, busy } = UI;

  const field = (label, input, hint) => h("label", { class: "field" }, h("span", { text: label }), input, hint ? h("span", { class: "hint", text: hint }) : null);
  const buttons = (...b) => h("div", { class: "dialog-buttons" }, ...b);
  const cancel = (text) => h("button", { type: "button", class: "ghost", onclick: closeDialog, text: text || T("Cancel") });
  const option = (value, text, selected) => h("option", { value, selected: selected || undefined, text });

  // short shows "Z:" as it is and a long folder by its last part.
  const short = (point) => point.length > 24 && point.includes("/") ? "…/" + point.split("/").filter(Boolean).pop() : point;

  // The chip on the vault card: where the drive is, or a button to connect.
  function chip(v, onDone) {
    const open = (e) => { e.stopPropagation(); dialog(v, onDone); };
    if (v.drive) {
      return h("button", { type: "button", class: "drive-chip on", title: T("Connected as {point}.", { point: v.drive }), onclick: open },
        h("span", { class: "dot" }), h("span", { class: "point", text: short(v.drive) }));
    }
    if (v.driveState === "waiting") {
      return h("button", { type: "button", class: "drive-chip wait", title: T("Waiting for {path}.", { path: v.driveWaiting }), onclick: open },
        h("span", { class: "dot" }), h("span", { text: T("Waiting for its folder") }));
    }
    if (v.driveState === "reconnecting") {
      return h("button", { type: "button", class: "drive-chip wait", title: v.driveProblem ? T(v.driveProblem.msg, v.driveProblem.args) : "", onclick: open },
        h("span", { class: "dot" }), h("span", { text: v.driveTry ? T("Connecting again (attempt {n})", { n: v.driveTry + 1 }) : T("Connecting …") }));
    }
    if (v.driveProblem) {
      return h("button", { type: "button", class: "drive-chip bad", title: T(v.driveProblem.msg, v.driveProblem.args), onclick: open },
        h("span", { class: "dot" }), h("span", { text: T("Drive not connected") }));
    }
    return h("button", { type: "button", class: "drive-chip", onclick: open }, h("span", { text: T("Connect as drive") }));
  }

  // autoBox: "connect when the program starts", saved at once.
  function autoBox(v) {
    const box = h("input", { type: "checkbox", checked: v.autoConnect || undefined });
    box.addEventListener("change", async () => {
      try {
        await post("/api/drives/auto", { id: v.id, on: box.checked });
        v.autoConnect = box.checked;
      } catch (err) {
        box.checked = !box.checked;
        toast(T(err.msg, err.args), true);
      }
    });
    return h("label", { class: "check" }, box, h("span", { text: T("Connect when the program is unlocked") }));
  }

  async function dialog(v, onDone) {
    let st;
    try { st = await get("/api/drives"); } catch (err) { toast(T(err.msg, err.args), true); return; }
    const errBox = h("div", { class: "error-box", hidden: true });
    const title = h("h2", { text: T("Drive: {name}", { name: v.name }) });
    if (v.driveProblem && !v.drive) showError(errBox, v.driveProblem);
    if (v.driveProblem && otherFolder(v.driveProblem)) errBox.append(useFolderButton(v.id, () => { closeDialog(); onDone(); }));

    if (!v.drive && (v.driveState === "waiting" || v.driveState === "reconnecting")) {
      const stop = h("button", { type: "button", class: "ghost", text: T("Stop waiting") });
      stop.addEventListener("click", () => busy(stop, "", async () => {
        try {
          await post("/api/drives/disconnect", { id: v.id });
          closeDialog();
          onDone();
        } catch (err) { showError(errBox, err); }
      }));
      const text = v.driveState === "waiting"
        ? T("The folder {path} is not there. Plug in its stick or drive: the vault connects by itself, also later.", { path: v.driveWaiting })
        : T("The drive was lost or the cloud did not answer. It connects again by itself, with growing pauses (up to a minute).");
      openDialog([title, h("p", { class: "selectable", text }), autoBox(v), errBox, buttons(stop, cancel(T("Close")))]);
      return;
    }

    if (v.drive) {
      const off = h("button", { type: "button", class: "primary", text: T("Disconnect") });
      off.addEventListener("click", () => busy(off, T("Disconnecting …"), async () => {
        showError(errBox, null);
        try {
          await post("/api/drives/disconnect", { id: v.id });
          closeDialog();
          toast(T("Drive disconnected."));
          onDone();
        } catch (err) { showError(errBox, err); }
      }));
      openDialog([title,
        h("p", { class: "selectable", text: T("Connected as {point}.", { point: v.drive }) }),
        h("p", { class: "hint", text: T("Programs open the files of the vault there, like on a USB stick. The drive and this page show the same files and share one cache.") }),
        autoBox(v), errBox, buttons(cancel(T("Close")), off)]);
      return;
    }

    if (!st.support.ok) {
      missing(st, title, errBox, v, onDone);
      return;
    }

    let place;
    if (st.support.letters) {
      const letters = st.letters || [];
      const saved = (v.mount || "").replace(/:.*$/, "");
      const pick = letters.includes(saved) ? saved : letters[letters.length - 1];
      place = h("select", {}, letters.map((l) => option(l + ":", l + ":", l === pick)));
      if (!letters.length) showError(errBox, { msg: "No drive letter is free.", hint: "Disconnect a drive or a network drive, then try again." });
    } else {
      place = h("input", { type: "text", value: v.mount || "", spellcheck: "false" });
    }
    const connect = h("button", { type: "submit", class: "primary", text: T("Connect") });
    const form = h("form", { onsubmit: (e) => { e.preventDefault(); busy(connect, T("Connecting …"), async () => {
      showError(errBox, null);
      try {
        const res = await post("/api/drives/connect", { id: v.id, point: place.value.trim() });
        closeDialog();
        toast(res.point ? T("Connected as {point}.", { point: res.point }) : T("The folder of the vault is not there. The drive connects as soon as it comes."));
        onDone();
      } catch (err) { showError(errBox, err); }
    }); } },
      title,
      h("p", { class: "muted", text: T("Shows the vault as a drive, so that every program can open its files: decrypted on the fly, nothing decrypted is stored on the disk for long.") }),
      st.support.letters
        ? field(T("Drive letter"), place)
        : field(T("Folder"), place, T("An empty folder, or one that does not exist yet. It is made when the drive connects and goes again with it.")),
      autoBox(v), errBox, buttons(cancel(), connect));
    openDialog(form);
  }

  // What is missing for drives, and the way to get it.
  function missing(st, title, errBox, v, onDone) {
    const s = st.support;
    if (s.missing === "winfsp") {
      const install = h("button", { type: "button", class: "primary", text: T("Install WinFsp") });
      const wait = h("p", { class: "hint", hidden: true, text: T("Downloading WinFsp … Then Windows asks whether the installer may make changes: answer Yes and click through it.") });
      if (st.installing) { install.disabled = true; wait.hidden = false; }
      install.addEventListener("click", () => busy(install, T("Installing …"), async () => {
        showError(errBox, null);
        wait.hidden = false;
        try {
          const res = await post("/api/drives/winfsp", {});
          closeDialog();
          toast(res.restart ? T("WinFsp is installed. Windows wants a restart before drives work.") : T("WinFsp is installed."));
          if (!res.restart) dialog(v, onDone);
        } catch (err) { showError(errBox, err); }
        wait.hidden = true;
      }));
      openDialog([title,
        h("p", { text: T("Windows needs WinFsp to show a vault as a drive. WinFsp is free and open source, and many programs use it (rclone, SSHFS-Win). The program downloads the tested version 2.2 and checks it before it starts the installer.") }),
        wait, errBox, buttons(cancel(), install)]);
      return;
    }
    const text = s.missing === "fuse"
      ? T("Linux needs FUSE to show a vault as a drive. Install the package fuse3, for example with: sudo apt install fuse3")
      : T("This version of the program cannot connect drives.");
    openDialog([title, h("p", { class: "selectable", text }), errBox, buttons(cancel(T("Close")))]);
  }

  // otherFolder: the problem of a copy of the vault, or of a replaced folder.
  const otherFolder = (p) => p.msg === "This is not the folder the vault was last opened in." ||
    p.msg === "The folder {path} was moved or replaced while the vault was open.";

  // useFolderButton accepts the folder now at the vault's place, after a
  // second question.
  function useFolderButton(id, onDone) {
    const b = h("button", { type: "button", class: "ghost", text: T("Use this folder") });
    b.addEventListener("click", async () => {
      const ok = await UI.confirmDialog(T("Use this folder?"),
        T("From now on the vault is opened from the folder at this place. If it is a copy, the original is not changed any more by this program. The keys are checked as always."),
        T("Use this folder"));
      if (!ok) return;
      try {
        await post("/api/vaults/usefolder", { id });
        toast(T("The vault uses this folder now."));
        onDone();
      } catch (err) { toast(T(err.msg, err.args), true); }
    });
    return h("div", { class: "row" }, b);
  }

  // waiting tells whether a drive that connects by itself is not there yet.
  const waiting = (vaults) => vaults.some((v) => v.driveState === "waiting" || v.driveState === "reconnecting" ||
    (v.autoConnect && !v.drive && !v.driveProblem));

  return { chip, dialog, waiting, useFolderButton };
})();
