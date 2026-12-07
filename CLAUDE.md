# Instructions for AI in this project

Applies to every AI working here (`AGENTS.md` points here). This file is public: only write what anyone may read. Private notes go to `_notes/` (not committed).

## Basis

- This project follows the **dev-starterkit** (`burnersen/dev-starterkit`, private). Kit version when created: **3.3**, template `go-cli`. Before larger work, fetch the kit, read `00-INDEX.md` and only the guides the task needs (`03` to `09`). If the kit is newer than the version above, say in one sentence what changed according to the newest entries at the top of `CHANGELOG.md`.
- **Language**: everything written into this repo is English (code, comments, commits, README, docs, release notes). The chat with the user is German, casual, without dashes. The language of the program's user interface is in the profile below; for new user-facing text ask the user if it is not decided yet (`09-docs.md`, D1).
- First say how you understood the task, wait for an okay on anything larger.
- Commands the user runs: one complete block to copy, with a backup first and the command to undo (`01-workflow.md`).

## Profile

| | |
|---|---|
| Purpose | CryptBridge-v2, successor of CryptBridge: opens rclone crypt vaults anywhere (local folders, folders of cloud apps, rclone remotes) in a local web page (PWA); later mounts them as drives like CryptBridge |
| Visibility | public |
| Language of code, comments, commits, docs | English |
| Language of the user interface | German and English (switchable) |
| Platforms | Windows x64 and ARM64, Linux x86_64 and ARM64 |
| License | GPL-3.0-only |

## Commands

```
gofmt -l .                      # must stay empty
go vet ./...
GOOS=windows go vet ./...
GOOS=windows go vet -tags cmount ./...   # Windows builds carry the tag cmount (WinFsp drives)
go test -race -count=1 ./...             # with fusermount3, the drive tests mount real FUSE drives
GOOS=windows CGO_ENABLED=0 go build -tags cmount -o cryptbridge-v2.exe .   # no cgo: cgofuse loads WinFsp's DLL
for f in internal/web/assets/*.js extension/*.js extension/src/*.js; do node --check "$f"; done
node extension/extension_check.js
```

Release: write `.github/release-notes/1.2.3.md`, then push the tag `v1.2.3` or start "Release > Run workflow" (`07-build-and-release.md`).

## Structure

See the head comment in `main.go`. `os.Exit` is only in `main()`, errors are shown only in `finish()`, all paths come from `paths.go`, all settings from the table in `config.go`.

