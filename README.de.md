<div align="center">

# 🔐 CryptCentral

### Deine verschlüsselten Tresore, egal wo sie liegen, im Browser.

**CryptCentral** öffnet [rclone-crypt](https://rclone.org/crypt/)-Tresore auf deinem PC, im Ordner einer Cloud-App (pCloud Drive, MEGA, Netzlaufwerk) oder direkt in einer Cloud, und zeigt dir deine Filme, Musik und Bilder im Browser. Ein Programm für Windows und Linux, ohne Installation.

[![CI](https://github.com/burnersen/CryptCentral/actions/workflows/ci.yml/badge.svg)](https://github.com/burnersen/CryptCentral/actions/workflows/ci.yml)
[![Windows x64 | ARM64](https://img.shields.io/badge/Windows-10%2F11%20x64%20%7C%20ARM64-0078D6?logo=windows)](#-voraussetzungen)
[![Linux](https://img.shields.io/badge/Linux-x86__64%20%7C%20ARM64-FCC624?logo=linux&logoColor=black)](#-voraussetzungen)
[![Made with Go](https://img.shields.io/badge/Made%20with-Go-00ADD8?logo=go)](#-selbst-bauen)
[![Lizenz: AGPLv3](https://img.shields.io/badge/Lizenz-AGPLv3-blue)](#-lizenz)
[![Ko-fi](https://img.shields.io/badge/Ko--fi-Support%20me-FF5E5B?logo=kofi&logoColor=white)](https://ko-fi.com/burnersen)

**[⬇️ Neueste Version herunterladen](https://github.com/burnersen/CryptCentral/releases/latest)** · **[☕ Spendier mir einen Kaffee](https://ko-fi.com/burnersen)**

<sub>🇬🇧 In English: [README.md](README.md)</sub>

*Kostenlos für alle, privat und im Beruf. Open Source unter der [AGPLv3](#-lizenz).*

</div>

<p align="center"><img src="docs/screenshots/player-de.webp" alt="Ein Film aus einem Tresor läuft im Browser, mit Untertiteln und der Leiste des Players" width="880"></p>

> ✅ **Im echten Einsatz getestet.** Beim Autor läuft es die ganze Zeit unter Windows und auf einem Rootserver mit Ubuntu und XFCE-Oberfläche, erreichbar über eine Subdomain einer eigenen Domain mit HTTPS (Caddy mit einem Zertifikat von Let's Encrypt), und beides läuft rund. Noch nicht auf einem echten Gerät ausprobiert: Windows auf ARM64, Rückmeldungen sind willkommen.
>
> CryptCentral ist der Nachfolger von [CryptBridge](https://github.com/burnersen/CryptBridge) und vault-player und kann alles, was die beiden können. Beide Programme nutzen dieselben Tresore, du kannst also jederzeit zurück.

> 🏷️ **CryptCentral hieß bis Version 0.73.2 CryptBridge-v2.** Dasselbe Programm, neuer Name: Das Update auf 1.0.0 nimmt alles von selbst mit (Einstellungen, Schlüsselbund, Tresore, Laufwerke, Konten, auf einem Server auch den Dienst). [Was dabei passiert](ANLEITUNG.md#von-cryptbridge-v2). Bis zum 2. März 2027 hat jedes Release seine Dateien auch unter den alten Namen, und Links auf die alte Adresse führen hierher.

> ⚠️ **Heb deine Schlüssel auf.** Ohne Passwort und Salt eines Tresors kann ihn niemand mehr öffnen. Druck für jeden Tresor das Notfallblatt aus (Tresor-Menü ⋯ > *Notfallblatt*).

---

## ⚡ 30 Sekunden, ohne Anleitung

1. Windows: lade [`cryptcentral.exe`](https://github.com/burnersen/CryptCentral/releases/latest/download/cryptcentral.exe) und starte sie. Linux: der [eine Befehl](#linux-desktop) weiter unten.
2. Dein Browser öffnet die Seite des Programms.
3. Wähl ein Masterpasswort. Die Karte *Erste Schritte* auf der Startseite führt dich durch den Rest: wo dein Tresor liegt (auf dem PC, im Ordner einer Cloud-App oder direkt in einer Cloud), dann sein Passwort und Salt. Fertig.
4. Danach hakt die Karte ab, was sich noch lohnt: das Notfallblatt aufbewahren, eine eigene App für die Cloud (Google Drive braucht eine, für pCloud und Dropbox wird sie empfohlen; die Anleitung auf der Seite zeigt jeden Schritt), und wenn du willst ein Laufwerk und Konten für andere Geräte. Mit × geschlossen, kommt sie unter *Menü > Erste Schritte* wieder.

## 📦 Installation

Das Programm ist für jedes System eine einzige Datei, den Rest macht seine Seite im Browser. Unter Linux trägt sich dieselbe Datei auch selbst ins Startmenü ein oder richtet einen ganzen Server ein. Alle Dateien liegen auf der Seite der [neuesten Version](https://github.com/burnersen/CryptCentral/releases/latest).

### Windows

1. Lade [`cryptcentral.exe`](https://github.com/burnersen/CryptCentral/releases/latest/download/cryptcentral.exe) (auf einem Windows-PC mit ARM-Prozessor: [`cryptcentral-arm64.exe`](https://github.com/burnersen/CryptCentral/releases/latest/download/cryptcentral-arm64.exe)) und leg sie dorthin, wo sie bleiben darf, zum Beispiel in einen Ordner `CryptCentral` in deinen Dokumenten.
2. Doppelklick. Wenn [SmartScreen warnt](#smartscreen): *Weitere Informationen*, dann *Trotzdem ausführen*. Dein Browser öffnet die Seite.
3. Wähl ein Masterpasswort und füg deinen ersten Tresor hinzu.

Gut zu wissen: *Menü > Einstellungen > Mit dem Computer starten* holt es nach jedem Neustart zurück, wartend im Tray. *Als Laufwerk verbinden* an einem Tresor installiert beim ersten Mal WinFsp auf einen Klick. Zum Entfernen *Mit dem Computer starten* ausschalten, das Programm beenden und die Datei löschen; Einstellungen und Schlüsselbund liegen im [Datenordner](ANLEITUNG.md#-wo-die-dateien-liegen).

### Linux (Desktop)

Ein Befehl, ohne sudo: er lädt das Programm für deinen Prozessor (x86_64 oder ARM64), legt es nach `~/.local/bin`, trägt *CryptCentral* mit seinem Symbol ins Startmenü ein und startet es.

```bash
curl -fsSLo cryptcentral https://github.com/burnersen/CryptCentral/releases/latest/download/cryptcentral-linux-$(uname -m) && chmod +x cryptcentral && ./cryptcentral install
```

Dein Browser öffnet die Seite: Masterpasswort wählen und den ersten Tresor hinzufügen. Danach startest du es aus dem Startmenü (oder mit `cryptcentral` im Terminal); *Menü > Einstellungen > Mit dem Computer starten* holt es nach jedem Neustart zurück. Für Tresore als Ordner (*Als Laufwerk verbinden*) braucht das System FUSE 3: `sudo apt install fuse3`. Rückgängig: `cryptcentral uninstall` (Schlüsselbund, Einstellungen und Tresore bleiben).

Nur ausprobieren, ohne Installation? Lass `install` weg: `./cryptcentral` startet es dort, wo es liegt, und Löschen der Datei entfernt es.

### Linux-Server (Ubuntu oder Debian)

Ein Befehl richtet alles ein: das Programm als Dienst, HTTPS unter einem eigenen Hostnamen (Caddy), die Firewall und fail2ban. Du brauchst einen Hostnamen, der auf den Server zeigt. Das Programm bringt sein Setup selbst mit, es ist also dieselbe Datei wie auf einem Desktop.

```bash
curl -fsSLo cryptcentral https://github.com/burnersen/CryptCentral/releases/latest/download/cryptcentral-linux-$(uname -m) && chmod +x cryptcentral && ./cryptcentral setup
```

Das Setup stellt ein paar Fragen (der Benutzer, der Hostname, das Masterpasswort) und endet mit der Adresse deiner Seite. Öffne sie im Browser deines PCs, melde dich mit dem Masterpasswort an und füg dort deine Tresore und Clouds hinzu. Die heruntergeladene Datei wird als `/usr/local/bin/cryptcentral` installiert und dort entfernt, wo sie lag. Ein erneuter Lauf des Setups (`sudo cryptcentral-setup`) ändert oder aktualisiert und behält alles; `sudo cryptcentral-setup uninstall` entfernt es wieder (Tresore und Schlüsselbund bleiben). Schritt für Schritt: [Linux-Server](docs/linux-server.md) (Englisch).

**Welcher Server?** Ein kleiner VPS sollte für alles reichen, außer fürs Umwandeln: Streaming, Dateien verwalten, zwischen MKV und MP4 umpacken, Videos schneiden und reparieren. Das Bild wird dabei nur durchgereicht oder kopiert, nicht neu berechnet; neue Dateien brauchen nur freien Speicherplatz für den Film. Die einzige Ausnahme ist das Umwandeln in H.265 oder AV1: Das braucht stundenlang die volle Leistung des Prozessors, und den teilst du dir auf einem VPS mit anderen. Nimm dafür einen Rootserver mit eigenen Kernen, oder lass es deinen PC machen. Der Rootserver des Autors steht bei netcup, damit läuft es wunderbar.

## ✨ Was es kann

- 🔓 **Öffnet Tresore überall:** auf dem PC oder einer Platte, im Ordner einer Cloud-App oder direkt in pCloud, Google Drive, OneDrive, Dropbox, MEGA, WebDAV, SFTP, S3 und mehr.
- 💽 **Tresore als Laufwerk** im Explorer oder als Ordner unter Linux, mit Uploads im Hintergrund.
- 🎬 **Player und Betrachter** für Filme, Musik, Bilder, Texte und PDFs, mit Untertiteln und Tonspuren; spielt über FFmpeg, was der Browser nicht kann.
- ✂️ **MP4 oder MKV mit einem Klick, Filme verlustfrei schneiden, Videos aus dem Internet laden** (yt-dlp).
- 🎞️ **Übersichtsbilder von Filmen:** der ganze Film auf einem Bild, im Raster deiner Wahl. Tippst du eine Stelle an, startet der Film dort.
- 📂 **Ein Dateimanager** mit einer Suche über alle Tresore, die schon beim Tippen findet (nach Art, Größe, Datum, Ordner), Hochladen, Verschieben, Kopieren und ZIP-Download.
- 📺 **Andere Geräte:** Konten für Fernseher, Handy und Familie, WebDAV für Infuse, Kodi und VLC, ein zweiter Schritt beim Anmelden (2FA), Passkeys (Face ID, Windows Hello) und Streaming-Passwörter, die nur lesen.
- 🌍 **Dein eigener Linux-Server** mit HTTPS, eingerichtet mit einem Befehl.
- 🛟 **Eine Rettungsdatei**, die einen Tresor in jedem Browser öffnet, ohne dieses Programm.

## 📖 Mehr

- **[Ausführliche Anleitung](ANLEITUNG.md):** Bildschirmfotos, Umstieg von der ersten CryptBridge, alle Funktionen, Aufruf, Einstellungen, wo die Dateien liegen und Sicherheit im Detail.
- **Anleitungen (englisch):** [Linux-Server](docs/linux-server.md) · [Heimnetz und Infuse](docs/home-network.md) · [Eigene Apps für die Clouds](docs/own-apps.md)

## 💻 Voraussetzungen

Windows 10 oder 11 (x64 oder ARM64) oder Linux (x86_64 oder ARM64) und ein aktueller Browser (Chrome, Edge, Firefox, Safari). Sonst nichts: [rclone](https://rclone.org) (1.76) ist im Programm eingebaut.

**Für Laufwerke:** unter Windows [WinFsp](https://winfsp.dev) (der Laufwerk-Dialog installiert es auf einen Klick, Windows fragt einmal um Erlaubnis), unter Linux FUSE 3 (`sudo apt install fuse3`, die meisten Desktops haben es schon).

<a id="smartscreen"></a>
**Windows SmartScreen** kann warnen, weil die Dateien noch nicht digital signiert sind. Wähl „Weitere Informationen", dann „Trotzdem ausführen". Jede Version wird von GitHub Actions aus diesem Repository gebaut, nie auf einem privaten PC, und `SHA256SUMS.txt` in der Version listet die Prüfsumme jeder Datei.

**Filme:** der Browser spielt MP4 (H.264, H.265 in Safari und Edge), WebM sowie MP3, AAC, FLAC. MKV mit AC-3- oder DTS-Ton läuft oft ohne Ton oder gar nicht: *In MP4 umwandeln* macht daraus eine MP4, die läuft (unter Windows und unter Linux mit x86_64 oder ARM64).

## 🔧 Selbst bauen

Du brauchst Go (die Version aus [`go.mod`](go.mod)).

```
go test ./...
go build -tags cmount -o cryptcentral.exe .
```

Unter Windows bringt das Tag `cmount` die Laufwerksbuchstaben über WinFsp mit. Bau ohne cgo (`set CGO_ENABLED=0`, der Standard, wenn kein C-Compiler installiert ist), sonst will es die Header von WinFsp. Linux braucht kein Tag.

Ein eigener Build nennt sich Version `dev`; die Veröffentlichungen bekommen ihre Version vom Tag. Die Programme anderer Projekte, die es enthält, stehen in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## 📜 Lizenz

AGPL-3.0-only, siehe [LICENSE](LICENSE) (bis Version 1.0.0: GPL-3.0-only). Frei nutzbar, privat und im Beruf. Wer es weitergibt oder eine geänderte Version für andere betreibt, behält die Lizenz bei, legt den Quellcode offen und nennt die Herkunft; eine geänderte Version braucht einen eigenen Namen. Der Name CryptCentral und das Logo gehören nicht zur Lizenz: [NOTICE.md](NOTICE.md). Was signiert wird und was das Programm übers Netz schickt: [Code-Signing-Richtlinie](CODE_SIGNING.md).

## 💬 Rückmeldung, Unterstützung und Haftung

Fehler gefunden oder eine Idee? [Schreib ein Issue](https://github.com/burnersen/CryptCentral/issues) und häng einen Problembericht an (*Menü > Updates > Fehlerbericht speichern*, mehr dazu in der [Anleitung](ANLEITUNG.md#-rückmeldung)). Wenn es deine Filme am Laufen hält, kannst du mir [auf Ko-fi einen Kaffee spendieren](https://ko-fi.com/burnersen). ☕

Ohne jede Gewährleistung, Nutzung auf eigenes Risiko. Soweit gesetzlich zulässig, haftet der Autor nicht für Schäden oder Datenverlust. Siehe Abschnitte 15 und 16 der [Lizenz](LICENSE).
