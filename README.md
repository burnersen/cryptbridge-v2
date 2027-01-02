<div align="center">

# 🔐 CryptCentral

### Your encrypted vaults, wherever they are, in your browser.

**CryptCentral** opens [rclone crypt](https://rclone.org/crypt/) vaults on your PC, in the folder of a cloud app (pCloud Drive, MEGA, a network drive) or directly in a cloud, and lets you watch, listen and look at your files in the browser. One program for Windows and Linux, nothing to install.

[![CI](https://github.com/burnersen/CryptCentral/actions/workflows/ci.yml/badge.svg)](https://github.com/burnersen/CryptCentral/actions/workflows/ci.yml)
[![Windows x64 | ARM64](https://img.shields.io/badge/Windows-10%2F11%20x64%20%7C%20ARM64-0078D6?logo=windows)](#-requirements)
[![Linux](https://img.shields.io/badge/Linux-x86__64%20%7C%20ARM64-FCC624?logo=linux&logoColor=black)](#-requirements)
[![Made with Go](https://img.shields.io/badge/Made%20with-Go-00ADD8?logo=go)](#-building-it-yourself)
[![License: AGPLv3](https://img.shields.io/badge/License-AGPLv3-blue)](#-license)
[![Ko-fi](https://img.shields.io/badge/Ko--fi-Support%20me-FF5E5B?logo=kofi&logoColor=white)](https://ko-fi.com/burnersen)

**[⬇️ Download the latest release](https://github.com/burnersen/CryptCentral/releases/latest)** · **[☕ Buy me a coffee](https://ko-fi.com/burnersen)**

<sub>🇩🇪 Auf Deutsch: [README.de.md](README.de.md)</sub>

*Free for everyone, at home or at work. Open source under the [AGPLv3](#-license).*

</div>

<p align="center"><img src="docs/screenshots/player-en.webp" alt="A film from a vault playing in the browser, with subtitles and the bar of the player" width="880"></p>

> ✅ **Tested in real use.** The author has it running all the time on Windows and on a root server with Ubuntu and an XFCE desktop, reached at a subdomain of a private domain over HTTPS (Caddy with a certificate from Let's Encrypt), and both run smoothly. Not tried on a real device yet: Windows on ARM64, reports are welcome.
>
> CryptCentral is the successor of [CryptBridge](https://github.com/burnersen/CryptBridge) and vault-player and can do everything both can. Both programs use the same vaults, so you can switch back at any time.

> 🏷️ **CryptCentral was called CryptBridge-v2 until version 0.73.2.** Same program, new name: the update to 1.0.0 takes everything along by itself (settings, keyring, vaults, drives, accounts, on a server the service too). [What happens on the way](MANUAL.md#from-cryptbridge-v2). Until 2 March 2027 every release also has its files under the old names, and links to the old address lead here.

> ⚠️ **Keep your keys.** Without the password and the salt of a vault, nobody can open it again. Print the emergency sheet of every vault (vault menu ⋯ > *Emergency sheet*).

---

## ⚡ 30 seconds, no manual

1. Windows: download [`cryptcentral.exe`](https://github.com/burnersen/CryptCentral/releases/latest/download/cryptcentral.exe) and start it. Linux: the [one command](#linux-desktop) below.
2. Your browser opens the page of the program.
3. Choose a master password. The card *First steps* on the start page takes you through the rest: where your vault is (on the PC, in the folder of a cloud app or directly in a cloud), then its password and salt. Done.
4. The card then ticks off what is still worth doing: keep the emergency sheet, your own app for the cloud (Google Drive needs one, for pCloud and Dropbox it is recommended; the guide on the page shows every step), and if you like a drive and accounts for other devices. Closed with ×, it comes back under *Menu > First steps*.

## 📦 Installation

The program is one file for every system, and its page in the browser does the rest. On Linux the same file also installs itself into the start menu or sets up a whole server. All files are on the page of the [latest release](https://github.com/burnersen/CryptCentral/releases/latest).

### Windows

1. Download [`cryptcentral.exe`](https://github.com/burnersen/CryptCentral/releases/latest/download/cryptcentral.exe) (on a Windows PC with an ARM processor: [`cryptcentral-arm64.exe`](https://github.com/burnersen/CryptCentral/releases/latest/download/cryptcentral-arm64.exe)) and put it where it may stay, for example a folder `CryptCentral` in your documents.
2. Double-click it. If [SmartScreen warns](#smartscreen): *More info*, then *Run anyway*. Your browser opens the page.
3. Choose a master password and add your first vault.

Good to know: *Menu > Settings > Start with the computer* brings it back after every restart, waiting in the tray. *Connect as drive* on a vault installs WinFsp on a click the first time. To remove the program, switch off *Start with the computer*, end it and delete the file; your settings and keyring are in the [data folder](MANUAL.md#-where-its-files-live).

### Linux (desktop)

One command, without sudo: it downloads the program for your processor (x86_64 or ARM64), puts it into `~/.local/bin`, adds *CryptCentral* with its icon to the start menu and starts it.

```bash
curl -fsSLo cryptcentral https://github.com/burnersen/CryptCentral/releases/latest/download/cryptcentral-linux-$(uname -m) && chmod +x cryptcentral && ./cryptcentral install
```

Your browser opens the page: choose a master password and add your first vault. From then on, start it from the start menu (or `cryptcentral` in a terminal); *Menu > Settings > Start with the computer* brings it back after every restart. For vaults as folders (*Connect as drive*) the system needs FUSE 3: `sudo apt install fuse3`. To undo: `cryptcentral uninstall` (your keyring, settings and vaults stay).

Only want to try it, without installing? Leave out `install`: `./cryptcentral` starts it from where it is, and deleting the file removes it.

### Linux server (Ubuntu or Debian)

One command sets up everything: the program as a service, HTTPS at a host name of your own (Caddy), the firewall and fail2ban. You need a host name that points to the server. The program carries its setup, so it is the same file as on a desktop.

```bash
curl -fsSLo cryptcentral https://github.com/burnersen/CryptCentral/releases/latest/download/cryptcentral-linux-$(uname -m) && chmod +x cryptcentral && ./cryptcentral setup
```

The setup asks a few questions (the user, the host name, the master password) and ends with the address of your page. Open it in the browser of your PC, sign in with the master password and add your vaults and clouds there. The downloaded file is installed as `/usr/local/bin/cryptcentral` and removed from where it was. Running the setup again (`sudo cryptcentral-setup`) changes or updates it and keeps everything; `sudo cryptcentral-setup uninstall` removes it again (vaults and keyring stay). Step by step: [Linux server](docs/linux-server.md).

**Which server?** A small VPS should be enough for everything except converting: streaming, managing files, repacking between MKV and MP4, cutting and repairing videos. The picture is only passed on or copied there, not computed anew; new files only need free disk space for the film. Converting to H.265 or AV1 is the one exception: it needs all the power of the processor for hours, and on a VPS you share that processor with others. For that take a root server with cores of its own, or let your PC do it. The author's root server is at netcup and runs very well with it.

## ✨ What it does

- 🔓 **Opens vaults everywhere:** on your PC or a disk, in the folder of a cloud app, or directly in pCloud, Google Drive, OneDrive, Dropbox, MEGA, WebDAV, SFTP, S3 and more.
- 💽 **Vaults as drives** in Explorer or as folders on Linux, with uploads in the background.
- 🎬 **Player and viewer** for films, music, pictures, text and PDFs, with subtitles and sound tracks; plays what the browser cannot through FFmpeg.
- ✂️ **MP4s that every browser plays, for one video or whole folders in one go, MKV too, cut films without loss, load videos from the internet** (yt-dlp).
- 🎞️ **Overviews of films:** the whole film in one picture, in a grid of your choice; tap a moment and the film starts there.
- 📂 **A file manager** for your vaults and, under *This computer*, for every drive and USB stick with nothing to set up, two windows side by side, with Ctrl+C, Ctrl+X and Ctrl+V, with favorites for the folders you use most, with a search through all vaults and the whole computer that finds while you type (by kind, size, date, folder), upload, move, copy and ZIP download, and a search for duplicates that take up space.
- 📺 **Other devices:** accounts for TV, phone and family, WebDAV for Infuse, Kodi and VLC, a second step at the sign-in (2FA), passkeys (Face ID, Windows Hello) and streaming passwords that only read.
- 🌍 **Your own Linux server** with HTTPS, set up by one command.
- 🛟 **A rescue file** that opens a vault in any browser, without this program.

## 📖 More

- **[Full guide](MANUAL.md):** screenshots, upgrading from the first CryptBridge, every feature, command line, settings, where the files live and security in detail.
- **Guides:** [Linux server](docs/linux-server.md) · [Home network and Infuse](docs/home-network.md) · [Own apps for the clouds](docs/own-apps.md)

## 💻 Requirements

Windows 10 or 11 (x64 or ARM64), or Linux (x86_64 or ARM64), and a current browser (Chrome, Edge, Firefox, Safari). Nothing else: [rclone](https://rclone.org) (1.76) is built into the program.

**For drives:** on Windows [WinFsp](https://winfsp.dev) (the drive dialog installs it on a click; Windows asks for permission once), on Linux FUSE 3 (`sudo apt install fuse3`, most desktops have it already).

<a id="smartscreen"></a>
**Windows SmartScreen** may warn because the files are not digitally signed yet. Choose "More info", then "Run anyway". Every release is built by GitHub Actions from this repository, never on a private PC, and `SHA256SUMS.txt` in the release lists the checksum of every file.

**Films:** the browser plays MP4 (H.264, H.265 in Safari and Edge), WebM and MP3, AAC, FLAC. MKV with AC-3 or DTS sound often plays without sound or not at all: *Convert to MP4* makes an MP4 of it that plays (on Windows, and on Linux with x86_64 or ARM64).

## 🔧 Building it yourself

You need Go (the version in [`go.mod`](go.mod)).

```
go test ./...
go build -tags cmount -o cryptcentral.exe .
```

On Windows the tag `cmount` brings rclone's WinFsp mount for drive letters. Build it without cgo (`set CGO_ENABLED=0`, the default when no C compiler is installed): with cgo it would need WinFsp's headers. Linux builds need no tag.

A local build calls itself version `dev`; releases get their version from the tag. The programs of other projects it contains are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## 📜 License

AGPL-3.0-only, see [LICENSE](LICENSE) (up to version 1.0.0: GPL-3.0-only). Free to use, at home and at work. Whoever passes it on or runs a changed version for others keeps the license, shows the source code and names where it comes from; a changed version needs a name of its own. The name CryptCentral and the logo are not part of the license: [NOTICE.md](NOTICE.md). What is signed and what the program sends over the network: [code signing policy](CODE_SIGNING.md).

## 💬 Feedback, support and disclaimer

Found a bug or have an idea? [Open an issue](https://github.com/burnersen/CryptCentral/issues) and attach a problem report (*Menu > Updates > Save a problem report*, details in the [full guide](MANUAL.md#-feedback)). If it keeps your films playing, you can [buy me a coffee on Ko-fi](https://ko-fi.com/burnersen). ☕

Provided "as is", without any warranty, at your own risk. As far as the law allows, the author is not liable for damages or data loss. See sections 15 and 16 of the [license](LICENSE).
