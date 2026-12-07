# Linux server: your vaults without your PC

[← Back to the README](../README.md)

*Optional, for advanced users.* Want to watch your films anywhere, without your PC at home running?
Rent a small Linux server (a VPS) and let one setup script turn it into a CryptBridge-v2 server. It runs
the same program as your PC, as a service: the page in the browser at a host name of your own, over
HTTPS, with your vaults from every cloud, the player, the accounts for other people and devices, and
WebDAV for video players such as **Infuse** on Apple TV, iPhone or iPad.

Made for **Ubuntu 24.04 and 26.04** and **Debian 12 and 13**, with or without a desktop, on x86_64 or
ARM64. Not tested on a real server yet: reports are welcome.

- [Before you start](#before-you-start)
- [Setup](#setup)
- [The first sign-in](#the-first-sign-in)
- [Vaults and clouds](#vaults-and-clouds)
- [Infuse and other video players](#infuse-and-other-video-players)
- [After a reboot](#after-a-reboot)
- [Ports 80 and 443 for a website](#ports-80-and-443-for-a-website)
- [The command `cryptbridge-v2-setup`](#the-command-cryptbridge-v2-setup)
- [Next to the first CryptBridge](#next-to-the-first-cryptbridge)
- [What the setup does](#what-the-setup-does)

---

## Before you start

- A **host name** that points to your server, such as `vault.example.org`: a name of your own domain
  (an A record with the server's IP), or a free name from [DuckDNS](https://www.duckdns.org). Every
  server needs its own name; the setup never suggests one. The certificate for HTTPS comes free from
  Let's Encrypt.

  > [!WARNING]
  > Host names of your provider (Contabo's `…contaboserver.net`, netcup's `…supersrv.de`) often do
  > **not** work: all customers share one Let's Encrypt limit, and it is usually used up.
- **Ports 80 and 443** reachable from the internet (also in the firewall of your provider, if it has
  one). A website on nginx or Apache can keep them: see
  [Ports 80 and 443 for a website](#ports-80-and-443-for-a-website).
- A **normal user** on the server (not root); the program runs as that user. Make one with
  `sudo adduser NAME` if there is only root.
- SSH access to the server.

## Setup

```bash
curl -fsSLO https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-setup.sh
sudo bash cryptbridge-v2-setup.sh
```

The setup asks:

1. the **user** the program runs as (the one you are signed in with is suggested),
2. the **host name** (it checks in the public DNS that the name points to this server),
3. what to do when **ports 80 and 443** are taken (only then),
4. the **master password**, twice. It protects every vault key and cloud sign-in of the server, and you
   type it in the browser to manage the server. If the user had CryptBridge-v2 before, type its master
   password.

Then it installs the packages (Caddy, FUSE 3, ufw, fail2ban), the newest program (checked against the
checksums of the release), the service, the HTTPS site, the firewall rules and the protection against
password guessing, and waits for the certificate. Running it again changes or repairs everything and
keeps every answer as the suggestion.

## The first sign-in

Open `https://vault.example.org/` (your host name) in the browser of your PC or phone. Below the sign-in,
choose **Sign in as the owner (master password)**. You get the whole page, as on your PC: vaults, cloud
connections, accounts, settings.

The master password is only ever accepted over HTTPS, and wrong passwords slow down per device and are
blocked by fail2ban (see below).

## Vaults and clouds

*Add vault* works as on your PC:

- **A vault in a cloud** (pCloud, Google Drive, Dropbox, OneDrive, MEGA): *Clouds > New connection*. The
  browser sign-in of Google, pCloud, Dropbox and OneDrive happens in **your** browser: the dialog shows
  *Open the sign-in page of the cloud*. Sign in there and allow the access; your browser then shows a
  page that cannot be reached (`127.0.0.1:53682`), which is expected. Copy the whole address from its
  address bar into the field of the dialog and choose *Finish the sign-in*. MEGA asks for e-mail,
  password and the two-factor code in the dialog itself.
- **Your own apps** (client ID and secret, recommended for Google Drive and pCloud): the same as on the
  PC, see [own apps](own-apps.md).
- **A folder on the server** (a second disk, say): its path on the server.

Each vault can be **connected as a drive**: it then appears as a folder `~/CryptBridge-v2/NAME` of the
user, for programs on the server and its desktop. Tick *Connect when the program is unlocked* to have it
back after every reboot. One vault that fails does not stop the others.

## Infuse and other video players

Make an **account** per person or device (*Menu > Accounts for other devices*) and tick what it may see,
as described in [home network and Infuse](home-network.md#2-make-an-account-per-person-or-device). On the
server the share is reached over HTTPS from anywhere:

| Field | Value |
|---|---|
| Protocol | WebDAV, **https** |
| Address | your host name, for example `vault.example.org` |
| Port | `443` |
| Path | `/dav` |
| User / password | the name and password of the account |

In a browser, other people open `https://vault.example.org/` and sign in with their account: the same
page, with only what is ticked and without the settings.

## After a reboot

The program starts with the server and opens its vaults **by itself**, without anyone typing the master
password: the setup keeps it as an encrypted systemd credential (`/etc/cryptbridge-v2/master.cred`).
systemd encrypts it with the TPM chip of the server if it has one, else with a key that only root can
read (`/var/lib/systemd/credential.secret`), and hands it to this service only. A copy of the disk
without the server cannot open it. Whoever is root on the server can, as with any server that starts
unattended.

After changing the master password on the page, tell the server the new one:

```bash
sudo cryptbridge-v2-setup master
```

## Ports 80 and 443 for a website

If nginx or Apache already serves a website, the setup offers:

1. **It keeps the ports and forwards your host name** to the program. The setup writes the site for
   nginx or Apache into `/etc/cryptbridge-v2/examples/` and prints the commands to add it and to get its
   certificate with certbot. Your websites go on running. Only once the site has HTTPS can you sign in
   as the owner.
2. **Pause it:** Caddy takes the ports, your websites are off. `sudo cryptbridge-v2-setup uninstall`
   starts them again, in the state they had.
3. **Neither for now:** the program runs, but only on the server itself.

## The command `cryptbridge-v2-setup`

| Command | What it does |
|---|---|
| `sudo cryptbridge-v2-setup` | set up again: change the user, the host name, the ports; repair |
| `sudo cryptbridge-v2-setup update` | the newest program, then a restart |
| `sudo cryptbridge-v2-setup master` | a new master password for the start after a reboot |
| `sudo cryptbridge-v2-setup status` | the version, the service, Caddy, addresses blocked by fail2ban |
| `sudo cryptbridge-v2-setup uninstall` | removes the service, the program, its Caddy site, fail2ban rule and kept master password; your vaults and the keyring in the user's home stay |

The log of the program is in `~/.local/state/cryptbridge-v2/cryptbridge-v2.log` of its user, the log of
the setup in `/var/log/cryptbridge-v2-setup.log`. `journalctl -u cryptbridge-v2` shows what the service
printed.

## Next to the first CryptBridge

On a server that runs the setup of the first CryptBridge, both can run side by side with **different
host names**: CryptBridge-v2 adds one line to its Caddyfile (`import /etc/caddy/cryptbridge-v2.caddy`).
The old setup writes its Caddyfile anew when it runs and drops that line: run
`sudo cryptbridge-v2-setup` once more afterwards. Taking over the old server (same host name, its vaults
and keys) comes with a later version.

## What the setup does

- **Packages:** `caddy` (only when it gets ports 80 and 443), `fuse3`, `ufw`, `fail2ban`, `curl`.
- **The program:** `/usr/local/bin/cryptbridge-v2`, the newest release for the processor, checked against
  `SHA256SUMS.txt` of the release. The setup itself: `/usr/local/sbin/cryptbridge-v2-setup`.
- **Settings of the program** (`~/.config/cryptbridge-v2/cryptbridge-v2.ini` of the user; your other lines
  stay): `openBrowser=false`, `remoteAddress=127.0.0.1:47824` (only on the server itself, reached
  through Caddy), `remoteHosts=` your host name, `trustProxy=true`, `ownerFromOtherDevices=true`. A start
  of the program with the user's desktop is switched off (the service runs it instead).
- **The service** `cryptbridge-v2.service`: runs the program as the user, at boot and again after a crash,
  with the master password as an encrypted credential. It prints no key of the page into the journal.
- **Caddy:** `/etc/caddy/cryptbridge-v2.caddy` with your host name, forwarding to the program. The
  Caddyfile of the package is replaced (a copy stays as `Caddyfile.before-cryptbridge-v2`); a Caddyfile
  of your own gets one `import` line.
- **Firewall (ufw):** ports 80 and 443 allowed. If ufw was off, it is switched on only after you agree,
  and the ports of SSH and remote desktop (xrdp, VNC) found on the server stay open.
- **fail2ban:** 8 refused sign-ins (accounts, WebDAV, master password) within 10 minutes block an
  address for one hour. A video player asking without a password first never counts.
- **Settings of the setup:** `/etc/cryptbridge-v2/settings` (the user, the host name and who serves the
  ports; no secrets).