- `internal/vault`: check, find and create vaults (CryptBridge's rules: never write into a folder that holds anything).
- `internal/keyring`: the encrypted keyring (master password); `internal/rcloneconf`: rclone's configuration in memory, saved only in the keyring.
- Own apps (client ID and secret) as in CryptBridge: the table in `internal/rcloneconf/services.go` (Google Drive required, pCloud recommended, Dropbox optional, OneDrive and MEGA none, follow-up answers, fixed settings). The app of a connection is in `keyring.Data.Apps`; the rclone section holds the app of its current sign-in. "Sign in again" signs in under a spare name and moves it in place only once it works (`internal/app/cloudapps.go`). A question of rclone only the user can answer (which OneDrive drive) waits, half made, for the page (`internal/app/asks.go`, `rcloneconf.AskError`). MEGA: the program signs in itself with go-mega and keeps only session and master key (`internal/rcloneconf/mega.go`). Own names of connections: `keyring.Data.Labels`; their space: `internal/app/remotespace.go`. Guides on the page: `cloudapps.js`, in the repo: `docs/own-apps.md`.
- `internal/app`: what the page can do; `internal/server`: the local web page, guard, sessions, streams; `internal/web/assets`: the page itself.
- `internal/mount`: a vault as a drive (rclone's cmount with WinFsp on Windows, its FUSE mount on Linux) on the VFS the page uses; the drive holds its own reference of the VFS (`VFS.Hold`), because rclone's unmount shuts it down. WinFsp is downloaded pinned (SHA-256, two sources) and started on a click. `internal/app/drives.go`: connect, disconnect, connect on unlock, connect again after the vault was opened anew. Tests never read their own FUSE drive from the test process (Go's poller can wait on itself): they use `cat` and `sh`.
- `takeover.go`: `import` (an rclone configuration through the door, `[cbcloud]`/`[cbvault]` of the first CryptBridge renamed, empty folders refused) and `uploads` (waits); `linux/setup.sh` uses them for `take_over` and `move_out`/`move_in`.
- `commands.go`, `menu.go`, `trayclient.go`: the commands for the running program (`cryptbridge-v2 menu`, `status`, `traffic`, `vault on|off|remove`, `streaming on|off`, `open`, `tray`, `setup`, `uninstall`; a plain start in a terminal opens the menu when the program runs already). They talk to it through `internal/control`, a Unix socket in the data folder (0600, only its user and root) served by `internal/server/control.go`: status, drive on/off, remove a vault, the pause of the access from other devices (`prefs.RemotePaused`, also over `remoteAddress`). Texts in `t(en, de)` by the system language; texts of the program (userr) through `web.German()`, the table of `i18n.js`. The desktop of a server: `setup_desktop` in `linux/setup.sh`.
- `internal/app/watch.go`: the watcher of the drives, as CryptBridge's: reconnects with growing pauses, waits for the folder of a vault on a stick, closes at once when it goes (`drive.Abandon`, no upload may make the folder anew), and with `internal/folderid` refuses a copy at the same path until "Use this folder".
- Accounts for other devices: `internal/access` (accounts, Argon2id hashes, rules per folder: the nearest rule decides, nothing without a tick), kept in `keyring.Data.Accounts`, managed in `internal/app/accounts.go` (every account its own library of places). `internal/server/remote.go`: the second listener (`remoteAddress`), host and origin check, sign-in with brakes per name and address, session cookie, routes by role; every handler asks `whoOf(r)` what the request may see. `internal/server/accounts.go`: the owner's API for accounts and ticks. `internal/server/dav.go`: WebDAV at `/dav/` (Basic with the accounts, kept 10 minutes as a salted hash; reads through `davFS`, changes through own handlers of PUT, DELETE into the trash, MKCOL, MOVE, COPY). `internal/server/network.go` and `remoteListener` in `serve.go`: the switch on the page opens and closes the listener while the program runs; `internal/firewall`: the Windows rule (PowerShell, elevated once). On the page: `UI.mode` and the marks `data-owner`, `data-change`, `data-remote`; `Dialogs.accounts`.
- `internal/server/owner.go`: on a server (`ownerFromOtherDevices`) the owner signs in with the master password from other devices, over HTTPS only (TLS or the trusted proxy's `X-Forwarded-Proto`). `unattended.go`: the service opens the keyring with the systemd credential `master`. `internal/rcloneconf/signinlink.go` and `internal/server/signinaway.go`: the browser sign-in of a cloud from another computer. `linux/setup.sh` (tests: `linux/tests/setup_test.sh`, shellcheck): the server setup, fail2ban reads the program's log lines `... refused client=IP`.
- `internal/server/door.go`: a browser without the key gets a form for the master password (only from the page itself: Origin), then the key cookie. `internal/browsers`: the browsers of this computer, the one chosen in the settings opens the page.
- `internal/probe`: picture and sound tracks from the headers of MP4/MOV and Matroska/WebM; `playcheck.js` asks the browser (canPlayType) and warns before a film stays black or silent.
- `internal/ffmpeg`: FFmpeg, pinned in `runtime.json` (size, SHA-256, build and source; Windows the full build 9.0.2 of gyan.dev, Linux x86_64/ARM64 BtbN's static month end build of October 2026, n9.0.2-39, because gyan.dev has no Linux), first from the own mirror (release `ffmpeg-9.0.2`, filled by `.github/workflows/mirror-ffmpeg.yml` after the live test `TestLiveRemux` on all three kinds of computer), downloaded on the first use after the page asked, into `<data>/ffmpeg/VERSION-PLATFORM` (counts only with `installed.txt`). It runs as a child process (the kit's block `child`: no window, job object, idle priority, `q` to stop) and reads the film through a local address of its own (`serve.go`: 127.0.0.1, a random token, a new handle per request), not through the page's server. `remux.go`: the rules of the first CryptBridge (picture copied, browser sound copied, other sound AAC, text subtitles mov_text, `hvc1`, `+faststart`). `internal/server/convert.go`: the job `mp4` (download, wait, convert, save, trash; one FFmpeg at a time; writes into `<data>/work`, emptied at every start; the MP4 goes next to the original with `UploadKeep`); `convert.js` on the page (row menu, the check of the viewer). `cut.go` (ffmpeg and server) and `cut.js`: cutting without loss with the bar under the film (the job `cut`: parts copied with `-ss`/`-to` before `-i`, joined with the concat demuxer, `NAME-cut.EXT` next to the original); `ffmpegReady`, `probeFilm`, `newWork`, `saveWork` in `convert.go` are the frame every FFmpeg job uses.
- `internal/ytdlp` and `internal/server/fetch.go`: videos from the internet (the job `fetch`: queue, load, tool, save; two at a time). A video file is loaded straight away (`Direct`: every connection and redirect checked, nothing from the own network), a page goes to yt-dlp (`Portal`). **yt-dlp is the one exception to kit S4** (never run "latest"): it must be new or sites stop working, so `Tool.Ready` takes the newest release, but only when `SHA2-256SUMS.sig` of exactly that tag is a valid signature of the yt-dlp release key built in (`signing-key.asc`, fingerprint pinned; `pgp.go` reads OpenPGP with the standard library) and the file matches the signed list; the old one stays as `.old`, an intact installed one goes on when the newest cannot be had, `yt-dlp -U` is never used. Portal logins: cookies of a cookies.txt by site in `keyring.Data.Logins` (`internal/app/logins.go`), given to one job as a file in its work folder, never back to the page; `fetch.js` on the page; `extension/` is the browser extension that makes the cookies.txt (built by `extension/build.js`, release assets `cryptbridge-v2-cookies-*.zip`).
- `internal/server/servers.go` and `servers.js`: several servers in one page as a switcher (decided with the user: no proxy, no shared lists): `prefs.Servers` (name and address, the owner changes it, every account reads it), links at the top of the menu; every server keeps its own sign-in.
- `rescue/` (from the first CryptBridge: `src/`, `build.mjs`, tests against a small rclone built from this module, `rescue/test/rclone`): one HTML file that opens a vault in any browser without the program; `node rescue/build.mjs` writes `internal/rescue/CryptBridge-Rescue.html`, which is embedded (`GET /api/rescue`, the link on the emergency sheet) and a release asset; CI checks that the built file matches the sources (`build.mjs --check`).
- `internal/update`, `internal/server/update.go`, `update.js`, `selfupdate.go`: the update, only on a click (kit S13, from the kit's block `update`): the tag is read on the way through GitHub's redirects of `/releases/latest/download/SHA256SUMS.txt`, the file is checked against that list, started once with `-version` (`prepareConsole` answers through a pipe for that), swapped (`NAME.bak` stays, "Bring back the version before"), then started with `-after-update=PID` from the path of the program's start (after the swap `os.Executable` names the backup on Linux). Refused while jobs or uploads run; a service says `sudo cryptbridge-v2-setup update`.
- `internal/firstcb` and `internal/server/firstcb.go`: the settings of the first CryptBridge's Windows program (`%APPDATA%\CryptBridge\settings.dat`: header, DPAPI, with its app password Argon2id and AES-GCM) become an rclone configuration and go through `ImportRclone`; only read, only format 3.
- `internal/app/status.go`: the files on their way (rclone's write-back cache and transfers), the space and the counted size of every vault, the upload limits (rclone's transfers and token bucket); the page polls `/api/status`, ending with uploads asks first (`internal/server/status.go`), the tray shows the state as a coloured dot (`internal/tray/badge.go`).
- `internal/drive`: an opened vault. Reading goes through rclone's VFS; changes (`files.go`, `trash.go`, `zip.go`) go through the `fs.Fs` and then tell the VFS. Nothing is written over, the top, the check file and `.trash` stay untouched. `internal/jobs`: long changes in the background.
- The trash keeps CryptBridge's form: `.trash/STAMP-ID/NAME` plus `.trash/STAMP-ID.json` with `{"from": "/VAULT/path", "at": unix}`, 30 days.
- Texts the user sees: English source texts; `userr.New/Wrap` with literal texts, `T()` in the page. Every text needs its German line in `i18n.js` (`TestEveryTextIsTranslated`).
- Must stay compatible with CryptBridge vaults: crypt settings, check file `.cryptbridge-vault`, tuning profiles.

## Plan

CryptBridge-v2 grows into the successor of CryptBridge **and** of vault-player (the web player, with everything it has); the three are brought together only when it surely works. Every feature of the old programs is on this list; tick it off here when done.

Done: player (0.1), tray and autostart, file manager with trash (0.2), own OAuth apps per connection and "Sign in again" (0.3), vaults as drives (0.4; a pCloud vault as a Windows drive, connect on start, tested by the user), the bar and the options of vault-player's player (0.5, taken ahead of step 3), uploads, limits, status and the tray colour of the drives (0.6), drives that come back by themselves, USB sticks, copies told apart, any browser with the master password at the door, the check of a film before it plays (0.7), MEGA with two-factor code, OneDrive drives, space and own names of the cloud connections (0.8), accounts for other devices with ticks per folder (0.9), WebDAV for Infuse in the home network with the accounts, switched on the page, Windows firewall rule (0.10), the Linux server: setup script, service that opens itself after a reboot, owner over HTTPS, cloud sign-in from another computer (0.11), the terminal menu and the server's desktop (0.12), taking over a server of the first CryptBridge and moving to a new server (0.13), downloads from the home screen app of an iPhone through Safari (0.14), sorting, the compact table, the row "Up to …", keys in the list and the search through all vaults (0.15), uploads in parts that go on after an interruption (0.16), FFmpeg pinned with its own mirror and MP4 in one click (0.17), cutting films without loss (0.18), videos from the internet with yt-dlp, portal logins and the browser extension (0.19), several servers in one page as a switcher in the menu (0.20), the rescue file, the update on a click and the settings of the first CryptBridge (0.21).

Next steps, in this order:

1. **Vaults as drives** (WinFsp on Windows, FUSE on Linux), as CryptBridge's Windows program:
   - done (0.4): a drive letter per vault (Linux: a folder), several at once, *connect on start*; the drive and the page share one VFS
   - done (0.4): WinFsp missing: download the pinned installer (checksum) and start it on a click; Linux: needs `fusermount3`
   - done (0.6): uploads go on in the background, a warning before ending while they run; upload speed limit and uploads at once
   - done (0.7): reconnect by itself after a crash of the drive or a cloud hiccup; a USB vault connects when the stick comes and closes when it goes; a copy of a vault is told apart from the original (a crash of the whole program still needs the master password again: see step 2, unattended start)
   - done (0.6): status: free space, vault size, uploads; the tray icon shows the state in colour
   - done (0.8): MEGA signs in with e-mail, password and two-factor code and keeps only the session (never the password); OneDrive with several drives asks which; free space and a name of one's own per cloud connection
2. **Access from outside and the Linux server**:
   - done (0.9): accounts: users only watch, administrators also change files; per account the folders and films it sees (ticks, as vault-player); other devices sign in at `remoteAddress` (plain HTTP in the home network)
   - done (0.10): LAN access as CryptBridge's, with the accounts instead of two fixed accesses: WebDAV at `/dav/` (users read, administrators change), switch and port on the page, a Windows firewall rule for private networks and the local subnet only (so it pauses in public networks), passwords easy to type with a remote
   - done (0.14): the iOS download rules of kit 12: in the home screen app of an iPhone or iPad the download goes to Safari (`x-safari-`) or is copied, with a link of its own (one file or ZIP, 30 minutes; `streams.linkURL`, `/api/link`, `UI.download`)
   - done (0.11): Linux server (Ubuntu, Debian): CryptBridge-v2 as a service (`linux/setup.sh`, installed as `cryptbridge-v2-setup`, release asset `cryptbridge-v2-setup.sh`), Caddy with automatic HTTPS, firewall, fail2ban on the program's log, several vaults from all clouds, ports 80 and 443 shared with nginx or Apache (example site and certbot) or paused, WebDAV for video players such as Infuse; tested only in parts (no real server yet)
   - everything the server of CryptBridge (`linux/setup.sh`, `docs/linux-server.md`) has, measured against it point by point:
     - done (0.11): one setup command for Ubuntu 24.04/26.04 and Debian 12/13, with or without a desktop: packages (Caddy, fuse3, ufw, fail2ban), the service (comes back by itself after a crash), ufw keeps the SSH and remote-desktop ports open before it is switched on; running the setup again updates and keeps everything; uninstall
     - done (0.13): moving to a new server: `cryptbridge-v2-setup export` (waits for the uploads, packs keyring and settings, stops the program) and `setup.sh move FILE`; the master password typed again
     - done (0.11): starts unattended after a reboot: the master password as a systemd credential (`LoadCredentialEncrypted`, TPM or the host key; `unattended.go`), `cryptbridge-v2-setup master` after a change
     - done (0.11): vaults and cloud sign-ins onto a server without a browser: through the page over HTTPS (`ownerFromOtherDevices`, `internal/server/owner.go`); the browser sign-in of Google, pCloud and Dropbox from the PC's browser (`rcloneconf/signinlink.go`: rclone's link, the address pasted back)
     - done (0.11, by the drives of 0.4): every vault a folder `~/CryptBridge-v2/NAME` (FUSE) for the desktop user, switched on or off on its own; one failing vault does not stop the others
     - done (0.11): streaming: WebDAV with the accounts, wrong passwords blocked by fail2ban; the web page itself is the player on the server (replaces vault-player there)
     - done (0.12): the `cryptbridge-v2` command in the terminal: menu with the status of every vault and of streaming, a traffic line ("↑ 4.2 MB/s, 2 files on the way, 3 waiting"), the traffic live, vault on/off/remove (adding stays on the page: cloud sign-in and keys), streaming on/off (stays off after a restart), setup again, update, uninstall; single commands for scripts
     - done (0.12): the server's desktop: icons (page, folder, menu), a file-manager bookmark, no film thumbnails in the vault folders (tumbler), the tray icon started with the desktop (`cryptbridge-v2 tray`, a second process asking the service)
     - done (0.11): the page at the server's own host name (a subdomain of one's own domain pointing to the server), HTTPS by Caddy, with a sign-in, as vault-player runs on the server today
     - done (0.13): taking over a server that runs CryptBridge's setup: same host name, its vaults and keys (`/etc/cryptbridge/`) moved over (`cryptbridge-v2 import`, keys checked, all before anything changes), its services, Caddy site and WebDAV replaced, nothing of the vaults in the cloud touched; Infuse gets a new account (path /dav); `/var/www/vault-player` stays
     - tested on a real server (Ubuntu with XFCE as with CryptBridge), with vaults in all five clouds
3. **The player of vault-player, with everything**, in these releases: 0.15 the list, 0.16 uploads in parts, 0.17 ffmpeg with MKV to MP4 and MP4 in one click, 0.18 cutting, 0.19 yt-dlp with portal logins and the browser extension, 0.20 several servers in one page:
   - done (0.5): the bar: 10 s back and ahead, previous and next file, speed, picture in picture, the keys (Space, arrows, M, F, C, < >, N, P, 1 to 9), time left on a tap; volume, speed and subtitle language kept per device
   - done (0.5): options: next file by itself (8 s to cancel), double tap skips 10 s, after a pause of over a minute 3 s back, sleep timer; lock screen and media keys (Media Session); swipe between pictures
   - done (0.5): delete in the player (twice, into the trash) and the next one starts; a note when a file cannot play on the iPhone (MKV, AVI by its name)
   - done (0.7): the check of a film before it plays (which picture and sound this browser cannot play, AC-3 included; read from the headers of MP4, MOV, MKV and WebM by `internal/probe` instead of ffprobe), "More details"
   - done (0.17): FFmpeg pinned as the kit says (`FFMPEG_VERSION` 9.0.2, `runtime.json`, own mirror), MKV to MP4 and MP4 in one click, also from the check of a film in the player
   - done (0.18): cut films without loss with ffmpeg (keep or remove parts on a bar under the film; `cut.js`, `internal/server/cut.go`, `internal/ffmpeg/cut.go`)
   - done (0.19): load videos from the internet with yt-dlp (only real videos of 5 MB and more, nothing left on failure, goes on with the page closed), portal logins from cookies.txt and the browser extension for it
   - done (0.15): a compact table view, sorting by name, date, size, type (day and time in every row), the row "Up to …", keys in the list, the search through all vaults on the start page (`browse.js`)
   - done (0.16): uploads of large files in parts that go on after an interruption (`internal/server/parts.go`, `putParts` in `files.js`; the parts wait in `<data>/uploads`, a week at most)
   - done (0.20): several servers in one page, as a switcher: the list of the other servers in the menu, a click goes to the page there (own sign-in); no vaults of several servers in one list, by the user's choice
4. done (0.21): **rescue file** (the vaults without the program: `rescue/`, built into `internal/rescue`, on the emergency sheet and in every release), **update button** (only on a click, kit S13: `internal/update`, `internal/server/update.go`, `selfupdate.go`), **import of the settings of CryptBridge** (`internal/firstcb`, Windows).

All steps of the plan are done. Open: the tests on real hardware (the Linux server with vaults in all five clouds, Windows on ARM64, the update and the takeover of the first CryptBridge's settings on Windows), then bringing the three programs together.

## Before every commit

Go through the checklists of `03` to `09` in the kit, at least: gofmt empty, vet and tests green, no new `_ =` without a comment, no secrets and private paths, README and release notes updated when something changes for users. Then `bash <kit>/tools/check-project.sh .`

## The kit learns along

If something comes up that helps other projects too (a bug that can come back, a good solution, a library with a good or bad result, a build trick, a better rule), add it to the kit right away, without asking, and tell the user afterwards in one sentence what went in. Append only, never reload whole files: `21-kit-learns.md` of the kit.
