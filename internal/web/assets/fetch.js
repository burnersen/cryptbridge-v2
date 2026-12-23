// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// Loading videos from the internet into a folder, as in vault-player:
// the dialog for addresses with a look at what is there, and the portal logins (the cookies of a
// cookies.txt, kept in the keyring, which the program gives to its
// downloads). The program does the loading and checks the file
// (internal/server/fetch.go); this page only asks. The job runs on with
// the page closed; the panel "Transfers" shows it.
"use strict";

const Fetch = (() => {
  const { h, get, post, toast, openDialog, closeDialog, busy, showError, date } = UI;
  const EXTENSION = "https://github.com/burnersen/cryptbridge-v2/releases/latest";
  const err2text = (err) => T(err.msg || "Something went wrong.", err.args);

  // load asks for addresses, shows what is there (title, length, size, the
  // videos of a playlist) and starts one job for all that is ticked. The
  // look is a help, not a condition: an address that could not be looked at
  // can be ticked and loaded all the same.
  const LOOK_AFTER = 600; // ms without typing
  function load(vault, path) {
    const text = h("textarea", { class: "fetch-text", rows: "3", placeholder: "https://", autocomplete: "off", autocapitalize: "off", spellcheck: "false" });
    const name = h("input", { type: "text", maxlength: "200", autocomplete: "off", placeholder: T("as the site names it") });
    const nameField = h("label", { class: "field" }, h("span", { text: T("File name (optional)") }), name);
    const quality = h("select", {},
      h("option", { value: "everywhere", text: T("Plays on every device (YouTube up to 1080p)") }),
      h("option", { value: "best", text: T("Best quality up to 4K (for newer devices)") }));
    quality.value = UI.recall("fetchQuality", ["everywhere", "best"], "everywhere");
    const list = h("div", { class: "fetch-list", hidden: true });
    const errBox = h("div", { class: "error-box", hidden: true });
    const go = h("button", { type: "submit", class: "primary", text: T("Load") });
    let sources = []; // { url, list, wait (a promise while it looks), found, err, picked }
    let timer = 0, open = true;

    const picks = () => sources.flatMap((s) => (s.found ? s.found.videos.filter((v, i) => s.picked.has(i)) : s.picked.has(0) ? [{ url: s.url }] : []));

    function look(s) {
      const wait = post("/api/files/fetch/look", { url: s.url, quality: quality.value, list: s.list }).then((found) => {
        if (s.wait !== wait) return; // asked again since
        const same = s.found && s.found.list === found.list && s.found.videos.length === found.videos.length;
        Object.assign(s, { found, err: null });
        if (!same) s.picked = new Set(found.videos.keys());
      }, (err) => {
        if (s.wait !== wait) return;
        Object.assign(s, { found: null, err, picked: new Set() });
      }).then(() => {
        if (s.wait !== wait) return;
        s.wait = null;
        if (open) show();
      });
      s.wait = wait;
    }

    // read takes the addresses from the field; the ones known keep their look.
    function read() {
      clearTimeout(timer);
      const urls = [...new Set(text.value.split(/\s+/).filter((u) => /^https?:\/\/[^\s/]+/i.test(u)))];
      sources = urls.map((url) => sources.find((s) => s.url === url) || { url, list: false, wait: null, found: null, err: null, picked: new Set([0]) });
      sources.filter((s) => !s.wait && !s.found && !s.err).forEach(look);
      show();
    }

    const details = (v) => [v.live ? T("live, is recorded") : "", v.length ? UI.clock(v.length) : "", v.height ? v.height + "p" : "", v.size ? UI.size(v.size) : ""].filter(Boolean).join(" · ");
    function row(s, i, title, small) {
      const box = h("input", { type: "checkbox", checked: s.picked.has(i) });
      box.addEventListener("change", () => { if (box.checked) s.picked.add(i); else s.picked.delete(i); count(s); });
      return h("label", { class: "fetch-row" }, box, h("span", { class: "fetch-title", text: title }), small ? h("small", { class: "muted", text: small }) : null);
    }

    function block(s) {
      if (s.wait && !s.found) return h("div", { class: "fetch-source" }, h("p", { class: "muted", text: T("Looking at {url} …", { url: s.url }) }));
      if (s.err) return h("div", { class: "fetch-source" }, row(s, 0, s.url, T("Load it all the same")), h("p", { class: "bad-text", text: err2text(s.err) }), s.err.hint ? h("p", { class: "muted", text: T(s.err.hint, s.err.args) }) : null);
      const f = s.found;
      if (!f.list) {
        return h("div", { class: "fetch-source" }, row(s, 0, f.videos[0].title, details(f.videos[0])),
          f.inList ? h("button", { type: "button", class: "link", disabled: !!s.wait, text: T("Show the whole playlist"), onclick: () => { s.list = true; look(s); show(); } }) : null);
      }
      const all = h("input", { type: "checkbox" });
      s.all = all;
      s.head = h("small", { class: "muted" });
      all.addEventListener("change", () => { s.picked = new Set(all.checked ? f.videos.keys() : []); show(); });
      return h("div", { class: "fetch-source" },
        h("label", { class: "fetch-row fetch-head" }, all, h("strong", { class: "fetch-title", text: f.title || s.url }), s.head),
        f.count > f.videos.length ? h("p", { class: "muted", text: T("Only the first {n} of {count} videos are shown.", { n: f.videos.length, count: f.count }) }) : null,
        h("div", { class: "fetch-videos" }, f.videos.map((v, i) => row(s, i, v.title, details(v)))));
    }

    // count brings the numbers up to date without drawing the lists anew.
    function count() {
      for (const s of sources) {
        if (!s.found || !s.found.list || !s.all) continue;
        const n = s.found.videos.length;
        s.all.checked = s.picked.size === n;
        s.all.indeterminate = s.picked.size > 0 && s.picked.size < n;
        s.head.textContent = T("{n} of {count} chosen", { n: s.picked.size, count: n });
      }
      const n = picks().length;
      go.textContent = n > 1 ? T("Load {n} videos", { n }) : T("Load");
      nameField.hidden = n > 1;
    }

    function show() {
      const at = [...list.querySelectorAll(".fetch-videos")].map((e) => e.scrollTop);
      list.replaceChildren(...sources.map(block));
      list.querySelectorAll(".fetch-videos").forEach((e, i) => { e.scrollTop = at[i] || 0; });
      list.hidden = !sources.length;
      count();
    }

    text.addEventListener("input", () => { clearTimeout(timer); timer = setTimeout(read, LOOK_AFTER); });
    quality.addEventListener("change", () => {
      UI.remember("fetchQuality", quality.value);
      // The size and the lines of the picture depend on it.
      sources.filter((s) => s.wait || (s.found && !s.found.list && (s.found.videos[0].length || s.found.videos[0].height))).forEach(look);
      show();
    });

    const form = h("form", { class: "fetch-form", onsubmit: async (ev) => {
      ev.preventDefault();
      showError(errBox, null);
      read();
      if (!sources.length) {
        showError(errBox, { msg: "This is not an address that can be loaded.", hint: "Paste an address that starts with https:// or http://." });
        text.focus();
        return;
      }
      const seen = new Set(sources.filter((s) => s.found || s.err));
      await busy(go, T("Looking …"), async () => {
        while (open && sources.some((s) => s.wait)) await Promise.all(sources.map((s) => s.wait));
      });
      count();
      if (!open) return;
      // A playlist or an error nobody has seen yet: first look, then load.
      if (sources.some((s) => !seen.has(s) && (s.err || s.found.list))) return;
      const videos = picks().map((v) => ({ url: v.url, item: v.item || 0, title: v.title || "", name: "" }));
      if (!videos.length) {
        showError(errBox, { msg: "No video is chosen.", hint: "Tick at least one." });
        return;
      }
      if (videos.length === 1) videos[0].name = name.value.trim();
      await busy(go, null, async () => {
        try {
          await Files.startJob("/api/files/fetch", { vault, path, quality: quality.value, videos });
          closeDialog();
          toast(videos.length > 1 ? T("Loading {n} videos, one after the other. It goes on with the page closed.", { n: videos.length }) : T("Loading the video. It goes on with the page closed."));
        } catch (err) { showError(errBox, err); }
      });
    } }, h("h2", { text: T("Load from the internet") }),
    h("label", { class: "field" }, h("span", { text: T("Addresses of videos, of their pages or of a playlist, one per line") }), text),
    list,
    h("label", { class: "field" }, h("span", { text: T("Quality") }), quality),
    nameField,
    h("p", { class: "muted", text: T("For the pages of video portals the program uses yt-dlp, which it downloads and keeps up to date itself, only with its valid signature. Only a video of at least 5 MB reaches the folder; if loading fails, nothing is left behind.") }),
    errBox,
    h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Cancel") }), go));
    openDialog(form, () => { open = false; clearTimeout(timer); });
    text.focus();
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

  // jobLines is what the panel shows of a job beside its step: which of
  // several videos it is, and what did not load.
  function jobLines(j) {
    const l = j.live || {}, out = [];
    if (j.state === "running" && l.of > 1) out.push(h("small", { class: "muted fetch-which", "data-k": "which", text: T("Video {file} of {files}", { file: l.n, files: l.of }) }));
    if (j.state === "running" && l.live) {
      out.push(h("small", { class: "muted fetch-which", "data-k": "live", text: T("A live stream is recorded until it ends, for 12 hours at most. You can end it whenever you like, what is there is kept.") }),
        h("button", { type: "button", class: "ghost fetch-finish", "data-k": "finish", "data-act": "finish-job", "data-id": j.id, text: T("End and keep") }));
    }
    for (const [i, g] of (l.gaps || []).entries()) {
      out.push(h("small", { class: "muted fetch-which", "data-k": "gap" + i, text: g.parts === 1 ? T("{title}: one part is missing on the site's server. The picture may jump there.", { title: g.title }) :
        T("{title}: {n} parts are missing on the site's server. The picture may jump there.", { title: g.title, n: g.parts }) }));
    }
    if ((l.failed || []).length) {
      out.push(h("ul", { class: "shrink-done fetch-failed", "data-k": "failed" }, l.failed.map((f, i) => h("li", { "data-k": "f" + i },
        h("span", { text: f.title }), h("small", { class: "bad-text", text: err2text(f) })))));
    }
    return out;
  }

  // pace: " · 5.2 MB/s · 1:20 left" while a video loads, " · 12:30 · 210 MB"
  // while a live stream is recorded.
  function pace(j) {
    const l = j.live || {};
    if (j.step === "load" && l.live) return " · " + UI.clock(l.live) + " · " + UI.size(l.bytes || 0);
    if (j.step !== "load" || !l.speed) return "";
    return " · " + UI.size(l.speed) + "/s" + (l.left > 0 ? " · " + T("{time} left", { time: UI.clock(l.left) }) : "");
  }

  return { load, logins, err2text, jobLines, pace };
})();
