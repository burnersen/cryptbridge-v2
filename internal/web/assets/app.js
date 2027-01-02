// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// The page: lock screen and first start, start page with the vaults,
// "continue watching" and the search through all vaults, folders with
// search, the row "Up to …", menu, keys. The address keeps
// where you are (#v=<vault>&p=<path>), so back and reload work. On another
// device (state.remote) the lock screen asks for an account instead, and
// the page shows only what the account may see and do.
"use strict";

(() => {
  const { el, h, get, post, showError, toast, compare, size, dateTime } = UI;
  const STATE_EVERY = 20000; // ms between checks whether the page was locked (also from the tray)

  let state = null;        // answer of /api/state
  let vaults = [];
  let entries = [];        // entries of the open folder
  let hits = null;         // hits of the search in the open folder, null without one
  let hitsAre = null;      // ... what else is known of them: { found, updating }
  let folderSearch = { at: "", q: "" }; // the newest search in a folder, for "Back" of the browser
  let route = { vault: "", path: "" }; // computer: the page with the drives
  const NO_SEARCH = { q: "", hits: [], per: new Map(), done: true };
  let home = NO_SEARCH;    // the search through all vaults: per vault what it answered
  let cameFrom = "";       // after going up: the row to put the focus on
  let cameCenter = false;  // ... in the middle of the view (a hit of a search, 0.33)
  let searchTimer = 0;
  let searchRun = 0;
  let installPrompt = null;
  let asOwner = false;     // on another device: the owner signs in with the master password

  // ---------- icons (inline SVG, no files, no fonts) ----------

  const ICONS = {
    home: "M4 11l8-7 8 7v9h-5v-6H9v6H4z",
    dir: "M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z",
    video: "M3 6h13v12H3zM16 10l5-3v10l-5-3",
    audio: "M9 18V5l11-2v13M9 18a3 3 0 1 1-6 0 3 3 0 0 1 6 0zM20 16a3 3 0 1 1-6 0 3 3 0 0 1 6 0z",
    image: "M3 5h18v14H3zM3 16l5-5 4 4 3-3 6 6M15.5 9.5a1.5 1.5 0 1 1 0-.01",
    text: "M6 3h9l4 4v14H6zM14 3v5h5M9 12h7M9 16h7",
    subtitle: "M3 6h18v12H3zM7 12h4M13 12h4M7 15h10",
    pdf: "M6 3h9l4 4v14H6zM14 3v5h5M9 14h6",
    file: "M6 3h9l4 4v14H6zM14 3v5h5",
    computer: "M3 4h18v12H3zM8 20h8M12 16v4",
    disk: "M4 5h16v14H4zM4 14h16M8 16.5h.01M11 16.5h5",
    stick: "M8 9h8v12H8zM9.5 9V3h5v6M11.5 5.5h1",
    net: "M4 4h16v8H4zM12 12v5M4 19h5M15 19h5M9 17h6v4H9z",
    vault: "M4 5h16v14H4zM12 9v6M9 12h6M4 9h2M4 15h2",
  };
  function icon(kind) {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("class", "icon");
    svg.setAttribute("aria-hidden", "true");
    const p = document.createElementNS("http://www.w3.org/2000/svg", "path");
    p.setAttribute("d", ICONS[kind] || ICONS.file);
    svg.append(p);
    return svg;
  }

  // ---------- lock screen and first start ----------

  // askState asks the program who this page is. A page that stayed open over
  // an update (a phone keeps it for days) is still the one of the version
  // before and knows nothing of what is new: it loads itself anew (0.59.1),
  // once for each version. Nothing gets lost: the restart ended every
  // sign-in, so there was nothing going on any more but a file on its way.
  async function askState() {
    const s = await get("/api/state");
    const mine = document.documentElement.dataset.version;
    if (!mine || !s.version || s.version === mine || Files.uploading() || typing()) return s;
    try {
      if (sessionStorage.getItem("cc.renewed") === s.version) return s;
      sessionStorage.setItem("cc.renewed", s.version);
    } catch (err) { return s; } // no storage: rather old than loading for ever
    location.reload();
    return new Promise(() => {}); // the page ends here
  }

  // typing: a password half typed on the lock screen is not thrown away.
  const typing = () => !el("lock-view").hidden && el("lock-password") === document.activeElement && el("lock-password").value !== "" && !el("lock-submit").disabled;

  async function start() {
    try {
      state = await askState();
    } catch (err) {
      showLock();
      showError(el("lock-error"), err);
      return;
    }
    applyMode();
    if (pageOpen()) showMain();
    else showLock();
  }

  const remote = () => !!(state && state.remote);
  const pageOpen = () => (remote() ? state.running && state.signedIn && !state.mustStep : state.unlocked);

  // applyMode shows what this page may do: everything on this computer;
  // on another device an account, and only an administrator changes files.
  function applyMode() {
    UI.setMode(remote(), !remote() || !!state.admin);
    document.body.classList.toggle("service", !!state.service); // a server: its service manager ends it
    if (remote() && el("lock-user")) el("lock-user").remove(); // the name field is the user name there
  }

  function brandTag() {
    return remote() && state.name ? T("Signed in as {name}", { name: state.name }) : T("Your vaults, everywhere");
  }

  function showLock() {
    stopWaiting();
    Panes.leave();
    if (Panes.inside) Panes.locked();
    if (remote()) { showSignIn(); return; }
    const setup = !state || state.setup;
    el("lock-view").hidden = false;
    el("main-view").hidden = true;
    el("menu").hidden = true;
    if (UI.dialogOpen()) UI.closeDialog();
    el("lock-lead").textContent = setup
      ? T("Choose a master password. It protects the keys of your vaults on this computer. At least {n} characters.", { n: (state && state.minPassword) || 8 })
      : T("Locked. Enter the master password.");
    el("lock-repeat-field").hidden = !setup;
    el("lock-warn").hidden = !setup;
    document.querySelector(".lock-lang").classList.toggle("first", setup); // the language first, before anything is typed
    el("lock-autostart-field").hidden = !(setup && state && state.autostart);
    el("lock-repeat").required = setup;
    el("lock-forgot").hidden = setup;
    el("lock-submit").textContent = setup ? T("Start") : T("Unlock");
    el("lock-password").autocomplete = setup ? "new-password" : "current-password";
    el("lock-password").value = "";
    el("lock-repeat").value = "";
    el("lock-password").focus();
  }

  // The sign-in on another device: name and password of an account, or
  // (a server that allows it, over HTTPS) the owner's master password.
  function showSignIn() {
    el("lock-view").hidden = false;
    el("main-view").hidden = true;
    el("menu").hidden = true;
    if (UI.dialogOpen()) UI.closeDialog();
    if (!state.owner) asOwner = false;
    askCode(false);
    el("lock-lead").textContent = asOwner
      ? T("Sign in as the owner with the master password.")
      : state.running
        ? T("Sign in with the name and password you got from the owner of CryptCentral.")
        : T("The program is locked on its computer. Ask its owner to unlock it.");
    el("lock-owner").hidden = !state.owner;
    el("lock-owner").textContent = asOwner ? T("Sign in with an account") : T("Sign in as the owner (master password)");
    el("lock-name-field").hidden = asOwner;
    el("lock-name").required = !asOwner;
    el("lock-password-label").textContent = asOwner ? T("Master password") : T("Password");
    el("lock-repeat-field").hidden = true;
    el("lock-warn").hidden = true;
    el("lock-autostart-field").hidden = true;
    el("lock-repeat").required = false;
    el("lock-forgot").hidden = true;
    el("lock-passkey").hidden = el("lock-passkey-hint").hidden = !(state.passkeys && Second.canPasskey());
    el("lock-submit").textContent = T("Sign in");
    el("lock-password").value = "";
    (asOwner || el("lock-name").value ? el("lock-password") : el("lock-name")).focus();
    if (state.running && state.signedIn && state.mustStep) mustStep();
  }

  // askCode shows the field for the second step (second.js), once the
  // program asked for it.
  function askCode(on) {
    el("lock-code-field").hidden = !on;
    el("lock-trust-field").hidden = !on;
    el("lock-code").required = on;
    el("lock-code").value = "";
    if (!on) el("lock-trust").checked = false;
    else el("lock-code").focus();
  }

  // mustStep: the owner wants a second step for this account; nothing else
  // opens before it is set up. Closing the dialog signs out.
  function mustStep() {
    Second.must(async () => { UI.closeDialog(); await restate(); if (pageOpen()) showMain(); else showLock(); },
      () => { UI.closeDialog(); signOut(); });
  }

  // After wrong tries the program asks to wait, half a minute at most; then
  // the page sends the same once more by itself, until somebody types.
  let waiting = 0;
  function stopWaiting() {
    if (!waiting) return;
    clearInterval(waiting);
    waiting = 0;
    showError(el("lock-error"), null);
  }
  // False when err is something else.
  function waitFor(err, again) {
    const seconds = err.status === 429 ? Number(err.args && err.args.seconds) : 0;
    if (!(seconds > 0)) return false;
    stopWaiting();
    const until = Date.now() + seconds * 1000;
    let shown = 0;
    const tick = () => {
      if (el("lock-view").hidden) { stopWaiting(); return; }
      const left = Math.ceil((until - Date.now()) / 1000);
      if (left > 0) {
        if (left !== shown) showError(el("lock-error"), new UI.ApiError(429, { error: { msg: err.msg, hint: "In {seconds} seconds it goes on by itself.", args: { seconds: left } } }));
        shown = left;
        return;
      }
      stopWaiting();
      if (el("lock-code").value && seconds > 15) askCode(true); // the one typed is not good any more
      else again();
    };
    waiting = setInterval(tick, 250);
    tick();
    return true;
  }

  async function signedIn() {
    state = await askState();
    el("lock-password").value = "";
    askCode(false);
    vaults = [];
    applyMode();
    if (!pageOpen()) { showLock(); return; }
    showMain();
  }

  // Face ID, a finger or Windows Hello in the place of all the fields.
  async function passkeySignIn() {
    stopWaiting();
    const box = el("lock-error");
    showError(box, null);
    await UI.busy(el("lock-passkey"), T("Checking …"), async () => {
      try { if (await Second.passkeySignIn()) await signedIn(); } catch (err) { showError(box, err); }
    });
  }

  async function submitSignIn() {
    const box = el("lock-error");
    showError(box, null);
    await UI.busy(el("lock-submit"), T("Checking …"), async () => {
      try {
        const step = { code: el("lock-code").value, trust: el("lock-trust").checked };
        const res = asOwner
          ? await post("/api/owner/unlock", Object.assign({ password: el("lock-password").value }, step))
          : await post("/api/account/signin", Object.assign({ name: el("lock-name").value.trim(), password: el("lock-password").value }, step));
        if (res.needsCode) { askCode(true); return; }
        await signedIn();
      } catch (err) {
        if (waitFor(err, submitSignIn)) return;
        showError(box, err);
        el(el("lock-code-field").hidden ? "lock-password" : "lock-code").select();
      }
    });
  }

  async function submitLock(e) {
    e.preventDefault();
    stopWaiting();
    if (remote()) submitSignIn(); else unlock();
  }

  async function unlock() {
    const setup = state && state.setup;
    const box = el("lock-error");
    showError(box, null);
    if (setup && el("lock-password").value !== el("lock-repeat").value) {
      showError(box, { msg: "The two passwords differ.", hint: "Type the same master password twice." });
      return;
    }
    await UI.busy(el("lock-submit"), T("Checking …"), async () => {
      try {
        await post(setup ? "/api/setup" : "/api/unlock", { password: el("lock-password").value });
        if (setup && state.autostart) {
          // Not worth stopping the start for: the settings show the state.
          try { await post("/api/autostart", { enabled: el("lock-autostart").checked }); } catch (err) { toast(T(err.msg, err.args), true); }
        }
        state = await askState();
        el("lock-password").value = el("lock-repeat").value = "";
        showMain();
      } catch (err) {
        if (waitFor(err, unlock)) return;
        showError(box, err);
        el("lock-password").select();
      }
    });
  }

  function showMain() {
    el("lock-view").hidden = true;
    el("main-view").hidden = false;
    el("brand-tag").textContent = brandTag();
    Look.load(); // the look kept with this sign-in
    Places.forget(); // whoever was here before
    placesKnown = false;
    Search.forget(); // so are the saved searches
    takeWanted();
    route = readRoute();
    render();
    openWanted();
    if (UI.mode.change) Files.watchJobs(); // jobs that run on from before the lock or a reload
  }

  // Called by UI when the program answers 401: the page was locked.
  async function locked() {
    Clip.locked();
    Panes.leave();
    if (Panes.inside) { Panes.locked(); return; } // the page around asks for the password
    if (el("lock-view").hidden) {
      state = Object.assign({}, state, { unlocked: false, setup: false, signedIn: false });
      await restate();
      showLock();
    }
  }

  // restate asks again who this page is: the owner who locked on another
  // device gets the sign-in of other devices back.
  async function restate() {
    try { state = await askState(); } catch (err) { setTimeout(backAgain, ASK_AGAIN[0]); } // keep what is known
    applyMode();
  }

  // Back on the page (again), it asks once more when no answer comes, and on
  // the lock screen too (0.62): one lost answer right after an update left the
  // page of the version before there.
  const ASK_AGAIN = [500, 1000, 2000, 4000]; // ms
  let askRun = 0;
  async function backAgain() {
    const run = ++askRun;
    for (const wait of ASK_AGAIN) {
      if (await watchLock(true) || run !== askRun) return;
      await pause(wait);
      if (run !== askRun || document.visibilityState !== "visible") return;
    }
  }

  // The program locks the page after the set idle time; this notices it
  // even when nobody clicks.
  // False when the program did not answer.
  async function watchLock(back) {
    const wasLocked = !el("lock-view").hidden;
    if ((wasLocked && back !== true) || document.visibilityState !== "visible") return true;
    try {
      const s = await askState();
      if (wasLocked || !el("lock-view").hidden) return true;
      if (remote() ? !(s.running && s.signedIn && !s.mustStep) : !s.unlocked) { state = s; locked(); }
      return true;
    } catch (err) { return false; } // the program is gone; the next click says so
  }

  async function signOut() {
    try { await post("/api/account/signout"); } catch (err) { /* signed out anyway: the cookie ends with the session */ }
    state = Object.assign({}, state, { signedIn: false });
    Look.signedOut();
    vaults = [];
    home = NO_SEARCH;
    folderSearch = { at: "", q: "" };
    showLock();
  }

  async function lockNow() {
    try { await post("/api/lock"); } catch (err) { /* locked anyway */ }
    state = Object.assign({}, state, { unlocked: false, setup: false });
    await restate();
    showLock();
  }

  // ---------- routing ----------

  function readRoute() {
    const q = new URLSearchParams(location.hash.slice(1));
    const two = !Panes.inside && Panes.read();
    if (two) return { vault: "", path: "", two };
    if (q.get("v") === "disks") return { vault: "", path: "", computer: true }; // no folder: what works on one leaves it alone
    return { vault: q.get("v") || "", path: q.get("p") || "" };
  }
  function go(vault, path) {
    const q = new URLSearchParams();
    if (vault) q.set("v", vault);
    if (vault && path) q.set("p", path);
    const hash = q.toString() ? "#" + q.toString() : "";
    if (location.hash !== hash) { stepped = true; location.hash = hash; } // hashchange renders
    else render();
    if (!hash) history.replaceState(null, "", location.pathname);
  }
  // What the Explorer opened with the program (0.70): its path comes behind
  // the # of the address, waits for the master password if need be, and does
  // not stay in the history.
  let wanted = "";
  function takeWanted() {
    const path = new URLSearchParams(location.hash.slice(1)).get("open");
    if (!path || Panes.inside) return false;
    wanted = path;
    history.replaceState(null, "", location.pathname);
    return true;
  }
  let playOnce = false; // the file openAt goes to opens as well
  async function openWanted() {
    const path = wanted;
    wanted = "";
    if (!path || remote()) return;
    try {
      const at = await post("/api/local/find", { path });
      if (at.dir) { go(at.vault, at.path); return; }
      playOnce = true;
      openAt(at.vault, parentOf(at), at.path);
    } catch (err) { toast(T(err.msg, err.args) + (err.hint ? "\n" + T(err.hint) : ""), true); }
  }

  // leaving ends what a folder still asks for once one goes on (0.67). A
  // browser sends six requests to one address at a time; the waiting
  // /api/changes of the folders before took them all, and the next folder
  // stayed empty for up to 25 seconds, until F5 (the user, 01.01.2027).
  // Whatever waits long for a folder takes leaving.signal.
  let leaving = new AbortController();
  let stepped = false; // the page itself went to the address, not "Back" of the browser
  function render() {
    if (el("main-view").hidden) return;
    leaving.abort();
    leaving = new AbortController();
    Places.left();
    searchRun++; // an answer for the folder before is no list of this one
    clearTimeout(searchTimer);
    clearTimeout(againTimer);
    // Back on the start page the search through all vaults is still there,
    // back in a folder the one in it.
    const back = !stepped && folderSearch.q && folderSearch.at === route.vault + "/" + route.path;
    stepped = false;
    Search.set(route.vault ? (back ? folderSearch.q : "") : home.q);
    el("search").placeholder = route.vault ? T("Search in this folder") : DiskSearch.placeholder();
    hits = null;
    el("computer-view").hidden = !route.computer;
    if (!route.two) Panes.leave();
    if (route.two) showTwo(); else if (route.vault) showFolder(); else if (route.computer) showComputer(); else showHome();
  }

  // Two windows side by side (panes.js): each is this page in a frame, and
  // this one only stands around them.
  function showTwo() {
    for (const id of ["home-view", "folder-view"]) el(id).hidden = true;
    el("search").hidden = true;
    Search.draw();
    Files.clear();
    Panes.show(route.two);
  }

  // The start page anew, without the search of before.
  function goHome() {
    if (Player.isOpen()) Player.close();
    home = NO_SEARCH;
    Panes.leave();
    go("", "");
  }

  // The drives of the computer (computer.js).
  async function showComputer() {
    if (!Computer.allowed()) { go("", ""); return; }
    el("home-view").hidden = true;
    el("folder-view").hidden = true;
    el("search").hidden = true;
    Search.draw();
    Files.clear();
    document.title = Computer.title() + " · CryptCentral";
    window.scrollTo(0, 0);
    Panes.named(Computer.title());
    const signal = leaving.signal;
    await Computer.show(true);
    if (!signal.aborted) focusCameFrom(el("computer-list"));
  }

  // ---------- start page ----------

  async function showHome() {
    el("home-view").hidden = false;
    el("folder-view").hidden = true;
    Files.clear();
    document.title = "CryptCentral";
    Panes.named("");
    const signal = leaving.signal;
    // Nobody waits for the disks: one that hangs answers late.
    const disks = DiskSearch.ids().join();
    DiskSearch.load().then(() => {
      if (signal.aborted || route.vault || route.computer || el("main-view").hidden) return;
      showSearch();
      if (home.q && DiskSearch.ids().join() !== disks) searchAll(home.q, true);
    });
    await loadVaults();
    if (signal.aborted) return; // in a folder meanwhile: without a vault its search field went away (0.68)
    showSearch();
    drawCards();
    window.scrollTo(0, 0);
    // A search through all vaults that was cut short by another search runs again.
    // What was found may have changed meanwhile: looked up again quietly.
    showHomeHits();
    if (home.q) searchAll(home.q, true);
    focusCameFrom(el("vaults-block"));
    if (remote() && UI.mode.change) Status.look(); // an administrator: the space at once
    else Status.paint();
    el("no-vaults").hidden = vaults.length > 0;
    if (!remote()) FirstSteps.show(el("first-steps"), vaults.filter((v) => !v.plain), () => render(), !!state.service).then((shown) => { if (shown) el("no-vaults").hidden = true; });
    else el("first-steps").hidden = true;
    el("no-vaults").textContent = remote()
      ? T("Nothing is shared with this account yet. Ask the owner of CryptCentral to tick folders for it.")
      : T("No vault yet. Add one with \"Add vault\": a folder on this computer, a folder of a cloud app such as pCloud Drive or MEGA, or a cloud connection.");
    loadContinue();
    Places.show();
    Tries.show(el("tries"), !remote());
    if (!driveChecks && !remote()) watchDrives();
  }

  // The field of the start page: there is something to search.
  function showSearch() {
    el("search").hidden = vaults.length === 0 && !DiskSearch.ready();
    el("search").placeholder = DiskSearch.placeholder();
    Search.draw();
  }

  // The vaults, and below them the ordinary folders (0.42).
  function drawCards() {
    const plain = vaults.filter((v) => v.plain);
    el("vault-list").replaceChildren(...vaults.filter((v) => !v.plain).map(vaultCard));
    el("folder-list").replaceChildren(...plain.map(vaultCard));
    el("folders-block").hidden = plain.length === 0;
    drawComputer();
  }

  // The card of this computer: at once, and once more with its name.
  let computerDrawn = false;
  function drawComputer() {
    el("computer-card").hidden = !Computer.allowed();
    if (!Computer.allowed()) return;
    el("computer-card").replaceChildren(Computer.card());
    if (computerDrawn) return;
    computerDrawn = true;
    Computer.ready().then(() => { if (!el("computer-card").contains(document.activeElement)) drawComputer(); });
  }

  // The mark of a folder without encryption.
  const openMark = () => h("span", { class: "badge open", title: T("The files in it lie on the disk as they are."), text: T("not encrypted") });

  async function loadVaults() {
    try {
      vaults = (await get("/api/vaults")).vaults;
      vaults.sort((a, b) => compare(a.name, b.name));
    } catch (err) {
      if (err.status !== 401) toast(T(err.msg, err.args), true);
    }
  }

  function vaultCard(v) {
    if (remote()) {
      // Another device learns only the name of a vault; an administrator
      // also sees how full it and its cloud are (0.29.12).
      const card = h("li", { class: "card vault-card", tabindex: "0", "data-path": v.id, "data-place": v.id, onclick: () => go(v.id, ""), onkeydown: (e) => { if (e.target === card && e.key === "Enter") go(v.id, ""); } },
        h("div", { class: "title" }, icon(v.plain ? "dir" : "vault"), h("span", { text: v.name }), v.plain ? openMark() : null),
        UI.mode.change ? h("div", { class: "vault-status", "data-id": v.id }) : null);
      return card;
    }
    const more = h("button", { type: "button", class: "more", "aria-label": T("Vault settings"), text: "⋯", onclick: (e) => {
      e.stopPropagation();
      Dialogs.vaultSettings(v, render);
    } });
    const card = h("li", { class: "card vault-card", tabindex: "0", "data-path": v.id, "data-place": v.id, onclick: () => go(v.id, ""), onkeydown: (e) => { if (e.target === card && e.key === "Enter") go(v.id, ""); } },
      h("div", { class: "title" }, icon(v.plain ? "dir" : "vault"), h("span", { text: v.name }), more),
      h("div", { class: "where", text: v.where }),
      h("div", { class: "drive-row" }, v.plain ? openMark() : Drives.chip(v, render)),
      h("div", { class: "vault-status", "data-id": v.id }));
    return card;
  }

  // Drives that connect by themselves (after unlocking, when a stick comes,
  // after a lost connection) take a moment: look again while one is on its
  // way and the start page shows.
  let driveChecks = 0;
  function watchDrives() {
    if (!Drives.waiting(vaults)) { driveChecks = 0; return; }
    driveChecks++;
    setTimeout(async () => {
      if (el("home-view").hidden) { driveChecks = 0; return; }
      await loadVaults();
      drawCards();
      Status.paint();
      watchDrives();
    }, 2000);
  }

  async function loadContinue() {
    let items = [];
    try { items = (await get("/api/continue")).items; } catch (err) { items = []; }
    if (items.some((it) => Computer.is(it.vault))) await Computer.ready();
    el("continue-block").hidden = items.length === 0 || home.q !== "";
    el("continue-clear").onclick = async () => {
      try { await post("/api/continue/clear", {}); } catch (err) { toast(T(err.msg, err.args), true); }
      loadContinue();
    };
    el("continue-list").replaceChildren(...items.map((it) => {
      const share = it.duration > 0 ? Math.round((it.position / it.duration) * 10) : 0;
      const open = () => openFromContinue(it);
      return h("li", { class: "card", tabindex: "0", "data-place": it.vault, "data-at": it.path, "data-what": "film", onclick: open, onkeydown: (e) => { if (e.key === "Enter") open(); } },
        h("div", { class: "name", title: it.name, text: it.name }),
        h("div", { class: "meta", text: vaultName(it.vault) + " · " + UI.clock(it.position) + (it.duration ? " / " + UI.clock(it.duration) : "") }),
        h("div", { class: "bar" }, h("span", { class: "bar-" + Math.min(10, Math.max(0, share)) })),
        h("button", { type: "button", class: "drop", "aria-label": T("Remove from the list"), title: T("Remove from the list"), text: "×", onclick: async (e) => {
          e.stopPropagation();
          try { await post("/api/continue/hide", { vault: it.vault, path: it.path }); } catch (err) { toast(T(err.msg, err.args), true); }
          loadContinue();
        } }));
    }));
  }

  // Opens a film of the list with its folder, so next, previous and
  // subtitles work as when it is opened from the folder.
  async function openFromContinue(it) {
    const parent = it.path.includes("/") ? it.path.slice(0, it.path.lastIndexOf("/")) : "";
    let list = [];
    try { list = (await get("/api/list", Computer.ask(it.vault, { vault: it.vault, path: parent }))).entries; } catch (err) { list = []; }
    const entry = list.find((e) => e.path === it.path) || { name: it.name, path: it.path, kind: it.kind, dir: false };
    Player.open(it.vault, entry, Browse.sorted(list), { folder: () => go(it.vault, parent) });
  }

  // ---------- folders ----------

  function vaultName(id) {
    const v = vaults.find((x) => x.id === id);
    return v ? v.name : Computer.diskName(id);
  }

  let placesKnown = false; // the star of the first folder needs the favorites
  async function showFolder() {
    el("home-view").hidden = true;
    el("folder-view").hidden = false;
    el("search").hidden = false;
    Search.draw();
    const signal = leaving.signal;
    await Promise.all([vaults.length ? null : loadVaults(), placesKnown ? null : Places.load().then(() => { placesKnown = true; })]);
    if (signal.aborted) return; // gone on meanwhile
    if (Computer.is(route.vault)) { await Computer.ready(); if (!vaultName(route.vault)) await Computer.load(); } // a stick that came since
    if (signal.aborted) return;
    const name = vaultName(route.vault);
    if (!name) { go("", ""); return; }
    document.title = (route.path ? route.path.split("/").pop() : name) + " · CryptCentral";
    crumbs(name);
    upRow(name);
    Win.show(name);
    await loadFolder();
    if (signal.aborted) return;
    if (Search.query() && !hits) search();
    watchFolder();
  }

  // ---------- changes made elsewhere (0.29.12) ----------

  // watchFolder keeps the open folder up to date while it is shown: it
  // waits on /api/changes (the server answers when the vault changed, from
  // a report of its cloud or a change through the program on any device)
  // and reads the folder again, quietly. Without reports of the cloud it
  // reads the folder again every QUIET_EVERY itself. One loop per folder:
  // a new folder ends the loop before.
  const QUIET_EVERY = 30000;
  let watchRun = 0;
  async function watchFolder() {
    const run = ++watchRun, signal = leaving.signal;
    const here = route.vault + "/" + route.path;
    const still = () => run === watchRun && here === route.vault + "/" + route.path && !el("folder-view").hidden;
    let gen = "";
    let last = Date.now();
    while (still()) {
      if (document.visibilityState !== "visible") { await pause(1000); continue; }
      let res;
      try {
        res = await get("/api/changes", { vault: route.vault, path: route.path, since: gen }, signal);
      } catch (err) {
        if (signal.aborted || err.status === 401 || err.status === 403 || err.status === 404) return; // locked, not shared, gone
        await pause(5000);
        continue;
      }
      if (!still()) return;
      const moved = gen !== "" && res.gen !== gen;
      gen = res.gen;
      if (moved || (!res.reports && Date.now() - last >= QUIET_EVERY)) {
        last = Date.now();
        await pause(300); // a change comes in several steps: read once after them
        if (still()) await quietReload(here);
      }
    }
  }

  const pause = (ms) => new Promise((done) => setTimeout(done, ms));

  // stayReload shows the open folder again after a change made on this
  // page (delete, rename, move, upload ...): in place, without jumping to the
  // top (0.29.13). A folder that cannot be read any more is loaded anew,
  // with its error.
  async function stayReload() {
    if (!(await quietReload(route.vault + "/" + route.path))) loadFolder();
  }

  // quietReload reads the open folder again and shows it only when it
  // changed: no "Reading …", the place in the list and the selection stay.
  // false: the folder could not be read.
  async function quietReload(here) {
    let res;
    try { res = await get("/api/list", Computer.ask(route.vault, { vault: route.vault, path: route.path })); } catch (err) { return false; }
    if (here !== route.vault + "/" + route.path) return true;
    const sig = (list) => JSON.stringify(list.map((e) => [e.path, e.dir, e.size, e.modified, e.watched || null, !!e.overview]));
    if (sig(res.entries) === sig(entries) && res.hidden === hiddenHere) {
      // What is in a folder can change without a sign of it in this list.
      if (Computer.is(route.vault)) for (const row of rows()) if (row._entry && row._entry.dir) folderSize(row._entry, row.querySelector(".size"), (text) => { row.querySelector(".size").textContent = text; });
      return true;
    }
    const sizes = new Map(Computer.is(route.vault) ? entries.map((e) => [e.path, e.dirSize]) : []);
    for (const e of res.entries) if (e.dir && sizes.get(e.path) !== undefined) e.dirSize = sizes.get(e.path); // shown until the new one is here
    entries = res.entries;
    hiddenHere = res.hidden;
    if (hits) { search(1); return true; } // the hits follow quietly; the folder shows anew when the search ends
    inPlace(() => showEntries(Browse.sorted(entries), false));
    return true;
  }

  // inPlace shows a list anew without losing the place in it: how far it is
  // scrolled and the row with the focus stay.
  function inPlace(show) {
    const y = window.scrollY;
    const focused = document.activeElement && document.activeElement.closest && document.activeElement.closest(".entries [data-path]");
    const focusPath = focused ? focused.dataset.path : "";
    keepRows = true;
    show();
    keepRows = false;
    window.scrollTo(0, y);
    if (focusPath) {
      const row = rows().find((x) => x.dataset.path === focusPath);
      if (row) row.focus({ preventScroll: true });
    }
  }

  // ---------- one folder up, like a file manager ----------

  // Where "up" goes: the parent folder, from the top of a vault the start page.
  const upPath = () => (route.path.includes("/") ? route.path.slice(0, route.path.lastIndexOf("/")) : "");

  function upRow(name) {
    const to = route.path ? upPath() : null;
    el("up-name").textContent = T("Up to {name}", { name: to === null ? (Computer.is(route.vault) ? Computer.title() : T("Vaults")) : to ? to.split("/").pop() : name });
    el("up-row").title = T("One folder up") + " (Alt+↑, ⌫)";
    el("up-row").hidden = false;
  }

  // goUp goes one folder up; the folder it came from gets the focus there,
  // so the arrow keys go on from it.
  function goUp() {
    if (route.computer) { cameFrom = "computer"; go("", ""); return; }
    if (!route.vault) return;
    if (!route.path && Computer.is(route.vault)) { cameFrom = route.vault + "/"; go("disks", ""); return; }
    if (!route.path) { cameFrom = route.vault; go("", ""); return; }
    cameFrom = route.path;
    go(route.vault, upPath());
  }

  function focusCameFrom(list) {
    if (!cameFrom) return;
    if (playOnce && !route.vault) return; // the start page, which is on its way out
    const row = [...list.querySelectorAll("[data-path]")].find((x) => x.dataset.path === cameFrom);
    const block = cameCenter ? "center" : "nearest";
    cameFrom = "";
    cameCenter = false;
    const play = playOnce;
    playOnce = false;
    if (row) { row.focus({ preventScroll: true }); row.scrollIntoView({ block }); }
    if (row && play) openEntry(row._entry, entries);
  }

  function crumbs(name) {
    const parts = route.path ? route.path.split("/") : [];
    const crumb = (text, p) => {
      const b = h("button", { type: "button", text, "data-place": route.vault, "data-at": p, onclick: () => go(route.vault, p) });
      Files.dropTarget(b, () => p); // drop entries here to move them up
      return b;
    };
    const nodes = [crumb(name, "")];
    if (Computer.is(route.vault)) nodes.unshift(h("button", { type: "button", text: Computer.title(), onclick: () => go("disks", "") }), h("span", { class: "sep", text: "›" }));
    parts.forEach((part, i) => {
      nodes.push(h("span", { class: "sep", text: "›" }));
      nodes.push(crumb(part, parts.slice(0, i + 1).join("/")));
    });
    if ((vaults.find((v) => v.id === route.vault) || {}).plain) nodes.push(openMark());
    nodes.push(Places.star(route.vault, route.path));
    el("crumbs").replaceChildren(...nodes);
  }

  async function loadFolder() {
    const box = el("folder-error");
    showError(box, null);
    el("folder-empty").hidden = true;
    el("folder-info").textContent = T("Reading …");
    drawRows(el("entries"), [], false);
    const at = route.vault + "/" + route.path, signal = leaving.signal;
    try {
      const res = await get("/api/list", Computer.ask(route.vault, { vault: route.vault, path: route.path }), signal);
      if (at !== route.vault + "/" + route.path) return; // moved on meanwhile
      entries = res.entries;
      hiddenHere = res.hidden;
      showEntries(Browse.sorted(entries), false);
      // A folder opens at its top (0.30.4, the user's phone: the place of
      // the page before stayed, and the first row lay under the fixed head).
      window.scrollTo(0, 0);
      focusCameFrom(el("entries"));
      Places.entered(route.vault, route.path);
    } catch (err) {
      if (signal.aborted || at !== route.vault + "/" + route.path) return; // the folder shown now has its own answer
      el("folder-info").textContent = "";
      showError(box, err);
      if (err.status === 404) Places.gone(route.vault, route.path);
      if (err.msg === "This is not the folder the vault was last opened in.") box.append(Drives.useFolderButton(route.vault, loadFolder));
    }
  }

  function showEntries(list, found) {
    const dirs = list.filter((e) => e.dir).length;
    const files = list.length - dirs;
    el("folder-info").textContent = found
      ? foundText(list.length, hitsAre || {})
      : T("{dirs} folders, {files} files", { dirs, files });
    if (hiddenHere && !found) el("folder-info").append(" · ", hiddenButton());
    const more = drawRows(el("entries"), list, found);
    if (list.length) el("entries-head").replaceChildren(Browse.head(redraw, () => Thumbs.folderItem(route.vault, route.path))); else el("entries-head").replaceChildren();
    Files.setShown(list, more);
    const empty = el("folder-empty");
    empty.hidden = list.length > 0;
    empty.textContent = found ? T("Nothing found.")
      : UI.mode.change ? T("This folder is empty. Drag files here, or upload them with \"+ New\".") : T("This folder is empty.");
  }

  // hiddenButton shows and hides what the system hides (0.62), and says that
  // there is something.
  let hiddenHere = 0;
  function hiddenButton() {
    const on = Look.hidden(), n = hiddenHere;
    return h("button", { type: "button", class: "link", id: "hidden-button", "aria-pressed": String(on), onclick: () => Look.change({ hidden: on ? "" : "show" }),
      text: on ? T("leave out {n} hidden", { n }) : T("show {n} hidden", { n }) });
  }

  // openEntry opens a folder or shows a file. A hit of a search from
  // another folder gets "Open the folder" in the viewer.
  function openEntry(e, list, more) {
    const vault = vaultOf(e);
    if (e.dir) { go(vault, e.path); return; }
    Player.open(vault, e, list.filter((x) => vaultOf(x) === vault), Object.assign(e.vault || parentOf(e) !== route.path ? { folder: () => openAt(vault, parentOf(e), e.path) } : {}, more));
  }
  const vaultOf = (e) => e.vault || route.vault; // a hit of the start page carries its vault
  const parentOf = (e) => (e.path.includes("/") ? e.path.slice(0, e.path.lastIndexOf("/")) : "");

  // searchHelp explains what the search understands (0.33, the query of
  // internal/drive/query.go).
  function searchHelp() {
    const rows = [
      ["break bad", T("Words in this order. Dot, space, underscore and dash count the same.")],
      ["(1).mp4", T("Brackets and other characters must be there as typed.")],
      ["\"Teil 2\"", T("Exactly this text.")],
      ["-sample", T("Not with this word.")],
      ["S01E*.mkv", T("* stands for any characters, ? for one.")],
      ["type:video", T("Only videos. Also audio, image, text, pdf, subtitle, folder, file.")],
      ["ext:ts", T("Only this ending, several with commas: ext:mp4,mkv")],
      ["size>1gb", T("Larger than 1 GB. Also <, >=, <= with KB, MB, GB, TB.")],
      ["size:1gb..5gb", T("From 1 to 5 GB. size:1gb is about 1 GB.")],
      ["date:today", T("Changed today. Also yesterday, week, month, year, 7d, 2025, 2025-03, 14.03.2025, 2024..2025, date>2025.")],
      ["folder:series", T("Only what lies in a folder with this in its name.")],
      ["overview:no", T("Films without an overview; overview:yes those that have one.")],
      ["film|series", T("One or the other.")],
      ["type:empty", T("Empty folders.")],
    ];
    UI.openDialog([
      h("h2", { text: T("How to search") }),
      h("div", { class: "search-rules" }, ...rows.flatMap(([ex, text]) => [h("code", { text: ex }), h("span", { text })])),
      h("p", { class: "hint", text: T("Upper and lower case and accents do not count. German words work too: typ:bild, endung:ts, größe>1gb, datum:heute, ordner:serien, leer:, übersicht:nein.") }),
      h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "primary", text: T("Close"), onclick: () => UI.closeDialog() })),
    ], () => el("search").focus());
  }

  // The rows of a list. A folder shows all of its rows. The hits of a search
  // may be thousands (0.58, the user's wish: all of them, not the first
  // 500): the first ones are drawn, the others as one scrolls towards them.
  // The list is as high as all of them from the start (padding), so the
  // scroll bar is right and may be dragged anywhere. What works on "all"
  // (Files.setShown) knows the whole list. Returns true when only more rows
  // came behind the ones that stand already.
  const ROWS = 200;    // rows drawn at once
  const LEAP = 600;    // the most at once, for a jump far down
  const AHEAD = 3000;  // pixels below the screen that are drawn already
  let keepRows = false; // the list comes anew in place (inPlace): as many rows as before
  let growing = 0;

  function drawRows(ul, list, found) {
    const was = ul._rows;
    if (found && keepRows && was && was.n && was.n <= list.length && was.live.length <= list.length && was.live.slice(0, was.n).every((e, i) => e === list[i])) {
      was.live.length = 0; // the rows drawn hold on to this list
      for (const e of list) was.live.push(e);
      padRows(ul);
      growSoon();
      return true;
    }
    const n = found ? Math.min(list.length, Math.max(ROWS, keepRows && was ? was.n : 0)) : list.length;
    const live = list.slice();
    ul._rows = found ? { live, n } : null;
    ul.replaceChildren(...live.slice(0, n).map((e) => entryRow(e, live, found)));
    padRows(ul);
    growSoon();
    return false;
  }

  function padRows(ul) {
    const r = ul._rows;
    const left = r ? r.live.length - r.n : 0;
    if (!left) { ul.style.paddingBottom = ""; return; }
    // Measured once: every look at the page after a change costs time.
    if (!r.high) r.high = (ul.lastElementChild.offsetTop + ul.lastElementChild.offsetHeight - ul.firstElementChild.offsetTop) / r.n;
    ul.style.paddingBottom = Math.round(r.high * left) + "px";
  }

  function moreRows(ul, count) {
    const r = ul._rows;
    const add = r.live.slice(r.n, r.n + count).map((e) => entryRow(e, r.live, true));
    r.n += add.length;
    ul.append(...add);
    Files.mark(add);
    padRows(ul);
  }

  // growRows draws what the view comes near to, a part per picture of the
  // screen, so the page stays quick however far one jumps.
  function growSoon() { if (!growing) growing = requestAnimationFrame(growRows); }
  function growRows() {
    growing = 0;
    for (const ul of [el("entries"), el("home-hits")]) {
      const r = ul._rows;
      if (!r || r.n >= r.live.length || !ul.offsetParent) continue;
      const missing = window.innerHeight + AHEAD - Look.fromRect(ul.lastElementChild.getBoundingClientRect().bottom);
      if (missing <= 0) continue;
      moreRows(ul, Math.min(LEAP, Math.max(ROWS, Math.ceil(missing / (r.high || 40)))));
      growSoon();
    }
  }
  // allRows: for the key End.
  function allRows() {
    const ul = el(route.vault ? "entries" : "home-hits"), r = ul._rows;
    if (r && r.n < r.live.length) moreRows(ul, r.live.length);
  }

  // openAt opens the folder of a hit of a search with the file in view and
  // focused (0.33, the user's wish), as after going up.
  function openAt(vault, dir, file) {
    cameFrom = file;
    cameCenter = true;
    go(vault, dir);
  }

  // redraw shows the open folder or the hits of its search again, in the
  // order and the view chosen now.
  function redraw() {
    if (!route.vault) {
      showHomeHits();
      if (home.q && [...home.per.values()].some((x) => x.found > x.hits.length)) searchAll(home.q, true);
      return;
    }
    if (hits) {
      showEntries(Browse.sorted(hits), true);
      if (hitsAre.found > hits.length) search(1);
    }
    else showEntries(Browse.sorted(entries), false);
  }

  // The columns of a row beside its name (0.30, the one view): type, day
  // and time, size (of a folder once counted).
  // day: the date of a row on a phone, without the time (that is in Info).
  function day(iso) {
    const d = new Date(iso);
    return isNaN(d) || d.getTime() <= 0 ? "" : d.toLocaleDateString(I18N.lang(), { day: "numeric", month: "short", year: "numeric" });
  }
  function metaOf(e) {
    const sz = h("span", { class: "size" + (e.dir && !UI.mode.change ? " none" : ""), text: e.dir ? "" : size(e.size) });
    if (e.dir) folderSize(e, sz, (text) => { sz.textContent = text; });
    return [h("span", { class: "type", text: Browse.typeOf(e) }), h("span", { class: "date", text: dateTime(e.modified) }), h("span", { class: "day", text: day(e.modified) }), sz, leftOf(e)];
  }

  // The size of a folder in its row (0.28.1): the folders of a list are
  // asked for in one request after the list is shown (/api/files/sizes).
  // The server counts a folder once and keeps it until something in it
  // changes, so a look at a list does not ask the cloud again. Only where
  // files change: an account that only watches sees what its ticks allow.
  let sizeWant = [];
  function folderSize(e, node, show) {
    if (!UI.mode.change) return;
    if (e.dirSize !== undefined) show(size(e.dirSize)); // known: drawn anew after sorting
    // The ones of a disk come out of its index (0.72): they are asked for
    // again when the list is read again, for they change without the page.
    if (e.dirSize !== undefined && !(Computer.is(vaultOf(e)) && Date.now() - (e.sizeAt || 0) > 5000)) return;
    if (!sizeWant.length) setTimeout(askSizes, 0); // after the list is on the page
    sizeWant.push({ vault: vaultOf(e), path: e.path, e, node, show });
  }
  const SIZES_AGAIN = [1000, 2000, 4000, 8000]; // ms, the last one from then on
  async function askSizes() {
    const signal = leaving.signal;
    let want = sizeWant.filter((w) => w.node.isConnected && w.vault === vaultOf(w.e));
    sizeWant = [];
    want.sort((a, b) => (a.vault < b.vault ? -1 : a.vault > b.vault ? 1 : 0)); // one request is for one vault
    for (let round = 0; want.length && !signal.aborted; round++) {
      const later = [];
      let news = false;
      for (let k = 0; k < want.length && !signal.aborted;) {
        const part = want.slice(k, k + 500).filter((w) => w.vault === want[k].vault);
        k += part.length;
        try {
          const res = await post("/api/files/sizes", { vault: part[0].vault, paths: part.map((w) => w.path) }, signal);
          for (const w of part) {
            const c = res.sizes[w.path];
            if (!c) continue;
            news = news || w.e.dirSize !== c.bytes;
            w.e.dirSize = c.bytes;
            w.e.sizeAt = Date.now();
            if (w.node.isConnected) w.show(size(c.bytes));
          }
          if (res.more) later.push(...part); // a disk that is still being read
        } catch (err) { /* no sizes: the rows stay as they are */ }
      }
      // Sorted by size: now the folders can take their places.
      if (news && Browse.bySize() && !signal.aborted) {
        if (round) { inPlace(redraw); return; } // the rows drawn now ask for what is missing
        redraw();
      }
      if (!later.length) return;
      await pause(SIZES_AGAIN[Math.min(round, SIZES_AGAIN.length - 1)]);
      while (document.hidden && !signal.aborted) await pause(1000);
      want = later.filter((w) => w.node.isConnected);
    }
  }

  // watchedMark shows on a film or song started before how far it was
  // watched (0.30: in the row itself, so every entry stays one row): the
  // time small beside the name and a thin line along the bottom of the
  // row, or a small tick when it was watched to the end.
  function watchedMark(e) {
    const w = e.watched;
    if (!w) return [];
    if (w.seen) return [h("span", { class: "seen-tick", title: T("Watched"), "aria-label": T("Watched"), text: "✓" })];
    const where = UI.clock(w.position) + (w.duration ? " / " + UI.clock(w.duration) : "");
    const out = [h("span", { class: "when", title: T("Stopped at {time}", { time: where }), text: UI.clock(w.position) })];
    if (w.duration > 0) {
      const bar = h("span", { class: "wbar", "aria-hidden": "true" });
      bar.style.width = Math.min(100, Math.max(1, (w.position / w.duration) * 100)).toFixed(1) + "%";
      out.push(bar);
    }
    return out;
  }

  // On a phone (0.73, the user's wish: not all in one place) the row says how
  // much is left, and the picture carries the length and how far it was seen.
  function leftOf(e) {
    const w = e.watched;
    if (!w) return null;
    if (w.seen) return h("span", { class: "left", text: "✓ " + T("Watched") });
    if (!(w.duration > w.position)) return h("span", { class: "left", text: T("Stopped at {time}", { time: UI.clock(w.position) }) });
    const n = Math.max(1, Math.round((w.duration - w.position) / 60));
    return h("span", { class: "left", text: n < 60 ? T("{n} min left", { n }) : T("{h} h {m} min left", { h: Math.floor(n / 60), m: n % 60 }) });
  }
  function coverOf(e) {
    if (e.dir || e.kind !== "video") return null;
    const w = e.watched, long = h("span", { class: "long" }), cover = h("span", { class: "cover", "aria-hidden": "true" }, long);
    if (w && !w.seen && w.duration > 0) {
      const done = h("span", { class: "done" });
      done.style.setProperty("--done", Math.min(100, Math.max(2, (w.position / w.duration) * 100)).toFixed(1) + "%");
      cover.append(done);
    }
    const known = e.length || (w && w.duration);
    if (known) long.textContent = UI.clock(known); else wantLength(e, long);
    return cover;
  }
  // The lengths the program knows already (/api/lengths), asked for after
  // the list is on the page; no film is read for them.
  let lengthWant = [];
  function wantLength(e, node) {
    if (!Win.phone() || e.length === 0) return; // 0: asked before, not known
    if (!lengthWant.length) setTimeout(askLengths, 0);
    lengthWant.push({ e, node, vault: vaultOf(e) });
  }
  async function askLengths() {
    const signal = leaving.signal, all = lengthWant.filter((w) => w.node.isConnected);
    lengthWant = [];
    for (const vault of new Set(all.map((w) => w.vault))) {
      const of = all.filter((w) => w.vault === vault);
      for (let k = 0; k < of.length && !signal.aborted; k += 100) {
        const part = of.slice(k, k + 100);
        let res;
        try { res = await post("/api/lengths", { vault, films: part.map(({ e }) => ({ path: e.path, size: e.size, modified: e.modified })) }, signal); } catch (err) { return; } // then the pictures carry none
        for (const { e, node } of part) {
          e.length = res.lengths[e.path] || 0;
          if (e.length) node.textContent = UI.clock(e.length);
        }
      }
    }
  }

  // nameCell: the name in one line (cut with … when too long, the whole
  // name in the tooltip of the row) and what was watched of it.
  const nameCell = (e) => h("span", { class: "name" }, h("span", { class: "name-text", text: e.name }),
    e.link ? h("span", { class: "link-mark", title: T("Link: it leads to another place"), "aria-label": T("Link: it leads to another place"), text: "↗" }) : null, ...watchedMark(e));

  // The dot beside the picture of a film: it has its overview (0.63, the
  // user's wish: to see where nothing is left to make).
  const overviewDot = () => h("span", { class: "ov-dot", role: "img", title: T("Has an overview"), "aria-label": T("Has an overview") });

  // An overview this page made or fetched: its row shows it at once, also
  // among the hits of a search.
  document.addEventListener("cc-overview", (ev) => {
    const { vault, path } = ev.detail;
    for (const li of document.querySelectorAll(".entries .entry")) {
      const e = li._entry;
      if (!e || e.path !== path || vaultOf(e) !== vault) continue;
      e.overview = true;
      if (!li.querySelector(".ov-dot")) li.querySelector(".name").before(overviewDot());
      const long = li.querySelector(".long");
      if (long && !long.textContent) { delete e.length; wantLength(e, long); }
    }
  });

  function entryRow(e, list, found) {
    const parent = parentOf(e);
    const li = h("li", { class: "entry" + (e.dir ? " is-dir" : "") + (e.watched && e.watched.seen ? " seen" : "") + (e.hidden ? " hidden-file" : ""), tabindex: "0", title: e.name,
      onclick: (ev) => { if (!Files.rowClick(ev, e)) openEntry(e, list); },
      onkeydown: (k) => {
        if (k.key === "Enter") openEntry(e, list);
        else if (k.key === " " && !k.altKey) {
          // Space marks the row or takes the mark away (0.30.1, the user's
          // wish: a file manager's key, not a quick look); with Shift it
          // marks everything from the last marked row to this one.
          k.preventDefault();
          k.stopPropagation();
          Files.rowClick({ shiftKey: k.shiftKey, ctrlKey: true }, e);
        }
      } },
      Thumbs.cell(vaultOf(e), e, icon(e.dir ? "dir" : e.kind)),
      coverOf(e),
      e.overview ? overviewDot() : null,
      nameCell(e),
      metaOf(e),
      e.vault && Computer.is(e.vault) ? h("span", { class: "in", text: T("in {folder}", { folder: Computer.where(e.vault, parent) }) })
        : e.vault ? h("span", { class: "in", text: T("in {folder}", { folder: vaultName(e.vault) + (parent ? " › " + parent.split("/").join(" › ") : "") }) })
        : found && parent !== route.path ? h("span", { class: "in", text: T("in {folder}", { folder: parent || vaultName(route.vault) }) }) : null);
    li._entry = e;
    Files.decorate(li, e);
    return li;
  }

  // Search (0.54: in the index of the program, so it may follow the typing):
  // in this folder with all below it, unless switched off. Only the newest
  // search shows its hits. While the program still reads the vault it says
  // "updating": then the page asks again, quietly.
  const AGAIN = [1000, 1500, 2000, 3000]; // ms, the last one from then on
  let againTimer = 0;
  function searchSoon() {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(search, 150);
  }
  function askAgain(run, tries, ask) {
    clearTimeout(againTimer);
    againTimer = setTimeout(() => {
      if (run !== searchRun) return;
      if (document.visibilityState !== "visible" || Player.isOpen()) askAgain(run, tries, ask); else ask(tries + 1);
    }, AGAIN[Math.min(tries, AGAIN.length - 1)]);
  }
  // The first answer has FIRST hits at most, so it is quick while one types;
  // all of them follow a moment later (all), and from then on every time.
  const FIRST = 500, REST_AFTER = 400; // drive.SearchFirstHits; ms
  const searchFor = async (vault, path, q, deep, all, once) => {
    const res = await get("/api/search", Computer.ask(vault, { vault, path, q, deep: deep ? "1" : "0", sort: Browse.sort(),
      mixed: document.documentElement.dataset.folders === "mixed" ? "1" : "0", all: all ? "1" : "0", once: once ? "1" : "0" }), leaving.signal);
    res.coming = !all && (res.found > res.hits.length || (res.truncated && res.hits.length >= FIRST));
    return res;
  };
  function askRest(run, ask) {
    clearTimeout(againTimer);
    againTimer = setTimeout(() => { if (run === searchRun) ask(); }, REST_AFTER);
  }
  // keepOld: a hit that is still the same stays the same object, so its row
  // can stay. Folders only when just the rest was asked for: their size may
  // be another one now.
  function keepOld(old, now, dirs) {
    const at = new Map(old.map((e) => [(e.vault || "") + "/" + e.path, e]));
    return now.map((e) => {
      const o = at.get((e.vault || "") + "/" + e.path);
      return o && o.dir === e.dir && (dirs || !e.dir) && o.size === e.size && o.modified === e.modified && !o.overview === !e.overview ? o : e;
    });
  }
  const same = (a, b) => JSON.stringify(a.map((e) => [e.vault, e.path, e.size, e.modified, !!e.overview])) === JSON.stringify(b.map((e) => [e.vault, e.path, e.size, e.modified, !!e.overview]));

  // foundText: how many there are, and what is not to be seen of them.
  function foundText(shown, are) {
    const n = (x) => x.toLocaleString(I18N.lang());
    return (are.found > shown && !are.coming ? T("{n} found, the first {shown} are shown", { n: n(are.found), shown: n(shown) }) : T("{n} found", { n: n(Math.max(shown, are.found || 0)) })) +
      (are.cut ? " · " + T("there may be more") : "") + (are.updating ? " · " + T("still reading …") : "");
  }

  async function search(tries, rest) {
    const quiet = tries > 0; // the same question again
    const q = Search.query();
    if (!route.vault) { searchAll(q); return; }
    const run = ++searchRun;
    folderSearch = { at: route.vault + "/" + route.path, q };
    if (!q) {
      if (hits) { hits = null; showEntries(Browse.sorted(entries), false); }
      return;
    }
    if (!hits) el("folder-info").textContent = T("Searching …");
    try {
      const res = await searchFor(route.vault, route.path, q, el("deep-search").checked, rest || (quiet && hits && hits.length > FIRST));
      if (run !== searchRun) return;
      showError(el("folder-error"), null);
      const old = hits;
      hits = quiet && old ? keepOld(old, res.hits, rest) : res.hits;
      hitsAre = { found: res.found, updating: res.updating, coming: res.coming, cut: res.truncated && res.found <= res.hits.length };
      if (quiet && old && same(old, hits)) { hits = old; el("folder-info").textContent = foundText(old.length, hitsAre); }
      else if (quiet) inPlace(() => showEntries(Browse.sorted(hits), true));
      else { showEntries(Browse.sorted(hits), true); window.scrollTo(0, 0); } // another question: its hits from the top
      if (res.coming) askRest(run, () => search((tries || 0) + 1, true));
      else if (res.updating) askAgain(run, tries || 0, search);
    } catch (err) {
      if (run === searchRun) showError(el("folder-error"), err);
    }
  }

  // searchAll looks through every vault at once, from the start page; each
  // vault's hits show as soon as they come. quiet: the same search again,
  // what was found stays until the new answer is there.
  async function searchAll(q, quiet, tries, rest) {
    const run = ++searchRun;
    home = { q, hits: quiet ? home.hits : [], per: quiet ? home.per : new Map(), done: !q };
    const mine = home;
    if (!quiet) { showHomeHits(); window.scrollTo(0, 0); }
    if (!q) return;
    // The vaults, and the disks of this computer (disksearch.js).
    const sources = [...DiskSearch.vaults(vaults).map((v) => v.id), ...DiskSearch.ids()];
    for (const id of mine.per.keys()) if (!sources.includes(id)) mine.per.delete(id);
    let left = sources.length;
    mine.done = left === 0;
    await Promise.all(sources.map(async (id) => {
      let res = null;
      const had = quiet && mine.per.get(id);
      try { res = await searchFor(id, "", q, true, rest || (had && had.hits.length > FIRST), sources.filter(Computer.is).length > 1); } catch (err) { res = null; } // a vault that cannot be read now: the others still count
      if (run !== searchRun) return;
      left--;
      if (res) mine.per.set(id, Object.assign(res, { hits: res.hits.map((e) => Object.assign({}, e, { vault: id })) }));
      else mine.per.delete(id);
      mine.done = left === 0;
      if (quiet && !mine.done) return;
      const old = mine.hits;
      mine.hits = [...mine.per.values()].flatMap((x) => x.hits);
      if (quiet) mine.hits = keepOld(old, mine.hits, rest);
      if (route.vault) return; // the user went into a folder meanwhile
      if (!quiet) { showHomeHits(); return; }
      if (same(old, mine.hits)) { mine.hits = old; homeInfo(); } else inPlace(showHomeHits);
    }));
    if (run !== searchRun || route.vault) return;
    if ([...mine.per.values()].some((x) => x.coming)) askRest(run, () => searchAll(q, true, (tries || 0) + 1, true));
    else if ([...mine.per.values()].some((x) => x.updating)) askAgain(run, tries || 0, (n) => searchAll(q, true, n));
  }

  function homeInfo() {
    const all = [...home.per.values()];
    const index = DiskSearch.about([...home.per].filter(([id]) => Computer.is(id)).map(([, x]) => x));
    el("home-hits-info").textContent = home.done ? foundText(home.hits.length, {
      found: all.reduce((n, x) => n + x.found, 0), updating: all.some((x) => x.updating), coming: all.some((x) => x.coming), cut: all.some((x) => x.truncated && x.found <= x.hits.length) }) + (index && " · " + index) : T("Searching …");
    DiskSearch.draw();
  }

  // The start page shows either the vaults or the hits of the search.
  function showHomeHits() {
    const on = home.q !== "";
    el("home-hits-block").hidden = !on;
    el("vaults-block").hidden = on;
    el("continue-block").hidden = on || el("continue-list").children.length === 0;
    el("places-block").hidden = on;
    if (route.vault) return;
    if (!on) { drawRows(el("home-hits"), [], true); Files.setShown([]); return; }
    const list = Browse.sorted(home.hits);
    homeInfo();
    const more = drawRows(el("home-hits"), list, true);
    // The order decides which of too many are shown: then ask anew.
    if (list.length) el("home-hits-head").replaceChildren(Browse.head(redraw)); else el("home-hits-head").replaceChildren();
    el("home-hits-empty").hidden = !home.done || list.length > 0;
    el("home-select").hidden = list.length === 0;
    Files.setShown(list, more);
  }

  async function refresh() {
    try { await post("/api/refresh", { id: route.vault }); } catch (err) { toast(T(err.msg, err.args), true); return; }
    await loadFolder();
    toast(T("Read afresh."));
  }

  // ---------- menu, keys, install, quit ----------

  function toggleMenu() {
    const m = el("menu");
    el("menu-tag").textContent = brandTag();
    if (!m.hidden) { m.hidden = true; return; }
    m.hidden = false;
    Servers.show();
    Menus.place(m, el("menu-button"), true);
    const first = m.querySelector("button:not([hidden])");
    if (first) first.focus();
  }

  async function quit() {
    // While files are on their way, the question about them is the only one.
    if (Status.pending() > 0) { Status.quit(ended); return; }
    const ok = await UI.confirmDialog(T("End the program?"), T("Playing films stop. Start CryptCentral again to come back."), T("End"));
    if (!ok) return;
    Status.quit(ended);
  }
  function ended() {
    document.body.replaceChildren(h("main", { class: "lock-view" },
      h("div", { class: "lock-card" }, h("h1", { text: "CryptCentral" }), h("p", { text: T("The program has ended. You can close this window.") }))));
  }

  function keys(e) {
    if (!el("lock-view").hidden) return;
    if (UI.dialogOpen()) {
      if (e.key === "Escape") UI.closeDialog();
      return;
    }
    if (e.key === "F6" && Panes.inside) { e.preventDefault(); Panes.step(); return; }
    const typing = e.target && (e.target.tagName === "INPUT" || e.target.tagName === "TEXTAREA" || e.target.tagName === "SELECT");
    if (e.key === "?" && !e.ctrlKey && !e.metaKey && (!typing || ["checkbox", "range"].includes(e.target.type))) { e.preventDefault(); Keys.open(); return; }
    if (Player.isOpen()) { if (Player.key(e)) e.preventDefault(); return; }
    // Tab goes from one window to the other (0.71, the user's wish), as in a
    // file manager; Shift+Tab still goes through the buttons of this page.
    if (e.key === "Tab" && !e.shiftKey && !e.ctrlKey && !e.altKey && !e.metaKey && (Panes.inside || Panes.takesTab(e.target)) && !(e.target.closest && e.target.closest(".menu"))) {
      e.preventDefault();
      Panes.step();
      return;
    }
    if (route.two) return; // the keys belong to the two windows
    if (e.key === "Escape" && typing && e.target.id === "search") { Search.set(""); search(); return; }
    if (e.key === "ArrowDown" && typing && e.target.id === "search" && rows()[0]) { e.preventDefault(); rows()[0].focus(); return; }
    if (typing && !e.target.classList.contains("pick-box")) return;
    if ((route.vault ? !el("folder-view").hidden : home.q && !route.computer) && Files.key(e)) { e.preventDefault(); return; }
    if (typing) return; // the box of a row: Del, F2 and Esc work after a tick, too
    if (e.key === "/" && !el("search").hidden) { e.preventDefault(); if (Panes.inside) Panes.find(); else el("search").focus(); return; }
    if ((e.key === "Backspace" && !e.altKey && !e.ctrlKey && !e.metaKey) || (e.key === "ArrowUp" && e.altKey && !e.ctrlKey && !e.metaKey)) {
      if (route.vault || route.computer) { e.preventDefault(); goUp(); }
      return;
    }
    const before = document.activeElement;
    if (e.key === "End" && !e.altKey && !e.ctrlKey && !e.metaKey) allRows();
    const to = Browse.step(e, rows());
    if (!to) return;
    e.preventDefault();
    // Shift with an arrow key selects from where the focus was, as in a
    // file manager.
    if (e.shiftKey && to.dataset.path) Files.shiftTo(before && before.dataset ? before.dataset.path : "", to.dataset.path);
  }

  // headroom: on a phone held sideways the bar and the head of the list take
  // most of the screen, so they go while one scrolls down and come back with
  // the first bit upwards (0.63, the user's choice). Only a finger does that,
  // never the page itself, which scrolls to the row one came from.
  function headroom() {
    const low = window.matchMedia("(pointer: coarse) and (max-height: 520px)");
    const root = document.documentElement, TURN = 24; // px, so a trembling finger does nothing
    let turn = 0, finger = false;
    const show = () => root.classList.remove("heads-away");
    window.addEventListener("touchmove", () => { finger = true; }, { passive: true });
    window.addEventListener("hashchange", () => { finger = false; show(); });
    window.addEventListener("resize", () => { if (!low.matches) show(); });
    document.addEventListener("focusin", (ev) => { if (ev.target.closest(".topbar, .folder-top")) show(); });
    window.addEventListener("scroll", () => {
      const y = Math.max(0, Math.min(window.scrollY, root.scrollHeight - window.innerHeight)); // without the rubber band of an iPhone
      const away = root.classList.contains("heads-away");
      if (!low.matches || !finger || y < 80 || document.activeElement === el("search")) { turn = y; show(); return; }
      if (away ? y > turn : y < turn) turn = y; // goes on the same way
      if (!away && y > turn + TURN) { root.classList.add("heads-away"); turn = y; }
      else if (away && y < turn - TURN) { show(); turn = y; }
    }, { passive: true });
  }

  let reloadShown = () => {}; // reads anew what is on the page (init)

  // The rows the arrow keys go through: the entries of the folder, on the
  // start page the films to continue and the vaults, or the hits.
  function rows() {
    if (route.vault) return [...el("entries").querySelectorAll(".entry")];
    return [...el(route.computer ? "computer-view" : "home-view").querySelectorAll("li[tabindex]")].filter((x) => x.offsetParent !== null);
  }

  function setLang(lang) {
    I18N.set(lang);
    UI.setCollatorLang(lang);
    UI.showTheme();
    Search.draw();
    Files.relabel();
    if (!el("lock-view").hidden) showLock();
    else { el("brand-tag").textContent = brandTag(); render(); }
    Panes.again();
  }

  function init() {
    I18N.apply();
    UI.setCollatorLang(I18N.lang());
    UI.showTheme();
    UI.onLocked = locked;
    Menus.init();
    Look.slider();
    Win.init({ go, icon, route: () => route, vaults: () => vaults, vaultName, up: goUp });
    Panes.init({
      route: () => route, reload: () => reloadShown(), count: Files.count, sendTo: Files.sendTo, uploading: Files.uploading,
      search: (q) => { el("search").value = q; for (const type of ["focus", "input"]) el("search").dispatchEvent(new Event(type)); },
      focusList: () => { const first = rows()[0]; if (first) first.focus(); },
      jobs: (id) => (id ? Files.follow(id) : Files.watchJobs()), panel: Files.showPanel, locked: () => { Panes.leave(); watchLock(true); },
    });
    Player.init({ vaultName });
    Picture.init();
    Status.init({ home: goHome, active: () => !remote() && !el("main-view").hidden && el("lock-view").hidden,
      admin: () => remote() && UI.mode.change && !el("main-view").hidden && el("lock-view").hidden });
    document.addEventListener("program-ended", ended);
    Files.init({
      route: () => route,
      reload: reloadShown = () => { if (route.vault) { if (Search.query()) search(1); else stayReload(); } else if (route.two) Panes.reload(); else if (home.q) searchAll(home.q, true); },
      vaults: () => vaults,
      place: (id) => vaults.find((v) => v.id === id) || Computer.place(id) || {},
      vaultName,
      active: () => el("lock-view").hidden && !UI.dialogOpen() && !Player.isOpen() && (route.vault ? !el("folder-view").hidden : home.q !== "" && !route.computer),
      open: openEntry,
      openAt: (e) => openAt(vaultOf(e), parentOf(e), e.path),
    });
    Search.init({ search: () => search() });

    Doubles.init({ vaults: () => vaults, vaultName });
    Computer.init({ go, icon });
    DiskSearch.init({ search: () => searchAll(Search.query()), home: () => {
      // The field once the start page is drawn: that empties it, and whoever typed at once typed for nothing.
      window.addEventListener("hashchange", () => { el("search").hidden = false; if (Panes.inside) Panes.find(); else el("search").focus(); }, { once: true });
      goHome();
    } });
    Places.init({ go, icon });
    Context.init({ go, openAt, route: () => route, vaults: () => vaults, fresh: loadVaults, render, refresh: () => el("refresh-button").click() });

    el("lock-form").addEventListener("submit", submitLock);
    for (const id of ["lock-name", "lock-password", "lock-repeat", "lock-code"]) el(id).addEventListener("input", stopWaiting);
    el("lock-owner").addEventListener("click", () => { asOwner = !asOwner; showSignIn(); });
    el("lock-passkey").addEventListener("click", passkeySignIn);
    el("lock-forgot").addEventListener("click", () => Dialogs.forgot(async () => {
      state = await askState();
      showLock();
      toast(T("Started again. Choose a new master password."));
    }));
    document.querySelectorAll("[data-lang]").forEach((b) => b.addEventListener("click", () => setLang(b.dataset.lang)));
    el("home-button").addEventListener("click", goHome);
    el("add-vault-button").addEventListener("click", () => Dialogs.addVault(() => render()));
    el("add-folder-button").addEventListener("click", () => Dialogs.addFolder(() => render()));
    el("theme-button").addEventListener("click", UI.nextTheme);
    el("menu-theme").addEventListener("click", UI.nextTheme); // stays open: three taps through three themes
    el("menu-button").addEventListener("click", toggleMenu);
    const menu = (id, fn) => el(id).addEventListener("click", () => { el("menu").hidden = true; fn(); });
    menu("menu-add", () => Dialogs.addVault(() => render()));
    menu("menu-first", () => FirstSteps.reopen(goHome));
    menu("menu-clouds", Dialogs.clouds);
    menu("menu-transfer", Dialogs.transfer);
    menu("menu-tasks", Files.showPanel);
    menu("menu-doubles", () => { const r = Panes.route() || route; Doubles.start(r.vault, r.path); });
    menu("menu-shrink", () => Shrink.settings());
    menu("menu-look", Look.open);
    menu("menu-keys", Keys.open);
    menu("menu-about", About.open);
    menu("menu-settings", Dialogs.settings);
    menu("menu-accounts", Dialogs.accounts);
    menu("menu-second", Second.open);
    menu("menu-logins", Fetch.logins);
    menu("menu-servers", Servers.manage);
    menu("menu-update", Update.open);
    menu("menu-lock", lockNow);
    menu("menu-signout", signOut);
    menu("menu-quit", quit);
    menu("menu-install", async () => {
      if (!installPrompt) return;
      installPrompt.prompt();
      installPrompt = null;
      el("menu-install").hidden = true;
    });
    el("overlay").addEventListener("click", (e) => { if (e.target === el("overlay")) UI.closeDialog(); });
    el("search").addEventListener("input", searchSoon);
    // The index of the search gets ready while one still types (api: no text).
    el("search").addEventListener("focus", () => {
      for (const v of route.vault ? [route.vault] : [...DiskSearch.vaults(vaults).map((x) => x.id), ...DiskSearch.ids()]) get("/api/search", { vault: v, path: "", q: "", deep: "1" }).catch(() => { /* the search says it */ });
    });
    el("search-clear").addEventListener("click", () => { Search.set(""); search(); el("search").focus(); });
    el("search-help").addEventListener("click", searchHelp);
    // The search of a folder looks into its subfolders too, unless switched off (kept on this device).
    el("deep-search").checked = UI.recall("deep", ["1", "0"], "1") === "1";
    el("deep-search").addEventListener("change", () => { UI.remember("deep", el("deep-search").checked ? "1" : "0"); if (Search.query()) search(); });
    el("up-row").addEventListener("click", goUp);
    el("computer-up").addEventListener("click", goUp);
    Files.dropTarget(el("up-row"), () => (route.vault && route.path ? upPath() : null)); // drop entries here to move them up
    // The path, the tools, the row "Up to …" and the head of the table stay
    // under the bar at the top while scrolling (0.30): their heights go
    // into the style sheet, so a row the keys go to is not hidden under them.
    new ResizeObserver(() => document.documentElement.style.setProperty("--topbar-h", document.querySelector(".topbar").offsetHeight + "px"))
      .observe(document.querySelector(".topbar"));
    new ResizeObserver(() => document.documentElement.style.setProperty("--folder-top-h", el("folder-top").offsetHeight + "px"))
      .observe(el("folder-top"));
    el("refresh-button").addEventListener("click", refresh);
    el("new-refresh").addEventListener("click", refresh);
    headroom();
    document.addEventListener("cc-folders", redraw);
    document.addEventListener("cc-rows", () => { // two fingers made the rows of a phone higher or lower
      for (const ul of [el("entries"), el("home-hits")]) if (ul._rows && ul.offsetParent) { ul._rows.high = 0; padRows(ul); }
      growSoon();
    });
    Rows.init();
    document.addEventListener("cc-reload", () => reloadShown());
    document.addEventListener("cc-hidden", () => { if (Computer.is(route.vault) && !el("folder-view").hidden) { if (hits) search(); stayReload(); } });
    window.addEventListener("scroll", growSoon, { passive: true });
    window.addEventListener("resize", growSoon);
    document.addEventListener("keydown", keys);
    document.addEventListener("vaults-changed", () => { vaults = []; render(); });
    document.addEventListener("viewer-closed", (e) => {
      if (!route.vault) { loadContinue(); if (home.q && e.detail && e.detail.changed) searchAll(home.q, true); }
      else if (e.detail && e.detail.changed && !el("folder-view").hidden) { if (Search.query()) search(1); else stayReload(); }
      else if (e.detail && e.detail.watched && !el("folder-view").hidden) {
        // A film was watched: its bar in the row follows at once (0.30.1).
        const here = route.vault + "/" + route.path;
        e.detail.watched.then(() => quietReload(here));
      }
    });
    window.addEventListener("hashchange", () => {
      if (Player.isOpen()) Player.close();
      if (takeWanted()) { if (!el("main-view").hidden) openWanted(); return; }
      route = readRoute();
      render();
    });
    window.addEventListener("beforeinstallprompt", (e) => {
      e.preventDefault();
      installPrompt = e;
      el("menu-install").hidden = false;
    });
    if ("serviceWorker" in navigator) {
      navigator.serviceWorker.register("/sw.js").catch((err) => console.warn("service worker", err));
    }
    setInterval(watchLock, STATE_EVERY);
    Status.look();
    document.addEventListener("visibilitychange", backAgain);
    start();
  }

  init();
})();
