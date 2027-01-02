# Code map

Where things are in CryptCentral, by topic. It is written for AI assistants (and for anyone new to the code): read this file, then open **only** the files of the topic at hand, instead of reading the whole repository. The rules of the project are in `CLAUDE.md`; this file only says where to look.

Keep it current: a new file, package or page script gets its line here in the same commit. `TestCodeMapNamesEveryPart` (`codemap_test.go`) fails when a package, a file of `internal/server` or a script of the page is missing here.

## How to look something up

1. Find the topic in **Topics** below. It names the Go files, the page scripts and the tests.
2. Inside a file, jump instead of reading it whole: `grep -n '^func\|^// ' FILE`, or `grep -rn 'Name' internal/` for a symbol.
3. An address of the page (`/api/...`) leads to its handler through **API addresses**.
4. History of a feature: `CLAUDE.md` (Structure, with the version that brought it) and `.github/release-notes/` (one file per version).

## The way of a request

```
browser (page: internal/web/assets/*.js)
  -> internal/server   guard.go (key cookie, host check) or remote.go (accounts from other devices)
                       session.go (master password unlocked?), api.go and the topic's file
  -> internal/app      what the page can do (vaults, drives, accounts, status)
  -> internal/drive    an opened vault: rclone's VFS (reading, cache) and fs.Fs (changes)
  -> rclone crypt -> the cloud or a local folder
```

Settings of the program: `config.go` (INI table). Keys, cloud connections, accounts, preferences of the page: `internal/keyring` (encrypted with the master password). Paths of data, log, cache: `paths.go`.

## Topics

