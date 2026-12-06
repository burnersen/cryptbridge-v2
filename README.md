<div align="center">

# vault-player-go

### KITSHORT

**KITDESCRIPTION** One EXE, nothing to install.

[![CI](https://github.com/burnersen/vault-player-go/actions/workflows/ci.yml/badge.svg)](https://github.com/burnersen/vault-player-go/actions/workflows/ci.yml)
[![Windows x64 | ARM64](https://img.shields.io/badge/Windows-10%2F11%20x64%20%7C%20ARM64-0078D6?logo=windows)](#requirements)
[![Linux](https://img.shields.io/badge/Linux-x86__64%20%7C%20ARM64-FCC624?logo=linux&logoColor=black)](#requirements)
[![Made with Go](https://img.shields.io/badge/Made%20with-Go-00ADD8?logo=go)](#building-it-yourself)
[![License: GPLv3](https://img.shields.io/badge/License-GPLv3-blue)](#license)
[![Ko-fi](https://img.shields.io/badge/Ko--fi-Support%20me-FF5E5B?logo=kofi&logoColor=white)](https://ko-fi.com/burnersen)

**[⬇️ Download the latest release](https://github.com/burnersen/vault-player-go/releases/latest)** · **[🌐 Website](https://tech.burnersen.de/en/tools/vault-player-go-en/)** · **[☕ Buy me a coffee](https://ko-fi.com/burnersen)**

<sub>🇩🇪 Auf Deutsch: [tech.burnersen.de/tools/vault-player-go](https://tech.burnersen.de/tools/vault-player-go/)</sub>

*Free for everyone, at home or at work. Open source under the [GPLv3](#license).*

</div>

> 💜 **Using vault-player-go and happy with it?** A ⭐ on GitHub is the easiest way to let me know,
> and it does more than you'd think: stars are how small projects like this one qualify for
> free code signing, which makes the Windows warning go away for everyone. Or
> [tell me what you use it for](https://github.com/burnersen/vault-player-go/issues/new), I read every message.
> Thanks for being here!

---

## ⚡ 30 seconds, no manual

1. Download `vault-player-go.exe` from the [latest release](https://github.com/burnersen/vault-player-go/releases/latest), a single file with nothing to install.
2. Drag a file onto it, or run it in a terminal:
   ```
   vault-player-go.exe "D:\Photos\holiday.jpg"
   ```
3. Done. KITRESULT

## ✨ What it does

- **First point:** what the user gets, not how it works.
- **Second point.**
- **Your files are safe:** what the tool never does (overwrite, delete, upload).

## 🚀 Usage

```
vault-player-go [flags] FILE...
```

| Flag | What it does |
|---|---|
| `-version` | Print the version and exit |
| `-debug` | Write more details to the log file |

**Exit codes**, for scripts:

| Code | Meaning |
|---|---|
| `0` | Everything done |
| `1` | Something failed; the message says what to do |
| `2` | Wrong call (unknown flag, no file given) |
| `3` | Stopped by the user (Ctrl+C) |

## ⚙️ Settings

On its first start vault-player-go writes a settings file with every setting, its default and a comment. Change a value, save, start again. A value that is not valid is reported and its default is used; your line stays as you wrote it. When a new version brings new settings, each one is added at its place in the file, next to the settings it belongs with; your own lines stay as they are, and the old file is kept next to it as `.bak`.

| Setting | Default | Meaning |
|---|---|---|
| `showSize` | `true` | Show the file size next to the checksum |
| `maxFileSizeMB` | `0` | Skip larger files (`0` = no limit) |

## 📁 Where its files live

| What | Windows | Linux |
|---|---|---|
| Settings | `%APPDATA%\vault-player-go\vault-player-go.ini` | `~/.config/vault-player-go/vault-player-go.ini` |
| Log | `%LOCALAPPDATA%\vault-player-go\logs\vault-player-go.log` | `~/.local/state/vault-player-go/vault-player-go.log` |

**Portable:** put an empty file `portable.txt` next to the exe, and everything stays in that folder. The log never grows past 2 MB; three older parts are kept.

## 💻 Requirements

Windows 10 or 11 (x64 or ARM64), or Linux (x86_64 or ARM64). Nothing else.

<a id="smartscreen"></a>
**Windows SmartScreen** may warn because the files are not digitally signed yet. Choose "More info", then "Run anyway". Every release is built by GitHub Actions from this repository, never on a private PC, and `SHA256SUMS.txt` in the release lists the checksum of every file.

## 🔧 Building it yourself

You need Go (the version in [`go.mod`](go.mod)).

```
go test ./...
go build -o vault-player-go.exe .
```

A local build calls itself version `dev`; releases get their version from the tag.

## 📜 License

GPL-3.0-only, see [LICENSE](LICENSE). Free to use, at home and at work.

## 💬 Feedback

Found a bug or have an idea? [Open an issue](https://github.com/burnersen/vault-player-go/issues). Please attach the log file (see above) and say what you did and what happened.
