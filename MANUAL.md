# CryptBridge-v2: full guide

**[← Back to the overview](README.md)**

> ✅ **Tested in real use.** The author has it running all the time on Windows and on a root server with Ubuntu and an XFCE desktop, reached at a subdomain of a private domain over HTTPS (Caddy with a certificate from Let's Encrypt), and both run smoothly. Not tried on a real device yet: Windows on ARM64, reports are welcome.
>
> CryptBridge-v2 is the successor of [CryptBridge](https://github.com/burnersen/CryptBridge) and of its web player vault-player, and it can do everything the two can: player, file manager, drives, accounts for other devices, WebDAV for Infuse, your own Linux server. Both programs work with the same vaults, so you can switch back at any time.

> ⚠️ **Keep your keys.** Without the password and the salt of a vault, nobody can open it again, not even you. Print the emergency sheet of every vault (vault menu ⋯ > *Emergency sheet*).

---

## ⚡ 30 seconds, no manual

1. Windows: download [`cryptbridge-v2.exe`](https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2.exe) and start it. Linux: the [one command](#linux-desktop) below.
2. Your browser opens the page of the program.
3. Choose a master password. The card *First steps* on the start page takes you through the rest: where your vault is (on the PC, in the folder of a cloud app or directly in a cloud), then its password and salt. Done.
4. The card then ticks off what is still worth doing: keep the emergency sheet, your own app for the cloud (Google Drive needs one, for pCloud and Dropbox it is recommended; the guide on the page shows every step), and if you like a drive and accounts for other devices. Closed with ×, it comes back under *Menu > First steps*.

## 📸 A look inside

<table>
<tr>
<td width="50%"><img src="docs/screenshots/home-en.webp" alt="The start page: continue watching and the vaults"><br><sub><b>Start page:</b> your vaults, and the films you stopped in the middle.</sub></td>
<td width="50%"><img src="docs/screenshots/folder-en.webp" alt="A folder of a vault in the compact table"><br><sub><b>A file manager:</b> sort, search, upload, move, delete.</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/search-en.webp" alt="A search through all vaults"><br><sub><b>Search</b> through all vaults at once, every hit with its vault and folder.</sub></td>
<td><img src="docs/screenshots/check-en.webp" alt="The player warns that the sound of a film will not play"><br><sub><b>Checks a film before it plays:</b> Dolby Digital sound in Chrome? One click makes an MP4 that plays.</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/cut-en.webp" alt="Cutting a film: every part that stays has its own colour and number"><br><sub><b>Cut films without loss:</b> mark the parts, every one in its own colour.</sub></td>
<td><img src="docs/screenshots/accounts-en.webp" alt="An account for another device, with the folders it may see"><br><sub><b>Accounts for other devices:</b> each one sees only the folders you ticked.</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/appearance-en.webp" alt="Appearance: accent colour, dark look, size of the page"><br><sub><b>Appearance:</b> accent colour, light, dark or black, the size of the page.</sub></td>
<td><img src="docs/screenshots/phone-list-en.webp" alt="The page on a phone" width="49%"> <img src="docs/screenshots/phone-player-en.webp" alt="The player on a phone" width="49%"><br><sub><b>On the phone</b> the same page, as an app on the home screen.</sub></td>
</tr>
</table>

<sub>All names and files in the pictures are made up for them.</sub>

## 📦 Installation

The program is one file for every system, and its page in the browser does the rest. On Linux the same file also installs itself into the start menu or sets up a whole server. All files are on the page of the [latest release](https://github.com/burnersen/cryptbridge-v2/releases/latest).

### Windows

1. Download [`cryptbridge-v2.exe`](https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2.exe) (on a Windows PC with an ARM processor: [`cryptbridge-v2-arm64.exe`](https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-arm64.exe)) and put it where it may stay, for example a folder `CryptBridge-v2` in your documents.
2. Double-click it. If [SmartScreen warns](#smartscreen): *More info*, then *Run anyway*. Your browser opens the page.
3. Choose a master password and add your first vault.

Good to know: *Menu > Settings > Start with the computer* brings it back after every restart, waiting in the tray. *Connect as drive* on a vault installs WinFsp on a click the first time. To remove the program, switch off *Start with the computer*, end it and delete the file; your settings and keyring are in the [data folder](#-where-its-files-live).

### Linux (desktop)

One command, without sudo: it downloads the program for your processor (x86_64 or ARM64), puts it into `~/.local/bin`, adds *CryptBridge-v2* with its icon to the start menu and starts it.

```bash
curl -fsSLo cryptbridge-v2 https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-linux-$(uname -m) && chmod +x cryptbridge-v2 && ./cryptbridge-v2 install
```

Your browser opens the page: choose a master password and add your first vault. From then on, start it from the start menu (or `cryptbridge-v2` in a terminal); *Menu > Settings > Start with the computer* brings it back after every restart. For vaults as folders (*Connect as drive*) the system needs FUSE 3: `sudo apt install fuse3`. To undo: `cryptbridge-v2 uninstall` (your keyring, settings and vaults stay).

Only want to try it, without installing? Leave out `install`: `./cryptbridge-v2` starts it from where it is, and deleting the file removes it.

### Linux server (Ubuntu or Debian)

One command sets up everything: the program as a service, HTTPS at a host name of your own (Caddy), the firewall and fail2ban. You need a host name that points to the server. The program carries its setup, so it is the same file as on a desktop.

```bash
curl -fsSLo cryptbridge-v2 https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-linux-$(uname -m) && chmod +x cryptbridge-v2 && ./cryptbridge-v2 setup
```

The setup asks a few questions (the user, the host name, the master password) and ends with the address of your page. Open it in the browser of your PC, sign in with the master password and add your vaults and clouds there. The downloaded file is installed as `/usr/local/bin/cryptbridge-v2` and removed from where it was. Running the setup again (`sudo cryptbridge-v2-setup`) changes or updates it and keeps everything; `sudo cryptbridge-v2-setup uninstall` removes it again (vaults and keyring stay). Step by step: [Linux server](docs/linux-server.md).

**Which server?** A small VPS should be enough for everything except converting: streaming, managing files, repacking between MKV and MP4, cutting and repairing videos. The picture is only passed on or copied there, not computed anew; new files only need free disk space for the film. Converting to H.265 or AV1 is the one exception: it needs all the power of the processor for hours, and on a VPS you share that processor with others. For that take a root server with cores of its own, or let your PC do it. The author's root server is at netcup and runs very well with it.

## ⬆️ Upgrading

### From the first CryptBridge

Nothing in your clouds or vault folders is changed, and the first CryptBridge keeps its settings, so you can go back at any time. Have the emergency sheet of every vault at hand, just in case.

**Windows**

1. In the first CryptBridge, disconnect all drives and end it (tray icon > *Quit*). Switch off its start with Windows, so the two do not open the same vault at once.
2. Download `cryptbridge-v2.exe` (`cryptbridge-v2-arm64.exe` on ARM) from the [latest release](https://github.com/burnersen/cryptbridge-v2/releases/latest), put it into a folder of its own and start it. Choose a master password.
3. *Menu > Cloud connections > From the first CryptBridge > Take over*. If the first CryptBridge has an app password, type it there. Every vault is added after its keys were checked.
4. In the menu of each vault, choose its drive letter and *connect on start* again; set up the access from other devices anew (*Menu > Accounts for other devices*).
5. Uninstall the first CryptBridge only once everything works here. To go back: end CryptBridge-v2 and start the first CryptBridge again.

This works in the Windows account and on the computer where the first CryptBridge ran (its settings are protected by Windows for that account). On another computer, add the vaults with password and salt from the emergency sheet.

**Linux server**

```bash
# Backup first: the cloud sign-ins and keys of the first CryptBridge
sudo tar czf ~/cryptbridge-backup-$(date +%F).tar.gz /etc/cryptbridge /etc/caddy/Caddyfile

# The setup of CryptBridge-v2: answer "yes" to "Take over the first CryptBridge?"
curl -fsSLo cryptbridge-v2 https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-linux-$(uname -m) && chmod +x cryptbridge-v2 && ./cryptbridge-v2 setup
```

The setup checks the keys of every vault before anything changes; if one fails, the first CryptBridge stays exactly as it was. When it asks whether to delete `/etc/cryptbridge`, answer no the first time: it is kept as `/etc/cryptbridge.taken-over`. Video players such as Infuse need a new account (path `/dav`). Details: [Taking over a server of the first CryptBridge](docs/linux-server.md#taking-over-a-server-of-the-first-cryptbridge).

To undo: `sudo cryptbridge-v2-setup uninstall` (vaults and keyring stay), unpack the backup with `sudo tar xzf ~/cryptbridge-backup-DATE.tar.gz -C /`, then run the setup of the first CryptBridge again.

### From an older CryptBridge-v2

Your keyring, vaults and settings are in the data folder, not next to the program, so a new program file finds everything again.

- **Windows and Linux desktop, from 0.21 on:** *Menu > Updates > Look for updates > Install*. The old version is kept and *Bring back the version before* returns to it.
- **Windows, 0.20 and older (once by hand):** end the program (tray icon > *End*), rename the old `cryptbridge-v2.exe` to `cryptbridge-v2.exe.bak`, put the new one from the [latest release](https://github.com/burnersen/cryptbridge-v2/releases/latest) in its place and start it. To undo, swap the two files back.
- **Linux desktop, 0.20 and older (once by hand),** in the folder of the program, after ending it:

  ```bash
  cp -p cryptbridge-v2-linux-x86_64 cryptbridge-v2-linux-x86_64.bak      # backup
  curl -fsSLo cryptbridge-v2-linux-x86_64.new https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-linux-x86_64
  chmod +x cryptbridge-v2-linux-x86_64.new && mv cryptbridge-v2-linux-x86_64.new cryptbridge-v2-linux-x86_64
  # undo: mv cryptbridge-v2-linux-x86_64.bak cryptbridge-v2-linux-x86_64
  ```

  (ARM64: `cryptbridge-v2-linux-aarch64`.)
- **Linux server:** *Menu > Updates* on the page, signed in as the owner, or `sudo cryptbridge-v2-setup update` in its terminal. A server set up with 0.22 or older gets the new version once by hand, then the page can do it: `curl -fsSLo cryptbridge-v2 https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-linux-$(uname -m) && chmod +x cryptbridge-v2 && ./cryptbridge-v2 setup update`.

## ✨ What it does

- **Opens vaults everywhere:** a folder on your PC or an external disk, the folder of a cloud app (pCloud Drive, MEGA, a network drive), or a cloud directly through rclone (pCloud, Google Drive, OneDrive, Dropbox, MEGA, WebDAV, SFTP, S3 and more). An existing `rclone.conf` can be imported.
- **Ordinary folders too:** *Add folder* on the start page puts a folder of this computer into the list as it is, without encryption, marked *not encrypted*. You play, search, rename, clean names, convert, cut and share it with accounts just like a vault. Copy or move something from it into a vault and it is encrypted on the way; the other way round it is decrypted. Deleting puts the file into the trash of the computer; only where the disk has none (most USB sticks, network drives) the page asks whether to delete for good. Nothing in such a folder is changed by itself.
- **Your own app at Google Drive, pCloud and Dropbox:** sign in through an app of your own instead of rclone's shared one, which the services block from time to time (Google Drive needs it). The program shows how, step by step with Copy buttons: [own apps](docs/own-apps.md). Your vaults stay the same, you only sign in once more.
- **Cloud connections as in CryptBridge:** MEGA signs in with e-mail address, password and the two-factor code of your authenticator app; the program keeps only the session MEGA gives it, never your password. A OneDrive account with several drives (business, SharePoint) asks which one to use. Every connection shows the used and free space of its account and can get a name of your own ("pCloud of the family").
- **Vaults as drives:** *Connect as drive* on a vault shows it as a drive letter in Explorer (Windows) or as a folder (Linux, by default `~/CryptBridge-v2/NAME`), so every program opens its files, decrypted on the fly. Several vaults at once; *Connect when the program is unlocked* brings them back after every start. The drive and the page share the same files and one cache. Windows needs [WinFsp](https://winfsp.dev): the program downloads the tested version and starts its installer on a click.
- **Drives that look after themselves, as in CryptBridge:** a drive that is lost (the drive system gave up, the cloud did not answer at the start) connects again by itself, with growing pauses up to a minute. A vault on a USB stick waits for the stick and connects when it is plugged in, and closes at once when it is pulled, so nothing is written where the folder was. The program remembers the folder a vault was opened in: a copy of the vault on another stick under the same drive letter is not opened until you choose *Use this folder*, so two copies do not drift apart unnoticed.
- **Uploads in the background, with the state in view:** what a program writes into a drive goes into the vault in the background. A big file uploaded on the page first comes to the program in pieces; keep the window open that long (the page asks before it closes too early). From then on the program puts it into the vault as a task of its own, also with the window closed; only the program must keep running. The vault card shows the files on their way with their progress, the free space of the cloud or disk and, on a click, the size of the vault; a chip at the top shows uploads on every page. Ending the program while files are on their way asks first: keep running, end once they are done, or end now (files from a drive go on at the next start; a file uploaded on the page must be chosen again and goes on where it stopped). In the settings: how many files go up at the same time (4) and a speed limit for uploads into a cloud.
- **Plays and shows:** films and music, pictures, text files and PDFs. A big bar under the film: time line, 10 seconds back and ahead, previous and next file of the folder, sound, volume, speed, subtitles (`Film.srt`, `Film.de.srt` next to the film, and the text subtitles inside the film), picture in picture, full screen. In full screen the film fills the whole screen and the bar lies over it; it goes away with the mouse pointer while the film plays and comes back with a move of the mouse, a tap or a key. On the desktop the keys too: Space, ← →, ↑ ↓, M, F, C, < >, N and P, and 1 to 9 jump to 10 to 90 % of the film. A tap on the time shows the time left or the time the film ends. Subtitles and sound tracks each have a menu: choose the language, or no subtitles. The subtitles stand in the middle above the bottom of the picture, in the size, colour, background and height you choose, with a time shift when they come too early or too late. Safari switches the sound tracks of a film itself; in every other browser the program plays the film with the chosen track through FFmpeg while it plays (the picture copied, nothing to wait for). Volume, speed, the languages and the look of the subtitles stay on the device. In the picture viewer a swipe goes to the picture before or after. On a phone held upright the bar has three rows of big buttons over the whole width, away from the rounded corners and the home bar: the time line, then previous, back, play, ahead and next, then the rest. Its size follows the height of the screen, the picture gets the rest.
- **Comfort in the player, all optional** (*Options* in the bar): play the next file of the folder by itself (with 8 seconds to cancel), a double tap on the left or right of the film skips 10 seconds on phones and tablets, after a pause of more than a minute the film goes on 3 seconds earlier, and a sleep timer pauses after 15 to 90 minutes or at the end of the file. Lock screen, headphones and media keys show the file and pause and skip.
- **Checks a film before it plays:** the program reads which picture and which sound an MP4, MOV, MKV or WebM holds, the browser says which of them it knows, and the player tells you before the film stays black or silent (for example Dolby Digital sound in Chrome or Brave, H.265 where the graphics card cannot); a film that plays shows nothing extra. The technical data are under *Info* in the menu of the file (⋯ or a right click): the short lines (file, picture, every sound track) and *More details* with everything the header of the file says, in groups: size, title, the program that wrote it, chapters, whether it starts at once; of the picture codec with profile and level, resolution, aspect ratio, frame rate (constant or variable), frames, bit depth and chroma, colours, HDR10, HLG or Dolby Vision, bit rate, key frames, turn; of every sound track codec with profile, Dolby Atmos, channels, sample rate, bit rate, language and the default track; subtitles with their marks. *Copy all details* puts it all into the clipboard. Only the headers are read, the film is not loaded for it.
- **Plays what the browser cannot:** when a browser cannot play the sound of a film (Dolby Digital, Dolby Digital Plus, DTS in Chrome or Edge) or does not know its container (MKV, AVI), the program plays it through FFmpeg while it plays: the picture is copied, the sound becomes AAC. Jumping works as usual. On the iPhone and the Mac, which play Dolby themselves, the player says when an H.265 film would stay black because it is marked hev1 instead of hvc1, and offers the MP4.
- **MP4 in one click, as in vault-player:** *Convert to MP4* (in the menu of a film, and in the player when its sound does not play) turns an MKV, AVI or MOV, or an MP4 with Dolby Digital or DTS sound, into an MP4 that browsers and the iPhone play. The picture is copied as it is, without loss and in seconds to minutes; every sound track becomes AAC, which every player plays: with more than two channels you choose AAC 5.1, AAC stereo or both (stereo first, because Apple's players stay silent otherwise, the 5.1 after it), text subtitles stay, H.265 is marked hvc1 for Apple. The MP4 goes next to the original (never over a file); tick it, and the original is deleted once the MP4 is there. It runs on in the program with the page closed, and if anything goes wrong, nothing is left behind. The program uses [FFmpeg](https://ffmpeg.org) for it, which it downloads the first time after asking (once, about 55 to 265 MB, checked by its SHA-256).
- **Or into an MKV:** *Convert to MKV* (in the menu of every film that is not one) packs an MP4, MOV, AVI or TS into an MKV. Picture, every sound track and the subtitles stay as they are: the better choice for films with many sound tracks or subtitles. An MP4 plays everywhere, but its sound becomes AAC and subtitles that are pictures (as on Blu-ray and DVD) do not fit into it; the program says so before it makes an MP4 of such a film. You choose the format freely when cutting and when converting to H.265 or AV1, too.
- **Cut films without loss, as in vault-player:** *Cut* in the player shows the whole film as a bar under the picture, the one time line while cutting. Mark the parts with *Start here* and *End here* (keys I and O), drag their handles or type the times, and either keep the marked parts or remove them (adverts, say). *End here* once more corrects the end of the last part; what you marked last counts exactly as marked. The marks stay until you cut or reload the page, also when you look at another film in between. Every part has its own colour and number, in the bar and in the list; what goes is plain, or hatched when you remove the marked parts. While you drag a handle, the film shows the picture there. The mouse wheel over the bar, or + and −, shows a shorter stretch of the film for finer marks; the slim line below moves along the film. The arrow keys go 10 seconds, with Ctrl one second, comma and full stop one picture back or ahead. The arrows beside the times of a part put its start or end where the film is, *Show* plays the part and stops at its end. On a wide screen the parts stand beside the film. The parts are copied as they are, so nothing loses quality and it takes seconds to minutes; several parts become one file or one file each, as an MP4 unless you choose MKV or the format of the original. An MKV keeps the subtitles inside. For an MP4 the program tells you before it starts that the subtitles leave the film, and puts them beside it: text as an SRT file with the same name (`Film-cut.mp4` and `Film-cut.srt`; more tracks also carry their language, `Film-cut.eng.srt`), so most players find them by themselves; pictures of a Blu-ray or DVD unchanged as `.sup` or `.mks`. Their times follow the cut. A film whose picture no MP4 can hold becomes an MKV. The new file lands next to the original, the original stays (or is deleted, if you tick it). A part can begin only at a key frame. With *Snap to key frames* (on at first) every start goes to the one before it, so you see exactly what you get; *Only from ...* moves it to the next one. Switched off, the start stays where you set it, and the page says where the part really begins. A place between two parts that is too short to be left out without loss stays in, and the running task says so. On a phone there are buttons for one picture and one second back or ahead; the picture takes a third, the big buttons stay, and the panel gets the rest of the screen. When you press *Cut* the player closes and the cut goes on under *Running tasks*. You can delete the original right away: it goes as soon as the cut is saved, and stays if the cut does not succeed.
- **Load videos from the internet, as in vault-player:** *Load from the internet* in a folder takes addresses of video files, of pages of a video portal or of a playlist, one per line. Before loading, it shows title, length and size of what is there; tick what you want. The program loads the videos one after the other and puts them into the folder, also with the page closed (*Transfers* shows speed and time left; a video that fails is named and does not stop the others). *Quality*: *Plays on every device* takes H.264 where the site has it (on YouTube up to 1080p), *Best quality up to 4K* takes the highest resolution, which newer devices play. Only a real video of 5 MB or more arrives; if loading fails, nothing is left behind. Sites yt-dlp does not know are read more closely: the program looks for the video in the scripts of the page and in embedded players. When a site turns it away, it tries once more like a browser, first as Chrome, then as Firefox; parts that are missing on the site's server are left out and named. **Live streams** are recorded until they end (12 hours at most) or until you choose *End and keep* in *Running tasks*. Some sites give their video only to a real browser: there, [VideoCatcher](https://github.com/burnersen/VideoCatcher) with its browser extension helps, which can save into the drive of a vault. For pages it uses [yt-dlp](https://github.com/yt-dlp/yt-dlp), which has to be new to work: the program downloads the newest release itself and keeps it up to date, but only if its checksum list carries a valid signature of the yt-dlp release key built into the program. YouTube also needs a program that runs its JavaScript: [Deno](https://deno.com) comes with the first YouTube address (about 43 MB, pinned by its SHA-256; yt-dlp's scripts run in it without access to your files or the network). For videos you only see when logged in, save the cookies of the portal under *Menu > Portal logins* (a cookies.txt; the browser extension from the release page makes it with one click). Some sites check for a real browser with a click or a short wait: play the video in your browser and save the cookies right after; since 0.44.1 the extension notes which browser they come from, because such a pass is only good for that one, and mostly only from the same internet connection (so rarely on a server). When the player on the page comes from another site, the extension lists that site with a tick and takes its cookies along (since 0.44.3). They are kept in the keyring behind the master password. Addresses in your own network are never loaded.
- **Several servers in one page:** under *Menu > Other servers* you list the other places where your CryptBridge-v2 runs (a server, the PC at home). They then stand at the top of the menu, for you and for every account of this page, and a click goes to the page there. Every server keeps its own sign-in and its own accounts; nothing of the other server is kept here but its name and address.
- **A rescue file:** *Save the rescue file* on the emergency sheet of a vault gives you one HTML file that opens the files of a vault in any browser, without this program and without the internet, with nothing but the password and the salt from the sheet. Keep it next to the sheet (the same file is in every release as `CryptBridge-Rescue.html`).
- **Updates only on a click:** the program never looks for updates by itself. *Menu > Updates > Look for updates* asks for the newest release; *Install* loads it, checks it against the checksums of the release, starts it once as a test, keeps the old version and restarts. *Bring back the version before* swaps the two again. Nothing is updated while jobs or uploads run. On a server the owner's page does the same: the program asks the setup of the server, which loads and checks the new version as root, keeps the old one and restarts the service (the program itself still cannot change its own file there). `sudo cryptbridge-v2-setup update` and `back` in its terminal do the same.
- **Coming from the first CryptBridge:** on the Windows computer where the first CryptBridge ran, *Menu > Cloud connections > From the first CryptBridge* takes over its cloud sign-ins and its vaults with their keys (with its app password, if it has one). Every vault's keys are checked first; the first CryptBridge and its settings stay untouched.
- **Any browser:** choose which browser the program opens (*Menu > Settings > Open the page in*, or *Open in* in the tray menu); browsers know different formats. Any other browser on the computer opens the page too: type the address (`http://127.0.0.1:47823/`) and enter the master password once.
- **Other devices with accounts of their own:** the TV, a phone, the PC of the family sign in with a name and password you give them. *Menu > Accounts for other devices* switches the access for the home network on (with its port, 47824) and makes the accounts. An account that *watches only* sees just the folders you ticked for it, vault by vault and folder by folder (a tick shares a folder with all it holds); an *administrator* sees everything, may change files, and sees how full every vault and its cloud is, with the size of the vault, which it may count anew. Every account keeps its own places in films. Other devices never learn the keys, the paths or the cloud connections, only the names of the vaults they may see.
- **Infuse, Kodi and VLC in the home network, as in CryptBridge:** video players and file apps open the vaults over **WebDAV** (`http://IP-OF-THIS-PC:47824/dav/`) with the name and password of an account, and see the same as in the browser: every vault a folder, inside only what is ticked. Administrators may also upload, rename, move and delete there (deleting there is for good, as on the page). On Windows the program makes one firewall rule, for private networks and the local subnet only, and warns when Windows counts the network as public. Step by step: [home network and Infuse](docs/home-network.md).
- **Your own Linux server, as in CryptBridge:** one setup script turns an Ubuntu or Debian server into a CryptBridge-v2 server at a host name of your own, with HTTPS (Caddy), a firewall and fail2ban. The program runs there as a service and opens its vaults by itself after a reboot (the master password is kept as an encrypted systemd credential). You manage it in the browser of your PC with the master password, sign in to Google, pCloud and Dropbox there, and Infuse plays from anywhere over WebDAV with an account. A website on nginx or Apache can keep ports 80 and 443. On the server, `cryptbridge-v2` in a terminal opens a menu with the status of every vault and of streaming and a traffic line (`↑ 4.2 MB/s, 2 files on the way, 3 waiting`), switches vaults and streaming on or off and runs the setup again; a server with a desktop gets icons, a bookmark, no film thumbnails in the vault folders and the tray icon. A server of the first CryptBridge is taken over by the same setup (its vaults with their keys checked, its host name with the certificate), and two commands move a server to a new one. Step by step: [Linux server](docs/linux-server.md).
- **Throw out what is bad, right in the player:** *Delete* twice, with a short pause between (or the Delete key twice), deletes the file for good and the next one starts; a quick double tap by mistake does not count. On the iPhone and iPad the player says plainly when a file cannot play there (MKV, AVI).
- **A file manager:** new folder, rename, move and copy (also into another vault; what has a name the target folder already has is not moved, it stays where it is and the page says which files these are), upload files and whole folders, download folders and several files as one ZIP. Big files go up in pieces: a lost connection is tried again by itself, and after a reload of the page or a restart of the program the same file chosen again goes on where it stopped. Select with a click on the box, Ctrl or Shift; drag files onto a folder or the path to move them (with Ctrl or Alt: copy), drop files from your computer anywhere into the window to upload them into the open folder. Every folder shows its size, counted through all its subfolders, and sorts by it; folders stay on top or stand among the files, as you choose in *Appearance*. On a computer with a mouse it works as the web page of a cloud: a small bar of actions once something is selected (at the bottom, or on the left or right in *Appearance*) (what fits a file or a folder), the symbols *Copy link*, *Download* and *Move* in the row under the mouse, the menu ⋯ with its keys (Del, F2, Ctrl+M move, Ctrl+C copy), and *Info* with the size and contents of a folder.
- **Downloads on the iPhone and iPad:** in the app on the home screen, iOS cannot ask where to save a file. There *Download* hands the file to Safari, which asks and puts it into Files > Downloads, or gives you the link to copy. The link opens only this one file (or this one ZIP) and is valid for 30 minutes. In Safari itself and everywhere else the download is as always.
- **Copy a link:** *Copy link* in the menu of a file (or of several, as one ZIP) gives a link that opens only this and is valid for 30 minutes (the link of a file longer while somebody watches through it: until 2 hours after the last access, a day at most), in any browser and in video players such as VLC, without signing in. While the access for other devices is on, a link copied on this computer carries the address of the home network, so the phone and the TV open it too; without it, it works on this computer only, and the page says so.
- **Deleting is for good, the same on every cloud:** after one question the file or folder is gone, as fast as deleting on the drive: one call to the cloud (a cloud may keep it in its own trash for a while). The vaults have no trash of their own any more; up to 0.26 deleting moved into a hidden trash inside the vault, and on some clouds (pCloud on a server) that move did not stick and the file stayed. What earlier versions left in that hidden trash is removed when the vault is opened.
- **Running tasks in the menu:** *Running tasks* brings back the panel with everything that runs (deleting, moving, uploads, MP4, downloads), also after you closed it. *Stop* asks before it ends anything, so a slip of the finger costs you nothing. What runs now stands on top, what waits below it. Everyone sees, stops and clears only their own tasks; administrators also those of accounts that only watch; the owner with the master password sees all of them, with the name of who started each.
- **Continue watching:** films go on where you stopped, also after a restart; every film you started shows how far you got in its folder. "Clear the list" empties the row on the start page, *Appearance* hides it.
- **Search:** parts of a name are enough, in the order you type them; case and accents do not matter, and dot, space, underscore and dash count the same (`break bad` finds `Breaking.Bad.S01E01.mkv`). Every other character counts as typed: `(1).mp4` finds `video.(1).mp4` and `video (1).mp4`, not `abc1.mp4`. `"exact text"` in quotes, `-sample` leaves out, `*` and `?` stand for any characters or one, and filters narrow it down: `type:video` (audio, image, text, pdf, subtitle, folder, file), `ext:ts` or `ext:mp4,mkv`, `size>1gb` (`<`, `>=`, `<=`, KB to TB); German words work too (`typ:bild`, `endung:ts`, `größe>1gb`). The **?** in the search field explains it, the **×** empties it. A hit opened from another folder has *Open the folder*, which shows that folder with the file in view. In a folder the search looks into its subfolders too (the switch *Including subfolders* next to the sorting turns that off, every device keeps your choice); on the start page it goes through all vaults at once, each hit with its vault and folder.
- **Clean up names, as ShrinkForge (formerly CloudForge) names its films:** *Clean up names* in the menu of a row (or in the bar of the marked rows) shows the old and the new name of every file and folder before anything changes: spaces and odd characters become dots, one dot between the parts, the ending in small letters (`Note (1).TXT` becomes `Note.1.txt`). A video is named after what is really in it: its resolution (below 720p by its height, from 720p by its class, so 1920x800 is 1080p), its codec, HDR when it is there, and the ending of its real container, so a wrongly named `video.h265.mp4.av1.mkv` becomes `video.1080p.h265.mp4`. A name keeps only its title (with year or episode), then resolution, `hdr` and codec, each once at the end: release tags such as `WEB-DL`, `BluRay`, `German`, `DDP5.1` or a group like `-GRP` go (`Charlottes Web 2006 German DL 1080p WEB-DL x264-GRP.mkv` becomes `Charlottes.Web.2006.1080p.h264.mkv`), a word of the title never does. The list of words that go is under *Settings*, *Clean names: words to leave out* (owner only). MP4, MOV, MKV and WebM are read by the program itself; for `.ts`, `.avi` and the rest it offers to download FFmpeg once. *Also everything inside the folders* goes through all subfolders. In a cloud the program reads several videos and renames several files at the same time, but every answer of the cloud takes a moment, also on a server in a data centre. Untick what should stay as it is; a name that is taken already is never written over, that entry keeps its name. For the owner and administrators.
- **Find duplicates, to free space:** *Menu > Find duplicates* (or in the menu of a folder) looks through a vault or a folder with all its subfolders. It shows videos that are there in several versions, whatever their names say about resolution, codec, ShrinkForge's mark `.cf` or ending: `Film.cf.1080p.h265.mp4`, `Film.1080p.h264.mp4` and `Film.720p.av1.mkv` are one film. Other files (from 100 KB on) are shown when name and size are the same. Every version comes with its size, resolution, codec, length and folder; a click on the name plays it, and the list comes back afterwards. Films that share a name but are not equally long are marked, they may be two different ones. Nothing is ticked or deleted by itself: tick what should go, or let *Tick all but the best version* do it (the highest resolution stays, and of several the smallest file; films not proved equally long are left alone), and a question comes before anything is deleted. One vault at a time. For the owner and administrators.
- **Convert videos to H.265 or AV1, as ShrinkForge (formerly CloudForge) does:** *Convert to H.265 or AV1* in the menu of a row (or in the bar of the marked rows, also for folders, with *Also the videos in the subfolders*) first shows which videos are converted and which stay as they are, and why (already H.265, too small, too little to gain, Dolby Vision 5 ...). Each video is measured first: CloudForge's Auto-CQ tries a few quality steps on short windows of the film (on its hardest scenes, found in seconds from the sizes of its packets, as NVENCForge does; when even the better step misses the target, it goes lower as long as each step still buys enough quality) and takes the smallest file that keeps VMAF 95 on average and 92 in the worst 5 % of the pictures; then it is converted, checked (picture, sound tracks, subtitles and the number of pictures against the original) and saved next to the original with a clean name (`Big.Film.2024.1080p.h265.mp4`). If it is not at least 7 % smaller, the original stays and nothing new is made, and it gets its clean name with CloudForge's mark `.cf` (`Big.Film.2024.cf.1080p.h264.mp4`): the next time it is not measured again. To measure it anyway, tick it in the list (*Measured before*), or take the `cf` out of the name. A result never carries the mark. A live view in *Running tasks* shows the step, the measured quality steps, percent, speed, time left, the expected size and, at the end, what was saved; everything about the video converted now stands on top, *Show the finished videos* lists the others, the newest first. It runs at the lowest priority, one video at a time, and goes on with the page closed; while someone streams a film, it slows its own reading from the cloud so the film goes first. The settings (owner and administrators, in the menu under *Converting videos* or through *Settings* in the window of a start): H.265 or AV1, MP4 or MKV, quality, minimum saving, resolution (as the source, or down to 2160p, 1440p, 1080p, 720p), main language of the sound, what becomes of the sound (AAC stereo first with every original track copied after it, only copied, or only AAC), 10 or 8 bit, the NVIDIA graphics card where it works or only the processor, and the speed of the encoder (slower means smaller at the same quality); the rest of CloudForge's values under *For the experienced*, with *Back to the defaults*. *Delete the original once the result is checked and saved* is off unless you tick it. With an NVIDIA graphics card (Windows or Linux, with its driver) the card converts H.265, and AV1 from the RTX 40 series on, with the settings measured in NVENCForge: the card's own quality scale, lookahead, B-frames, AQ, and decoding on the card (H.264, H.265, AV1 and VP9 up to 50 Mbit/s, the processor takes over if that fails), and scaling down on the card. *Sharpen after making it smaller* under *For the experienced* is off by default: it costs much time. What an older card cannot do is asked one by one and left out. Quality target, minimum saving, sound, checks and names stay exactly the same; the speed of the card (p1 to p7, p5 by default) is under *For the experienced*. Needs FFmpeg with its ffprobe; the page offers to download both. For the owner and administrators.
- **Check and repair videos:** *Check and repair* in the menu of a row (or in the bar of the marked rows, also for folders, with *Also the videos in the subfolders*) looks for faults and says for each video what is wrong: pictures in the wrong order (it stutters everywhere), a wrong speed (picture and sound drift apart), pictures at uneven times (it judders), H.265 that shows no picture on iPhone, iPad and Mac, several sound tracks switched on at once (silent on Apple devices), a missing length (no jumping), an index at the end of an MP4 (it starts late). These are repaired without converting: the picture is copied as it is, so no quality is lost and it takes seconds to a few minutes. When every fifth picture is there twice (a film blown up from 24 to 30 pictures a second), only converting helps: tick such a video, and it is converted with your settings of *Converting videos* (with the NVIDIA graphics card, if you use it) and its extra pictures are left out. When pictures are missing, or the file is broken, the program says so: only another copy of the video helps there. The look reads only a few seconds at three places of the film, not the whole file. The repaired video is checked and saved as a new file next to the original (`Film (repaired).mp4`); with *Delete the original once the repaired video is checked and saved* it takes the name of the original instead. Nothing is changed before you tick and start it. It runs in *Running tasks* and goes on with the page closed. New downloads (*Load from the internet*) are repaired by themselves, and so is a video while it is converted (a tick in *Converting videos*). Needs FFmpeg with its ffprobe. For the owner and administrators.
- **One view, made for work:** every folder is one table with a head that stays at the top, together with the path and the buttons above it, however long the folder is. A click on a column head sorts by it (a second click turns the order round); folders stay on top and "Episode 2" comes before "Episode 10". Drag the edge of a column head to make it wider or narrower (a double click brings its width back), and ⋮ at the end of the head shows or hides *Type*, *Changed* and *Size*. Every device keeps its widths and columns. A row *Up to …* sits over the files (drop files onto it to move them one folder up). Films you started show it in their row: a thin bar at the bottom of the row and the time small and grey next to the name; a film seen to the end gets a small ✓ and its name a little paler.
- **Keys and the mouse as in a file manager:** a click with Ctrl adds a row to the selection, Shift selects everything up to it, Ctrl+A the whole folder; a right click on a row opens its menu. The arrow keys, Page Up and Down, Home and End go through the list, Shift with an arrow selects on the way, Enter opens, **Space marks the row or takes the mark away** (with Shift everything from the last marked row). Backspace or Alt+↑ goes one folder up, `/` jumps into the search, Del, F2, Ctrl+M and Ctrl+C delete, rename, move and copy, the marked rows or, with nothing marked, the row under the mouse (Del always asks first). Drag rows onto a folder or onto a part of the path above to move them there (Ctrl copies).
- **Pictures that fit:** a picture always fits the screen. The mouse wheel or two fingers zoom in where you point, drag moves the picture around, 0 fits it again. A double click or F shows it in full screen, without the bar; a double click there brings it back to fit. On the iPhone, where Safari gives full screen to videos only, the page itself hides the bar and gives the picture the whole screen (in the app on the home screen that is the whole display); a tap or Esc brings the bar back. ← and → go to the picture before or after (the next one is loaded ahead, so it is there at once), Esc closes. *Slideshow* (S) goes through the pictures of the folder every 3 seconds; pressing S again makes it 5, then 8 seconds, then stops.
- **Preview pictures:** photos and films show a small picture in their row, and a larger one while the mouse rests on it. The rows on the screen come first, several at a time, from the top down; a row scrolled away before its turn is dropped, so after a jump to the end of a folder of thousands the pictures you see come at once. When every row in view has its picture, the rest of the folder follows by itself, a few at a time; the program always makes the pictures of the rows someone looks at first, on every device, and the rest gives way at once; a film needs FFmpeg (the same one as for *Convert to MP4*). Of a film only the few MB around that picture are read from the cloud. When the cloud does not answer once, the page asks for that picture again by itself. The program keeps them sealed with the key of your keyring (names and pictures never lie in the clear on the disk), 300 MB at most, on the computer or server it runs on, never in the vault. A picture belongs to the size and the time of its file, not to its folder and name: moved, renamed or copied (the time stays), a file keeps its picture at once; changed, it gets a new one. ⋮ in the head of a folder makes the pictures of that folder anew, *Menu > Appearance* shows their space and deletes all of them, and switches them off. *Preview picture* in the bar of the player chooses the picture of that film at the moment shown.
- **Move your vaults to another computer:** *Menu > Export and import vaults* writes the chosen vaults into one file, sealed with a password of its own (Argon2id and AES-256-GCM; the master password is asked first). The file holds the keys of the vaults, their cloud connections with the sign-in, your own app and the name of the connection, and the tuning of each vault. On the other computer *Import* shows what the file holds; a vault already there is marked, a connection of the same name is used when it opens the same vaults, otherwise it gets a name of its own. Accounts for other devices, portal logins, drive letters and *connect on start* stay on the computer they belong to. OneDrive and Dropbox renew their sign-in now and then: if a cloud refuses after a while on one of the two computers, *Sign in again* there.
- **Checks before it trusts:** password and salt are tested against the vault before it is added. A wrong key never shows an empty vault as if it were right.
- **Never destroys a vault:** a new vault is only created in an empty or new folder. A folder with anything in it, even a single hidden file, is refused, and nothing is written.
- **Compatible:** the same vaults as [CryptBridge](https://github.com/burnersen/CryptBridge) and plain rclone, with the same settings and the same check file (`.cryptbridge-vault`).
- **Locked with a master password:** the keys of your vaults and the logins of your clouds are kept only in an encrypted keyring (Argon2id and AES-256-GCM). After 15 minutes without use the page locks itself; films that play go on playing.
- **Waits in the tray and starts with the computer:** an icon in the notification area (Windows) or the tray of the desktop (Linux) opens the page, locks it or ends the program. A dot on the icon shows the state: green while drives are connected, amber while files are on their way (leave the computer on; this counts the uploads of the page from their first piece too), red when something needs a look. *Start with the computer* (in the tray menu or the settings) brings it back after every restart, waiting locked in the tray.
- **Installs as an app:** in Chrome or Edge, *Menu > Install as app* puts it on your desktop and start menu.
- **German and English, light, dark and black** (pure black for OLED screens).
- **The look is yours:** *Menu > Appearance*, for the owner and for every account: the size of the whole page with a slider (70 to 150 %, kept per device, because screens differ), an accent colour (eight to click or any colour of your own), the top bar in the accent colour or dark, round or square corners, the size of the rows (small, normal, large, very large: the preview pictures grow with them), preview pictures on or off. The look is kept with your sign-in, so every device you sign in on looks the same; a device can also keep a look of its own. The page no longer zooms by accident on a phone (a quick double tap on *10 s ahead*).

## 🚀 Usage

```
cryptbridge-v2 [flags]
```

| Flag | What it does |
|---|---|
| `-version` | Print the version and exit |
| `-no-browser` | Do not open the browser; the address is shown |
| `-debug` | Write more details to the log file, rclone's too |
| `-autostart` | Started at log-in: wait in the tray, open no browser |
| `-no-tray` | No icon in the tray |

The program runs until you choose *End* in its tray menu or *Menu > End the program* on the page, or press Ctrl+C in a terminal. Starting it a second time opens the page of the running one; on Linux, in a terminal, it opens the menu of the running one instead.

**Commands on Linux** (for the running program, a server most of all; more in [Linux server](docs/linux-server.md#the-command-cryptbridge-v2)):

| Command | What it does |
|---|---|
| `cryptbridge-v2 install` | Linux desktop: into `~/.local/bin` and the start menu, then it starts (no sudo) |
| `cryptbridge-v2 uninstall` | Takes that out again (keyring, settings and vaults stay); on a server the setup's uninstall |
| `cryptbridge-v2 setup [COMMAND]` | The server setup the program carries (see [Linux server](docs/linux-server.md)) |
| `cryptbridge-v2 menu` | The menu: status, traffic, vaults on and off, streaming, setup |
| `cryptbridge-v2 status` | The status of every vault and of streaming |
| `cryptbridge-v2 traffic` | What goes up to and down from the clouds, live |
| `cryptbridge-v2 vault on\|off NAME` | A vault's folder on or off, also after a restart |
| `cryptbridge-v2 vault remove NAME` | Remove a vault from this computer (the cloud is not touched) |
| `cryptbridge-v2 vault export FILE [NAME ...]` | Vaults with their cloud connections into one sealed file (all without names; asks for the master password and a password of the file) |
| `cryptbridge-v2 vault import FILE` | The vaults of such a file onto this computer |
| `cryptbridge-v2 streaming on\|off` | The access from other devices (page and WebDAV) |
| `cryptbridge-v2 open` | The page in the browser |
| `cryptbridge-v2 tray` | The tray icon of a server's desktop |
| `cryptbridge-v2 uploads` | Waits until every file is uploaded into its vault |
| `cryptbridge-v2 report` | Saves a problem report for the developer (see Feedback) |
| `cryptbridge-v2 import FILE` | The clouds and vaults of an rclone configuration (`-` reads it from the input) |

The menu speaks German when the system does (`LANG=de_…`). On Windows it has no window of its own; started from a terminal it writes there, and an error at the start is shown in a message window.

**Tray on Linux:** KDE, Xfce, Cinnamon, MATE and Ubuntu show the icon by themselves; plain GNOME needs the extension *AppIndicator and KStatusNotifierItem Support*. Without a tray the program works the same, only the icon is missing.

**Exit codes**, for scripts:

| Code | Meaning |
|---|---|
| `0` | Ended normally |
| `1` | Something failed; the message says what to do |
| `2` | Wrong call (unknown flag, extra argument) |
| `3` | Stopped before the page was running |
| `10` | The program runs already; its page was opened |

## ⚙️ Settings

Most settings are on the page (*Menu > Settings*, and ⋯ on every vault). A few settings of the program itself are in a settings file, written on the first start with every setting, its default and a comment. Change a value, save, start again. A value that is not valid is reported and its default is used; your line stays as you wrote it.

| Setting | Default | Meaning |
|---|---|---|
| `port` | `47823` | Port of the page on this computer. The installed app is bound to it. |
| `openBrowser` | `true` | Open the page in the browser on start |
| `cacheMaxGB` | `10` | Largest cache for vaults read directly from a cloud |
| `remoteAddress` | empty | Access from other devices at a fixed address; wins over the switch on the page. Empty: switched on the page. For a server behind Caddy: `127.0.0.1:47824` with `trustProxy = true`. |
| `remoteHosts` | empty | Host names other devices may use besides IP addresses, separated by commas (for example the name of your own server behind Caddy) |
| `trustProxy` | `false` | `true` when a reverse proxy on this computer (Caddy) passes the requests on and adds HTTPS |
| `ownerFromOtherDevices` | `false` | `true`: the owner signs in with the master password from other devices too, to manage a server without a screen. Only over HTTPS (behind Caddy with `trustProxy = true`); the [server setup](docs/linux-server.md) sets it. |

**How much is read ahead** depends on the use of a vault: *Films and large files*, *Mixed*, *Documents and small files* (the same profiles as in CryptBridge) or your own values. The first two load a film from a cloud with up to 4 connections: one begins, so the picture comes at once, the others join while data comes in. After a jump the loading of the old place stops at once.

## 📁 Where its files live

| What | Windows | Linux |
|---|---|---|
| Settings | `%APPDATA%\CryptBridge-v2\CryptBridge-v2.ini` | `~/.config/cryptbridge-v2/cryptbridge-v2.ini` |
| Keyring, positions, cache | `%LOCALAPPDATA%\CryptBridge-v2\` | `~/.local/state/cryptbridge-v2/` |
| Log | `%LOCALAPPDATA%\CryptBridge-v2\logs\cryptbridge-v2.log` | `~/.local/state/cryptbridge-v2/cryptbridge-v2.log` |
| Drives | a drive letter of your choice | `~/CryptBridge-v2/NAME` (or a folder of your choice) |
| FFmpeg (after the first *Convert to MP4* or *Cut*) | `%LOCALAPPDATA%\CryptBridge-v2\ffmpeg\` | `~/.local/state/cryptbridge-v2/ffmpeg/` |
| Deno (after the first YouTube address) | `%LOCALAPPDATA%\CryptBridge-v2\deno\` | `~/.local/state/cryptbridge-v2/deno/` |
| yt-dlp (after the first page of a video portal) | `%LOCALAPPDATA%\CryptBridge-v2\yt-dlp\` and `yt-dlp-plugin\` | `~/.local/state/cryptbridge-v2/yt-dlp/` and `yt-dlp-plugin/` |

**Portable:** put an empty file `portable.txt` next to the program, and everything stays in that folder. The log never grows past 2 MB; three older parts are kept.

**Forgot the master password?** *Forgot the master password?* on the lock screen sets the old keyring aside (it is renamed, never deleted) and lets you start again. Your vaults are not touched; add them again with their password and salt from the emergency sheet.

## 🔒 Security

- The page is only reachable from this computer (`127.0.0.1`), with a random key that the program hands to your browser by itself; other web pages cannot use it. You never have to type or keep the key: `http://127.0.0.1:47823/` is enough. Only a copied link opens without it, for its one file and 30 minutes, longer only while it is being watched. A browser without the key gets a small page that asks for the master password; it accepts the form only from itself, and wrong tries slow down.
- The master password is never stored. The keyring is encrypted with a key derived from it (Argon2id, 64 MiB, 3 passes); a copy of the previous state is kept as `.bak`.
- Wrong master passwords slow down: from the fifth wrong try, every try waits longer.
- Other devices (only while the access is switched on) sign in with an account, in the browser with a session cookie, video players over WebDAV with the name and password on every request (checked once, then kept for 10 minutes as a salted hash in memory). Passwords of accounts are stored as Argon2id hashes in the keyring; wrong tries slow down per name and per device; the session cookie is only for this page (HttpOnly, SameSite Strict, over HTTPS also Secure) and ends after 30 days without use, when the program ends, and at once when the password changes or the account is removed. An account reaches only what is ticked for it, checked by the program on every request, not only hidden on the page. A download that the app on an iPhone hands to Safari gets a link of its own, for that one file and 30 minutes, never the session. In the home network the connection is plain HTTP: use the access from the internet only behind a reverse proxy with HTTPS (Caddy).
- On a server (`ownerFromOtherDevices = true`) the owner signs in from other devices with the master password, only over HTTPS; wrong tries slow down per device, and fail2ban blocks an address after 8 refused sign-ins in 10 minutes. The master password for the start after a reboot is an encrypted systemd credential (TPM, else a key only root reads); see [Linux server](docs/linux-server.md#after-a-reboot).
- Security updates come by themselves: once a day a workflow (`.github/workflows/guard.yml`) looks for published flaws in Go and in the libraries the program uses; when one has a fix, it updates, runs the tests and publishes a patch version with release notes. When anything fails it publishes nothing and opens an issue. Your copy updates only when you click *Install*.
- Nothing is sent anywhere except to the clouds you connect. No telemetry, no account, no ads. The program downloads only four things, each on a click and checked: WinFsp for drives on Windows, FFmpeg for *Convert to MP4* and *Cut* and Deno for YouTube (all three pinned by their SHA-256), and yt-dlp for pages of video portals (the newest release, only with the valid signature of its makers). Videos you load from the internet come from the address you give.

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
go build -tags cmount -o cryptbridge-v2.exe .
```

On Windows the tag `cmount` brings rclone's WinFsp mount for drive letters. Build it without cgo (`set CGO_ENABLED=0`, the default when no C compiler is installed): with cgo it would need WinFsp's headers. Linux builds need no tag.

A local build calls itself version `dev`; releases get their version from the tag. The programs of other projects it contains are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## 📜 License

GPL-3.0-only, see [LICENSE](LICENSE). Free to use, at home and at work.

## 💬 Feedback

Found a bug or have an idea? [Open an issue](https://github.com/burnersen/cryptbridge-v2/issues) and say what you did and what happened. Please attach a problem report: *Menu > Updates > Save a problem report*, or `cryptbridge-v2 report` in the terminal of a server. It holds the version, the end of the log and what each part of the program waits for (that shows where it hangs), with the names of files, folders, clouds and accounts, addresses and paths taken out. Read it before you send it; the program sends nothing by itself.