| Topic | Go (backend) | Page | Tests and notes |
|---|---|---|---|
| Start, flags, exit codes | `main.go`, `serve.go`, `errors.go`, `output.go`, `logging.go`, `paths.go`, `config.go` | | `main_test.go`, `config_test.go` |
| Lock screen, master password, sessions | `internal/server/session.go`, `api.go` (`apiSetup`, `apiUnlock`, `apiLock`), `internal/keyring/keyring.go` | `app.js` | `server_test.go` |
| Wrong tries at the sign-in: who waits, never anybody shut out | `internal/access/gate.go` (the rules, the same file in VideoCatcher-v2), `internal/server/tries.go`, `dav.go` (`davAccount`), `internal/app/second.go` (`KnownMac`) | `app.js` (`waitFor`: the countdown) | `internal/access/gate_test.go`, `internal/server/tries_test.go`, `internal/web/test/second.browser.js` |
| The notice when somebody tries to get in | `internal/access/tally.go` (what is counted and when it is worth a notice, the same file in VideoCatcher-v2), `internal/server/tallies.go` | `tries.js` | `internal/access/tally_test.go`, `internal/server/tallies_test.go`, `internal/web/test/second.browser.js` |
| Key cookie, door for other browsers | `internal/server/guard.go`, `door.go`, `page.go`, `icons.go` | `index.html`, `sw.js` | `door_test.go`, `icons_test.go` |
| Vaults: add, create, check, profiles | `internal/vault/*`, `internal/app/vaults.go`, `internal/tuning/tuning.go`, `internal/server/api.go` | `dialogs.js` | `internal/vault/*_test.go` |
| Folders without encryption, trash of the computer | `internal/app/folders.go`, `internal/drive/plain.go`, `internal/recycle/*` | `dialogs.js` (`addFolder`), `files.js` (`toTrash`), `app.js` (`drawCards`) | `folders_test.go`, `plain_test.go`, `internal/recycle/*_test.go` |
| This computer: all disks, without setting anything up | `internal/disks/*` (which there are), `internal/app/disks.go` (opens them, `IsDisk`), `internal/drive/disk.go` (links, hidden files, what is guarded), `internal/server/api.go` (`apiDisks`) | `computer.js`, `files.js` (`pickTarget`, `removeFiles`), `app.js` (`hiddenButton`) | `internal/disks/*_test.go`, `internal/server/disks_test.go`, in a browser: `internal/web/test/computer.browser.js` |
| Favorites, folders used last | `internal/server/places.go` (sealed, by account) | `places.js`, `app.js` (`crumbs`, `showHome`), `files.js` (row menu, `pickTarget`) | `places_test.go`, in a browser: `internal/web/test/places.browser.js` |
| Show in Explorer, open with another program | `internal/reveal/*`, `internal/app/localpath.go`, `internal/server/local.go` (only on the page of the computer itself) | `places.js` (`local`) | `local_test.go`, `internal/reveal/reveal_windows_test.go` |
| A row of a list on a phone: its picture, facts, size by two fingers, long names | `internal/server/lengths.go` | `rows.js`, `look.js` (`densePhone`), `app.js` (`coverOf`, `leftOf`, `askLengths`), `style.css` ("A row (0.73)") | `internal/web/test/rows.browser.js` |
| The open folder as a window: frame, bar of the places, last line, menus from the bottom | | `window.js` (`Win`), `style.css` (its last part, "The open folder as a window"), `look.js` (`html.phone`, `html.pane`), `index.html` (`#folder-view`, `#row-menu`) | `internal/web/test/windows.browser.js` |
| Menus: closing, placing, the right button; the size of the rows and all around them | | `menus.js` (`Menus`), `context.js` (`Context`), `look.js` (`dense`, `slider`), the last two parts of `style.css` | `internal/web/test/windows.browser.js` (`menus`, `size`) |
| Two windows side by side | `internal/server/server.go` (`securityHeaders`: the page may be a frame of itself) | `panes.js`, `files.js` (`sendTo`, `follow`, `fromBeside`), `app.js` (`showTwo`) | `internal/web/test/windows.browser.js` |
| "Open with CryptCentral" in the Explorer | `internal/openwith/*` (the registry), `main.go` (`-open`, `pageAt`), `internal/app/localpath.go` (`Find`), `internal/server/local.go` (`apiFind`, `apiSetOpenWith`) | `app.js` (`takeWanted`, `openWanted`), `dialogs.js` (`settings`) | `openwith_windows_test.go`, `places_test.go` (`TestLocalPrograms`), `windows.browser.js` (`opened`) |
| Keyboard shortcuts | | `keys.js` (the list), `app.js` (`keys`), `browse.js` (`step`), `files.js`, `player.js`, `picture.js`, `cut.js` (`key`) | every new key gets its line in `keys.js` |
| Cloud connections, own apps, sign in | `internal/rcloneconf/*` (`services.go` the app table, `mega.go`, `signinlink.go`), `internal/app/remotes.go`, `cloudapps.go`, `asks.go`, `mega.go`, `remotespace.go`, `internal/server/signinaway.go` | `dialogs.js`, `cloudapps.js` | `asks_test.go`, `signinaway_test.go`, `docs/own-apps.md` |
| Opened vault: listing, reading, changes | `internal/drive/drive.go`, `files.go`, `zip.go`, `sizes.go`, `notify.go`, `notrash.go`, `partial.go`, `trash.go`, `openonce.go`, `plain.go`, `disk.go`, `pieces.go`, `reading.go`, `renamemany.go`, `kind.go` | `files.js`, `browse.js`, `app.js` | `internal/drive/*_test.go` |
| Search | `internal/drive/query.go` (what can be typed), `index.go` (names, sizes and dates of the vault in memory), `search.go`, `internal/server/search.go`, `internal/app/app.go` (`indexStore`) | `search.js` (field and buttons), `app.js` (`search`, `searchAll`, `searchHelp`) | `query_test.go`, `index_test.go`, `search_test.go`, `search_check.js` |
| Search over the whole computer | `internal/drive/diskindex.go` (the index of a disk, reading, comparing, searching), `diskindexfile.go` (kept over a restart), `disksizes.go` (the sizes of its folders, `apiSizes` in `internal/server/files.go`), `internal/watchdir/*` (what Windows reports), `internal/app/diskindex.go` (which disks, what is left out), `internal/disks/*`, `internal/server/search.go` (`apiDiskSearch`, `apiCheckDisks`) | `disksearch.js`, `app.js` (`searchAll`) | `diskindex_test.go`, `diskindex_live_test.go`, `mounted_windows_test.go`, `internal/server/disksearch_test.go`, `internal/watchdir/*_test.go`, in a browser: `internal/web/test/disksearch.browser.js` |
| Changes made elsewhere (live list) | `internal/drive/notify.go`, `internal/server/api.go` (`apiChanges`) | `app.js` (`watchFolder`, `quietReload`) | `notify_test.go`, `changes_test.go`, `waiting_test.go` |
| **Streaming films and music** | `internal/server/stream.go` (`/stream/`), `prefetch.go` (reading ahead by playing time for Safari and WebDAV players), `live.go` (FFmpeg live, subtitles), `internal/ffmpeg/live.go`, `internal/drive/drive.go` (`OpenFile`), `internal/drive/reading.go` (what the VFS loads from a cloud: connections, stop after a jump, a player that waits goes first), `internal/tuning/tuning.go` (VFS values per profile), `internal/yield/yield.go` (background work gives way) | `player.js`, `playerbar.js`, `tracks.js`, `playcheck.js` | `prefetch_test.go`, `internal/drive/reading_test.go`; Caddy in front on a server: `write_caddy`, network: `tune_network` in `linux/setup.sh` |
| Player: bar, keys, subtitles, sound tracks; the buttons above the film, the page under a finger | | `player.js`, `playerbar.js` (`peek`, `bare`), `tracks.js`, `picture.js`, `style.css` (`.viewer-bar`, the last block: nothing to mark), `app.js` (`headroom`) | `internal/web/test/phone.browser.js` |
| Film check before playing, details | `internal/probe/*`, `internal/server/api.go` (`apiProbe`) | `playcheck.js` | `internal/probe/*_test.go` |
| Continue watching, watched marks | `internal/library/library.go`, `internal/server/api.go` (`apiPosition`, `apiContinue`) | `app.js` (`watchedMark`), `browse.js` | `library_test.go` |
| Preview pictures | `internal/thumbs/*`, `internal/drive/pieces.go`, `internal/ffmpeg/frame.go`, `internal/server/thumbs.go` | `thumbs.js` | `thumbs_test.go`, `thumbgate_test.go` |
| Overviews of films (a grid of pictures, the times, the facts above) | `internal/sheet/*` (settings, facts, drawing), `internal/ffmpeg/stills.go`, `internal/drive/pieces.go` (`Hold`, `Another`), `internal/server/overview.go`; after a download: `internal/server/downloads.go` | `overview.js`, `thumbs.js` (`hover`), `player.js` (`playAt`), `app.js` (`overviewDot`) | `internal/sheet/sheet_test.go`, `internal/ffmpeg/stills_test.go`, `internal/server/overview_test.go`, `internal/web/test/overview.browser.js` |
| Uploads (also in parts) | `internal/server/files.go` (`apiUpload`), `parts.go` (`savePart`: the job `upload`) | `files.js` (`putParts`) | `parts_test.go` |
| Status, space, upload limits, tray dot | `internal/app/status.go`, `internal/server/status.go`, `internal/tray/badge.go` | `status.js` | `status_test.go`, `transfers_test.go` |
| Background jobs (move, copy, delete, convert) | `internal/jobs/jobs.go`, `internal/server/files.go` (`apiJobs`, `mayJob`: who sees whose) | `files.js` (`showPanel`, `panelRows`), `ui.js` (`patchChildren`) | `ownjobs_test.go` |
| Drives (WinFsp, FUSE), watcher, USB sticks | `internal/mount/*`, `internal/app/drives.go`, `watch.go`, `internal/folderid/*`, `internal/server/drives.go` | `drives.js` | `watch_test.go`, `drives_linux_test.go` |
| Accounts for other devices, remote listener | `internal/access/access.go`, `internal/app/accounts.go`, `internal/server/remote.go`, `accounts.go`, `network.go`, `owner.go`, `internal/firewall/*` | `dialogs.js` (`Dialogs.accounts`) | `accounts_test.go`, `remote_test.go` |
| Second step of the sign-in (2FA), streaming passwords | `internal/access/step.go` (codes, spare codes, remembered devices), `internal/access/ownkey.go` (the user's own key, typed or from a QR code), `internal/access/player.go` (streaming passwords), `internal/app/second.go`, `internal/server/second.go`, `dav.go` (`davAccount`), `commands.go` (`second`: `2fa off NAME`) | `second.js`, `app.js` (`askCode`, `mustStep`), `dialogs.js` (the page of an account) | `step_test.go`, `ownkey_test.go`, `internal/server/second_test.go`, `internal/web/test/second.browser.js` |
| Passkeys (Face ID, finger, Windows Hello) | `internal/access/passkey.go` (the checks, the same file in VideoCatcher-v2), `internal/app/passkeys.go`, `internal/server/passkeys.go` | `second.js` (section Passkeys), `app.js` (`passkeySignIn`), `index.html` | `internal/access/passkey_test.go`, `internal/server/passkeys_test.go`, `internal/web/test/second.browser.js` (a device played by Chromium) |
| WebDAV (Infuse and others) | `internal/server/dav.go` | | `dav_test.go`, `docs/home-network.md` |
| Linux server setup, service, Caddy, fail2ban | `linux/setup.sh`, `linux/embed.go`, `setupscript.go`, `install.go`, `unattended.go`, `watchdog.go`, `takeover.go` | | `linux/tests/setup_test.sh`, `install_test.go`, `docs/linux-server.md` |
| Terminal commands and menu | `commands.go`, `menu.go`, `trayclient.go`, `exportcmd.go`, `internal/control/*`, `internal/server/control.go` | | `commands_test.go`, `control_test.go` |
| Tray and autostart | `desktop.go`, `internal/tray/*`, `internal/autostart/*` | | |
| FFmpeg: download, pin, child processes | `internal/ffmpeg/ffmpeg.go`, `download.go`, `child*.go`, `serve.go`, `inspect.go`, `runtime.json` | | `.github/workflows/mirror-ffmpeg.yml` |
| Many films or whole folders into MP4s | `internal/ffmpeg/tomp4.go`, `internal/server/tomp4.go` | `convert.js` | `tomp4_test.go` (both), `mp4.browser.js` |
| One film into an MKV (or an MP4, for cached pages) | `internal/ffmpeg/remux.go`, `internal/ffmpeg/mkv.go`, `internal/server/convert.go` | `convert.js` | `convert_test.go`, `mkv_test.go` |
| Checking and repairing videos (order of the pictures, speed, doubled pictures ...) | `internal/repair/*` (the rules, a copy that is in three programs: `internal/repair/compare.sh`), `internal/ffmpeg/repair.go`, `internal/server/repair.go`; in the player: `internal/server/convert.go` (`orderLost`) | `repair.js`, `player.js` (`showCheck`), `convert.js` | `internal/repair/real_test.go`, `internal/ffmpeg/repair_test.go`, `internal/server/repair_test.go`, `internal/server/order_test.go` |
| Cutting without loss, subtitles beside the cut | `internal/ffmpeg/cut.go`, `internal/ffmpeg/cutsubs.go`, `internal/ffmpeg/cutkeys.go` (where a part really begins), `internal/server/cut.go` | `cut.js` (the rules of the marks: `internal/web/test/cut_check.js`, the panel in a browser: `internal/web/test/cut.browser.js`, the speed against the last release: `internal/web/test/speed.browser.js`) | |
| Converting to H.265 or AV1 | `internal/shrink/*` (core: ShrinkForge's `kern`, a module), `internal/server/shrink.go` | `shrink.js` | `shrink_test.go` |
| Clean names | `internal/cleanname/cleanname.go` (rules: ShrinkForge's `namen`), `internal/drive/renamemany.go`, `internal/server/cleanname.go`, `names.go` | `cleanname.js` | `cleanname_test.go`, `names_test.go` |
| Finding duplicates | `internal/cleanname/alike.go` (which names are the same), `internal/drive/drive.go` (`AllFiles`), `internal/server/doubles.go` | `doubles.js` (rules: `internal/web/test/doubles_check.js`, the window in a browser: `internal/web/test/doubles.browser.js`) | `alike_test.go`, `doubles_test.go` |
| Videos from the internet, portal logins | `internal/ytdlp/*`, `internal/server/fetch.go` (what is asked for, logins), `internal/server/downloads.go` (the job: break, restart, room, saving again), `internal/server/versions.go` (there in another version already), `internal/app/logins.go` | `fetch.js` | `fetch_test.go`, `downloads_test.go`; browser extension: `extension/` |
| Export and import of vaults | `internal/keyring/export.go`, `internal/app/export.go`, `internal/server/export.go`, `exportcmd.go` | `dialogs.js` (`Dialogs.transfer`) | `export_test.go` |
| The name of before 1.0.0 (CryptBridge-v2): moving folders, sealed files, cookies, a server | `internal/oldname/*`, `oldname.go`, `goon_*.go`, `internal/keyring` (`oldKey`), `internal/server/oldcookies.go`, `linux/setup.sh` ("The name of before 1.0.0") | `look.js` | `oldname_test.go`, `oldname_live_test.go`, `internal/oldname/move_test.go`, `linux/tests/rename_test.sh`, `.github/ci/server-move.sh` |
| Settings of the first CryptBridge | `internal/firstcb/*`, `internal/server/firstcb.go` | `dialogs.js` | `firstcb_test.go` |
| Appearance | `internal/server/look.go` | `look.js`, `style.css` | `look_test.go` |
| Several servers in one page | `internal/server/servers.go` | `servers.js` | `servers_test.go` |
| First steps card | `internal/server/firststeps.go` | `firststeps.js` | `firststeps_test.go` |
| Update on a click | `internal/update/*`, `internal/server/update.go`, `selfupdate.go`; on a server the helper in `linux/setup.sh` | `update.js` | `update_test.go` |
| Problem report | `internal/report/report.go`, `report.go`, `internal/server/report.go` | | |
| Rescue file (vaults without the program) | `rescue/src/*`, `rescue/build.mjs`, `internal/rescue/` (built file, embedded) | | `rescue/test/` (node tests, a small rclone) |
| Texts and languages | `internal/userr/userr.go`, `internal/web/web.go` (`German`) | `i18n.js` (every text needs its German line) | `TestEveryTextIsTranslated` (`internal/web/web_test.go`) |
| Small helpers of the page | | `ui.js` (elements, dialogs, `T()`) | |
| Browsers of this computer | `internal/browsers/*`, `browser.go` | | |
| Atomic writes | `internal/atomicfile/atomicfile.go`, `files.go` | | |

## Directory index

### Root (package `main`)

`main.go` (head comment lists the files), `serve.go`, `browser.go`, `errors.go`, `output.go`, `logging.go`, `paths.go`, `config.go`, `files.go`, `console_*.go`, `detach_*.go`, `desktop.go`, `commands.go`, `menu.go`, `trayclient.go`, `exportcmd.go`, `takeover.go`, `report.go`, `selfupdate.go`, `setupscript.go`, `install.go`, `unattended.go`, `watchdog.go`, `oldname.go`, `goon_*.go`. Build resources for Windows: `winres/`.

### `internal/` packages

| Package | What |
|---|---|
| `access` | accounts of other devices, Argon2id, rules per folder |
| `app` | holds it all together: vaults, remotes, drives, accounts, status, export, watcher |
| `atomicfile` | files that hold the old or the new content, never half |
| `autostart` | start with the login (Windows Run key, XDG autostart) |
| `browsers` | the browsers of this computer |
| `cleanname` | clean names (rules from ShrinkForge's `namen`) |
| `control` | Unix socket for the terminal commands |
| `disks` | the disks of this computer: drive letters (Windows), the file system and what is mounted (Linux) |
| `drive` | an opened vault: VFS, files, search, sizes, notify |
| `ffmpeg` | FFmpeg pinned, child processes, remux, cut, live, frame, looking at and repairing a film |
| `firewall` | the Windows firewall rule |
| `firstcb` | reads the settings of the first CryptBridge (Windows) |
| `folderid` | tells apart folders with the same path |
| `jobs` | long changes in the background |
| `keyring` | the encrypted keyring, export files |
| `library` | positions for "continue watching" |
| `mount` | a vault as a drive (WinFsp, FUSE) |
| `oldname` | the name of before 1.0.0: what was called so, and the move to the one of today |
| `probe` | reads MP4/MOV and Matroska headers |
| `ramdir` | the folder in memory for logins yt-dlp needs as a file; the same file as in VideoCatcher-v2 |
| `recycle` | the trash of the computer: recycle bin (Windows), freedesktop trash (Linux) |
| `rcloneconf` | rclone's configuration in memory, services, MEGA, sign-in links |
| `repair` | what is wrong with a video and how it is put right; the same copy as in VideoCatcher and ShrinkForge |
| `report` | the problem report, cleaned |
| `reveal` | shows a file in the file manager of this computer, opens it with another program |
| `openwith` | "Open with CryptCentral" in the menu of the Windows Explorer |
| `rescue` | the embedded rescue file |
| `server` | the web page, guard, API, streams, WebDAV, jobs (see below) |
| `sheet` | draws the overview of a film |
| `shrink` | converting with ShrinkForge's core |
| `thumbs` | preview pictures, sealed cache |
| `tray` | tray icon and its coloured dot |
| `tuning` | rclone VFS values per profile (films, mixed, documents) |
| `update` | the update on a click |
| `userr` | errors the user can act on |
| `vault` | open, check, find, create vaults |
| `watchdir` | what changes below a folder, as Windows reports it |
| `web` | the page, embedded (`internal/web/assets/`) |
| `yield` | background work gives way to streaming |
| `ytdlp` | videos from the internet: yt-dlp checked by signature, loading (`load.go`), what is tried after a failure (`ways.go`), live streams (`live.go`), where it unpacks itself (`unpack.go`, the same file as in VideoCatcher-v2), a look before it (`look.go`), Deno for YouTube (`deno.go`, `deno.json`), the forms cookies are copied in (`cookieformats.go`), Firefox's logins (`firefox.go`), the closer look at pages (`plugin.go`; the rules are VideoCatcher's package `plugin`, a module) |

### `internal/server` files

| File | What |
|---|---|
| `server.go` | the server, the route table of the owner's page |
| `guard.go`, `door.go`, `session.go`, `page.go`, `icons.go` | key cookie, door form, unlock state, the page and its assets, icons |
| `api.go` | state, unlock, vaults, list, search, open, probe, positions, remotes, settings |
| `stream.go`, `prefetch.go`, `live.go` | streaming, reading ahead, FFmpeg live and subtitles |
| `files.go`, `parts.go` | file changes, jobs, uploads, uploads in parts |
| `remote.go`, `accounts.go`, `network.go`, `owner.go` | the listener for other devices, accounts, switching it, owner from other devices |
| `oldcookies.go` | the cookies of before 1.0.0 get their names of today |
| `tries.go` | who waits where before a password is checked; known devices |
| `tallies.go` | the notice about tries to get in |
| `passkeys.go` | signing in with a passkey, making and deleting them |
| `second.go` | the second step of the sign-in, streaming passwords |
| `dav.go` | WebDAV |
| `thumbs.go` | preview pictures |
| `overview.go` | the overviews of films |
| `lengths.go` | how long films are, for the pictures of a list, from what is known already |
| `convert.go`, `tomp4.go`, `cut.go`, `shrink.go`, `repair.go`, `cleanname.go`, `names.go`, `doubles.go`, `sources.go`, `fetch.go`, `downloads.go`, `versions.go` | MP4, cutting, converting, checking and repairing, clean names, the owner's word list, finding duplicates, films running jobs still need (deleting waits), videos from the internet, films that are there in another version |
| `drives.go`, `status.go`, `control.go` | drives, status, the control socket |
| `export.go`, `firstcb.go`, `firststeps.go`, `look.go`, `servers.go`, `signinaway.go`, `update.go`, `report.go` | one feature each, as named |

### `internal/web/assets` (the page)

| Script | What |
|---|---|
| `index.html`, `style.css`, `sw.js`, `manifest.webmanifest` | the page, its look, the service worker, the app manifest |
| `app.js` | lock screen, start page, folder loading, search, watched marks |
| `ui.js` | building elements, dialogs, `T()` |
| `i18n.js` | German texts for every English source text |
| `search.js` | the search field, its buttons, the saved searches |
| `second.js` | sign-in and security: the second step (2FA), streaming passwords |
| `browse.js`, `files.js` | the table view, the file manager (select, bar, keys, uploads) |
| `clipboard.js` | copy, cut and paste of entries, files pasted from the computer |
| `dialogs.js` | vaults, connections, accounts, settings, export |
| `player.js`, `playerbar.js`, `tracks.js`, `playcheck.js`, `picture.js` | the viewer |
| `thumbs.js`, `status.js`, `drives.js`, `look.js`, `servers.js`, `update.js`, `firststeps.js`, `tries.js`, `cloudapps.js` | one feature each |
| `convert.js`, `cut.js`, `shrink.js`, `repair.js`, `overview.js`, `cleanname.js`, `fetch.js` | the FFmpeg and yt-dlp features |
| `doubles.js` | finding duplicates |
| `computer.js` | "This computer": its card, the view of the drives |
| `disksearch.js` | the search over the whole computer: where to search, the line on the index, its switches |
| `places.js` | favorites, the folders used last, the other programs of this computer |
| `rows.js` | the rows under a finger: two fingers for their size, long names that move through |
| `window.js` | the open folder as a window: title, bar of the places, last line, sheets of a phone |
| `menus.js` | what all menus share: closing them (Esc, a press beside them, both windows) and placing them whole |
| `context.js` | the menus of the right button beside the rows: vaults, drives, path, favorites, free place |
| `panes.js` | two windows side by side, both sides of it: the page around and a frame |
| `keys.js` | the list of the keys |
| `about.js` | *About CryptCentral*: version, license, source code |

### Other folders

| Path | What |
|---|---|
| `linux/` | `linux/setup.sh` (server setup, embedded), `linux/tests/setup_test.sh`, `linux/tests/rename_test.sh` |
| `rescue/` | sources and build of the rescue file |
| `extension/` | the browser extension for cookies.txt (`extension/build.js`, `extension/sign.js` (Mozilla's signature, in a release), `extension/extension_check.js`, `extension/src/`) |
| `docs/` | `linux-server.md`, `home-network.md`, `own-apps.md`, screenshots |
| `tools/notices.py` | rewrites `THIRD_PARTY_NOTICES.md` |
| `.github/workflows/` | `ci.yml` (checks), `speed.yml` (the tests in the browser, in five lists), `release.yml`, `.github/ci/` (what they run: `gotest.sh`, `browser.sh`, `ffmpeg.sh`, `same-extension.sh`, `last-signed.sh`, `server-move.sh`, `old-release.sh`), `.github/actions/packages` (packages of Ubuntu, kept between runs), `guard.yml` (daily security guard, `.github/guard/`), `mirror-ffmpeg.yml`, `mirror-deno.yml`, `mirror-winfsp.yml`, `mirror-ytdlp.yml` (every day) |
| `.github/release-notes/` | one file per version |

## API addresses

Every handler is `func (s *Server) apiNAME` in `internal/server`. By prefix:

| Prefix | File |
|---|---|
| `/api/state`, `/api/setup`, `/api/unlock`, `/api/lock`, `/api/reset`, `/api/vaults` (add, create, update, remove, sheet, inspect), `/api/profiles`, `/api/list`, `/api/changes`, `/api/refresh`, `/api/open`, `/api/link`, `/api/probe`, `/api/text`, `/api/position`, `/api/continue*`, `/api/remotes*`, `/api/backends`, `/api/browse`, `/api/settings`, `/api/browsers`, `/api/master/change`, `/api/autostart` | `api.go` |
| `/stream/` | `stream.go` (with `live.go` for `?live=1` and `?sub=N`) |
| `/api/status`, `/api/vaults/count*`, `/api/quit` | `status.go` |
| `/api/files/*` (mkdir, rename, transfer, delete, zip, info, sizes), `/api/upload`, `/api/jobs*` | `files.go` |
| `/api/upload/part`, `/api/upload/finish`, `/api/upload/forget` | `parts.go` |
| `/api/files/names/*` | `cleanname.go` |
| `/api/mp4/*` | `tomp4.go` |
| `/api/files/mp4`, `/api/ffmpeg` | `convert.go`; `/api/ffmpeg/install` in `live.go` |
| `/api/files/cut` | `cut.go` |
| `/api/places` | `places.go` |
| `/api/local...` | `local.go` |
| `/api/disks` | `api.go` (`apiDisks`) |
| `/api/disks/search`, `/api/disks/check` | `search.go` |
| `/api/doubles` (`/look`) | `doubles.go` |
| `/api/shrink/*` | `shrink.go` |
| `/api/repair/*` | `repair.go` |
| `/api/files/fetch` (`/look`, `/check`), `/api/ytdlp`, `/api/logins*` | `fetch.go` |
| `/api/thumb`, `/api/thumbs*` | `thumbs.go` |
| `/api/overview*` | `overview.go` |
| `/api/lengths` | `lengths.go` |
| `/api/drives*`, `/api/vaults/usefolder` | `drives.go` |
| `/api/vaults/export`, `/api/vaults/import*` | `export.go` |
| `/api/import/first` | `firstcb.go` |
| `/api/accounts*` | `accounts.go` |
| `/api/passkey`, `/api/passkeys` | `passkeys.go` |
| `/api/second`, `/api/players/*` | `second.go` |
| `/api/tries` | `tallies.go` |
| `/api/network`, `/api/firewall*` | `network.go` |
| `/api/look` | `look.go` |
| `/api/search`, `/api/searches` | `search.go` |
| `/api/servers`, `/api/rescue` | `servers.go` |
| `/api/firststeps` | `firststeps.go` |
| `/api/update*` | `update.go` |
| `/api/report` | `report.go` |
| `/api/remotes/signinlink`, `/api/remotes/return` | `signinaway.go` |
| `/api/account/*`, `/api/owner/unlock`, `/api/space`, routes of other devices | `remote.go`, `owner.go` |
| `/dav/` | `dav.go` |

## Numbers that decide speed

| What | Where |
|---|---|
| VFS chunk size, read ahead, cache age per profile | `internal/tuning/tuning.go` (`profiles`) |
| Connections per film, their parts, when an old download stops | `internal/drive/reading.go` (`segmentSize`, `rampStep`, `nearBy`, `sweepAfterClose`) |
| How long a copied link is valid | `internal/server/stream.go` (`linkLife`, `linkUsedLife`, `linkMost`) |
| Reading ahead after a request (Safari, Infuse) | `internal/server/prefetch.go` (`prefetchTime`, `prefetchMin`, `prefetchMax`, `prefetchIdle`) |
| Stream address life, cache header of a stream | `internal/server/stream.go` |
| FFmpeg live at once | `internal/server/live.go` (`maxLive`) |
| Background work while streaming | `internal/yield/yield.go` (`Linger`, `Crawl`) |
| Listings kept, cloud asked every n seconds | `internal/tuning/tuning.go` (`notifiedDirCacheTime`, `pollInterval`), `internal/drive/notify.go` |
| Index of the disks: how long an answer waits for changes, how often everything is compared | `internal/drive/diskindex.go` (`diskSettle`, `diskUnreported`, `diskReported`), `internal/app/diskindex.go` (`diskSearchAfter`, `diskSearchLook`) |
| Preview pictures at once, cache size | `internal/server/thumbs.go` (`thumbCacheMax`, the gate) |
| Pictures of an overview at once, cache size | `internal/server/overview.go` (`shotsAtOnce`, `sheetsAtOnce`, `sheetCacheMax`) |
| Proxy in front on a server | `write_caddy` in `linux/setup.sh` (`flush_interval -1`, no HTTP/3) |
| TCP of a server (BBR, no slow start after a pause) | `tune_network` in `linux/setup.sh` |
