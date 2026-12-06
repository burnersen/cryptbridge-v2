# Code signing policy

> **Status:** `vault-player-go.exe` is not code signed yet. Free code signing
> through the [SignPath Foundation](https://signpath.org) is planned as soon as
> vault-player-go is known well enough to qualify. Everything for it is prepared, and
> this policy already describes how it will work. Every release says in its
> text whether its files are signed.
>
> Once signing is active: free code signing provided by
> [SignPath.io](https://about.signpath.io), certificate by
> [SignPath Foundation](https://signpath.org).

## What is signed

Only `vault-player-go.exe`, built from the source code in this repository by the
[release workflow](.github/workflows/release.yml) on GitHub-hosted runners.
Nothing that was built elsewhere is signed with this certificate. Every
signing request is approved by hand, release by release.

KITTHIRDPARTY Programs of other projects that vault-player-go downloads are never
signed by this project; they stay exactly as their projects published them.

The file properties of the signed exe name the product `vault-player-go` and the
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

What vault-player-go does on the network, and only for that:

- KITNETWORK (for example: "Nothing at all." or "Download of FFmpeg from GitHub,
  only if it is missing.")

There is no telemetry, no update check unless you start one, no account and
no advertising.

## Changes to your files

KITFILES (for example: "Results go into new files; your originals are never
changed. Delete means the recycle bin, never a permanent delete.")

## Verifying a download

- **Checksums:** every release has `SHA256SUMS.txt`. In PowerShell:
  `Get-FileHash vault-player-go.exe` and compare.
- **Signature** (once active): right-click `vault-player-go.exe` > *Properties* >
  *Digital Signatures*. A signed release shows *SignPath Foundation*.
- **Build it yourself:** see [Building it yourself](README.md#-building-it-yourself).

## Reporting a problem

If you think a signed file of this project does something it should not,
please open an [issue](https://github.com/burnersen/vault-player-go/issues).
Signed files that break these rules can also be reported to the
[SignPath Foundation](https://signpath.org).
