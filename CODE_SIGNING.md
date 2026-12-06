# Code signing policy

> **Status:** `cryptbridge-v2.exe` is not code signed yet. Free code signing
> through the [SignPath Foundation](https://signpath.org) is planned as soon as
> CryptBridge-v2 is known well enough to qualify. Everything for it is prepared, and
> this policy already describes how it will work. Every release says in its
> text whether its files are signed.
>
> Once signing is active: free code signing provided by
> [SignPath.io](https://about.signpath.io), certificate by
> [SignPath Foundation](https://signpath.org).

## What is signed

Only `cryptbridge-v2.exe`, built from the source code in this repository by the
[release workflow](.github/workflows/release.yml) on GitHub-hosted runners.
Nothing that was built elsewhere is signed with this certificate. Every
signing request is approved by hand, release by release.

The exe contains Go modules of other projects (rclone above all), compiled
from source into the one file; they are listed in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). CryptBridge-v2 downloads no
other programs.

The file properties of the signed exe name the product `CryptBridge-v2` and the
version of the release; SignPath refuses to sign a file that does not match.

## Team roles

| Role | Who |
| ---- | --- |
| Committers and reviewers | [burnersen](https://github.com/burnersen) |
| Approvers | [burnersen](https://github.com/burnersen) |

Changes from anybody else (pull requests) are reviewed by a committer before
they are merged. All team members use multi-factor authentication for GitHub
and for SignPath.

## Privacy policy

This program will not transfer any information to other networked systems
unless specifically requested by the user or the person installing or
operating it.

What CryptBridge-v2 does on the network, and only for that:

- The page of the program is served only on this computer (`127.0.0.1`).
- Connections to the clouds you add yourself (pCloud, Google Drive and so
  on), to read your vaults there and to sign in. The sign-in happens on the
  page of the cloud in your browser.

There is no telemetry, no update check unless you start one, no account and
no advertising.

## Changes to your files

Version 0.1 only reads the files of your vaults. The only things it writes
into a vault folder are a new vault (only into an empty or new folder, never
into a folder that holds anything) and its check file `.cryptbridge-vault`.
Its own files (settings, encrypted keyring, positions, cache, log) are kept
in its own folders, see the README. *Start with the computer*, only when the
user switches it on, adds one value under
`HKCU\Software\Microsoft\Windows\CurrentVersion\Run` (Windows) or the file
`~/.config/autostart/cryptbridge-v2.desktop` (Linux); switching it off
removes it again.

## Verifying a download

- **Checksums:** every release has `SHA256SUMS.txt`. In PowerShell:
  `Get-FileHash CryptBridge-v2.exe` and compare.
- **Signature** (once active): right-click `cryptbridge-v2.exe` > *Properties* >
  *Digital Signatures*. A signed release shows *SignPath Foundation*.
- **Build it yourself:** see [Building it yourself](README.md#-building-it-yourself).

## Reporting a problem

If you think a signed file of this project does something it should not,
please open an [issue](https://github.com/burnersen/cryptbridge-v2/issues).
Signed files that break these rules can also be reported to the
[SignPath Foundation](https://signpath.org).
