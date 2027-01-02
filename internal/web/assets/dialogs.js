// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The dialogs: add or create a vault, choose a folder, a vault's settings
// and emergency sheet, cloud connections, accounts for other devices,
// settings, forgotten master password.
"use strict";

const Dialogs = (() => {
  const { h, get, post, showError, errorBox, toast, openDialog, closeDialog, confirmDialog, busy, size } = UI;

  const field = (label, input, hint) => h("label", { class: "field" }, h("span", { text: label }), input, hint ? h("span", { class: "hint", text: hint }) : null);
  const buttons = (...b) => h("div", { class: "dialog-buttons" }, ...b);
  const cancel = (text) => h("button", { type: "button", class: "ghost", onclick: closeDialog, text: text || T("Cancel") });
  const option = (value, text, selected) => h("option", { value, selected: selected || undefined, text });

  // A random salt of 32 letters and digits: as much as a long password,
  // easy to write down.
  function randomSalt() {
    const abc = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789";
    const b = new Uint8Array(32);
    crypto.getRandomValues(b);
    return Array.from(b, (x) => abc[x % abc.length]).join("");
  }

  // ---------- a folder without encryption ----------

  async function addFolder(onDone) {
    const name = h("input", { type: "text", placeholder: T("for example Films") });
    const path = h("input", { type: "text", placeholder: T("for example D:\\Films or /home/me/Films"), spellcheck: "false" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const add = h("button", { type: "submit", class: "primary", text: T("Add folder") });
    const choose = h("button", { type: "button", class: "ghost", text: T("Choose …"), onclick: async () => {
      const picked = await pickFolder("", path.value);
      openDialog(form); // the picker took its place
      if (picked !== null) path.value = picked;
      path.focus();
    } });
    const form = h("form", { onsubmit: (e) => { e.preventDefault(); busy(add, T("Checking …"), async () => {
      showError(errBox, null);
      try {
        await post("/api/folders/add", { name: name.value.trim(), path: path.value.trim() });
        closeDialog();
        toast(T("Folder added."));
        onDone();
      } catch (err) { showError(errBox, err); }
    }); } },
      h("h2", { text: T("Add folder without encryption") }),
      h("p", { class: "muted", text: T("An ordinary folder of this computer. You play, rename, convert and search in it as in a vault. What you copy from it into a vault is encrypted on the way.") }),
      h("p", { class: "warn-box", text: T("Nothing in it is encrypted: whoever gets to the disk can read the files.") }),
      h("div", { class: "field-row" }, field(T("Folder"), path), choose),
      field(T("Name in the list"), name, T("Leave it empty to use the name of the folder.")),
      errBox, buttons(cancel(), add));
    openDialog(form);
  }

  // ---------- add or create a vault ----------

  async function addVault(onDone, mode, startWhere) {
    let remotes = [], profiles = [];
    try {
      [remotes, profiles] = await Promise.all([get("/api/remotes").then((r) => r.remotes), get("/api/profiles").then((r) => r.profiles)]);
    } catch (err) { toast(T(err.msg, err.args), true); return; }
    let creating = mode === "create";
    let where = "local";

    const name = h("input", { type: "text", placeholder: T("for example Films") });
    const remote = h("select", {}, remotes.map((r) => option(r.name, (r.label || r.name) + " (" + r.title + ")")));
    const remoteField = field(T("Cloud connection"), remote);
    const path = h("input", { type: "text", placeholder: T("for example P:\\Vault or /home/me/pCloudDrive/Vault"), spellcheck: "false" });
    const choose = h("button", { type: "button", class: "ghost", text: T("Choose …") });
    const password = h("input", { type: "password", autocomplete: "off", spellcheck: "false" });
    const salt = h("input", { type: "password", autocomplete: "off", spellcheck: "false" });
    const show = h("input", { type: "checkbox" });
    const makeSalt = h("button", { type: "button", class: "ghost", text: T("Make a salt") });
    const encName = h("select", {}, option("standard", T("standard (recommended)"), true), option("obfuscate", "obfuscate"), option("off", "off"));
    const encDirs = h("input", { type: "checkbox", checked: true });
    const encoding = h("select", {}, option("base32", T("base32 (recommended)"), true), option("base64", "base64"), option("base32768", "base32768"));
    const suffix = h("input", { type: "text", value: ".bin" });
    const profile = h("select", {}, profiles.map((p) => option(p.id, T(p.name), p.id === "films")));
    const profileUse = h("span", { class: "hint" });
    const result = h("div", { class: "result" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const check = h("button", { type: "button", class: "ghost", text: T("Check") });
    const submit = h("button", { type: "submit", class: "primary" });
    const title = h("h2");
    const lead = h("p", { class: "muted" });
    const warn = h("p", { class: "warn-box", text: T("Write down password and salt now, for example on paper. Without both, nobody can ever open the vault again, not even you.") });
    const segLocal = h("button", { type: "button", text: T("Folder on this computer") });
    const segRemote = h("button", { type: "button", text: T("Cloud connection") });
    const segMode = h("div", { class: "seg" },
      h("button", { type: "button", text: T("Add existing vault"), onclick: () => setMode(false) }),
      h("button", { type: "button", text: T("Create a new vault"), onclick: () => setMode(true) }));

    function setMode(c) {
      creating = c;
      segMode.children[0].classList.toggle("active", !c);
      segMode.children[1].classList.toggle("active", c);
      title.textContent = c ? T("Create a new vault") : T("Add vault");
      lead.textContent = c
        ? T("A new vault goes into an empty or new folder. Nothing is written into a folder that holds anything.")
        : T("Choose the folder of the vault and enter its password and salt. They are checked before the vault is added.");
      submit.textContent = c ? T("Create vault") : T("Add vault");
      warn.hidden = !c;
      makeSalt.hidden = !c;
      check.hidden = c;
      result.replaceChildren();
    }
    function setWhere(w) {
      where = w;
      segLocal.classList.toggle("active", w === "local");
      segRemote.classList.toggle("active", w === "remote");
      remoteField.hidden = w !== "remote";
      path.placeholder = w === "remote" ? T("folder in the cloud, for example Vault") : T("for example P:\\Vault or /home/me/pCloudDrive/Vault");
    }
    segLocal.addEventListener("click", () => setWhere("local"));
    segRemote.addEventListener("click", () => {
      if (!remotes.length) { toast(T("No cloud connection yet. Add one in the menu under Cloud connections."), true); return; }
      setWhere("remote");
    });
    show.addEventListener("change", () => { password.type = salt.type = show.checked ? "text" : "password"; });
    makeSalt.addEventListener("click", () => { salt.value = randomSalt(); show.checked = true; password.type = salt.type = "text"; });
    choose.addEventListener("click", async () => {
      // The picker takes the place of this dialog (one dialog at a time):
      // bring it back with everything entered so far.
      const picked = await pickFolder(where === "remote" ? remote.value : "", path.value);
      openDialog(form);
      if (picked !== null) path.value = picked;
      path.focus();
    });
    const showUse = () => { const p = profiles.find((x) => x.id === profile.value); profileUse.textContent = p ? T(p.use) : ""; };
    profile.addEventListener("change", showUse);

    const spec = () => ({
      name: name.value.trim(),
      location: { remote: where === "remote" ? remote.value : "", path: path.value.trim() },
      crypt: { filenameEncryption: encName.value, directoryNameEncryption: encDirs.checked, filenameEncoding: encoding.value, suffix: suffix.value.trim() },
      keys: { password: password.value, salt: salt.value },
      profile: profile.value,
    });

    const verdictText = {
      match: ["ok-box", "Password and salt fit this vault."],
      empty: ["note", "This folder is empty: there is no vault in it yet. Use \"Create a new vault\" to make one here."],
      mismatch: ["error-box", "Password or salt do not fit this vault."],
      notvault: ["error-box", "This folder holds ordinary files, not a vault."],
      unverifiable: ["warn-box", "Nothing in this folder can prove the keys."],
    };
    check.addEventListener("click", () => busy(check, T("Checking …"), async () => {
      showError(errBox, null);
      result.replaceChildren();
      try {
        const res = await post("/api/vaults/inspect", spec());
        const [cls, text] = verdictText[res.verification.verdict] || ["note", res.verification.verdict];
        result.append(h("p", { class: cls, text: T(text) }));
        if (res.candidates && res.candidates.length) {
          result.append(h("p", { class: "muted", text: T("Folders below that look like vaults:") }));
          const base = path.value.trim().replace(/[\\/]+$/, "");
          const sep = where === "remote" || base.startsWith("/") ? "/" : "\\";
          result.append(h("ul", { class: "list" }, res.candidates.map((c) => h("li", { class: "pick", onclick: () => {
            path.value = c.path ? base + sep + (sep === "\\" ? c.path.replace(/\//g, "\\") : c.path) : base;
            result.replaceChildren();
          } }, h("span", { text: c.path || base }), c.confirmed ? h("span", { class: "badge", text: T("vault") }) : null))));
        }
      } catch (err) { showError(errBox, err); }
    }));

    const form = h("form", { onsubmit: (e) => { e.preventDefault(); go(false); } },
      segMode, title, lead,
      field(T("Name in the list"), name, T("Leave it empty to use the name of the folder.")),
      h("div", { class: "seg" }, segLocal, segRemote),
      remoteField,
      h("div", { class: "field-row" }, field(T("Folder"), path), choose),
      h("div", { class: "grid2" }, field(T("Password"), password), field(T("Salt (password2)"), salt, T("Leave it empty if the vault has none."))),
      h("div", { class: "row between" }, h("label", { class: "check" }, show, h("span", { text: T("Show password and salt") })), makeSalt),
      warn,
      h("details", {}, h("summary", { text: T("Encryption settings (only if the vault was made with other settings)") }),
        h("div", { class: "grid2" }, field(T("File name encryption"), encName), field(T("File name encoding"), encoding)),
        h("label", { class: "check" }, encDirs, h("span", { text: T("Encrypt folder names") })),
        field(T("File ending (only with file name encryption off)"), suffix)),
      field(T("Use"), profile, null), profileUse,
      result, errBox,
      buttons(cancel(), check, submit));

    async function go(confirm) {
      await busy(submit, creating ? T("Creating …") : T("Checking …"), async () => {
        showError(errBox, null);
        try {
          const res = await post(creating ? "/api/vaults/create" : "/api/vaults/add", creating ? spec() : Object.assign(spec(), { confirm }));
          closeDialog();
          toast(creating ? T("Vault created.") : T("Vault added."));
          onDone(res.vault);
          if (creating) sheet(res.vault, password.value, salt.value);
        } catch (err) {
          if (err.status === 428) {
            const ok = await confirmDialog(T("Nothing in this folder can prove the keys."),
              T("The folder has neither the check file nor encrypted names. If password or salt are wrong, the vault looks empty. Add it anyway?"), T("Add anyway"));
            if (ok) { openDialog(form); go(true); }
            return;
          }
          showError(errBox, err);
        }
      });
    }
    setMode(creating);
    setWhere(startWhere === "remote" && remotes.length ? "remote" : "local");
    showUse();
    openDialog(form);
  }

  // ---------- folder picker ----------

  // Resolves with the chosen path, or null.
  function pickFolder(remote, start) {
    return new Promise((resolve) => {
      let chosen = null;
      let current = remote ? start.replace(/^\/+|\/+$/g, "") : start;
      const list = h("ul", { class: "list" });
      const here = h("input", { type: "text", spellcheck: "false" });
      const errBox = h("div", { class: "error-box", hidden: true });
      const up = h("button", { type: "button", class: "ghost", text: T("Up") });
      const parentOf = (p) => {
        if (remote) return p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "";
        const t = p.replace(/[\\/]+$/, "");
        const i = Math.max(t.lastIndexOf("/"), t.lastIndexOf("\\"));
        if (i < 0) return "";
        if (i === 0) return "/";
        if (/^[A-Za-z]:$/.test(t.slice(0, i))) return t.slice(0, i) + "\\";
        return t.slice(0, i);
      };
      async function load(p) {
        current = p;
        here.value = p;
        showError(errBox, null);
        list.replaceChildren(h("li", {}, h("span", { class: "busy", text: T("Reading …") })));
        try {
          const res = await post("/api/browse", { remote, path: p });
          list.replaceChildren(...res.folders.map((f) => h("li", { class: "pick", tabindex: "0", onclick: () => load(f.path), onkeydown: (e) => { if (e.key === "Enter") load(f.path); } },
            h("span", { text: f.name }))));
          if (!res.folders.length) list.replaceChildren(h("li", {}, h("span", { class: "muted", text: T("No folders in here.") })));
        } catch (err) {
          list.replaceChildren();
          showError(errBox, err);
        }
      }
      up.addEventListener("click", () => load(parentOf(current)));
      here.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); load(here.value.trim()); } });
      openDialog([
        h("h2", { text: T("Choose a folder") }),
        h("p", { class: "muted", text: remote ? T("Folders of the cloud connection {name}.", { name: remote }) : T("Drives and folders of this computer. Folders of cloud apps (pCloud Drive, MEGA, network drives) are here too.") }),
        h("div", { class: "field-row" }, field(T("Folder"), here, T("For a new vault you can add the name of a new folder at the end.")), up),
        errBox, list,
        buttons(cancel(), h("button", { type: "button", class: "primary", text: T("Use this folder"), onclick: () => { chosen = here.value.trim(); closeDialog(); } })),
      ], () => resolve(chosen));
      load(current);
    }).finally(() => undefined);
  }

  // ---------- a vault's settings, emergency sheet, removal ----------

  async function vaultSettings(v, onDone) {
    let profiles = [];
    try { profiles = (await get("/api/profiles")).profiles; } catch (err) { toast(T(err.msg, err.args), true); return; }
    const name = h("input", { type: "text", value: v.name });
    const profile = h("select", {}, profiles.map((p) => option(p.id, T(p.name), p.id === v.profile)), option("custom", T("Own values"), v.profile === "custom"));
    const use = h("span", { class: "hint" });
    const base = v.custom || (profiles.find((p) => p.id === (v.profile === "custom" ? "films" : v.profile)) || profiles[0]).values;
    const vals = {
      chunkSize: h("input", { type: "text", value: base.chunkSize }),
      chunkSizeLimit: h("input", { type: "text", value: base.chunkSizeLimit }),
      readAhead: h("input", { type: "text", value: base.readAhead }),
      chunkStreams: h("input", { type: "number", min: "0", max: "16", value: String(base.chunkStreams) }),
      writeBack: h("input", { type: "text", value: base.writeBack }),
      cacheMaxAge: h("input", { type: "text", value: base.cacheMaxAge }),
    };
    const custom = h("div", { class: "grid2" },
      field(T("First read size"), vals.chunkSize), field(T("Largest read size"), vals.chunkSizeLimit),
      field(T("Read ahead (cloud connections)"), vals.readAhead), field(T("Parallel downloads per file"), vals.chunkStreams),
      field(T("Wait before uploading"), vals.writeBack), field(T("Time in the cache"), vals.cacheMaxAge));
    const showUse = () => {
      const p = profiles.find((x) => x.id === profile.value);
      use.textContent = p ? T(p.use) : T("Your own rclone values. Sizes like 64M or 1G, times like 5s, 1h or 7d.");
      custom.hidden = profile.value !== "custom";
    };
    profile.addEventListener("change", showUse);
    const errBox = h("div", { class: "error-box", hidden: true });
    const save = h("button", { type: "submit", class: "primary", text: T("Save") });
    const form = h("form", { onsubmit: (e) => { e.preventDefault(); busy(save, T("Saving …"), async () => {
      showError(errBox, null);
      try {
        const body = { id: v.id, name: name.value, profile: profile.value, custom: null };
        if (profile.value === "custom") {
          body.custom = { chunkSize: vals.chunkSize.value.trim(), chunkSizeLimit: vals.chunkSizeLimit.value.trim(), readAhead: vals.readAhead.value.trim(),
            chunkStreams: parseInt(vals.chunkStreams.value, 10) || 0, writeBack: vals.writeBack.value.trim(), cacheMaxAge: vals.cacheMaxAge.value.trim() };
        }
        await post("/api/vaults/update", body);
        closeDialog();
        toast(T("Saved."));
        onDone();
      } catch (err) { showError(errBox, err); }
    }); } },
      h("h2", { text: v.plain ? T("Folder settings") : T("Vault settings") }),
      h("p", { class: "muted selectable", text: v.where }),
      field(T("Name in the list"), name),
      v.plain ? null : [field(T("Use"), profile), use, custom],
      v.plain ? null : h("p", { class: "hint", text: T("The values decide how much is read at once and kept on this computer. A change takes effect when the vault is opened next.") }),
      errBox,
      buttons(
        h("button", { type: "button", class: "ghost danger-text", text: T("Remove from the list"), onclick: () => removeVault(v, onDone) }),
        v.plain ? null : h("button", { type: "button", class: "ghost", text: T("Emergency sheet"), onclick: () => sheetAsk(v) }),
        cancel(), save));
    showUse();
    openDialog(form);
  }

  async function removeVault(v, onDone) {
    const ok = await confirmDialog(T("Remove {name} from the list?", { name: v.name }),
      v.plain ? T("Only the entry goes: the folder and its files stay where they are, untouched.")
        : T("Only the entry goes: the files of the vault stay where they are, untouched. To add it again you need its password and salt."), T("Remove"), true);
    if (!ok) return;
    try {
      await post("/api/vaults/remove", { id: v.id });
      toast(T("Removed from the list."));
      onDone();
    } catch (err) { toast(T(err.msg, err.args), true); }
  }

  // The emergency sheet shows the keys: the master password is asked again.
  function sheetAsk(v) {
    const pw = h("input", { type: "password", autocomplete: "current-password" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const showBtn = h("button", { type: "submit", class: "primary", text: T("Show") });
    openDialog(h("form", { onsubmit: (e) => { e.preventDefault(); busy(showBtn, T("Checking …"), async () => {
      try {
        const s = await post("/api/vaults/sheet", { id: v.id, password: pw.value });
        sheet(s, s.keys.password, s.keys.salt);
      } catch (err) { showError(errBox, err); }
    }); } },
      h("h2", { text: T("Emergency sheet") }),
      h("p", { class: "muted", text: T("It shows password and salt of the vault. Enter the master password again.") }),
      field(T("Master password"), pw), errBox, buttons(cancel(), showBtn)));
  }

  function sheet(v, password, salt) {
    // The step "Emergency sheet" of the first steps is done once a sheet was shown.
    post("/api/firststeps", { sheet: true }).catch(() => { /* only a tick on the start page */ });
    const c = v.crypt || {};
    const loc = v.location || {};
    const row = (k, val) => [h("dt", { text: k }), h("dd", { text: val || "-" })];
    openDialog([
      h("h2", { text: T("Emergency sheet: {name}", { name: v.name }) }),
      h("p", { text: T("Print it or write it down and keep it safe, away from the computer. With these values the vault opens in CryptCentral, the first CryptBridge or plain rclone, also without this computer.") }),
      h("div", { class: "sheet" }, h("dl", {},
        row(T("Vault"), v.name), row(T("Folder"), v.where),
        row(T("Password"), password), row(T("Salt (password2)"), salt || T("none")),
        row("filename_encryption", c.filenameEncryption), row("directory_name_encryption", String(c.directoryNameEncryption)),
        row("filename_encoding", c.filenameEncoding), row("suffix", c.filenameEncryption === "off" ? c.suffix : "-"),
        row(T("Made"), new Date().toLocaleString(I18N.lang())))),
      h("p", { class: "hint", text: T("rclone: rclone config create myvault crypt remote=\"{where}\" password=\"...\" password2=\"...\" --obscure", { where: loc.remote ? loc.remote + ":" + loc.path : loc.path || v.where }) }),
      h("p", { class: "hint no-print", text: T("The rescue file is a web page that opens a vault in any browser with these values, without this program and without rclone. Save it now and keep a copy with your backups.") }),
      buttons(h("a", { class: "ghost no-print", href: "/api/rescue", download: "CryptCentral-Rescue.html", text: T("Save the rescue file") }),
        h("button", { type: "button", class: "ghost no-print", text: T("Print"), onclick: () => window.print() }), cancel(T("Close"))),
    ]);
  }

  // The space of a connection's account, filled in when the cloud answers.
  function spaceLine(name) {
    const line = h("span", { class: "hint", text: T("Asking for the space …") });
    get("/api/remotes/space?name=" + encodeURIComponent(name)).then((sp) => {
      if (sp.total > 0 && sp.used >= 0) {
        const free = sp.free >= 0 ? sp.free : sp.total - sp.used;
        line.replaceChildren(h("meter", { min: "0", max: String(sp.total), value: String(sp.used), high: String(sp.total * 0.9), optimum: "0" }),
          h("span", { text: " " + T("{used} used, {free} free of {total}", { used: size(sp.used), free: size(free), total: size(sp.total) }) }));
      } else if (sp.free >= 0) {
        line.textContent = T("{free} free", { free: size(sp.free) });
      } else {
        line.textContent = T("The cloud does not tell its space.");
      }
    }).catch((err) => {
      line.className = "hint warn-text";
      line.textContent = T(err.msg, err.args) + (err.hint ? " " + T(err.hint, err.args) : "");
    });
    return line;
  }

  // ---------- cloud connections ----------

  async function clouds() {
    const listBox = h("ul", { class: "list" });
    const errBox = h("div", { class: "error-box", hidden: true });
    async function load() {
      try {
        const res = await get("/api/remotes");
        listBox.replaceChildren(...res.remotes.map((r) => h("li", {},
          h("span", { class: "grow" }, h("span", { text: (r.label || r.name) + " (" + r.title + ")" }),
            r.label ? h("span", { class: "hint", text: T("Name for rclone: {name}", { name: r.name }) }) : null,
            spaceLine(r.name),
            r.app === "required" && !r.ownApp ? h("span", { class: "hint warn-text", text: T("Needs your own app.") }) : null,
            r.app === "optional" && !r.ownApp ? h("span", { class: "hint", text: T("Uses rclone's shared access. Tip: your own app keeps it free of blocks and limits shared with others (Open).") }) : null,
            r.ownApp && !r.signedInWithOwnApp ? h("span", { class: "hint", text: T("Sign in again to use your own app.") }) : null),
          h("button", { type: "button", class: "link", text: T("Open"), onclick: () => remotePage(r.name) }),
          h("button", { type: "button", class: "link danger-text", text: T("Remove"), onclick: async () => {
            if (!await confirmDialog(T("Remove the connection {name}?", { name: r.name }), T("Its login is deleted from the keyring. Files in the cloud are not touched."), T("Remove"), true)) { clouds(); return; }
            try { await post("/api/remotes/remove", { name: r.name }); toast(T("Removed.")); } catch (err) { toast(T(err.msg, err.args), true); }
            clouds();
          } }))));
        if (!res.remotes.length) listBox.replaceChildren(h("li", {}, h("span", { class: "muted", text: T("No cloud connection yet.") })));
      } catch (err) { showError(errBox, err); }
    }
    const first = h("button", { type: "button", class: "ghost", hidden: true, text: T("From the first CryptBridge") });
    openDialog([
      h("h2", { text: T("Cloud connections") }),
      h("p", { class: "muted", text: T("For vaults the program reads directly from a cloud, without a cloud app. Logins and tokens are kept in the encrypted keyring only. A folder a cloud app provides (pCloud Drive, MEGA) needs no connection: choose it as a folder on this computer.") }),
      listBox, errBox,
      buttons(cancel(T("Close")), first,
        h("button", { type: "button", class: "ghost", text: T("Import rclone.conf"), onclick: importConf }),
        h("button", { type: "button", class: "primary", text: T("New connection"), onclick: newRemote })),
    ]);
    load();
    // Only where the first CryptBridge left its settings (its Windows account).
    get("/api/import/first").then((r) => { if (r.found) { first.hidden = false; first.onclick = () => importFirst(r); } }).catch(() => {});
  }

  // signInAway helps with a browser sign-in when the program runs on
  // another computer (a server): rclone waits there, so this browser opens
  // the cloud's sign-in page and the user pastes back the address it is
  // sent to. null on the computer of the program itself.
  function signInAway() {
    if (["127.0.0.1", "localhost", "[::1]"].includes(location.hostname)) return null;
    const box = h("div", { class: "note away" }, h("p", { text: T("Waiting for the sign-in page of the cloud …") }));
    const until = Date.now() + 5 * 60 * 1000;
    let attached = false;
    async function look() {
      if (document.body.contains(box)) attached = true;
      else if (attached || Date.now() > until) return; // the dialog was closed
      let res = { url: "" };
      try { res = await get("/api/remotes/signinlink"); } catch (err) { /* asked again below */ }
      if (!res.url) { setTimeout(look, 1500); return; }
      const pasted = h("input", { type: "text", spellcheck: "false", autocomplete: "off", class: "mono", placeholder: "http://127.0.0.1:53682/?state=…" });
      const errBox = h("div", { class: "error-box", hidden: true });
      const done = h("button", { type: "button", class: "primary", text: T("Finish the sign-in") });
      done.addEventListener("click", () => busy(done, T("Checking …"), async () => {
        showError(errBox, null);
        try {
          await post("/api/remotes/return", { url: pasted.value });
          box.replaceChildren(h("p", { text: T("Received. The sign-in finishes …") }));
        } catch (err) { showError(errBox, err); }
      }));
      box.replaceChildren(
        h("p", { text: T("The program runs on another computer, so you sign in here, in this browser:") }),
        h("ol", {},
          h("li", {}, h("a", { href: res.url, target: "_blank", rel: "noopener noreferrer", text: T("Open the sign-in page of the cloud") })),
          h("li", { text: T("Sign in and allow the access. Then this browser shows a page that cannot be reached (127.0.0.1:53682 or localhost:53682): that is expected.") }),
          h("li", { text: T("Copy the whole address from its address bar and paste it here:") })),
        pasted, errBox, done);
    }
    setTimeout(look, 800);
    return box;
  }

  // One connection: its own app and a new sign-in. The vaults in it stay
  // as they are.
  async function remotePage(name, notice) {
    let r;
    try { r = (await get("/api/remotes")).remotes.find((x) => x.name === name); } catch (err) { toast(T(err.msg, err.args), true); return; }
    if (!r) { clouds(); return; }
    const errBox = h("div", { class: "error-box", hidden: true });
    const result = notice ? h("p", { class: notice[0], text: notice[1] }) : null;
    const app = CloudApps.offersApp(r) ? CloudApps.card(r, "remote", r) : null;
    const signIn = h("button", { type: "button", class: "primary", text: T("Sign in again") });

    async function signInAgain() {
      const ok = await confirmDialog(T("Sign in to {name} again now?", { name: r.name }),
        T("The browser opens the sign-in page. Vaults in this connection are closed for a moment and open again by themselves; a film playing from one of them stops."), T("Sign in again"));
      if (!ok) { remotePage(name); return; }
      openDialog([h("h2", { text: T("Sign in again") }), ...CloudApps.signInHints(r, r.ownApp), h("p", { class: "muted", text: T("Waiting for the sign-in … (up to 5 minutes)") }), signInAway()]);
      try {
        const res = await post("/api/remotes/signin", { name: r.name });
        if (!await answerAsks(res)) { remotePage(name, ["note", T("Cancelled. The old sign-in is kept.")]); return; }
        document.dispatchEvent(new Event("vaults-changed"));
        remotePage(name, ["ok-box", T("Signed in to {name} again. The vaults in it are unchanged.", { name: r.name })]);
      } catch (err) {
        remotePage(name, ["warn-box", T(err.msg, err.args) + (err.hint ? " " + T(err.hint, err.args) : "")]);
      }
    }
    signIn.addEventListener("click", signInAgain);

    // MEGA: a new session with password and code, in a form of its own.
    function megaAgain() {
      const inputs = {};
      const go = h("button", { type: "submit", class: "primary", text: T("Sign in again") });
      const box = h("div", { class: "error-box", hidden: true });
      return h("form", { onsubmit: (e) => { e.preventDefault(); busy(go, T("Signing in …"), async () => {
        showError(box, null);
        try {
          await post("/api/remotes/signin", { name: r.name, user: inputs.user.value, password: inputs.pass.value, code: inputs["2fa"].value });
          document.dispatchEvent(new Event("vaults-changed"));
          remotePage(name, ["ok-box", T("Signed in to {name} again. The vaults in it are unchanged.", { name: r.name })]);
        } catch (err) { inputs.pass.value = ""; showError(box, err); }
      }); } },
        r.user ? h("p", { class: "muted", text: T("Signed in as {user}.", { user: r.user }) }) : null,
        h("p", { class: "hint", text: T("A new sign-in is only needed when MEGA ended the session. Your vaults stay exactly as they are.") }),
        ...megaFields(inputs, r.user), box, h("div", { class: "row" }, go));
    }

    const save = app ? h("button", { type: "button", class: "primary", text: T("Save app") }) : null;
    if (save) save.addEventListener("click", () => busy(save, T("Saving …"), async () => {
      showError(errBox, null);
      try {
        await post("/api/remotes/app", { name: r.name, ...app.values() });
      } catch (err) { showError(errBox, err); return; }
      if (!r.oauth) { remotePage(name, ["ok-box", T("Saved.")]); return; }
      if (await confirmDialog(T("Your app is saved."), T("Sign in to {name} again now, so that the program uses it? Until then the current sign-in keeps working.", { name: r.name }), T("Sign in again"))) {
        r.ownApp = true;
        signInAgain();
        return;
      }
      remotePage(name, ["ok-box", T("Saved. Your app is used from the next sign-in (Sign in again).")]);
    }));
    const shared = app && r.ownApp && r.app === "optional" ? h("button", { type: "button", class: "ghost", text: T("Use rclone's shared access again") }) : null;
    if (shared) shared.addEventListener("click", async () => {
      if (!await confirmDialog(T("Use rclone's shared access again?"), T("Your current sign-in keeps working; the shared access is used from the next sign-in."), T("Use shared access"))) { remotePage(name); return; }
      try {
        await post("/api/remotes/app", { name: r.name, clientId: "", clientSecret: "" });
        remotePage(name, ["note", T("Removed. The next sign-in uses rclone's shared access.")]);
      } catch (err) { remotePage(name, ["warn-box", T(err.msg, err.args)]); }
    });

    const label = h("input", { type: "text", value: r.label || "", maxlength: "60", placeholder: r.name });
    const saveLabel = h("button", { type: "button", class: "ghost", text: T("Save name") });
    saveLabel.addEventListener("click", () => busy(saveLabel, T("Saving …"), async () => {
      try {
        await post("/api/remotes/label", { name: r.name, label: label.value });
        document.dispatchEvent(new Event("vaults-changed"));
        remotePage(name, ["ok-box", T("Saved.")]);
      } catch (err) { showError(errBox, err); }
    }));

    openDialog([
      h("h2", { text: r.label || r.name }),
      h("p", { class: "muted", text: r.label ? r.title + " · " + T("Name for rclone: {name}", { name: r.name }) : r.title }),
      spaceLine(r.name),
      result,
      h("div", { class: "field-row" }, field(T("Your name for it"), label, T("Shown in the lists instead of {name}. Leave it empty for {name}.", { name: r.name })), saveLabel),
      r.oauth ? h("p", { class: "hint", text: T("A new sign-in is needed after the cloud ended the old one, or to use a new own app. Your vaults stay exactly as they are.") }) : null,
      r.oauth ? h("div", { class: "row" }, signIn) : null,
      r.password ? megaAgain() : null,
      app ? app.node : null,
      app ? h("div", { class: "row" }, save, shared) : null,
      errBox,
      buttons(h("button", { type: "button", class: "ghost", text: T("Back"), onclick: clouds })),
    ].filter(Boolean));
  }

  // The cloud sign-ins and vaults of the first CryptBridge's Windows
  // program, read from its settings (internal/firstcb); they go the way
  // of an rclone configuration, so every vault's keys are checked.
  function importFirst(info) {
    const password = h("input", { type: "password", autocomplete: "off" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const result = h("div", { class: "result" });
    const go = h("button", { type: "submit", class: "primary", text: T("Take over") });
    openDialog(h("form", { onsubmit: (e) => { e.preventDefault(); busy(go, T("Importing …"), async () => {
      showError(errBox, null);
      result.replaceChildren();
      try {
        const res = await post("/api/import/first", { password: password.value });
        result.append(h("p", { class: "ok-box", text: T("{clouds} connections and {vaults} vaults taken over.", { clouds: res.clouds.length, vaults: res.vaults.length }) }));
        for (const s of res.skipped) result.append(h("p", { class: "warn-box", text: s.name + ": " + T(s.reason) }));
        document.dispatchEvent(new Event("vaults-changed"));
      } catch (err) { showError(errBox, err); }
    }); } },
      h("h2", { text: T("From the first CryptBridge") }),
      h("p", { class: "muted", text: T("The cloud sign-ins and the vaults with their keys are taken over from the settings of the first CryptBridge on this computer. The keys of every vault are checked first. The first CryptBridge and its settings stay as they are; end it before you connect a vault here as a drive. Drive letters and the access from other devices are set here anew.") }),
      info.locked ? field(T("App password of the first CryptBridge"), password, T("The password it asks for at its start.")) : null,
      result, errBox,
      buttons(h("button", { type: "button", class: "ghost", text: T("Back"), onclick: clouds }), go)));
  }

  function importConf() {
    const text = h("textarea", { rows: "10", spellcheck: "false", placeholder: "[pcloud]\ntype = pcloud\ntoken = {...}" });
    const file = h("input", { type: "file", accept: ".conf,.txt,text/plain" });
    file.addEventListener("change", async () => { if (file.files[0]) text.value = await file.files[0].text(); });
    const errBox = h("div", { class: "error-box", hidden: true });
    const result = h("div", { class: "result" });
    const go = h("button", { type: "submit", class: "primary", text: T("Import") });
    openDialog(h("form", { onsubmit: (e) => { e.preventDefault(); busy(go, T("Importing …"), async () => {
      showError(errBox, null);
      result.replaceChildren();
      try {
        const res = await post("/api/remotes/import", { text: text.value });
        result.append(h("p", { class: "ok-box", text: T("{clouds} connections and {vaults} vaults taken over.", { clouds: res.clouds.length, vaults: res.vaults.length }) }));
        for (const s of res.skipped) result.append(h("p", { class: "warn-box", text: s.name + ": " + T(s.reason) }));
        document.dispatchEvent(new Event("vaults-changed"));
      } catch (err) { showError(errBox, err); }
    }); } },
      h("h2", { text: T("Import rclone.conf") }),
      h("p", { class: "muted", text: T("Paste the content of rclone.conf or choose the file. Cloud connections are taken over; crypt remotes become vaults after their keys were checked. The file itself is not kept.") }),
      field(T("File"), file), field(T("Content"), text), result, errBox,
      buttons(h("button", { type: "button", class: "ghost", text: T("Back"), onclick: clouds }), go)));
  }

  // rclone asks something only the user can answer, such as which of
  // several OneDrive drives to use. Resolves true when the connection is
  // done, false when the user cancelled; errors of the next step throw.
  async function answerAsks(res) {
    while (res && res.ask) {
      const { ticket, question } = res.ask;
      const pick = await new Promise((resolve) => {
        let answered = false;
        const done = (v) => { answered = true; closeDialog(); resolve(v); };
        const known = question.name === "config_driveid";
        const radios = question.choices.map((c, i) => h("label", { class: "check" },
          h("input", { type: "radio", name: "ask", value: c.value, checked: i === 0 || undefined }),
          h("span", { text: c.help || c.value })));
        openDialog([
          h("h2", { text: known ? T("Which drive should the program use?") : T("rclone asks") }),
          h("p", { class: "muted", text: known ? T("This account has several drives. Vaults can only be in the one chosen here; for another, add a second connection.") : question.help }),
          h("div", { class: "choices" }, radios),
          h("div", { class: "dialog-buttons" },
            h("button", { type: "button", class: "ghost", onclick: () => done(null), text: T("Cancel") }),
            h("button", { type: "button", class: "primary", text: T("Use it"), onclick: () => {
              const on = radios.map((r) => r.querySelector("input")).find((i) => i.checked);
              done(on ? on.value : null);
            } })),
        ], () => { if (!answered) resolve(null); });
      });
      if (pick === null) {
        try { await post("/api/remotes/answer", { ticket, cancel: true }); } catch (err) { /* the server drops it after 10 minutes anyway */ }
        return false;
      }
      openDialog([h("h2", { text: T("Connecting …") }), h("p", { class: "muted", text: T("Checking the chosen drive …") })]);
      res = await post("/api/remotes/answer", { ticket, answer: pick });
    }
    return true;
  }

  // MEGA signs in with e-mail address, password and two-factor code; the
  // program keeps only the session. inputs gets rclone's names.
  function megaFields(inputs, user) {
    inputs.user = h("input", { type: "email", value: user || "", autocomplete: "username", spellcheck: "false" });
    inputs.pass = h("input", { type: "password", autocomplete: "current-password" });
    inputs["2fa"] = h("input", { type: "text", inputmode: "numeric", autocomplete: "one-time-code", maxlength: "7", placeholder: "123456" });
    return [
      field(T("E-mail address"), inputs.user),
      field(T("Password"), inputs.pass),
      field(T("Two-factor code"), inputs["2fa"], T("The six digits of your authenticator app. Leave it empty if your account has no two-factor authentication.")),
      h("p", { class: "hint", text: T("The program signs in once and keeps only the session MEGA gives it, never your password. If MEGA ends the session (a new password, signing out everywhere), sign in again here.") }),
    ];
  }

  async function newRemote() {
    let backends = [];
    try { backends = (await get("/api/backends")).backends; } catch (err) { toast(T(err.msg, err.args), true); return; }
    // The services the program knows first, the rest of rclone's list after.
    const known = ["pcloud", "drive", "onedrive", "dropbox", "mega"];
    const sorted = backends.filter((b) => known.includes(b.type)).sort((a, b) => known.indexOf(a.type) - known.indexOf(b.type))
      .concat(backends.filter((b) => !known.includes(b.type)));
    const type = h("select", {}, sorted.map((b) => option(b.type, known.includes(b.type) ? b.title : b.type + ": " + b.description, b.type === "pcloud")));
    const name = h("input", { type: "text", value: "pcloud", spellcheck: "false" });
    const opts = h("div");
    const optsBox = h("details", {}, h("summary", { text: T("Options") }), opts);
    const appBox = h("div");
    const hints = h("div");
    const inputs = {};
    let app = null;
    function render() {
      const b = backends.find((x) => x.type === type.value);
      opts.replaceChildren();
      for (const k of Object.keys(inputs)) delete inputs[k];
      app = CloudApps.offersApp(b) ? CloudApps.card(b, "add") : null;
      optsBox.hidden = !!b && b.type === "mega";
      appBox.replaceChildren(...(app ? [app.node] : []));
      hints.replaceChildren(...(b && b.oauth ? CloudApps.signInHints(b, false).slice(0, 1) : []));
      if (b && b.type === "onedrive") hints.append(h("p", { class: "hint", text: T("The program uses rclone's access to OneDrive: personal Microsoft accounts cannot have an app of their own.") }));
      if (!b) return;
      if (b.type === "mega") {
        appBox.replaceChildren(...megaFields(inputs));
        return;
      }
      for (const o of b.options) {
        let input;
        if (o.examples && o.examples.length && !o.secret) {
          input = h("select", {}, option("", o.required ? "" : T("(default)")), o.examples.map((x) => option(x, x, x === o.default)));
        } else {
          input = h("input", { type: o.secret ? "password" : "text", value: o.secret ? "" : (o.default === "<nil>" ? "" : o.default), spellcheck: "false", autocomplete: "off" });
        }
        inputs[o.name] = input;
        opts.append(field(o.name + (o.required ? " *" : ""), input, o.help));
      }
    }
    type.addEventListener("change", () => { name.value = type.value; render(); });
    const errBox = h("div", { class: "error-box", hidden: true });
    const go = h("button", { type: "submit", class: "primary", text: T("Connect") });
    openDialog(h("form", { onsubmit: (e) => { e.preventDefault(); busy(go, T("Connecting … (up to 5 minutes for a login)"), async () => {
      showError(errBox, null);
      const params = {};
      for (const [k, input] of Object.entries(inputs)) if (input.value !== "") params[k] = input.value;
      const codes = app ? app.values() : { clientId: "", clientSecret: "" };
      const b = backends.find((x) => x.type === type.value);
      if (b && b.oauth) {
        hints.replaceChildren(...CloudApps.signInHints(b, codes.clientId !== ""));
        const away = signInAway();
        if (away) hints.append(away);
      }
      try {
        const res = await post("/api/remotes/create", { name: name.value.trim(), type: type.value, params, ...codes });
        if (!await answerAsks(res)) { toast(T("Cancelled. The connection was not added.")); clouds(); return; }
        toast(T("Connection added."));
        clouds();
      } catch (err) {
        if (!document.body.contains(errBox)) { toast(T(err.msg, err.args) + (err.hint ? " " + T(err.hint, err.args) : ""), true); clouds(); return; }
        showError(errBox, err);
      }
    }); } },
      h("h2", { text: T("New connection") }),
      field(T("Kind of cloud"), type), field(T("Name"), name, T("Short, without spaces, for example pcloud.")),
      appBox, hints, optsBox, errBox,
      buttons(h("button", { type: "button", class: "ghost", text: T("Back"), onclick: clouds }), go)));
    render();
  }

  // ---------- settings ----------

  async function settings() {
    let prefs = { lockMinutes: 15 };
    let auto = { supported: false, enabled: false };
    let where = { browsers: [], address: "" };
    let withUs = { supported: false, enabled: false }; // stays so on other devices: there is no such route there
    try {
      [prefs, auto, where, withUs] = await Promise.all([get("/api/settings"), get("/api/autostart"), get("/api/browsers"), get("/api/openwith").catch(() => withUs)]);
    } catch (err) { toast(T(err.msg, err.args), true); return; }
    const browser = h("select", {}, option("", T("The default browser"), !prefs.browser),
      where.browsers.map((b) => option(b.id, b.name, b.id === prefs.browser)));
    if (prefs.browser && !where.browsers.some((b) => b.id === prefs.browser)) browser.value = "";
    const copyRow = (text, label) => {
      const box = h("input", { type: "text", readonly: true, value: text, class: "mono", onfocus: (e) => e.target.select() });
      const btn = h("button", { type: "button", class: "ghost", text: T("Copy") });
      btn.addEventListener("click", async () => {
        try { await navigator.clipboard.writeText(text); toast(T("Copied.")); } catch (err) { box.select(); toast(T("Press Ctrl+C to copy."), true); }
      });
      return field(label, h("div", { class: "copyrow" }, box, btn));
    };
    const autostart = h("input", { type: "checkbox", checked: auto.enabled || undefined });
    const explorer = h("input", { type: "checkbox", id: "set-explorer", checked: withUs.enabled || undefined });
    const lock = h("select", {}, [0, 5, 15, 30, 60, 240].map((m) => option(String(m), m === 0 ? T("Never") : T("{n} minutes", { n: m }), m === prefs.lockMinutes)));
    if (![0, 5, 15, 30, 60, 240].includes(prefs.lockMinutes)) lock.append(option(String(prefs.lockMinutes), T("{n} minutes", { n: prefs.lockMinutes }), true));
    const theme = h("select", {}, ["", "light", "dark", "black"].map((t) => option(t, { "": T("Like the system"), light: T("Light"), dark: T("Dark"), black: T("Black") }[t], UI.themeNow() === t)));
    const lang = h("select", {}, option("en", "English", I18N.lang() === "en"), option("de", "Deutsch", I18N.lang() === "de"));
    const parallel = h("input", { type: "number", min: "1", max: "16", step: "1", value: String(prefs.uploadsParallel || 4) });
    const speed = h("input", { type: "text", inputmode: "decimal", placeholder: T("no limit"), value: prefs.uploadMaxMBps ? String(prefs.uploadMaxMBps) : "" });
    // The words clean names leave out behind the title (0.35.1).
    const nameFilter = h("textarea", { rows: "3", spellcheck: "false", class: "mono" });
    nameFilter.value = prefs.nameFilterText || "";
    const filterBack = h("button", { type: "button", class: "ghost", text: T("Back to the standard"), onclick: () => { nameFilter.value = prefs.nameFilterDefault || ""; } });
    const oldPw = h("input", { type: "password", autocomplete: "current-password" });
    const newPw = h("input", { type: "password", autocomplete: "new-password" });
    const newPw2 = h("input", { type: "password", autocomplete: "new-password" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const pwErr = h("div", { class: "error-box", hidden: true });
    const save = h("button", { type: "submit", class: "primary", text: T("Save") });
    const change = h("button", { type: "button", class: "ghost", text: T("Change master password") });
    change.addEventListener("click", () => busy(change, T("Saving …"), async () => {
      showError(pwErr, null);
      if (newPw.value !== newPw2.value) { showError(pwErr, { msg: "The two new passwords differ.", hint: "Type the new master password twice the same way." }); return; }
      try {
        await post("/api/master/change", { old: oldPw.value, new: newPw.value });
        oldPw.value = newPw.value = newPw2.value = "";
        if (document.body.classList.contains("service")) {
          showError(pwErr, { msg: "Master password changed. This server still opens itself with the old one after a restart.", hint: "On the server, run: sudo cryptcentral-setup master" });
        } else toast(T("Master password changed."));
      } catch (err) { showError(pwErr, err); }
    }));
    openDialog(h("form", { onsubmit: (e) => { e.preventDefault(); busy(save, T("Saving …"), async () => {
      showError(errBox, null);
      try {
        const mbps = speed.value.trim() === "" ? 0 : Number(speed.value.trim().replace(",", "."));
        if (!(mbps >= 0)) { showError(errBox, { msg: "The upload speed must be between 0.1 and 10000 MB/s.", hint: "Leave it empty for no limit." }); return; }
        await post("/api/settings", { lockMinutes: parseInt(lock.value, 10), uploadsParallel: parseInt(parallel.value, 10) || 0, uploadMaxMBps: mbps, browser: browser.value, nameFilter: nameFilter.value });
        if (auto.supported && autostart.checked !== auto.enabled) await post("/api/autostart", { enabled: autostart.checked });
        if (withUs.supported && explorer.checked !== withUs.enabled) await post("/api/openwith", { enabled: explorer.checked });
        UI.setTheme(theme.value);
        I18N.set(lang.value);
        closeDialog();
        toast(T("Saved."));
      } catch (err) { showError(errBox, err); }
    }); } },
      h("h2", { text: T("Settings") }),
      field(T("Lock the page after"), lock, T("Only the page locks: films keep playing, the vaults stay open. Unlock with the master password.")),
      auto.supported ? h("label", { class: "check" }, autostart, h("span", { text: T("Start with the computer (waits in the tray)") })) : null,
      auto.supported ? h("p", { class: "hint", text: T("After a restart the program waits in the tray, locked. Click its icon to open the page.") }) : null,
      withUs.supported ? h("label", { class: "check" }, explorer, h("span", { text: T("\"Open with CryptCentral\" in the menu of the Windows Explorer") })) : null,
      withUs.supported ? h("p", { class: "hint", text: T("For a file, a folder or a drive. Windows 11 shows it under \"Show more options\". Switch it off before you delete the program.") }) : null,
      h("div", { class: "grid2" }, field(T("Look"), theme), field(T("Language"), lang)),
      h("div", { class: "grid2" }, field(T("Uploads at the same time"), parallel), field(T("Upload speed in MB/s"), speed)),
      h("p", { class: "hint", text: T("For files that go into a cloud, from a drive or this page, for all vaults together. Empty: no limit. A vault in a folder of a cloud app is not slowed down: there the app uploads.") }),
      field(T("Open the page in"), browser, T("Browsers play different formats: when a film does not play in one, try another (Firefox, Chrome, Edge, Brave).")),
      h("details", {}, h("summary", { text: T("Open the page in another browser") }),
        h("p", { class: "hint", text: T("Type this address into any browser on this computer and enter the master password there:") }),
        copyRow(where.address, T("Address"))),
      h("details", {}, h("summary", { text: T("Clean names: words to leave out") }),
        h("p", { class: "hint", text: T("Clean names keep the title with year or episode, then resolution, hdr and codec. These words go when they stand behind the title, never inside it. Separate them by commas.") }),
        nameFilter, filterBack),
      errBox,
      h("details", {}, h("summary", { text: T("Change master password") }),
        field(T("Current master password"), oldPw), field(T("New master password"), newPw), field(T("Repeat the new master password"), newPw2), pwErr, change),
      buttons(cancel(), save)));
  }

  // ---------- accounts for other devices ----------

  // The accounts other devices (TV, phone, another PC) sign in with: who
  // only watches, who also changes files, and per account the folders it
  // sees, ticked one folder at a time as in vault-player.
  async function accounts() {
    let res;
    try { res = await get("/api/accounts"); } catch (err) { toast(T(err.msg, err.args), true); return; }
    const where = network(res);
    const list = h("ul", { class: "list" }, res.accounts.map((a) => h("li", {},
      h("span", { class: "grow" }, h("span", { text: a.name }),
        h("span", { class: "hint", text: a.admin ? T("Administrator: sees everything and changes files") : a.vaults === 1 ? T("Watches only: sees something in 1 vault") : T("Watches only: sees something in {n} vaults", { n: a.vaults }) }),
        a.step || a.must ? h("span", { class: "hint", text: a.step ? T("Second step (2FA): on") : T("Second step (2FA): not set up yet") }) : null),
      h("button", { type: "button", class: "link", text: T("Open"), onclick: () => accountPage(a.id) }))));
    if (!res.accounts.length) list.replaceChildren(h("li", {}, h("span", { class: "muted", text: T("No account yet.") })));
    openDialog([
      h("h2", { text: T("Accounts for other devices") }),
      h("h3", { text: T("Home network") }),
      where,
      h("h3", { text: T("Accounts") }),
      list,
      buttons(cancel(T("Close")), h("button", { type: "button", class: "primary", text: T("New account"), onclick: newAccount })),
    ]);
  }

  // The access from other devices: the switch for the home network, the
  // addresses for browsers and video players, the Windows firewall.
  function network(res, note) {
    const box = h("div", { class: "network" });
    const on = h("input", { type: "checkbox", checked: res.remote || undefined, disabled: res.fixed || !res.offered || undefined });
    const port = h("input", { type: "number", min: "1024", max: "65535", step: "1", value: String(res.port), class: "port", disabled: res.fixed || undefined });
    const errBox = h("div", { class: "error-box", hidden: true });
    const apply = h("button", { type: "button", class: "ghost", text: T("Apply") });
    const send = (wantOn) => busy(apply, T("Saving …"), async () => {
      showError(errBox, null);
      on.disabled = true;
      try {
        const r = await post("/api/network", { on: wantOn, port: parseInt(port.value, 10) || 0 });
        box.replaceWith(network(Object.assign({}, res, r), r.note));
      } catch (err) {
        showError(errBox, err);
        on.checked = res.remote;
        on.disabled = false;
      }
    });
    on.addEventListener("change", () => send(on.checked));
    apply.addEventListener("click", () => send(true));
    const add = (...nodes) => box.append(...nodes.filter((n) => n)); // append writes null as text
    const links = res.links || [];
    const dav = links.map((l) => l + "dav/");
    add(
      res.fixed
        ? h("p", { class: "hint", text: T("Set in the settings file (remoteAddress): {address}.", { address: res.address }) })
        : h("div", { class: "row" },
          h("label", { class: "check grow" }, on, h("span", { text: T("Devices in the home network may sign in (TV, phone, another PC)") })),
          h("label", { class: "row", title: T("Port") }, h("span", { class: "hint", text: T("Port") }), port),
          res.remote ? apply : null),
      errBox,
      note === "declined" ? h("p", { class: "warn-box", text: T("Windows did not change its firewall (the question was answered with No). Devices may not get in: use Allow in the firewall below.") }) : null,
      note === "failed" ? h("p", { class: "warn-box", text: T("The Windows firewall could not be changed. The log has the details.") }) : null);
    if (res.remote) {
      add(
        h("p", { text: T("In a browser of the other device:") }),
        ...links.map((l) => h("p", { class: "mono selectable", text: l })),
        links.length ? null : h("p", { class: "hint", text: T("Listening at {address}.", { address: res.address }) }),
        h("p", { text: T("In a video player such as Infuse, Kodi or VLC: a WebDAV share with the name of an account and a streaming password (open the account to make one).") }),
        ...dav.map((l) => h("p", { class: "mono selectable", text: l })),
        links.length ? h("p", { class: "hint", text: T("In Infuse: Settings > Shares > Add share > WebDAV. Address {host}, port {port}, path /dav, then the name of the account and the streaming password.", { host: new URL(links[links.length - 1]).hostname, port: new URL(links[links.length - 1]).port || "80" }) }) : null,
        h("p", { class: "hint", text: T("At home the files travel unlocked, protected by the password only. Switch it on only in your own network, never in a hotel or café, and never open the port on your router.") }));
      firewall(box);
    }
    return box;
  }

  // firewall shows what the Windows firewall does with the port (only on
  // Windows; reading it takes a moment).
  async function firewall(box) {
    let res;
    try { res = await get("/api/firewall"); } catch (err) { return; }
    const st = res.firewall;
    if (!st.supported) return;
    const line = h("div", { class: res.ok && !st.public ? "ok-box" : "warn-box" });
    const allow = h("button", { type: "button", class: "ghost", text: T("Allow in the firewall") });
    allow.addEventListener("click", () => busy(allow, T("Waiting for Windows …"), async () => {
      try { await post("/api/firewall/allow", {}); line.remove(); firewall(box); toast(T("Saved.")); } catch (err) { toast(T(err.msg, err.args), true); }
    }));
    const says = [];
    if (res.ok) says.push(T("Windows firewall: devices of a private home network get in at port {port}, nothing more.", { port: res.port }));
    if (!st.rule) says.push(T("Windows firewall: no rule for the home network yet."));
    if (st.blocked) says.push(T("A rule of the Windows firewall blocks this program (made when its question was cancelled)."));
    if (st.wide) says.push(T("A rule of the Windows firewall lets this program in from public networks too."));
    if (st.public) says.push(T("Windows counts a network of this computer as public: devices there cannot get in. Change it in Windows Settings > Network & internet > your connection > Network profile type."));
    says.forEach((t) => line.append(h("p", { text: t })));
    if (!res.ok) line.append(h("p", { class: "hint", text: T("Allow in the firewall makes one rule: this program, port {port}, private networks, the local subnet only. Other rules of this program are removed. Windows asks for permission.", { port: res.port }) }), allow);
    box.append(line);
  }

  // A password field that shows what is typed: the owner passes it on.
  const shownPassword = () => h("input", { type: "text", autocomplete: "off", spellcheck: "false", autocapitalize: "none", class: "mono" });

  function newAccount() {
    const name = h("input", { type: "text", autocomplete: "off", spellcheck: "false", placeholder: T("for example Living room") });
    const pw = shownPassword();
    const admin = h("input", { type: "checkbox" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const ok = h("button", { type: "submit", class: "primary", text: T("Create") });
    openDialog(h("form", { onsubmit: (e) => { e.preventDefault(); busy(ok, T("Saving …"), async () => {
      showError(errBox, null);
      try {
        const r = await post("/api/accounts/add", { name: name.value.trim(), password: pw.value, admin: admin.checked });
        accountPage(r.account.id, ["note", T("Created. Now tick what it may see.")]);
      } catch (err) { showError(errBox, err); }
    }); } },
      h("h2", { text: T("New account") }),
      field(T("Name"), name, T("A person or a device, for example Anna or Living room TV.")),
      field(T("Password"), pw, T("At least 8 characters. Easy to type on a TV remote: for example four short words.")),
      h("label", { class: "check" }, admin, h("span", { text: T("Administrator: sees everything and may change files") })),
      errBox,
      buttons(h("button", { type: "button", class: "ghost", text: T("Back"), onclick: accounts }), ok)));
  }

  async function accountPage(id, notice) {
    let acc, vaults;
    try {
      const [res, vs] = await Promise.all([get("/api/accounts"), get("/api/vaults")]);
      acc = res.accounts.find((a) => a.id === id);
      vaults = vs.vaults.slice().sort((a, b) => UI.compare(a.name, b.name));
    } catch (err) { toast(T(err.msg, err.args), true); return; }
    if (!acc) { accounts(); return; }
    const errBox = h("div", { class: "error-box", hidden: true });
    const send = async (what, body) => {
      showError(errBox, null);
      try {
        await post("/api/accounts/change", Object.assign({ id, what }, body));
        toast(T("Saved."));
        if (what !== "password") accountPage(id);
        return true;
      } catch (err) { showError(errBox, err); return false; }
    };
    const change = (what, body, button) => busy(button, T("Saving …"), () => send(what, body));
    const name = h("input", { type: "text", value: acc.name, autocomplete: "off", spellcheck: "false" });
    const saveName = h("button", { type: "button", class: "ghost", text: T("Rename") });
    saveName.addEventListener("click", () => change("name", { name: name.value.trim() }, saveName));
    const pw = shownPassword();
    const savePw = h("button", { type: "button", class: "ghost", text: T("Set") });
    savePw.addEventListener("click", () => change("password", { password: pw.value }, savePw).then((ok) => { if (ok) pw.value = ""; }));
    const role = h("select", {}, option("watch", T("Watches only"), !acc.admin), option("admin", T("Administrator: also changes files"), acc.admin));
    role.addEventListener("change", async () => {
      role.disabled = true;
      if (!await send("admin", { admin: role.value === "admin" })) { role.disabled = false; role.value = acc.admin ? "admin" : "watch"; }
    });
    const must = h("input", { type: "checkbox", checked: acc.must || undefined });
    must.addEventListener("change", async () => {
      must.disabled = true;
      if (!await send("must", { must: must.checked })) { must.disabled = false; must.checked = acc.must; }
    });
    const stepOff = h("button", { type: "button", class: "ghost danger-text", text: T("Switch off its second step") });
    stepOff.addEventListener("click", async () => {
      const yes = await confirmDialog(T("Switch off the second step of {name}?", { name: acc.name }), T("For when the phone with the codes is gone. Its devices are signed out, then the password is enough until it is set up anew."), T("Switch off"), true);
      if (!yes || await send("stepoff", {})) accountPage(id);
    });
    const remove = h("button", { type: "button", class: "ghost danger-text", text: T("Remove account") });
    remove.addEventListener("click", async () => {
      if (!await confirmDialog(T("Remove the account {name}?", { name: acc.name }), T("Devices signed in with it are signed out. Its places in films are deleted. The vaults are not touched."), T("Remove"), true)) { accountPage(id); return; }
      try { await post("/api/accounts/remove", { id }); toast(T("Removed.")); } catch (err) { toast(T(err.msg, err.args), true); }
      accounts();
    });
    openDialog([
      h("h2", { text: acc.name }),
      notice ? h("p", { class: notice[0], text: notice[1] }) : null,
      field(T("Name"), h("div", { class: "copyrow" }, name, saveName)),
      field(T("New password"), h("div", { class: "copyrow" }, pw, savePw), T("At least 8 characters. Devices signed in with the old one are signed out.")),
      field(T("May"), role),
      errBox,
      h("h3", { text: T("Second step (2FA)") }),
      h("p", { class: "hint", text: acc.step ? T("It is on: signing in also asks for a code of the app on the phone.") : T("It is off. Whoever uses the account switches it on: Menu > Sign-in and security.") }),
      h("label", { class: "check" }, must, h("span", { text: T("This account must have a second step") },
        h("span", { class: "hint", text: T("Until it is set up, the account sees nothing, and video players get in with a streaming password only.") }))),
      acc.step ? h("div", { class: "row" }, stepOff) : null,
      h("h3", { text: T("Streaming passwords") }),
      Second.players(acc.players, acc.id, acc.step || acc.must, () => accountPage(id)),
      acc.admin
        ? h("p", { class: "note", text: T("Administrators see all vaults and everything in them.") })
        : ticks(acc, vaults),
      buttons(remove, h("button", { type: "button", class: "ghost", text: T("Back"), onclick: accounts }), h("button", { type: "button", class: "primary", text: T("Done"), onclick: closeDialog })),
    ]);
  }

  const stateText = (s) => (s === "shared" ? T("Shared") : s === "partly" ? T("Partly") : T("Hidden"));

  // ticks: what the account sees, one folder of one vault at a time. A tick
  // shares a folder with all it holds; a box half filled means something
  // inside is ticked or left out.
  function ticks(acc, vaults) {
    const wrap = h("div", { class: "ticks-box" });
    if (!vaults.length) { wrap.append(h("p", { class: "muted", text: T("No vault yet.") })); return wrap; }
    const vaultSel = h("select", {}, vaults.map((v) => option(v.id, v.name)));
    const crumbs = h("nav", { class: "crumbs" });
    const top = h("label", { class: "check" });
    const listBox = h("ul", { class: "ticks" });
    const errBox = h("div", { class: "error-box", hidden: true });
    let vault = vaults[0].id, dir = "", run = 0;

    const box = (state, onTick) => {
      const b = h("input", { type: "checkbox" });
      b.checked = state === "shared";
      b.indeterminate = state === "partly";
      b.addEventListener("change", () => onTick(state !== "shared", b));
      return b;
    };
    async function tick(p, allow, b) {
      b.disabled = true;
      showError(errBox, null);
      try { await post("/api/accounts/tick", { account: acc.id, vault, path: p, allow }); } catch (err) { showError(errBox, err); }
      load();
    }
    async function load() {
      const mine = ++run;
      let res;
      try {
        res = await get("/api/accounts/ticks", { account: acc.id, vault, path: dir });
      } catch (err) {
        if (mine === run) showError(errBox, err);
        return;
      }
      if (mine !== run) return;
      showError(errBox, null);
      const parts = dir ? dir.split("/") : [];
      const crumb = (text, p) => h("button", { type: "button", text, onclick: () => { dir = p; load(); } });
      crumbs.replaceChildren(crumb(vaults.find((v) => v.id === vault).name, ""),
        ...parts.flatMap((part, i) => [h("span", { class: "sep", text: "›" }), crumb(part, parts.slice(0, i + 1).join("/"))]));
      top.replaceChildren(box(res.state, (allow, b) => tick(dir, allow, b)),
        h("span", { text: dir ? T("Everything in this folder") : T("The whole vault") }),
        h("span", { class: "pill " + res.state, text: stateText(res.state) }));
      const entries = res.entries.slice().sort((a, b) => (a.dir === b.dir ? UI.compare(a.name, b.name) : a.dir ? -1 : 1));
      listBox.replaceChildren(...entries.map((e) => h("li", {},
        h("label", { class: "tick", title: T("Share") }, box(e.state, (allow, b) => tick(e.path, allow, b))),
        h("button", { type: "button", class: "go", disabled: !e.dir || undefined, title: e.dir ? T("Open") : "", onclick: () => { if (e.dir) { dir = e.path; load(); } } },
          h("span", { text: (e.dir ? "📁 " : "") + e.name })),
        h("span", { class: "pill " + e.state, text: stateText(e.state) }))));
      if (!entries.length) listBox.replaceChildren(h("li", {}, h("span", { class: "muted", style: "padding-left: 12px", text: T("This folder is empty.") })));
    }
    vaultSel.addEventListener("change", () => { vault = vaultSel.value; dir = ""; load(); });
    wrap.append(h("h3", { text: T("What it sees") }),
      h("p", { class: "hint", text: T("Tick a folder to share it with everything in it. Tap a folder's name to tick only some of what it holds. Nothing is shared until it is ticked.") }),
      field(T("Vault"), vaultSel), crumbs, top, listBox, errBox);
    load();
    return wrap;
  }

  // ---------- forgotten master password ----------

  async function forgot(onDone) {
    const ok = await confirmDialog(T("Forgot the master password?"),
      T("Without it the saved vaults and cloud connections cannot be read. You can start again with a new master password: the old keyring is set aside, not deleted. Your vaults are not touched; add them again with their password and salt (emergency sheet)."),
      T("Start again"), true);
    if (!ok) return;
    const word = h("input", { type: "text", spellcheck: "false", autocomplete: "off" });
    const errBox = h("div", { class: "error-box", hidden: true });
    const go = h("button", { type: "submit", class: "primary danger-bg", text: T("Start again") });
    openDialog(h("form", { onsubmit: (e) => { e.preventDefault(); busy(go, "", async () => {
      try { await post("/api/reset", { confirm: word.value.trim() }); closeDialog(); onDone(); } catch (err) { showError(errBox, err); }
    }); } },
      h("h2", { text: T("Start again") }),
      field(T("Type RESET to confirm."), word), errBox, buttons(cancel(), go)));
  }


  // ---------- export and import of vaults (0.30) ----------

  // transfer: the vaults with their cloud connections into a file sealed
  // with a password of its own, and such a file into this program.
  function transfer() {
    openDialog([
      h("h2", { text: T("Export and import vaults") }),
      h("p", { class: "muted", text: T("Takes vaults with their cloud connections (sign-in, own app, own name) and settings to another computer or server. The file is encrypted with a password you choose for it.") }),
      h("p", { class: "hint", text: T("Not in the file: accounts for other devices, portal logins, drive letters and connect on start. They belong to each computer.") }),
      buttons(cancel(T("Close")),
        h("button", { type: "button", class: "ghost", text: T("Import vaults"), onclick: importVaults }),
        h("button", { type: "button", class: "primary", text: T("Export vaults"), onclick: exportVaults })),
    ]);
  }

  // saveText gives the user a text file: a download, or on an iPhone's
  // home screen app the share sheet (it cannot save a download there).
  async function saveText(name, text) {
    const file = new File([text], name, { type: "application/octet-stream" });
    const apple = /iPad|iPhone|iPod/.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
    if (apple && navigator.canShare && navigator.canShare({ files: [file] })) {
      try { await navigator.share({ files: [file] }); return; } catch (err) { if (err && err.name === "AbortError") return; }
    }
    const url = URL.createObjectURL(file);
    const a = h("a", { href: url, download: name });
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 60000);
  }

  async function exportVaults() {
    let list = [];
    try { list = ((await get("/api/vaults")).vaults || []).filter((v) => !v.plain); } catch (err) { toast(T(err.msg, err.args), true); return; }
    const ticks = list.map((v) => h("input", { type: "checkbox", value: v.id, checked: true }));
    const master = h("input", { type: "password", autocomplete: "current-password", required: true });
    const pass = h("input", { type: "password", autocomplete: "new-password", minlength: "8", required: true });
    const again = h("input", { type: "password", autocomplete: "new-password", minlength: "8", required: true });
    const errBox = h("div", { class: "error-box", hidden: true });
    const result = h("div", { class: "result" });
    const go = h("button", { type: "submit", class: "primary", text: T("Export") });
    openDialog(h("form", { onsubmit: (e) => { e.preventDefault(); busy(go, T("Encrypting …"), async () => {
      showError(errBox, null);
      result.replaceChildren();
      if (pass.value !== again.value) { showError(errBox, { msg: "The two passwords are not the same.", hint: "Type the password of the file twice." }); return; }
      const ids = ticks.filter((t) => t.checked).map((t) => t.value);
      try {
        const res = await post("/api/vaults/export", { ids, master: master.value, password: pass.value });
        await saveText(res.name, res.content);
        result.append(h("p", { class: "ok-box", text: T("{n} vaults exported into {file}. Keep the password apart from the file.", { n: ids.length, file: res.name }) }));
      } catch (err) { showError(errBox, err); }
    }); } },
      h("h2", { text: T("Export vaults") }),
      list.length ? h("div", { class: "choices" }, list.map((v, i) => h("label", { class: "check" }, ticks[i],
        h("span", {}, h("b", { text: v.name }), " ", h("span", { class: "muted", text: v.where }))))) :
        h("p", { class: "muted", text: T("There is no vault yet.") }),
      field(T("Master password"), master),
      field(T("Password of the file"), pass, T("At least 8 characters. It is asked when the file is imported.")),
      field(T("The same once more"), again),
      h("p", { class: "hint", text: T("OneDrive and Dropbox renew their sign-in now and then. When both computers use the same connection at the same time, one of them may need \"Sign in again\" later. Google Drive, pCloud and MEGA do not mind.") }),
      result, errBox,
      buttons(h("button", { type: "button", class: "ghost", text: T("Back"), onclick: transfer }), go)));
  }

  function importVaults() {
    const file = h("input", { type: "file", accept: ".ccexport,.cb2export,application/json,application/octet-stream", required: true });
    const pass = h("input", { type: "password", autocomplete: "off", required: true });
    const errBox = h("div", { class: "error-box", hidden: true });
    const listBox = h("div", { class: "choices" });
    const result = h("div", { class: "result" });
    const go = h("button", { type: "submit", class: "primary", text: T("Read the file") });
    let text = "", ticks = [];
    file.addEventListener("change", () => { text = ""; ticks = []; listBox.replaceChildren(); go.textContent = T("Read the file"); });
    openDialog(h("form", { onsubmit: (e) => { e.preventDefault(); busy(go, ticks.length ? T("Checking the keys …") : T("Reading …"), async () => {
      showError(errBox, null);
      result.replaceChildren();
      try {
        if (!ticks.length) {
          if (!file.files[0]) return;
          text = await file.files[0].text();
          const p = await post("/api/vaults/import/peek", { file: text, password: pass.value });
          ticks = p.vaults.map((v) => h("input", { type: "checkbox", value: v.id, checked: !v.known || undefined, disabled: v.known || undefined }));
          listBox.replaceChildren(...p.vaults.map((v, i) => h("label", { class: "check" }, ticks[i],
            h("span", {}, h("b", { text: v.name }), " ", h("span", { class: "muted", text: v.cloud ? v.cloud + " · " + v.where : v.where }),
              v.known ? h("span", { class: "hint", text: " " + T("(here already)") }) : null,
              v.local && !v.known ? h("span", { class: "hint", text: " " + T("(a folder on the other computer: only if the same path is here)") }) : null))));
          if (!ticks.some((t) => !t.disabled)) { result.append(h("p", { class: "ok-box", text: T("Every vault of the file is here already.") })); ticks = []; return; }
          go.textContent = T("Add the ticked vaults");
          return;
        }
        const ids = ticks.filter((t) => t.checked && !t.disabled).map((t) => t.value);
        const res = await post("/api/vaults/import", { file: text, password: pass.value, ids });
        result.append(h("p", { class: "ok-box", text: T("{clouds} connections and {vaults} vaults taken over.", { clouds: res.clouds.length, vaults: res.vaults.length }) }));
        for (const s of res.skipped) result.append(h("p", { class: "warn-box", text: s.name + ": " + T(s.reason) }));
        ticks = [];
        listBox.replaceChildren();
        go.textContent = T("Read the file");
        document.dispatchEvent(new Event("vaults-changed"));
      } catch (err) { showError(errBox, err); }
    }); } },
      h("h2", { text: T("Import vaults") }),
      h("p", { class: "muted", text: T("Choose a file made with \"Export vaults\" and enter its password. The keys of every vault are checked before it is added; nothing is added twice.") }),
      field(T("File"), file), field(T("Password of the file"), pass), listBox, result, errBox,
      buttons(h("button", { type: "button", class: "ghost", text: T("Back"), onclick: transfer }), go)));
  }

  return { addVault, addFolder, vaultSettings, clouds, newRemote, importFirst, accounts, settings, forgot, sheet, sheetAsk, transfer };
})();
