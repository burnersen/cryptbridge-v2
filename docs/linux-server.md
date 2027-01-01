# Linux server: your vaults without your PC

[← Back to the README](../README.md)

*Optional, for advanced users.* Want to watch your films anywhere, without your PC at home running?
Rent a small Linux server (a VPS) and let one setup script turn it into a CryptBridge-v2 server. It runs
the same program as your PC, as a service: the page in the browser at a host name of your own, over
HTTPS, with your vaults from every cloud, the player, the accounts for other people and devices, and
WebDAV for video players such as **Infuse** on Apple TV, iPhone or iPad.

Made for **Ubuntu 24.04 and 26.04** and **Debian 12 and 13**, with or without a desktop, on x86_64 or
ARM64. Tested in real use on a root server at netcup with Ubuntu and an XFCE desktop, at a subdomain of
a private domain with HTTPS from Caddy and Let's Encrypt. Reports from other servers are welcome.

- [Before you start](#before-you-start)
- [Setup](#setup)
- [The first sign-in](#the-first-sign-in)
- [Vaults and clouds](#vaults-and-clouds)
- [Infuse and other video players](#infuse-and-other-video-players)
- [A second step at the sign-in (2FA)](#a-second-step-at-the-sign-in-2fa)
- [After a reboot](#after-a-reboot)
- [The command `cryptbridge-v2`](#the-command-cryptbridge-v2)
- [What goes up and down: the traffic view](#what-goes-up-and-down-the-traffic-view)
- [The desktop of the server](#the-desktop-of-the-server)
- [Ports 80 and 443 for a website](#ports-80-and-443-for-a-website)
- [The command `cryptbridge-v2-setup`](#the-command-cryptbridge-v2-setup)
- [Moving to a new server](#moving-to-a-new-server)
- [Taking over a server of the first CryptBridge](#taking-over-a-server-of-the-first-cryptbridge)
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
- **Which server?** A small VPS should be enough for everything except converting: streaming, managing
  files, repacking between MKV and MP4, cutting and repairing videos. The picture is only passed on or copied
  there, not computed anew; new files only need free disk space for the film. Converting to H.265 or
  AV1 is the one exception: it needs all the power of the processor for hours, and a VPS shares its
  processor with others. Take a root server with cores of its own for that, or let your PC do it.

## Setup

One command, as your normal user (it asks for the sudo password). It downloads the program for the
processor of the server (`uname -m`: x86_64 or aarch64); the program carries the setup, so this one
file is all a server needs:

```bash
curl -fsSLo cryptbridge-v2 https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-linux-$(uname -m) && chmod +x cryptbridge-v2 && ./cryptbridge-v2 setup
```

The program is installed as `/usr/local/bin/cryptbridge-v2`, the setup as `cryptbridge-v2-setup`, and
the downloaded file is removed once it is installed. `cryptbridge-v2 setup-script` prints the setup it
carries, to read it (or to run it with `bash -x` when something needs a closer look).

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

The master password is only ever accepted over HTTPS. Wrong passwords cost time, but never shut anybody
out (see below).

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
| User | the name of the account |
| Password | a [streaming password](home-network.md#2-make-an-account-per-person-or-device) of the account (or, while it has no second step, its own password) |

In a browser, other people open `https://vault.example.org/` and sign in with their account: the same
page, with only what is ticked and without the settings.

## A second step at the sign-in (2FA)

A server stands open to the whole internet, so switch it on (0.55): sign in with the master password,
*Menu > Sign-in and security > Switch on*, scan the QR code with an app on your phone (or type its text),
confirm with the number the app shows and put the spare codes away. From then on the master password alone lets nobody in from outside. Every account can do the same,
and on the page of an account you can make it a duty.

**One entry in the app for several programs of your own:** below the QR code, *Use my own QR code or text*
takes the one you use elsewhere already, as a picture (a photo, a picture of the screen, or one entry of
*Transfer accounts* in Google Authenticator) or as a text (at least 16 characters, only A to Z and 2 to 7;
one you made up will do, too). VideoCatcher-v2 takes the same one. Whoever knows it has the numbers of all of
them, so keep separate ones for mail, bank and clouds. To change it, switch the second step off and on again.

**Quicker, and safer still: a passkey** (0.59). *Menu > Sign-in and security > Passkeys*, on each device you
use: from then on *Sign in with a passkey* and one look (Face ID, a finger, Windows Hello) opens the page,
without name, password and code. It works only at the address of your server, so a fake page gets nothing.
Keep the password and 2FA: they are the way in from a device without a passkey.

Video players cannot ask for a code: give each its own streaming password **before** you switch the second
step of its account on, the password of the account stops working there. A player that still asks with the
old one is refused, and slows nothing else down.

**Phone gone, no spare code left?** On the server itself, as the user of the program or with `sudo`:

```bash
cryptbridge-v2 2fa              # who has it
cryptbridge-v2 2fa off master   # off for the master password (or the name of an account)
```

The start after a reboot, the vault folders and the menu in the terminal need no code.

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

## The command `cryptbridge-v2`

Type `cryptbridge-v2` in a terminal of the server (over SSH or on its desktop, as the user of the
program or with `sudo`): it opens a menu with the state of everything, in German when the server speaks
German.

```text
CryptBridge-v2 0.12.0, runs as a service, unlocked
Page:      https://vault.example.org/  (on this computer: http://127.0.0.1:47823/)
Streaming: on, WebDAV for video players at https://vault.example.org/dav
Traffic:   ↑ 4.2 MB/s, 2 files on the way, 3 waiting   ↓ 18.0 MB/s

Vaults:
  Films                         on   ~/CryptBridge-v2/Films   (pcloud:Films, 1.2 TB free)
  Backup                        off   (gdrive:Backup, 812.4 GB free)
Add vaults and clouds on the page.

  1) Traffic, live
  2) Switch a vault on or off
  3) Remove a vault from this computer
  4) Switch streaming off
  5) Run the setup again (change, repair)
  6) Update the program
  7) Uninstall
  0) End
```

- **Traffic:** in one line what goes up into the clouds (speed, files on the way, files waiting in the
  cache) and what comes down (a film playing). The live view is [below](#what-goes-up-and-down-the-traffic-view).
- **A vault on or off:** *on* connects its folder `~/CryptBridge-v2/NAME` and connects it again after
  every start; *off* disconnects it and keeps it off. Files still on their way go on uploading. The
  vault itself stays on the page either way.
- **Remove a vault:** takes it off this server (its key, its folder, its ticks in the accounts). The vault
  in the cloud and its files are not touched; adding it again needs its keys. While files of it still
  wait for their upload, the menu says how many and asks once more.
- **Streaming off:** the page for accounts and WebDAV for video players are closed, also after a restart,
  until you switch streaming on again. The vault folders and the page on the server itself keep working.
  Caddy keeps ports 80 and 443 (to free them for a website, see
  [Ports 80 and 443 for a website](#ports-80-and-443-for-a-website)).
- **Add vaults and clouds** on the page: the sign-in of a cloud and the keys belong there.

The same as single commands, for scripts:

| Command | What it does |
|---|---|
| `cryptbridge-v2` or `cryptbridge-v2 menu` | the menu |
| `cryptbridge-v2 status` | the status, once |
| `cryptbridge-v2 traffic` | the traffic, live |
| `cryptbridge-v2 vault on NAME` / `off NAME` | a vault's folder on or off (a name with spaces in quotes) |
| `cryptbridge-v2 vault remove NAME` | remove a vault from this server |
| `cryptbridge-v2 streaming on` / `off` | streaming on or off |
| `cryptbridge-v2 2fa` / `2fa off NAME` | who has a second step at the sign-in; off when a phone is gone |
| `cryptbridge-v2 open` | the page in the browser of the desktop |
| `cryptbridge-v2 tray` | the tray icon in this desktop session |
| `cryptbridge-v2 setup` / `uninstall` | the same as `sudo cryptbridge-v2-setup` (`uninstall`) |
| `cryptbridge-v2 setup-script` | prints the setup the program carries |

How it works: the program listens for these commands on a socket in its data folder
(`~/.local/state/cryptbridge-v2/control.sock`), which only its user and root may open. So it needs no
password and no network port, and it never hands out a key or the content of a file.

## What goes up and down: the traffic view

Choose *Traffic, live* in the menu, or run `cryptbridge-v2 traffic`. The view draws itself anew every
two seconds; any key takes you back.

```text
CryptBridge-v2: traffic with the clouds   14:02:11

In total now:  ↑ up 4.2 MB/s   ↓ down 18.0 MB/s

Films (pcloud:Films)
  ↑ Uploading  4.2 MB/s   2 files, 3 waiting
      ↑ Holiday 2026.mkv              41 %     1.0 GB of     2.4 GB   3.1 MB/s
      ↑ Notes.pdf                     68 %     2.2 MB of     3.1 MB   1.1 MB/s
  ↓ Downloading  18.0 MB/s   1 file
      ↓ The big film.mkv              12 %     2.9 GB of    24.1 GB   18.0 MB/s

Backup (gdrive:Backup)
  not open (switched off or not used since the start)
```

The names are the real names of your files: the view only runs on the server, for the program's user and
root.

## The desktop of the server

On a server with a desktop (XFCE over remote desktop, say) the setup adds, for the program's user:

- **Three icons on the desktop:** *CryptBridge-v2* opens the page in the browser of the desktop (it asks
  for the master password), *CryptBridge-v2 vaults* opens the folder `~/CryptBridge-v2`, *CryptBridge-v2
  menu* opens the menu in a terminal. XFCE trusts them at once when you are signed in to the desktop
  while the setup runs; else it asks once.
- **A bookmark** *CryptBridge-v2* in the side bar of the file manager.
- **No thumbnails of films** in `~/CryptBridge-v2`: a thumbnail reads part of every film from the cloud
  whenever a folder opens. The video thumbnailers of XFCE skip the folder (`~/.config/tumbler/tumbler.rc`).
- **The tray icon,** started with every desktop session of the user (on the screen and over remote
  desktop), and at once in the sessions that run while the setup runs. Its dot shows the state of the
  vaults as on a PC: green while folders are connected, amber while files are on their way, red when
  something needs a look (or the service does not answer). Hover for the traffic line; its menu opens the
  page, the menu in a terminal or the folder of the vaults. To switch it off for good, untick
  *CryptBridge-v2 tray icon* in the desktop's autostart settings (XFCE: *Settings > Session and Startup >
  Application Autostart*); a new setup run keeps it off.

On a server without a desktop the setup skips all of this.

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
| `sudo cryptbridge-v2-setup update` | the newest program and the setup it carries, then a restart; the program of before is kept. The same as *Menu > Updates* on the page |
| `sudo cryptbridge-v2-setup back` | the program of before the last update again (once more undoes it). The same as *Bring back the version before* on the page |
| `sudo cryptbridge-v2-setup master` | a new master password for the start after a reboot |
| `sudo cryptbridge-v2-setup status` | the version, the service, Caddy |
| `sudo cryptbridge-v2-setup export` | moving: waits for the uploads, packs keyring and settings, stops the program here (see [Moving](#moving-to-a-new-server)) |
| `./cryptbridge-v2 setup move FILE` | moving: sets up a new server with that file (the program downloaded as in [Setup](#setup)) |
| `sudo cryptbridge-v2-setup uninstall` | removes the service, the program, its Caddy site, kept master password, icons, bookmark and tray icon; your vaults and the keyring in the user's home stay |

**Updates from the page.** The program runs as a normal user and its file belongs to root, so it cannot replace itself. The setup installs a small helper for it: when the owner clicks *Install* under *Menu > Updates*, the program puts an empty file into `/var/lib/cryptbridge-v2/requests` (the one folder there that belongs to its user), systemd sees it (`cryptbridge-v2-update.path`) and starts `cryptbridge-v2-setup update` as root. The file says only that it is there, nothing in it is read: the program can ask for an update or for the version of before, and for nothing else. Accounts cannot ask, only the owner. Nothing is updated without a click.

The log of the program is in `~/.local/state/cryptbridge-v2/cryptbridge-v2.log` of its user, the log of
the setup in `/var/log/cryptbridge-v2-setup.log`. `journalctl -u cryptbridge-v2` shows what the service
printed.

**The watchdog.** Every half minute the service asks its own page and its address for other devices for
an answer, as Caddy does. When three asks in a row get none, it writes what every part of the program
waits for into `hang-report.txt` in its data folder (`~/.local/state/cryptbridge-v2/` of its user, next to the log), says so
in the log (`watchdog: ...`) and ends; systemd starts it again and the vaults open by themselves. No
remote desktop and no restart of the server needed. Attach that file to an issue: it shows what hung.

**When the whole server goes off.** The program never shuts the server down (it has no right to). The
journal of the boot before says who did, with `sudo` (an ordinary user sees only their own lines):

```
sudo journalctl -b -1 -n 60 --no-pager
sudo journalctl -b -1 -k --no-pager | grep -iE "oom|killed process|panic|watchdog"
last -x shutdown reboot | head
```

Common causes: automatic reboots after updates (`Unattended-Upgrade::Automatic-Reboot` in
`/etc/apt/apt.conf.d/50unattended-upgrades`), the power settings of the desktop (*Power Manager* of
XFCE: "When inactive: shut down"), or work of the hosting company on the host.

## Moving to a new server

Two commands, nothing to set up again by hand: vaults, cloud sign-ins, accounts and settings come along.

1. **On the old server:**

   ```bash
   sudo cryptbridge-v2-setup export
   ```

   It waits until every file is in its vault (a file still in the cache would stay behind), then
   stops the program there (two servers must not work on the same vaults) and writes
   `/root/cryptbridge-v2-move.tar`, readable for root only. It holds the keyring (protected by your master
   password), the settings of the program and the answers of the setup; no cache, no log, no files of
   the vaults. Started again by mistake? `sudo systemctl enable --now cryptbridge-v2` brings it back.

2. **Copy the file** to the new server, for example `scp /root/cryptbridge-v2-move.tar NEW-SERVER:`
   (as root, or copy it to your user first).

3. **On the new server** (the same Linux user must exist there: `sudo adduser NAME`):

   ```bash
   curl -fsSLo cryptbridge-v2 https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-linux-$(uname -m)
   chmod +x cryptbridge-v2 && ./cryptbridge-v2 setup move cryptbridge-v2-move.tar
   ```

   The setup runs as on a first server, with the user and host name of the old one as its answers. It
   asks for the **master password** once more: the copy kept for the start after a reboot is bound to
   the old machine and cannot move.

4. **Point the host name to the new server** (the A record of your domain, or DuckDNS). Caddy gets the
   certificate as soon as the name points there; until then the HTTPS check at the end warns, which is
   expected.

Once everything works on the new server, uninstall on the old one (`sudo cryptbridge-v2-setup uninstall`).

## Taking over a server of the first CryptBridge

On a server that runs the setup of the first CryptBridge, the setup of CryptBridge-v2 offers to take its
place: run it as usual (`./cryptbridge-v2 setup`, see [Setup](#setup)) and answer **yes** to *Take over the first
CryptBridge?*. Its user and host name become the answers. Then:

1. **Every vault** goes into CryptBridge-v2 with its name, cloud sign-in and keys (from
   `/etc/cryptbridge/rclone/N.conf`). The keys are checked in the cloud first; an empty or missing folder
   is refused too (the vault moved). If one vault fails, the first CryptBridge stays exactly as it was:
   fix the cause, run the setup again, and it goes on with the vaults not in yet.
2. **Uploads still waiting** in the first CryptBridge's cache go up first (a vault that was off is
   started for it). Ctrl+C stops waiting; the next run goes on.
3. **Its services go**: the mount of every vault, WebDAV, the web player and its tools, the fail2ban rule,
   the tray icon, the desktop icons and the command `cryptbridge`. The folders `~/CryptBridge/NAME` go
   when they are empty (a file put there by hand keeps its folder).
4. **The vaults that were on** are on here, in `~/CryptBridge-v2/NAME`.
5. **The same host name** with its certificate: the first CryptBridge's Caddyfile goes (the one from
   before it comes back if there was one), CryptBridge-v2's site takes its place, and Caddy keeps
   renewing the certificate by itself. Web servers it had paused stay paused, and come back with the
   uninstall of CryptBridge-v2.
6. Its cache `/var/cache/cryptbridge` goes once nothing waits in it. `/etc/cryptbridge` holds the
   cloud sign-ins and keys in rclone's form: the setup asks before deleting it (the default when every
   vault connected; if one did not, the default is to keep it); kept, it is renamed to
   `/etc/cryptbridge.taken-over`.

Nothing in the clouds is touched. **Video players** such as Infuse: the streaming account of the first
CryptBridge does not come along. Make an account on the page ([Accounts](#infuse-and-other-video-players))
and change the share in the player: path `/dav`, the new name and password. **The web player
(vault-player)** of the first CryptBridge is replaced by the page of CryptBridge-v2 itself; its files and
accounts stay in `/var/www/vault-player` until you delete them. `/usr/local/bin/rclone` stays too.

Answered **no**, both run side by side with **different host names**: CryptBridge-v2 adds one line to
the old Caddyfile (`import /etc/caddy/cryptbridge-v2.caddy`). The old setup writes its Caddyfile anew
when it runs and drops that line: run `sudo cryptbridge-v2-setup` once more afterwards.

A first CryptBridge older than 0.9 (one vault only) is not taken over: run its setup once
(`sudo cryptbridge setup`) so it updates its files, then the setup of CryptBridge-v2.

**From the first CryptBridge to a new server:** take it over on the old server first, then
[move](#moving-to-a-new-server).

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
- **Wrong passwords:** the program slows them down itself: after a few wrong tries the next one from the same
  connection waits, 30 seconds at most, and is then really checked. So the right login always gets in, and
  nobody can shut you out; a device that was signed in before, a passkey and a streaming password never wait
  for others. That leaves about 2,900 guesses a day for one connection: use a good password, and the second
  step. Up to 0.64 fail2ban blocked an address after 8 wrong tries; an update takes that rule away.
- **Tries of strangers:** the start page says when somebody had the right password but not the code, got it right
  after many wrong tries, or tried 20 wrong ones and more. It only tells, nobody is blocked. What was counted is in
  `signin-tries.json` in the data folder (numbers and addresses, never a password), a month at most.
- **fail2ban** watches the SSH sign-in of the server, nothing of CryptBridge-v2.
- **Network for streaming:** `/etc/sysctl.d/90-cryptbridge-v2.conf` switches on BBR and keeps a
  connection at full speed after a pause (players ask for films in pieces). It changes only how the
  server sends; a congestion control of your own stays. Uninstall takes it back.
- **Desktop** (only with one): three icons, a bookmark, no film thumbnails in `~/CryptBridge-v2`, the
  tray icon (`~/.config/autostart/cryptbridge-v2-tray.desktop`); see
  [The desktop of the server](#the-desktop-of-the-server).
- **Settings of the setup:** `/etc/cryptbridge-v2/settings` (the user, the host name and who serves the
  ports; no secrets).
