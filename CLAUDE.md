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
| Purpose | KITDESCRIPTION |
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
go build -o vault-player-go.exe .
```

Release: write `.github/release-notes/1.2.3.md`, then push the tag `v1.2.3` or start "Release > Run workflow" (`07-build-and-release.md`).

## Structure

See the head comment in `main.go`. `os.Exit` is only in `main()`, errors are shown only in `finish()`, all paths come from `paths.go`, all settings from the table in `config.go`.

## Before every commit

Go through the checklists of `03` to `09` in the kit, at least: gofmt empty, vet and tests green, no new `_ =` without a comment, no secrets and private paths, README and release notes updated when something changes for users. Then `bash <kit>/tools/check-project.sh .`

## The kit learns along

If something comes up that helps other projects too (a bug that can come back, a good solution, a library with a good or bad result, a build trick, a better rule), add it to the kit right away, without asking, and tell the user afterwards in one sentence what went in. Append only, never reload whole files: `21-kit-learns.md` of the kit.
