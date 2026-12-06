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
go test -race -count=1 ./...
go build -o cryptbridge-v2.exe .
for f in internal/web/assets/*.js; do node --check "$f"; done
```

Release: write `.github/release-notes/1.2.3.md`, then push the tag `v1.2.3` or start "Release > Run workflow" (`07-build-and-release.md`).

## Structure

See the head comment in `main.go`. `os.Exit` is only in `main()`, errors are shown only in `finish()`, all paths come from `paths.go`, all settings from the table in `config.go`.

- `internal/vault`: check, find and create vaults (CryptBridge's rules: never write into a folder that holds anything).
- `internal/keyring`: the encrypted keyring (master password); `internal/rcloneconf`: rclone's configuration in memory, saved only in the keyring.
- Own apps (client ID and secret) as in CryptBridge: the table in `internal/rcloneconf/services.go` (Google Drive required, pCloud recommended, Dropbox optional, OneDrive and MEGA none, follow-up answers, fixed settings). The app of a connection is in `keyring.Data.Apps`; the rclone section holds the app of its current sign-in. "Sign in again" signs in under a spare name and moves it in place only once it works (`internal/app/cloudapps.go`). Guides on the page: `cloudapps.js`, in the repo: `docs/own-apps.md`.
- `internal/app`: what the page can do; `internal/server`: the local web page, guard, sessions, streams; `internal/web/assets`: the page itself.
- `internal/drive`: an opened vault. Reading goes through rclone's VFS; changes (`files.go`, `trash.go`, `zip.go`) go through the `fs.Fs` and then tell the VFS. Nothing is written over, the top, the check file and `.trash` stay untouched. `internal/jobs`: long changes in the background.
- The trash keeps CryptBridge's form: `.trash/STAMP-ID/NAME` plus `.trash/STAMP-ID.json` with `{"from": "/VAULT/path", "at": unix}`, 30 days.
- Texts the user sees: English source texts; `userr.New/Wrap` with literal texts, `T()` in the page. Every text needs its German line in `i18n.js` (`TestEveryTextIsTranslated`).
- Must stay compatible with CryptBridge vaults: crypt settings, check file `.cryptbridge-vault`, tuning profiles.

## Plan

CryptBridge-v2 grows into the successor of CryptBridge; the two are brought together only when it surely works. Done: player (0.1), tray and autostart, file manager with trash (0.2), own OAuth apps per connection and "Sign in again" (0.3). Next steps: mounting vaults as drives (WinFsp on Windows, FUSE on Linux), rescue file, update button, LAN access (then mind the iOS download rules of kit 12), import of CryptBridge settings.

## Before every commit

Go through the checklists of `03` to `09` in the kit, at least: gofmt empty, vet and tests green, no new `_ =` without a comment, no secrets and private paths, README and release notes updated when something changes for users. Then `bash <kit>/tools/check-project.sh .`

## The kit learns along

If something comes up that helps other projects too (a bug that can come back, a good solution, a library with a good or bad result, a build trick, a better rule), add it to the kit right away, without asking, and tell the user afterwards in one sentence what went in. Append only, never reload whole files: `21-kit-learns.md` of the kit.
