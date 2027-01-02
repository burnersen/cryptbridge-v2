// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only
//
// "About CryptCentral" in the menu, for every account: whose program this is,
// its license and the source code of exactly this version. The license asks
// for it (section 13: whoever uses the program over a network can get its
// source; section 7 and NOTICE.md: this note stays in changed versions).
"use strict";

const About = (() => {
  const { h, openDialog, closeDialog } = UI;
  // A changed version names its own repository here and adds "Based on
  // CryptCentral by burnersen" with the old address (NOTICE.md).
  const HOME = "https://github.com/burnersen/CryptCentral";

  // at is the place of the source of this version; a build of one's own has no tag.
  const at = (version) => (/^\d+\.\d+\.\d+/.test(version) ? "v" + version : "main");

  function open() {
    const version = document.documentElement.dataset.version || "dev";
    const link = (text, url) => h("li", {}, h("a", { href: url, target: "_blank", rel: "noreferrer noopener", text }));
    const file = (name) => HOME + "/blob/" + at(version) + "/" + name;
    openDialog([h("h2", { text: T("About CryptCentral") }),
      h("p", { text: T("Version {version}", { version }) + " · Copyright © 2026 burnersen" }),
      h("p", { text: T("Free software under the GNU AGPL, version 3. You may use it, at home and at work, change it and pass it on. It comes without any warranty.") }),
      h("p", { class: "muted", text: T("Whoever passes it on or runs a changed version for others keeps this license, shows the source code and names where it comes from. A changed version needs a name of its own.") }),
      h("ul", { class: "about-links" },
        link(T("Source code of this version"), HOME + "/tree/" + at(version)),
        link(T("License"), file("LICENSE")),
        link(T("Name and origin"), file("NOTICE.md")),
        link(T("Parts of other projects"), file("THIRD_PARTY_NOTICES.md"))),
      h("div", { class: "dialog-buttons" }, h("button", { type: "button", class: "primary", text: T("Close"), onclick: closeDialog }))]);
  }

  return { open };
})();
