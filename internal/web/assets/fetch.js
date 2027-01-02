// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Loading videos from the internet into a folder, as in vault-player:
// the dialog for addresses with a look at what is there (qualities, sizes,
// whether it loads), and the portal logins (cookies in whatever form they
// were copied, kept in the keyring, and Firefox's), which the program gives
// to its downloads. The program does the loading and checks the file
// (internal/server/fetch.go, downloads.go); this page only asks. The job runs
// on with the page closed and after a restart; the panel "Transfers" shows
// it, with a break, the next try and the way to the logins.
"use strict";

const Fetch = (() => {
  const { h, get, post, toast, openDialog, closeDialog, busy, showError, date } = UI;
  const EXTENSION = "https://github.com/burnersen/CryptCentral/releases/latest";
  const err2text = (err) => T(err.msg || "Something went wrong.", err.args);

  // load asks for addresses, shows what is there (title, length, size, the
  // videos of a playlist) and starts one job for all that is ticked. The
  // look is a help, not a condition: an address that could not be looked at
  // can be ticked and loaded all the same.
  const LOOK_AFTER = 600; // ms without typing
  const LINES = [2160, 1440, 1080, 720, 480]; // to choose from while the site's own are not known
  const LEAST = 1024 * 1024, LEAST_SOUND = 100 * 1024; // fetchMin, fetchMinSound in fetch.go
  const isSound = (q) => q === "sound" || q === "mp3";
  function load(vault, path) {
    const text = h("textarea", { class: "fetch-text", rows: "3", placeholder: "https://", autocomplete: "off", autocapitalize: "off", spellcheck: "false" });
    const name = h("input", { type: "text", maxlength: "200", autocomplete: "off", placeholder: T("as the site names it") });
    const nameField = h("label", { class: "field" }, h("span", { text: T("File name (optional)") }), name);
    const quality = h("select", {});
    let wanted = UI.recall("fetchQuality", ["everywhere", "best", "sound", "mp3", ...LINES.map(String)], "everywhere");
    const clean = h("input", { type: "checkbox", checked: UI.recall("fetchClean", ["1", ""], "") === "1" });
    const subs = h("select", {}, [["", T("None")], ["de", T("German")], ["en", T("English")], ["de,en", T("German and English")], ["all", T("All languages")]].map(([value, label]) => h("option", { value, text: label })));
    subs.value = UI.recall("fetchSubs", ["", "de", "en", "de,en", "all"], "");
    const auto = h("input", { type: "checkbox", checked: UI.recall("fetchAutoSubs", ["1", ""], "") === "1" });
    const sheet = h("input", { type: "checkbox", checked: UI.recall("fetchOverview", ["1", ""], "") === "1" });
    const sheetField = h("label", { class: "check" }, sheet, h("span", { text: T("Make an overview, pictures of the whole film") }));
    const cleanField = h("label", { class: "check" }, clean, h("span", { text: T("Give it a clean name") }));
    const subsField = h("label", { class: "field" }, h("span", { text: T("Subtitles, as SRT files beside the video") }), subs);
    const autoField = h("label", { class: "check" }, auto, h("span", { text: T("Also those the site writes or translates by itself") }));
    // extras shows only what fits the choice above it.
    function extras() {
      subsField.hidden = sheetField.hidden = isSound(wanted);
      autoField.hidden = subsField.hidden || !subs.value || subs.value === "all";
    }
    clean.addEventListener("change", () => UI.remember("fetchClean", clean.checked ? "1" : ""));
    sheet.addEventListener("change", () => UI.remember("fetchOverview", sheet.checked ? "1" : ""));
    subs.addEventListener("change", () => { UI.remember("fetchSubs", subs.value); extras(); });
    auto.addEventListener("change", () => UI.remember("fetchAutoSubs", auto.checked ? "1" : ""));
    const list = h("div", { class: "fetch-list", hidden: true });
    const errBox = h("div", { class: "error-box", hidden: true });
    const go = h("button", { type: "submit", class: "primary", text: T("Load") });
    // { url, list, wait (a promise while it looks), found, forQuality, err, picked,
    //   check ({ state, msg, hint, args }; state "" while it checks), stop (ends the check) }
    let sources = [];
    let timer = 0, open = true;

    const picks = () => sources.flatMap((s) => (s.found ? s.found.videos.filter((v, i) => s.picked.has(i)) : s.picked.has(0) ? [{ url: s.url }] : []));

    function endCheck(s) {
      if (s.stop) s.stop.abort();
      s.stop = null;
      s.check = null;
    }

    // check asks whether the one video at s really loads. Loading never waits for it.
    function check(s) {
      endCheck(s);
      if (!open || !s.found || s.found.list) return;
      const v = s.found.videos[0];
      if (v.file) { // the look had the file itself on the line
        s.check = v.size && v.size < (isSound(wanted) ? LEAST_SOUND : LEAST) ? { state: "no", msg: "The file is so small that it cannot be the video." } : { state: "yes" };
        return;
      }
      const stop = s.stop = new AbortController();
      s.check = { state: "" };
      post("/api/files/fetch/check", { url: v.url, item: v.item || 0, quality: wanted }, stop.signal).catch(() => null).then((answer) => {
        if (s.stop !== stop) return; // ended, or asked again since
        s.stop = null;
        s.check = answer; // no answer: nothing is said
        if (open) show();
      });
    }

    function look(s) {
      endCheck(s);
      const forQuality = wanted;
      const wait = post("/api/files/fetch/look", { url: s.url, quality: forQuality, list: s.list }).then((found) => {
        if (s.wait !== wait) return; // asked again since
        const same = s.found && s.found.list === found.list && s.found.videos.length === found.videos.length;
        Object.assign(s, { found, forQuality, err: null });
        if (!same) s.picked = new Set(found.videos.keys());
      }, (err) => {
        if (s.wait !== wait) return;
        Object.assign(s, { found: null, err, picked: new Set() });
      }).then(() => {
        if (s.wait !== wait) return;
        s.wait = null;
        check(s);
        if (open) show();
      });
      s.wait = wait;
    }

    // read takes the addresses from the field; the ones known keep their look.
    function read() {
      clearTimeout(timer);
      const urls = [...new Set(text.value.split(/\s+/).filter((u) => /^https?:\/\/[^\s/]+/i.test(u)))];
      sources.filter((s) => !urls.includes(s.url)).forEach(endCheck);
      sources = urls.map((url) => sources.find((s) => s.url === url) || { url, list: false, wait: null, found: null, err: null, picked: new Set([0]) });
      sources.filter((s) => !s.wait && !s.found && !s.err).forEach(look);
      show();
    }

    // chosen is the quality of v that is loaded: the largest up to the lines
    // asked for, as yt-dlp takes it. null: only a look can tell.
    function chosen(v) {
      const all = v.qualities || [], n = Number(wanted);
      return n && all.length ? all.find((q) => q.lines <= n) || all[all.length - 1] : null;
    }
    function details(v) {
      const q = isSound(wanted) ? {} : chosen(v) || { lines: v.height, size: v.size };
      return [v.live ? T("live, is recorded") : "", v.length ? UI.clock(v.length) : "", q.lines ? q.lines + "p" : "", q.size ? UI.size(q.size) : ""].filter(Boolean).join(" · ");
    }

    // choices fills the list of qualities: those of the one video that is
    // chosen, with their sizes, else those of all that are known.
    function choices() {
      const known = picks().map((v) => v.qualities || []).filter((q) => q.length);
      const one = known.length === 1 && picks().length === 1 ? known[0] : [];
      const lines = new Set(known.length ? known.flat().map((q) => q.lines) : LINES);
      if (Number(wanted)) lines.add(Number(wanted));
      const list = [["everywhere", T("Plays on every device (YouTube up to 1080p)")], ["best", T("Best quality up to 4K (for newer devices)")],
        ...[...lines].sort((a, b) => b - a).map((n) => {
          const q = one.find((x) => x.lines === n);
          return [String(n), !q ? T("At most {n}p", { n }) : q.size ? T("{n}p, about {size}", { n, size: UI.size(q.size) }) : n + "p"];
        }), ["sound", T("Only the sound (M4A)")], ["mp3", T("Only the sound (MP3)")]];
      const same = list.length === quality.options.length && list.every(([value, label], i) => quality.options[i].value === value && quality.options[i].textContent === label);
      if (!same) quality.replaceChildren(...list.map(([value, label]) => h("option", { value, text: label })));
      quality.value = wanted;
    }

    function checked(s) {
      const c = s.check;
      if (!c || !s.picked.has(0)) return [];
      if (!c.state) return [h("p", { class: "muted", text: T("Checking whether it loads …") })];
      if (c.state === "yes") return [h("p", { class: "ok", text: T("It loads.") })];
      const why = h("p", { class: c.state === "no" ? "bad-text" : "muted", text: (c.state === "no" ? T("It does not load:") : T("Not clear whether it loads:")) + " " + err2text(c) });
      return c.hint ? [why, h("p", { class: "muted", text: T(c.hint, c.args) })] : [why];
    }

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
        return h("div", { class: "fetch-source" }, row(s, 0, f.videos[0].title, details(f.videos[0])), checked(s),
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
      choices();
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
      wanted = quality.value;
      UI.remember("fetchQuality", wanted);
      extras();
      for (const s of sources) {
        if (s.wait) { look(s); continue; }
        if (!s.found || s.found.list || s.found.videos[0].file) continue;
        const v = s.found.videos[0];
        // The size and the lines of the picture depend on it.
        if (s.forQuality !== wanted && !isSound(wanted) && !chosen(v) && (v.length || v.height)) look(s);
        else if (!s.check || s.check.state !== "yes") check(s);
      }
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
      sources.forEach(endCheck);
      show();
      await busy(go, null, async () => {
        try {
          await Files.startJob("/api/files/fetch", { vault, path, quality: wanted, clean: clean.checked,
            subs: isSound(wanted) ? "" : subs.value, autoSubs: auto.checked, overview: sheet.checked && !isSound(wanted), videos });
          closeDialog();
          toast(videos.length > 1 ? T("Loading {n} videos, one after the other. It goes on with the page closed.", { n: videos.length }) : T("Loading the video. It goes on with the page closed."));
        } catch (err) { showError(errBox, err); }
      });
    } }, h("h2", { text: T("Load from the internet") }),
    h("label", { class: "field" }, h("span", { text: T("Addresses of videos, of their pages or of a playlist, one per line") }), text),
    list,
    h("label", { class: "field" }, h("span", { text: T("Quality") }), quality),
    subsField, autoField, cleanField, sheetField, nameField,
    h("p", { class: "muted", text: T("For the pages of video portals the program uses yt-dlp, which it downloads and keeps up to date itself, only with its valid signature. Only a real video reaches the folder; if loading fails, nothing is left behind.") }),
    errBox,
    h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "ghost", onclick: closeDialog, text: T("Cancel") }), go));
    choices();
    extras();
    openDialog(form, () => { open = false; clearTimeout(timer); sources.forEach(endCheck); });
    text.focus();
  }

  // logins shows the portal logins: the sites with cookies, a place to add
  // some, and Firefox's. site: the one a download asked a login for.
  function logins(site) {
    if (typeof site !== "string") site = ""; // from the menu
    const list = h("ul", { class: "logins" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const paste = h("textarea", { class: "cookies-text", spellcheck: "false", "aria-label": T("Or paste the cookies here"), placeholder: T("Or paste the cookies here") });
    // Some forms do not say which site they are from: then this asks.
    const from = h("input", { type: "text", autocomplete: "off", autocapitalize: "off", spellcheck: "false", placeholder: "example.org", value: site });
    const fromField = h("label", { class: "field", hidden: true }, h("span", { text: T("Which site are these cookies from?") }), from);
    let waiting = ""; // the text that waits for that answer
    const firefox = h("div", { class: "firefox-logins", hidden: true });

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
      const f = data.firefox || {};
      firefox.hidden = !f.found && !f.on;
      const box = h("input", { type: "checkbox", checked: f.on, disabled: !f.may });
      box.addEventListener("change", async () => {
        try { await post("/api/logins/firefox", { on: box.checked }); } catch (err) { showError(errBox, err); }
        show();
      });
      firefox.replaceChildren(h("label", { class: "check" }, box, h("span", { text: T("Use the logins of the Firefox on this computer") })),
        h("p", { class: "muted", text: T("What you are signed in to there then works for the downloads too. Firefox is only read. Some sites block accounts that load a lot, so a second account is safer.") + (f.may ? "" : " " + T("Only the owner of the program can change this.")) }));
      if (!data.ytdlp.available) list.append(h("li", { class: "muted", text: T("There is no yt-dlp for this computer, so pages of video portals do not load here. Video files load all the same.") }));
    }

    async function save(text) {
      if (!text.trim()) return;
      showError(errBox, null);
      try {
        const answer = await post("/api/logins", { text, site: from.value.trim() });
        if (answer.needSite) {
          waiting = text;
          fromField.hidden = false;
          from.focus();
          return;
        }
        waiting = "";
        fromField.hidden = true;
        from.value = site;
        toast(T("Saved: {sites}", { sites: answer.sites.join(", ") }));
        paste.value = "";
        show();
      } catch (err) { showError(errBox, err); }
    }

    const file = h("input", { type: "file", accept: ".txt,.json,text/plain,application/json", hidden: true });
    file.addEventListener("change", async () => {
      const f = file.files[0];
      file.value = "";
      if (!f) return;
      if (f.size > 2 * 1024 * 1024) { showError(errBox, { msg: "This file is too large for a cookies.txt.", hint: "Export only the cookies of the video portal." }); return; }
      save(await f.text());
    });
    openDialog([
      h("h2", { text: T("Portal logins") }),
      site ? h("p", { class: "note", text: T("{site} wants a login for this video. Add its cookies here, then load the video again.", { site }) }) : null,
      h("p", { class: "muted", text: T("For videos you only see when logged in. Load or paste the cookies of the portal here, in the form your browser extension gives them: cookies.txt (Netscape), JSON, header string or cURL. They are kept in the keyring behind the master password, are given only to the downloads of this program, and are never shown again.") }),
      h("p", { class: "muted" }, T("The browser extension of CryptCentral makes the cookies.txt with one click:"), " ",
        h("a", { href: EXTENSION, target: "_blank", rel: "noopener noreferrer", text: T("download it") })),
      // An account in the home network without HTTPS (0.50): say what that means, once, here.
      UI.mode.remote && location.protocol === "http:" ? h("p", { class: "note", text: T("This page is open without HTTPS, so the cookies go through your network unencrypted. Add them only in a network you trust.") }) : null,
      list, file,
      h("div", { class: "dialog-buttons start" },
        h("button", { type: "button", class: "ghost", text: T("Choose a file"), onclick: () => file.click() }),
        h("button", { type: "button", class: "ghost", text: T("Save the pasted text"), onclick: () => save(paste.value.trim() ? paste.value : waiting) })),
      paste, fromField, errBox, firefox,
      h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "primary", onclick: closeDialog, text: T("Close") })),
    ]);
    show();
  }

  // again starts a new job with the videos of the job j that did not load.
  // Those whose name the folder has already wait for an answer (mode):
  // "leave" the one that is there, "replace" it, or "keep" both.
  const sentAgain = new Set(); // jobs whose failed videos are on their way once more, or were answered
  const isThere = (v) => !!v.there;
  async function again(j, mode) {
    const mark = j.id + (mode ? " there" : "");
    if (sentAgain.has(mark)) return;
    sentAgain.add(mark);
    const all = j.live.again, videos = all.filter((v) => isThere(v) === !!mode).map((v) => (mode ? { ...v, mode } : v));
    try {
      if (mode !== "leave") await Files.startJob("/api/files/fetch", { vault: j.vault, path: j.dir || "", quality: j.live.quality || "",
        clean: !!j.live.clean, subs: j.live.subs || "", autoSubs: !!j.live.autoSubs, overview: !!j.live.overview, videos });
      if (all.length === videos.length) await UI.post("/api/jobs/clear", { id: j.id });
    } catch (err) {
      sentAgain.delete(mark);
      toast(err2text(err), true);
    }
    Files.watchJobs();
  }

  // otherText says which other version of the film v is there, and what the
  // new one has.
  function otherText(v) {
    const file = (v.in ? v.in + "/" : "") + v.there;
    return [T("In another version:") + " " + file, v.marks, v.size > 0 ? UI.size(v.size) : "", v.lines > 0 ? T("the new one: {lines}", { lines: v.lines + "p" }) : ""].filter(Boolean).join(" · ");
  }

  // answers are the buttons for the videos that are there already.
  function answers(j, there) {
    const b = (mode, text) => h("button", { type: "button", class: "ghost", "data-k": mode, "data-act": "fetch-again", "data-id": j.id, "data-mode": mode, text });
    return h("div", { class: "fetch-there", "data-k": "there" },
      there.map((v) => h("small", { text: v.other ? otherText(v) : T("In the folder:") + " " + v.there + (v.size > 0 ? " · " + UI.size(v.size) : "") })),
      h("div", {}, b("leave", T("Leave it")), b("replace", T("Replace")), b("keep", T("Keep both"))),
      h("small", { class: "muted", text: there.every((v) => v.other) ? T("Replace: the version you have goes once the new one is loaded. Keep both: both stay.") :
        T("Replace: the old file goes once the new one is loaded. Keep both: the new one gets a number.") }));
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
    if (j.state === "running" && l.wait) {
      out.push(h("small", { class: "bad-text fetch-which", "data-k": "why", text: err2text(l.wait) + (l.wait.hint ? " " + T(l.wait.hint, l.wait.args) : "") }),
        h("small", { class: "muted fetch-which", "data-k": "until", text: T("What is loaded stays. Next try: {when}", { when: UI.dateTime(l.wait.until * 1000) }) }),
        h("button", { type: "button", class: "ghost fetch-finish", "data-k": "now", "data-act": "job-go", "data-id": j.id, text: T("Try now") }));
    }
    if (j.state === "running" && j.paused && j.step !== "paused") out.push(h("small", { class: "muted fetch-which", "data-k": "soon", text: T("The break begins once this step is done.") }));
    if ((l.noSubs || []).length) out.push(h("small", { class: "muted fetch-which", "data-k": "nosubs", text: T("{titles}: the site has no subtitles in the chosen languages.", { titles: l.noSubs.join(", ") }) }));
    const login = (site, k) => h("button", { type: "button", class: "ghost fetch-finish", "data-k": k, "data-act": "fetch-login", "data-site": site, text: T("Add a login for {site}", { site }) });
    for (const [i, g] of (l.gaps || []).entries()) {
      out.push(h("small", { class: "muted fetch-which", "data-k": "gap" + i, text: g.parts === 1 ? T("{title}: one part is missing on the site's server. The picture may jump there.", { title: g.title }) :
        T("{title}: {n} parts are missing on the site's server. The picture may jump there.", { title: g.title, n: g.parts }) }));
    }
    if ((l.failed || []).length) {
      out.push(h("ul", { class: "shrink-done fetch-failed", "data-k": "failed" }, l.failed.map((f, i) => h("li", { "data-k": "f" + i },
        h("span", { text: f.title }), h("small", { class: "bad-text", text: err2text(f) })))));
    }
    if (j.state !== "running" && !j.by) for (const site of new Set([l.login, ...(l.failed || []).map((f) => f.login)].filter(Boolean))) out.push(login(site, "login " + site));
    const there = (l.again || []).filter(isThere), failed = (l.again || []).length - there.length;
    if (j.state === "failed" && !j.by && there.length && !sentAgain.has(j.id + " there")) out.push(answers(j, there));
    if (j.state === "failed" && !j.by && failed && !sentAgain.has(j.id)) {
      out.push(h("button", { type: "button", class: "ghost fetch-finish", "data-k": "again", "data-act": "fetch-again", "data-id": j.id, text: j.count > 1 ? T("Load the failed ones again") : T("Try again") }));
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

  return { load, logins, err2text, jobLines, pace, again };
})();
