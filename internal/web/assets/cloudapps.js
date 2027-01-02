// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// Own apps at pCloud, Google Drive and Dropbox, as the old CryptBridge
// shows them: why, a guide with Copy buttons, the fields for client ID and
// client secret, and hints while the browser sign-in runs. The texts that
// are copied into the forms of the services stay English on purpose.
"use strict";

const CloudApps = (() => {
  const { h, toast } = UI;

  const HOME = "https://github.com/burnersen/CryptCentral";
  const APP_NAME = "CryptCentral (personal)";
  const PCLOUD_REASON = "Personal use only. I use the open-source tool CryptCentral (" + HOME + "), which is based on rclone, " +
    "to access my own pCloud account: it opens an encrypted folder of my pCloud on my own computers. Only my own pCloud " +
    "account will use this app. It needs access to all folders because my existing encrypted folders are not inside an " +
    "app folder, and write access to upload my files.";
  const DROPBOX_SCOPES = ["account_info.read", "files.metadata.write", "files.content.write", "files.content.read", "sharing.write"];

  // The company whose app it is, for the titles.
  const OWNERS = { pcloud: "pCloud", drive: "Google", dropbox: "Dropbox" };

  // rich turns **bold** into <strong> and {name} into the node of slots.
  function rich(text, slots) {
    const out = [];
    const re = /\*\*([^*]+)\*\*|\{(\w+)\}/g;
    let last = 0, m;
    while ((m = re.exec(text))) {
      if (m.index > last) out.push(text.slice(last, m.index));
      if (m[1] !== undefined) out.push(h("strong", { text: m[1] }));
      else out.push(slots && slots[m[2]] !== undefined ? slots[m[2]] : m[0]);
      last = re.lastIndex;
    }
    if (last < text.length) out.push(text.slice(last));
    return out;
  }

  const link = (url, text) => h("a", { href: url, target: "_blank", rel: "noopener noreferrer", text });

  // A value to paste into the form of a service, with its Copy button.
  function copyable(value) {
    const code = h("code", { class: value.length > 80 ? "copy-text long selectable" : "copy-text selectable", text: value });
    const button = h("button", { type: "button", class: "link", text: T("Copy"), onclick: async () => {
      try {
        await navigator.clipboard.writeText(value);
        toast(T("Copied."));
      } catch (err) {
        const range = document.createRange();
        range.selectNodeContents(code);
        const sel = window.getSelection();
        sel.removeAllRanges();
        sel.addRange(range);
        toast(T("Selected. Copy it with Ctrl+C."), true);
      }
    } });
    return h("span", { class: "copy" }, code, button);
  }

  const step = (...nodes) => h("li", {}, ...nodes);
  const row = (name, ...value) => h("tr", {}, h("th", { text: name }), h("td", {}, ...value));

  function pcloudGuide(redirect) {
    return h("details", { class: "guide" },
      h("summary", { text: T("How to get your own pCloud app (once; pCloud has to approve it)") }),
      h("ol", { class: "steps" },
        step(...rich(T("Open {link}, log in with your pCloud account and request a new application."), { link: link("https://docs.pcloud.com/my_apps/", T("My Apps on pCloud")) })),
        step(...rich(T("Fill in the request like this, then click **Create request**:")),
          h("table", { class: "form-guide" },
            row(T("App name"), copyable(APP_NAME)),
            row(T("Application Type"), h("strong", { text: "Personal use" })),
            row(T("Folder access"), ...rich(T("**All folders**: your vaults are normal folders in your pCloud"))),
            row(T("Write access"), ...rich(T("**Yes**: needed to upload files"))),
            row(T("Website"), copyable(HOME)),
            row(T("Expected number of users"), h("strong", { text: "1" })),
            row(T("Reason"), copyable(PCLOUD_REASON)))),
        step(T("Wait until pCloud approves the app. This can take about a day, so request it now, before you need it.")),
        step(...rich(T("Open the approved app on My Apps, switch to **Settings** and add this address under **Redirect URIs**, exactly like this:")), " ", copyable(redirect),
          h("span", { class: "hint", text: T("Without it, pCloud answers the sign-in with \"redirect_uri is not authorized\". Set \"Allow implicit grant\" to Disallow and click Save changes.") })),
        step(...rich(T("Copy the app's **Client ID** and **Client secret** into the fields below.")))));
  }

  function driveGuide() {
    return h("details", { class: "guide" },
      h("summary", { text: T("How to set up your own Google app (once, about 15 minutes, free)") }),
      h("ol", { class: "steps" },
        step(...rich(T("Open the {link} and sign in with your Google account. Create a new project, for example {name}, and make sure it is selected at the top of the page."),
          { link: link("https://console.cloud.google.com/projectcreate", T("Google Cloud Console")), name: copyable("CryptCentral") })),
        step(...rich(T("Turn on the {link}: click **Enable**."), { link: link("https://console.cloud.google.com/apis/library/drive.googleapis.com", T("Google Drive API")) })),
        step(...rich(T("Open the {link} and click **Get started**:"), { link: link("https://console.cloud.google.com/auth/overview", T("Google Auth Platform")) }),
          h("table", { class: "form-guide" },
            row(T("App name"), copyable(APP_NAME)),
            row(T("User support email"), T("your own email address")),
            row(T("Audience"), h("strong", { text: "External" })),
            row(T("Contact information"), ...rich(T("your own email address; then agree and click **Create**"))))),
        step(...rich(T("Open {link}, click **Add or remove scopes** and add {scope} (tick it in the list, or paste it under \"Manually add scopes\"). Click **Update**, then **Save**."),
          { link: link("https://console.cloud.google.com/auth/scopes", T("Data access")), scope: copyable("https://www.googleapis.com/auth/drive") })),
        step(...rich(T("Open {link}, add your own Google address under **Test users**, then click **Publish app** and confirm."), { link: link("https://console.cloud.google.com/auth/audience", T("Audience")) }),
          h("span", { class: "hint" }, ...rich(T("Important: while the app stays in \"Testing\", Google ends every sign-in after 7 days. If Google asks for a homepage and a privacy policy first, enter them under Branding: {home}. Done when \"Publishing status\" says **In production**. No verification needed: do not upload a logo and do not ask Google to check your branding. If Google still reports problems with the homepage or the privacy policy, ignore them."), { home: copyable(HOME) }))),
        step(...rich(T("Open {link}, click **Create client**, choose the application type **Desktop app**, name it {name} and click **Create**."),
          { link: link("https://console.cloud.google.com/auth/clients", T("Clients")), name: copyable("CryptCentral") })),
        step(...rich(T("Copy the **Client ID** and the **Client secret** Google shows into the fields below.")), " ",
          h("span", { class: "hint", text: T("One Google app serves all your Google accounts.") })),
        step(...rich(T("When you sign in, Google warns that it has not verified the app: it is your own app, which only you use. Click **Advanced**, then **Go to CryptCentral (personal) (unsafe)** and **Continue**.")))));
  }

  function dropboxGuide(redirect) {
    const scopes = [];
    DROPBOX_SCOPES.forEach((s, i) => { if (i) scopes.push(", "); scopes.push(h("strong", { text: s })); });
    return h("details", { class: "guide" },
      h("summary", { text: T("How to set up your own Dropbox app (optional, about 5 minutes)") }),
      h("ol", { class: "steps" },
        step(...rich(T("Open the {link}, sign in and click **Create app**: choose **Scoped access** and **Full Dropbox**, and give it a name of your own, for example \"CryptCentral\" followed by your name. Dropbox wants names that nobody else uses."),
          { link: link("https://www.dropbox.com/developers/apps", T("Dropbox App Console")) })),
        step(...rich(T("On the **Permissions** tab, tick {scopes}, then click **Submit**."), { scopes: h("span", {}, ...scopes) })),
        step(...rich(T("On the **Settings** tab, add this address under **OAuth 2 Redirect URIs** and click **Add**:")), " ", copyable(redirect)),
        step(...rich(T("Copy the **App key** into \"Client ID\" and the **App secret** into \"Client secret\" below.")))));
  }

  function intro(type) {
    switch (type) {
      case "pcloud": return T("CryptCentral signs in to pCloud through rclone. Without an own app it uses rclone's shared access, which pCloud has blocked for hours at a time before (most recently on 5 October 2026). With your own app, the program no longer depends on it. Your vaults stay exactly as they are, same keys, same files; you only sign in once more.");
      case "drive": return T("Google Drive needs your own Google app: Google is retiring rclone's shared access during 2026. Setting it up takes about 15 minutes, once, and costs nothing. The guide below shows every step.");
      case "dropbox": return T("Optional: without an own app, the program signs in through rclone's shared access to Dropbox, which works. Your own app keeps you independent of the limits that access shares with every rclone user.");
      default: return "";
    }
  }

  function title(info, where) {
    const owner = OWNERS[info.type] || info.title;
    if (info.app === "required") return T("Your own {owner} app (needed)", { owner });
    if (info.type === "pcloud" && where === "remote") return T("Own {owner} app (recommended)", { owner });
    return T("Own {owner} app (optional)", { owner });
  }

  // What the connection signs in with now.
  function state(r) {
    if (r.ownApp && r.signedInWithOwnApp) return T("Your own app (client ID {id}).", { id: r.clientId });
    if (r.ownApp) return T("Your own app (client ID {id}) is saved, but the current sign-in was made without it. Sign in again to use it.", { id: r.clientId });
    if (r.app === "required") return T("No app saved yet. It is needed to sign in.");
    return T("rclone's shared access (no own app saved).");
  }

  // card builds the part for the own app of a service: where is "add" (a
  // new connection) or "remote" (one that exists, r has its state).
  // values() returns the typed codes.
  function card(info, where, r) {
    const id = h("input", { type: "text", spellcheck: "false", autocomplete: "off", value: r && r.ownApp ? r.clientId : "" });
    const secret = h("input", { type: "password", spellcheck: "false", autocomplete: "off",
      placeholder: r && r.ownApp ? T("saved; enter it again only to change it") : "" });
    const show = h("button", { type: "button", class: "ghost", text: T("Show"), onclick: () => {
      secret.type = secret.type === "password" ? "text" : "password";
      show.textContent = secret.type === "password" ? T("Show") : T("Hide");
    } });
    const guide = info.type === "pcloud" ? pcloudGuide(info.redirectUrl) : info.type === "drive" ? driveGuide() : dropboxGuide(info.redirectUrl);
    guide.open = info.app === "required" && where === "add";
    const node = h("section", { class: "app-card" },
      h("h3", { text: title(info, where) }),
      h("p", { class: "muted", text: intro(info.type) }),
      r ? h("p", { class: r.app === "required" && !r.ownApp ? "warn-box" : "note", text: state(r) }) : null,
      guide,
      h("div", { class: "grid2" },
        h("label", { class: "field" }, h("span", { text: T("Client ID") }), id),
        h("label", { class: "field" }, h("span", { text: T("Client secret") }), h("span", { class: "field-row" }, secret, show))),
      h("p", { class: "hint", text: T("Already have an own app for the old CryptBridge? Use the same client ID and secret here.") }),
      h("p", { class: "hint", text: T("The codes are kept encrypted in the keyring, like your sign-in. They are used only for signing in.") }));
    return { node, values: () => ({ clientId: id.value.trim(), clientSecret: secret.value.trim() }) };
  }

  // Hints while the browser sign-in runs, for the service and the app.
  function signInHints(info, ownApp) {
    const out = [h("p", { class: "note", text: T("After \"Connect\" the browser opens the login page of the cloud. Log in there and allow access; then come back here.") })];
    if (info.type === "drive") {
      out.push(h("p", { class: "hint" }, ...rich(T("Google shows \"Google hasn't verified this app\": that is your own app, which only you use. Click **Advanced**, then **Go to … (unsafe)** and **Continue**."))));
    }
    if (info.type === "pcloud" && !ownApp) {
      out.push(h("p", { class: "hint", text: T("If the pCloud page shows \"Invalid 'client_id'\", pCloud is blocking rclone's shared access at the moment: try again later, or set up your own pCloud app.") }));
    }
    if (ownApp && info.redirectUrl) {
      out.push(h("p", { class: "hint" }, ...rich(T("If the page says that the redirect address is not allowed, add {url} to your app, exactly like this. If it says the client ID is invalid, check the client ID."), { url: h("code", { text: info.redirectUrl }) })));
    }
    return out;
  }

  const offersApp = (info) => info && (info.app === "optional" || info.app === "required");

  return { card, signInHints, offersApp, state };
})();
