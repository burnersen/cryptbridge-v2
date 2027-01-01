# Home network and Infuse

[← Back to the README](../README.md)

**Watch your films on the TV at home.** CryptBridge-v2 can let the other devices of your home network in:
a TV or Apple TV with a video player such as Infuse, Kodi or VLC, a phone, a tablet, another PC. In a
browser they get the same page as you, in a video player every vault is a folder. Each device signs in
with an **account** you make for it, and sees only what you ticked for that account.

> [!WARNING]
> Inside your home network the files travel **unlocked**, protected by the password only. Switch the
> access on only in your own network, never in a hotel or café, and never open its port on your router.

## 1. Switch it on

*Menu > Accounts for other devices*, tick *Devices in the home network may sign in*. The port is
`47824`; change it only if another program uses it.

- **Windows** asks once for permission (the usual administrator prompt): the program makes one rule in
  the Windows firewall for itself and this port, for **private** networks and devices of the same
  network only. Rules Windows made for the program earlier (when it asked by itself) are removed, as they
  may let devices in from public networks or block the program. The dialog says what the firewall does.
- If Windows counts your home network as **public**, the devices cannot get in. Change it in *Windows
  Settings > Network & internet > your connection > Network profile type > Private*.
- **Linux:** if a firewall runs (ufw), allow the port for your home network, for example
  `sudo ufw allow from 192.168.0.0/16 to any port 47824 proto tcp`.

The access stays on after a restart until you untick it. While the program is locked on its computer
(after a restart, before the master password), devices are told so and get nothing.

## 2. Make an account per person or device

*New account*: a name (*Living room*, *Anna*) and a password that is easy to type with a TV remote (four
short words). Then tick what it may see: a tick shares a folder with everything in it; tap a folder's
name to tick only some of what it holds. Nothing is shared until it is ticked.

- *Watches only*: reads and plays; nothing can be changed or deleted, also not over WebDAV.
- *Administrator*: sees everything and may change files (upload, rename, move, delete), add the cookies of video
  portals and see which uploads are still on their way. Vaults, keys, accounts and settings stay with the master
  password.

**A streaming password for each video player** (0.55): open the account, *New streaming password*, give it
the name of the device. It is shown once, only reads, and can be deleted alone when the device is gone.
The password of the account works in players too, unless the account has a second step.

**A second step (2FA):** whoever uses the account switches it on in the browser, *Menu > Sign-in and
security*. *This account must have a second step* makes it a duty.

## 3. Add the share in the video player

The dialog shows the address of this PC, for example `http://192.168.1.20:47824/dav/`.

| Field | Value |
|---|---|
| Protocol | WebDAV, `http` (not https) |
| Address | the IP address the dialog shows, for example `192.168.1.20` |
| Port | `47824` |
| Path | `/dav` |
| User | the name of the account |
| Password | a streaming password of the account (or, while it has no second step, its own password) |

**Infuse** on Apple TV, iPhone or iPad: *Settings > Shares > Add share > WebDAV*. **Kodi**: *Videos >
Files > Add videos > Browse > Add network location > WebDAV server (HTTP)*. **VLC**: *Network > Add a
server > WebDAV*. **A Mac**: *Finder > Go > Connect to Server*, `http://192.168.1.20:47824/dav/`.

In a **browser** of the other device, open `http://192.168.1.20:47824/` and sign in with the account:
the same page as on this PC, without the settings.

> [!TIP]
> Give the PC a fixed address in your router (the router calls it *always assign the same IP*), so
> the share keeps working after a restart of the router.

## Away from home

Never open the port on your router. On the road, connect your phone or laptop to your home network
through a **VPN** (the VPN of your router, such as a FRITZ!Box with WireGuard, or Tailscale with a subnet
router in your home network); the device then reaches the PC as if it were at home. For access without
your PC running: a [Linux server](linux-server.md) of your own.

## Good to know

- Video players send the password with every request. The program checks it once (Argon2id, slow on
  purpose) and then keeps it for ten minutes as a salted hash in memory. A new password or a removed
  account ends the access at once.
- A streaming password never changes anything: file apps that should upload or delete need the password of
  an administrator without a second step, or use the vault as a drive.
- Wrong passwords slow guesses down, as on the page. A player that had the right password before, or has a
  streaming password, waits for nobody else.
- Deleting over WebDAV is for good, as on the page (a cloud may keep it in its own trash for a while).
- An upload that breaks off (Wi-Fi lost, app closed) leaves nothing behind when the app sent its size;
  file apps that send in chunks may leave a shorter file: check large uploads afterwards.
