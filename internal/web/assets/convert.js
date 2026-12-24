// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// "MP4 in one click", as in vault-player: a film that a browser cannot
// play (MKV, AVI, AC-3 or DTS sound) becomes an MP4 next to it. The
// picture stays as it is, without loss; sound the browsers cannot play
// becomes AAC. The program does it with FFmpeg (internal/ffmpeg), which
// it downloads the first time after asking here. The job runs on in the
// program with the page closed; the panel "Transfers" shows it.
"use strict";

const Convert = (() => {
  const { h, get, toast, openDialog, closeDialog, busy, size, showError } = UI;
  const err2text = (err) => T(err.msg || "Something went wrong.", err.args);

  const MP4 = /\.(mp4|m4v)$/i;
  const mp4Name = (name) => name.replace(/\.[^.]+$/, "") + ".mp4";

  // useful says whether to offer it for entry: a film that is not an MP4
  // already, or one whose sound this browser cannot play (check, from
  // PlayCheck.judge). Only who may change files gets it.
  function useful(entry, check) {
    if (!UI.mode.change || entry.kind !== "video") return false;
    return !MP4.test(entry.name) || !!(check && (check.soundBad || check.markBad || check.elsewhere || check.orderLost));
  }

  // start asks, then starts the job. done runs once the job is there.
  async function start(vault, entry, done) {
    let ff;
    try { ff = await get("/api/ffmpeg"); } catch (err) { toast(err2text(err), true); return; }
    if (!ff.available) { toast(T("There is no FFmpeg for this computer."), true); return; }
    // The sound (0.29): every track becomes AAC, the most compatible
    // sound of an MP4; with more than two channels the user chooses 5.1,
    // stereo or both (0.29.10: stereo first, the 5.1 tracks after it).
    let surround = true;
    try {
      const film = await UI.post("/api/probe", { vault, path: entry.path });
      if (film.known) surround = film.streams.some((s) => s.type === "audio" && s.channels > 2);
    } catch (err) { /* unknown: offer all three */ }
    const soundChoice = (value, label, checked) => {
      const input = h("input", { type: "radio", name: "cvsound", value, checked });
      return h("label", { class: "check" }, input, h("span", { text: label }));
    };
    const sounds = surround ? h("fieldset", { class: "cvsound" }, h("legend", { text: T("Sound") }),
      soundChoice("both", T("AAC 5.1 and AAC stereo (recommended: plays on every player)"), true),
      soundChoice("surround", T("AAC 5.1 only"), false),
      soundChoice("stereo", T("AAC stereo only"), false)) : null;
    const trash = h("input", { type: "checkbox" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const go = h("button", { type: "submit", class: "primary", text: T("Convert") });
    const lines = [
      h("p", { text: T("The picture stays as it is, without loss. The sound becomes AAC, which every player plays, text subtitles stay. The MP4 goes next to the original as {name}.", { name: mp4Name(entry.name) }) }),
    ];
    if (sounds) lines.push(sounds);
    if (!ff.installed) {
      lines.push(h("p", { class: "muted", text: T("For this the program downloads FFmpeg once ({size}).", { size: size(ff.size) }) }));
    }
    const form = h("form", { onsubmit: async (ev) => {
      ev.preventDefault();
      await busy(go, null, async () => {
        showError(errBox, null);
        try {
          await Files.startJob("/api/files/mp4", { vault, path: entry.path, trash: trash.checked,
            sound: sounds ? sounds.querySelector("input:checked").value : "stereo" });
          closeDialog();
          toast(T("Converting. It goes on with the page closed."));
          if (done) done();
        } catch (err) { showError(errBox, err); }
      });
    } }, h("h2", { text: T("Convert to MP4") }), ...lines,
    h("label", { class: "check" }, trash, h("span", { text: T("Delete the original once the MP4 is there") })), errBox,
    h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Cancel") }), go));
    openDialog(form);
    go.focus();
  }

  // button is a button that offers it, for the viewer.
  function button(vault, entry, text) {
    return h("button", { type: "button", class: "link", text: text || T("Convert to MP4"), onclick: () => start(vault, entry) });
  }

  return { useful, start, button };
})();
