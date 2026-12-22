# CryptBridge-v2: ausführliche Anleitung

**[← Zurück zur Übersicht](README.de.md)**

> 🚧 **Fast am Ziel.** CryptBridge-v2 ist der Nachfolger von [CryptBridge](https://github.com/burnersen/CryptBridge) und seinem Web-Player vault-player und kann alles, was die beiden können: Player, Dateimanager, Laufwerke, Konten für andere Geräte, WebDAV für Infuse, dein eigener Linux-Server. Es wird gerade noch auf echter Hardware getestet (ein Server mit Tresoren in allen fünf Clouds, Windows auf ARM). Beide Programme arbeiten mit denselben Tresoren, du kannst also jederzeit zurück.

> ⚠️ **Heb deine Schlüssel auf.** Ohne Passwort und Salt eines Tresors kann ihn niemand mehr öffnen, auch du nicht. Druck für jeden Tresor das Notfallblatt aus (Tresor-Menü ⋯ > *Notfallblatt*).

---

## ⚡ 30 Sekunden, ohne Anleitung

1. Windows: lade [`cryptbridge-v2.exe`](https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2.exe) und starte sie. Linux: der [eine Befehl](#linux-desktop) weiter unten.
2. Dein Browser öffnet die Seite des Programms.
3. Wähl ein Masterpasswort. Die Karte *Erste Schritte* auf der Startseite führt dich durch den Rest: wo dein Tresor liegt (auf dem PC, im Ordner einer Cloud-App oder direkt in einer Cloud), dann sein Passwort und Salt. Fertig.
4. Danach hakt die Karte ab, was sich noch lohnt: das Notfallblatt aufbewahren, eine eigene App für die Cloud (Google Drive braucht eine, für pCloud und Dropbox wird sie empfohlen; die Anleitung auf der Seite zeigt jeden Schritt), und wenn du willst ein Laufwerk und Konten für andere Geräte. Mit × geschlossen, kommt sie unter *Menü > Erste Schritte* wieder.

## 📸 Ein Blick hinein

<table>
<tr>
<td width="50%"><img src="docs/screenshots/home-de.webp" alt="Die Startseite: Weiterschauen und die Tresore"><br><sub><b>Startseite:</b> deine Tresore und die Filme, die du mittendrin angehalten hast.</sub></td>
<td width="50%"><img src="docs/screenshots/folder-de.webp" alt="Ein Ordner eines Tresors in der kompakten Tabelle"><br><sub><b>Ein Dateimanager:</b> sortieren, suchen, hochladen, verschieben, löschen.</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/search-de.webp" alt="Eine Suche durch alle Tresore"><br><sub><b>Suche</b> durch alle Tresore auf einmal, jeder Treffer mit Tresor und Ordner.</sub></td>
<td><img src="docs/screenshots/check-de.webp" alt="Der Player warnt, dass der Ton eines Films nicht läuft"><br><sub><b>Prüft einen Film vor dem Abspielen:</b> Dolby-Digital-Ton in Chrome? Ein Klick macht eine MP4, die läuft.</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/cut-de.webp" alt="Einen Film schneiden: grüne Teile bleiben, rote fallen weg"><br><sub><b>Filme verlustfrei schneiden:</b> Teile markieren, Grün bleibt, Rot fällt weg.</sub></td>
<td><img src="docs/screenshots/accounts-de.webp" alt="Ein Konto für ein anderes Gerät, mit den Ordnern, die es sehen darf"><br><sub><b>Konten für andere Geräte:</b> jedes sieht nur die Ordner, die du angehakt hast.</sub></td>
</tr>
<tr>
<td><img src="docs/screenshots/appearance-de.webp" alt="Darstellung: Akzentfarbe, dunkles Aussehen, Größe der Seite"><br><sub><b>Darstellung:</b> Akzentfarbe, hell, dunkel oder schwarz, die Größe der Seite.</sub></td>
<td><img src="docs/screenshots/phone-list-de.webp" alt="Die Seite auf dem Handy" width="49%"> <img src="docs/screenshots/phone-player-de.webp" alt="Der Player auf dem Handy" width="49%"><br><sub><b>Auf dem Handy</b> dieselbe Seite, als App auf dem Home-Bildschirm.</sub></td>
</tr>
</table>

<sub>Alle Namen und Dateien auf den Bildern sind dafür ausgedacht.</sub>

## 📦 Installation

Das Programm ist für jedes System eine einzige Datei, den Rest macht seine Seite im Browser. Unter Linux trägt sich dieselbe Datei auch selbst ins Startmenü ein oder richtet einen ganzen Server ein. Alle Dateien liegen auf der Seite der [neuesten Version](https://github.com/burnersen/cryptbridge-v2/releases/latest).

### Windows

1. Lade [`cryptbridge-v2.exe`](https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2.exe) (auf einem Windows-PC mit ARM-Prozessor: [`cryptbridge-v2-arm64.exe`](https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-arm64.exe)) und leg sie dorthin, wo sie bleiben darf, zum Beispiel in einen Ordner `CryptBridge-v2` in deinen Dokumenten.
2. Doppelklick. Wenn [SmartScreen warnt](#smartscreen): *Weitere Informationen*, dann *Trotzdem ausführen*. Dein Browser öffnet die Seite.
3. Wähl ein Masterpasswort und füg deinen ersten Tresor hinzu.

Gut zu wissen: *Menü > Einstellungen > Mit dem Computer starten* holt es nach jedem Neustart zurück, wartend im Tray. *Als Laufwerk verbinden* an einem Tresor installiert beim ersten Mal WinFsp auf einen Klick. Zum Entfernen *Mit dem Computer starten* ausschalten, das Programm beenden und die Datei löschen; Einstellungen und Schlüsselbund liegen im [Datenordner](#-wo-die-dateien-liegen).

### Linux (Desktop)

Ein Befehl, ohne sudo: er lädt das Programm für deinen Prozessor (x86_64 oder ARM64), legt es nach `~/.local/bin`, trägt *CryptBridge-v2* mit seinem Symbol ins Startmenü ein und startet es.

```bash
curl -fsSLo cryptbridge-v2 https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-linux-$(uname -m) && chmod +x cryptbridge-v2 && ./cryptbridge-v2 install
```

Dein Browser öffnet die Seite: Masterpasswort wählen und den ersten Tresor hinzufügen. Danach startest du es aus dem Startmenü (oder mit `cryptbridge-v2` im Terminal); *Menü > Einstellungen > Mit dem Computer starten* holt es nach jedem Neustart zurück. Für Tresore als Ordner (*Als Laufwerk verbinden*) braucht das System FUSE 3: `sudo apt install fuse3`. Rückgängig: `cryptbridge-v2 uninstall` (Schlüsselbund, Einstellungen und Tresore bleiben).

Nur ausprobieren, ohne Installation? Lass `install` weg: `./cryptbridge-v2` startet es dort, wo es liegt, und Löschen der Datei entfernt es.

### Linux-Server (Ubuntu oder Debian)

Ein Befehl richtet alles ein: das Programm als Dienst, HTTPS unter einem eigenen Hostnamen (Caddy), die Firewall und fail2ban. Du brauchst einen Hostnamen, der auf den Server zeigt. Das Programm bringt sein Setup selbst mit, es ist also dieselbe Datei wie auf einem Desktop.

```bash
curl -fsSLo cryptbridge-v2 https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-linux-$(uname -m) && chmod +x cryptbridge-v2 && ./cryptbridge-v2 setup
```

Das Setup stellt ein paar Fragen (der Benutzer, der Hostname, das Masterpasswort) und endet mit der Adresse deiner Seite. Öffne sie im Browser deines PCs, melde dich mit dem Masterpasswort an und füg dort deine Tresore und Clouds hinzu. Die heruntergeladene Datei wird als `/usr/local/bin/cryptbridge-v2` installiert und dort entfernt, wo sie lag. Ein erneuter Lauf des Setups (`sudo cryptbridge-v2-setup`) ändert oder aktualisiert und behält alles; `sudo cryptbridge-v2-setup uninstall` entfernt es wieder (Tresore und Schlüsselbund bleiben). Schritt für Schritt: [Linux-Server](docs/linux-server.md) (Englisch).

## ⬆️ Umsteigen und aktualisieren

### Von der ersten CryptBridge

An deinen Clouds und Tresor-Ordnern wird nichts geändert, und die erste CryptBridge behält ihre Einstellungen. Du kannst also jederzeit zurück. Leg dir zur Sicherheit das Notfallblatt jedes Tresors bereit.

**Windows**

1. In der ersten CryptBridge alle Laufwerke trennen und sie beenden (Tray-Symbol > *Beenden*). Schalt ihren Start mit Windows aus, damit nicht beide denselben Tresor gleichzeitig öffnen.
2. `cryptbridge-v2.exe` (auf ARM `cryptbridge-v2-arm64.exe`) aus der [neuesten Version](https://github.com/burnersen/cryptbridge-v2/releases/latest) laden, in einen eigenen Ordner legen und starten. Masterpasswort wählen.
3. *Menü > Cloud-Verbindungen > Aus der ersten CryptBridge > Übernehmen*. Hat die erste CryptBridge ein App-Passwort, gib es dort ein. Jeder Tresor kommt dazu, nachdem seine Schlüssel geprüft wurden.
4. Im Menü jedes Tresors den Laufwerksbuchstaben und *beim Start verbinden* neu wählen, den Zugriff von anderen Geräten neu einrichten (*Menü > Konten für andere Geräte*).
5. Die erste CryptBridge erst deinstallieren, wenn hier alles läuft. Zurück geht es so: CryptBridge-v2 beenden und die erste CryptBridge wieder starten.

Das geht in dem Windows-Konto und auf dem Computer, wo die erste CryptBridge lief (ihre Einstellungen schützt Windows für dieses Konto). Auf einem anderen Computer fügst du die Tresore mit Passwort und Salt vom Notfallblatt hinzu.

**Linux-Server**

```bash
# Zuerst die Sicherung: Cloud-Anmeldungen und Schlüssel der ersten CryptBridge
sudo tar czf ~/cryptbridge-backup-$(date +%F).tar.gz /etc/cryptbridge /etc/caddy/Caddyfile

# Das Setup von CryptBridge-v2: die Frage nach der Übernahme der ersten CryptBridge mit "yes" beantworten
curl -fsSLo cryptbridge-v2 https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-linux-$(uname -m) && chmod +x cryptbridge-v2 && ./cryptbridge-v2 setup
```

Das Setup prüft die Schlüssel jedes Tresors, bevor sich etwas ändert. Scheitert einer, bleibt die erste CryptBridge genau so, wie sie war. Fragt es, ob `/etc/cryptbridge` gelöscht werden soll, antworte beim ersten Mal mit Nein: dann bleibt der Ordner als `/etc/cryptbridge.taken-over` erhalten. Videoplayer wie Infuse brauchen ein neues Konto (Pfad `/dav`). Einzelheiten: [Taking over a server of the first CryptBridge](docs/linux-server.md#taking-over-a-server-of-the-first-cryptbridge).

Rückgängig: `sudo cryptbridge-v2-setup uninstall` (Tresore und Schlüsselbund bleiben), die Sicherung mit `sudo tar xzf ~/cryptbridge-backup-DATUM.tar.gz -C /` auspacken, dann das Setup der ersten CryptBridge noch einmal laufen lassen.

### Von einer älteren CryptBridge-v2

Schlüsselbund, Tresore und Einstellungen liegen im Datenordner, nicht neben dem Programm. Eine neue Programmdatei findet also alles wieder.

- **Windows und Linux-Desktop, ab 0.21:** *Menü > Updates > Nach Updates suchen > Installieren*. Die alte Version bleibt aufgehoben, *Vorherige Version zurückholen* bringt sie wieder.
- **Windows, 0.20 und älter (einmal von Hand):** Programm beenden (Tray-Symbol > *Beenden*), die alte `cryptbridge-v2.exe` in `cryptbridge-v2.exe.bak` umbenennen, die neue aus der [neuesten Version](https://github.com/burnersen/cryptbridge-v2/releases/latest) an ihre Stelle legen und starten. Rückgängig: die beiden Dateien zurücktauschen.
- **Linux-Desktop, 0.20 und älter (einmal von Hand),** im Ordner des Programms, nachdem es beendet ist:

  ```bash
  cp -p cryptbridge-v2-linux-x86_64 cryptbridge-v2-linux-x86_64.bak      # Sicherung
  curl -fsSLo cryptbridge-v2-linux-x86_64.new https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-linux-x86_64
  chmod +x cryptbridge-v2-linux-x86_64.new && mv cryptbridge-v2-linux-x86_64.new cryptbridge-v2-linux-x86_64
  # Rückgängig: mv cryptbridge-v2-linux-x86_64.bak cryptbridge-v2-linux-x86_64
  ```

  (ARM64: `cryptbridge-v2-linux-aarch64`.)
- **Linux-Server:** *Menü > Updates* auf der Seite, als Besitzer angemeldet, oder `sudo cryptbridge-v2-setup update` im Terminal des Servers. Ein Server, der mit 0.22 oder älter eingerichtet wurde, bekommt die neue Version einmal von Hand, danach kann es die Seite: `curl -fsSLo cryptbridge-v2 https://github.com/burnersen/cryptbridge-v2/releases/latest/download/cryptbridge-v2-linux-$(uname -m) && chmod +x cryptbridge-v2 && ./cryptbridge-v2 setup update`.

## ✨ Was es kann

- **Öffnet Tresore überall:** einen Ordner auf deinem PC oder einer externen Platte, den Ordner einer Cloud-App (pCloud Drive, MEGA, Netzlaufwerk) oder direkt eine Cloud über rclone (pCloud, Google Drive, OneDrive, Dropbox, MEGA, WebDAV, SFTP, S3 und mehr). Eine vorhandene `rclone.conf` lässt sich importieren.
- **Auch normale Ordner:** *Ordner hinzufügen* auf der Startseite nimmt einen Ordner dieses Computers so in die Liste, wie er ist, ohne Verschlüsselung und mit dem Zeichen *nicht verschlüsselt*. Du kannst darin abspielen, suchen, umbenennen, Namen bereinigen, umwandeln, schneiden und ihn für Konten freigeben wie einen Tresor. Kopierst oder verschiebst du etwas von dort in einen Tresor, wird es dabei verschlüsselt, andersherum entschlüsselt. Löschen legt die Datei in den Papierkorb des Computers; nur wo die Platte keinen hat (die meisten USB-Sticks, Netzlaufwerke), fragt die Seite, ob endgültig gelöscht werden soll. Von selbst wird in so einem Ordner nichts verändert.
- **Eigene App bei Google Drive, pCloud und Dropbox:** anmelden über eine eigene App statt über die gemeinsame von rclone, die die Dienste immer wieder sperren (Google Drive braucht sie). Das Programm zeigt Schritt für Schritt mit Kopieren-Knöpfen, wie es geht: [eigene Apps](docs/own-apps.md) (englisch). Deine Tresore bleiben gleich, du meldest dich nur einmal neu an.
- **Cloud-Verbindungen wie bei CryptBridge:** MEGA meldet sich mit E-Mail-Adresse, Passwort und dem Zwei-Faktor-Code deiner Authenticator-App an; das Programm behält nur die Sitzung, die MEGA ihm gibt, nie dein Passwort. Ein OneDrive-Konto mit mehreren Laufwerken (Business, SharePoint) fragt, welches es nehmen soll. Jede Verbindung zeigt den belegten und freien Speicher ihres Kontos und kann einen eigenen Namen bekommen („pCloud der Familie“).
- **Tresore als Laufwerk:** *Als Laufwerk verbinden* an einem Tresor zeigt ihn als Laufwerksbuchstaben im Explorer (Windows) oder als Ordner (Linux, normal `~/CryptBridge-v2/NAME`), so öffnet jedes Programm seine Dateien, entschlüsselt im Moment des Lesens. Mehrere Tresore gleichzeitig; *Verbinden, sobald das Programm entsperrt ist* holt sie nach jedem Start zurück. Laufwerk und Seite teilen sich dieselben Dateien und einen Cache. Windows braucht [WinFsp](https://winfsp.dev): das Programm lädt die geprüfte Version und startet die Installation auf einen Klick.
- **Laufwerke, die auf sich selbst aufpassen, wie bei CryptBridge:** ein Laufwerk, das wegfällt (das Laufwerksystem gibt auf, die Cloud antwortet beim Start nicht), verbindet sich von selbst neu, mit wachsenden Pausen bis zu einer Minute. Ein Tresor auf einem USB-Stick wartet auf den Stick und verbindet sich, sobald er steckt, und schließt sich sofort, wenn er gezogen wird, damit nichts dorthin geschrieben wird, wo der Ordner war. Das Programm merkt sich den Ordner, in dem ein Tresor geöffnet war: eine Kopie des Tresors auf einem anderen Stick unter demselben Laufwerksbuchstaben wird erst geöffnet, wenn du *Diesen Ordner nehmen* wählst, damit zwei Kopien nicht unbemerkt auseinanderlaufen.
- **Uploads im Hintergrund, mit dem Stand im Blick:** was ein Programm in ein Laufwerk schreibt, geht im Hintergrund in den Tresor. Eine große Datei, die du auf der Seite hochlädst, kommt erst in Stücken beim Programm an; so lange muss das Fenster offen bleiben (die Seite fragt nach, bevor sie zu früh schließt). Danach legt das Programm sie als eigene Aufgabe in den Tresor, auch bei geschlossenem Fenster; nur das Programm muss weiterlaufen. Die Karte des Tresors zeigt die Dateien auf dem Weg mit ihrem Fortschritt, den freien Speicher der Cloud oder Platte und auf einen Klick die Größe des Tresors; ein Chip oben zeigt Uploads auf jeder Seite. Wer das Programm beendet, während Dateien unterwegs sind, wird erst gefragt: weiterlaufen lassen, beenden, sobald sie fertig sind, oder jetzt beenden (Dateien vom Laufwerk gehen beim nächsten Start weiter; eine auf der Seite hochgeladene wählst du noch einmal aus, sie macht dort weiter, wo sie war). In den Einstellungen: wie viele Dateien gleichzeitig hochgehen (4) und ein Tempolimit für Uploads in eine Cloud.
- **Spielt ab und zeigt an:** Filme und Musik, Bilder, Textdateien und PDFs. Eine große Leiste unter dem Film: Zeitleiste, 10 Sekunden zurück und vor, vorige und nächste Datei des Ordners, Ton, Lautstärke, Tempo, Untertitel (`Film.srt`, `Film.de.srt` neben dem Film, und die Text-Untertitel im Film), Bild im Bild, Vollbild. Im Vollbild füllt der Film den ganzen Bildschirm und die Leiste liegt darüber; sie verschwindet mit dem Mauszeiger, solange der Film läuft, und kommt mit einer Mausbewegung, einem Tipp oder einer Taste zurück. Am Computer auch die Tasten: Leertaste, ← →, ↑ ↓, M, F, C, < >, N und P, und 1 bis 9 springen auf 10 bis 90 % des Films. Ein Tipp auf die Zeit zeigt die Restzeit oder die Uhrzeit, zu der der Film endet. Untertitel und Tonspuren haben je ein Menü: Sprache wählen, oder keine Untertitel. Die Untertitel stehen mittig über dem unteren Bildrand, in der Größe, Farbe, mit dem Hintergrund und in der Höhe, die du wählst, mit einer Zeitkorrektur, wenn sie zu früh oder zu spät kommen. Safari schaltet die Tonspuren eines Films selbst um; in jedem anderen Browser spielt das Programm den Film mit der gewählten Spur beim Abspielen über FFmpeg (das Bild kopiert, ohne Warten). Lautstärke, Tempo, die Sprachen und das Aussehen der Untertitel bleiben auf dem Gerät. Bei Bildern geht ein Wischen zum Bild davor oder danach. Auf dem Handy im Hochformat hat die Leiste drei Reihen großer Knöpfe über die ganze Breite, weg von den runden Ecken und dem Home-Balken: die Zeitleiste, dann vorige, zurück, Play, vor und nächste, dann der Rest. Ihre Größe richtet sich nach der Höhe des Bildschirms, das Bild bekommt den Rest.
- **Komfort im Player, alles freiwillig** (*Optionen* in der Leiste): die nächste Datei des Ordners von selbst abspielen (mit 8 Sekunden zum Abbrechen), Doppeltippen links oder rechts im Film springt auf Handy und Tablet 10 Sekunden, nach einer Pause von über einer Minute geht der Film 3 Sekunden früher weiter, und ein Schlaftimer hält nach 15 bis 90 Minuten oder am Ende der Datei an. Sperrbildschirm, Kopfhörer und Medientasten zeigen die Datei und halten an und springen.
- **Prüft einen Film vor dem Abspielen:** das Programm liest, welches Bild und welchen Ton eine MP4, MOV, MKV oder WebM enthält, der Browser sagt, welche er davon kennt, und der Player sagt es dir, bevor der Film schwarz oder stumm bleibt (zum Beispiel Dolby-Digital-Ton in Chrome oder Brave, H.265, wo die Grafikkarte es nicht kann); ein Film, der läuft, zeigt nichts extra. Die technischen Daten stehen unter *Info* im Menü der Datei (⋯ oder Rechtsklick): die kurzen Zeilen (Datei, Bild, jede Tonspur) und *Mehr Details* mit allem, was im Kopf der Datei steht, in Gruppen: Größe, Titel, das Programm, das sie geschrieben hat, Kapitel, ob sie sofort startet; vom Bild Codec mit Profil und Level, Auflösung, Seitenverhältnis, Bildrate (konstant oder variabel), Bilder, Bittiefe und Farbunterabtastung, Farben, HDR10, HLG oder Dolby Vision, Bitrate, Schlüsselbilder, Drehung; von jeder Tonspur Codec mit Profil, Dolby Atmos, Kanäle, Abtastrate, Bitrate, Sprache und die Standardspur; Untertitel mit ihren Markierungen. *Alle Details kopieren* legt alles in die Zwischenablage. Gelesen werden nur die Köpfe, der Film wird dafür nicht geladen.
- **Spielt, was der Browser nicht kann:** kann ein Browser den Ton eines Films nicht abspielen (Dolby Digital, Dolby Digital Plus, DTS in Chrome oder Edge) oder kennt er seinen Container nicht (MKV, AVI), spielt ihn das Programm beim Abspielen über FFmpeg ab: das Bild wird kopiert, der Ton wird AAC. Springen geht wie immer. Auf dem iPhone und dem Mac, die Dolby selbst abspielen, sagt der Player, wenn ein H.265-Film schwarz bliebe, weil er als hev1 statt hvc1 gekennzeichnet ist, und bietet die MP4 an.
- **MP4 mit einem Klick, wie in vault-player:** *In MP4 umwandeln* (im Menü eines Films und im Player, wenn sein Ton nicht läuft) macht aus einer MKV, AVI oder MOV, oder einer MP4 mit Dolby-Digital- oder DTS-Ton, eine MP4, die Browser und das iPhone abspielen. Das Bild wird kopiert, wie es ist, ohne Verlust und in Sekunden bis Minuten; jede Tonspur wird AAC, das jeder Player abspielt: bei mehr als zwei Kanälen wählst du AAC 5.1, AAC Stereo oder beides (Stereo zuerst, weil Apples Player sonst stumm bleiben, danach das 5.1), Text-Untertitel bleiben, H.265 wird für Apple als hvc1 gekennzeichnet. Die MP4 kommt neben das Original (nie über eine Datei); mit Haken wird das Original gelöscht, sobald die MP4 da ist. Das läuft im Programm weiter, auch mit geschlossener Seite, und wenn etwas schiefgeht, bleibt nichts liegen. Das Programm nimmt dafür [FFmpeg](https://ffmpeg.org), das es beim ersten Mal nach einer Frage herunterlädt (einmalig, etwa 55 bis 265 MB, geprüft mit seiner SHA-256).
- **Filme verlustfrei schneiden, wie in vault-player:** *Schneiden* im Player zeigt den ganzen Film als Leiste unter dem Bild. Markiere die Teile mit *Anfang hier* und *Ende hier* (Tasten I und O), zieh an ihren Griffen, und behalte die markierten Teile oder entferne sie (Werbung zum Beispiel). Grün bleibt, Rot fällt weg. Die Teile werden kopiert, wie sie sind, also ohne Qualitätsverlust und in Sekunden bis Minuten; mehrere Teile werden eine Datei oder je eine Datei, im Format des Originals, als MP4 oder als MKV. Die neue Datei landet neben dem Original als `Film-cut.mkv`, das Original bleibt (oder wird gelöscht, wenn du das ankreuzt). Ein Teil beginnt am Schlüsselbild vor seinem Anfang, er kann also ein paar Sekunden früher anfangen. Auf dem Handy ist beim Schneiden nur die Zeitleiste des Schnitts zu sehen: das Bild bekommt ein Drittel, die großen Knöpfe bleiben, der Rest des Bildschirms gehört dem Schnitt.
- **Videos aus dem Internet laden, wie in vault-player:** *Aus dem Internet laden* in einem Ordner nimmt Adressen von Videodateien, von Seiten eines Videoportals oder einer Playlist, eine pro Zeile. Vor dem Laden siehst du Titel, Länge und Größe und setzt Haken bei dem, was du willst. Das Programm lädt die Videos nacheinander und legt sie in den Ordner, auch mit geschlossener Seite (*Übertragungen* zeigt Tempo und Restzeit; ein Video, das scheitert, wird genannt und hält die anderen nicht auf). *Qualität*: *Läuft auf jedem Gerät* nimmt H.264, wo die Seite es hat (bei YouTube bis 1080p), *Beste Qualität bis 4K* nimmt die höchste Auflösung, die neuere Geräte abspielen. Nur ein echtes Video ab 5 MB kommt an; scheitert das Laden, bleibt nichts liegen. Für Seiten nutzt es [yt-dlp](https://github.com/yt-dlp/yt-dlp), das neu sein muss, um zu funktionieren: das Programm lädt die neueste Version selbst und hält sie aktuell, aber nur, wenn ihre Prüfsummenliste eine gültige Signatur des im Programm eingebauten yt-dlp-Schlüssels trägt. YouTube braucht außerdem ein Programm für sein JavaScript: [Deno](https://deno.com) kommt mit der ersten YouTube-Adresse (rund 43 MB, fest über seine SHA-256; die Skripte von yt-dlp laufen darin ohne Zugriff auf deine Dateien oder das Netz). Für Videos, die du nur angemeldet siehst, speichere die Cookies des Portals unter *Menü > Portal-Logins* (eine cookies.txt; die Browser-Erweiterung von der Release-Seite macht sie mit einem Klick). Sie liegen im Schlüsselbund hinter dem Masterpasswort. Adressen in deinem eigenen Netz werden nie geladen.
- **Mehrere Server auf einer Seite:** unter *Menü > Andere Server* trägst du die anderen Orte ein, an denen dein CryptBridge-v2 läuft (ein Server, der PC zu Hause). Sie stehen dann oben im Menü, für dich und für jedes Konto dieser Seite, und ein Klick wechselt auf die Seite dort. Jeder Server behält seine eigene Anmeldung und seine eigenen Konten; vom anderen Server wird hier nichts gespeichert außer Name und Adresse.
- **Eine Rettungsdatei:** *Rettungsdatei speichern* auf dem Notfallblatt eines Tresors gibt dir eine einzelne HTML-Datei, die die Dateien eines Tresors in jedem Browser öffnet, ohne dieses Programm und ohne Internet, nur mit Passwort und Salt vom Blatt. Heb sie beim Notfallblatt auf (dieselbe Datei liegt jeder Veröffentlichung als `CryptBridge-Rescue.html` bei).
- **Updates nur auf Klick:** das Programm sucht nie von selbst nach Updates. *Menü > Updates > Nach Updates suchen* fragt nach der neuesten Veröffentlichung, *Installieren* lädt sie, prüft sie gegen die Prüfsummen der Veröffentlichung, startet sie einmal zur Probe, hebt die alte Version auf und startet neu. *Vorherige Version zurückholen* tauscht die beiden wieder. Solange Aufgaben oder Uploads laufen, wird nichts aktualisiert. Auf einem Server macht die Seite des Besitzers dasselbe: das Programm bittet das Setup des Servers, das die neue Version als root lädt und prüft, die alte aufhebt und den Dienst neu startet (das Programm selbst darf dort seine eigene Datei nicht ändern). `sudo cryptbridge-v2-setup update` und `back` im Terminal machen dasselbe.
- **Umstieg von der ersten CryptBridge:** auf dem Windows-Computer, auf dem die erste CryptBridge lief, übernimmt *Menü > Cloud-Verbindungen > Aus der ersten CryptBridge* ihre Cloud-Anmeldungen und ihre Tresore samt Schlüsseln (mit ihrem App-Passwort, falls sie eins hat). Vorher werden die Schlüssel jedes Tresors geprüft, die erste CryptBridge und ihre Einstellungen bleiben unberührt.
- **Andere Geräte mit eigenen Konten:** der Fernseher, ein Handy, der PC der Familie melden sich mit Namen und Passwort an, die du ihnen gibst. *Menü > Konten für andere Geräte* schaltet den Zugang fürs Heimnetz ein (mit eigenem Port, 47824) und legt die Konten an. Ein Konto, das *nur schaut*, sieht nur die Ordner, die du dafür angehakt hast, Tresor für Tresor und Ordner für Ordner (ein Haken teilt einen Ordner mit allem darin); ein *Administrator* sieht alles, darf Dateien ändern und sieht, wie voll jeder Tresor und seine Cloud ist, mit der Größe des Tresors, die er neu zählen darf. Jedes Konto hat seine eigenen Stellen in Filmen. Andere Geräte erfahren nie die Schlüssel, die Pfade oder die Cloud-Verbindungen, nur die Namen der Tresore, die sie sehen dürfen.
- **Infuse, Kodi und VLC im Heimnetz, wie bei CryptBridge:** Videoplayer und Datei-Apps öffnen die Tresore über **WebDAV** (`http://IP-DIESES-PCS:47824/dav/`) mit Name und Passwort eines Kontos und sehen dasselbe wie im Browser: jeder Tresor ein Ordner, darin nur das Angehakte. Administratoren dürfen dort auch hochladen, umbenennen, verschieben und löschen (gelöscht ist dort endgültig, wie auf der Seite). Unter Windows legt das Programm eine Firewall-Regel an, nur für private Netzwerke und das lokale Subnetz, und warnt, wenn Windows das Netz für öffentlich hält. Schritt für Schritt: [Heimnetz und Infuse](docs/home-network.md) (Englisch).
- **Dein eigener Linux-Server, wie bei CryptBridge:** ein Setup-Skript macht aus einem Ubuntu- oder Debian-Server einen CryptBridge-v2-Server unter einem eigenen Hostnamen, mit HTTPS (Caddy), Firewall und fail2ban. Das Programm läuft dort als Dienst und öffnet seine Tresore nach einem Neustart von selbst (das Masterpasswort liegt als verschlüsseltes systemd-Credential bereit). Verwaltet wird er im Browser deines PCs mit dem Masterpasswort, die Anmeldung bei Google, pCloud und Dropbox passiert dort, und Infuse spielt von überall über WebDAV mit einem Konto. Eine Website auf nginx oder Apache kann die Ports 80 und 443 behalten. Auf dem Server öffnet `cryptbridge-v2` im Terminal ein Menü mit dem Status jedes Tresors und des Streamings und einer Verkehrszeile (`↑ 4,2 MB/s, 2 Dateien unterwegs, 3 wartend`), schaltet Tresore und Streaming an oder aus und startet das Setup erneut; ein Server mit Desktop bekommt Symbole, ein Lesezeichen, keine Film-Vorschaubilder in den Tresorordnern und das Tray-Symbol. Einen Server der ersten CryptBridge übernimmt dasselbe Setup (ihre Tresore mit geprüften Schlüsseln, ihren Hostnamen mit dem Zertifikat), und zwei Befehle ziehen einen Server auf einen neuen um. Schritt für Schritt: [Linux-Server](docs/linux-server.md) (Englisch).
- **Jeder Browser:** wähle, welchen Browser das Programm öffnet (*Menü > Einstellungen > Seite öffnen in*, oder *Öffnen in* im Tray-Menü); Browser kennen unterschiedliche Formate. Jeder andere Browser auf dem Computer öffnet die Seite auch: Adresse eingeben (`http://127.0.0.1:47823/`) und einmal das Masterpasswort.
- **Was nichts taugt, gleich im Player wegwerfen:** zweimal *Löschen* mit einer kurzen Pause dazwischen (oder zweimal Entf) löscht die Datei endgültig und die nächste startet; ein schnelles Doppeltippen aus Versehen zählt nicht. Auf iPhone und iPad sagt der Player klar, wenn eine Datei dort nicht läuft (MKV, AVI).
- **Ein Dateimanager:** neuer Ordner, umbenennen, verschieben und kopieren (auch in einen anderen Tresor), Dateien und ganze Ordner hochladen, Ordner und mehrere Dateien als eine ZIP herunterladen. Große Dateien gehen in Stücken hoch: Bricht die Verbindung ab, versucht es das Programm von selbst wieder, und nach einem Neuladen der Seite oder einem Neustart des Programms geht dieselbe Datei, noch einmal gewählt, da weiter, wo sie aufgehört hat. Auswählen per Klick aufs Kästchen, mit Strg oder Umschalt; Dateien auf einen Ordner oder den Pfad ziehen verschiebt sie (mit Strg oder Alt: kopieren), Dateien vom Computer irgendwo ins Fenster ziehen lädt sie in den offenen Ordner hoch. Jeder Ordner zeigt seine Größe, gezählt durch alle Unterordner, und lässt sich danach sortieren; Ordner stehen oben oder zwischen den Dateien, wie du es unter *Darstellung* wählst. Am Computer mit Maus geht es wie auf der Webseite einer Cloud: eine kleine Leiste mit dem, was zur Auswahl passt, sobald etwas markiert ist (unten, oder unter *Darstellung* links oder rechts), die Symbole *Link kopieren*, *Herunterladen* und *Verschieben* in der Zeile unter der Maus, das Menü ⋯ mit seinen Tasten (Entf, F2, Strg+M verschieben, Strg+C kopieren) und *Info* mit Größe und Inhalt eines Ordners.
- **Downloads auf iPhone und iPad:** in der App auf dem Home-Bildschirm kann iOS nicht fragen, wo eine Datei hin soll. Dort gibt *Herunterladen* die Datei an Safari weiter, das fragt und sie in Dateien > Downloads legt, oder gibt dir den Link zum Kopieren. Der Link öffnet nur diese eine Datei (oder diese eine ZIP) und gilt 30 Minuten. In Safari selbst und überall sonst ist der Download wie immer.
- **Laufende Aufgaben im Menü:** *Laufende Aufgaben* holt die Anzeige mit allem zurück, was läuft (Löschen, Verschieben, Uploads, MP4, Downloads), auch wenn du sie geschlossen hast. Was gerade läuft, steht oben, was wartet, darunter. Jeder sieht, stoppt und entfernt nur seine eigenen Aufgaben; Administratoren auch die von Konten, die nur schauen; der Besitzer mit dem Masterpasswort sieht alle, mit dem Namen dabei, wer sie gestartet hat.
- **Link kopieren:** *Link kopieren* im Menü einer Datei (oder mehrerer, als ein ZIP) gibt einen Link, der nur das öffnet und 30 Minuten gilt (der Link einer Datei länger, solange jemand darüber schaut: bis 2 Stunden nach dem letzten Zugriff, höchstens einen Tag), in jedem Browser und in Videoplayern wie VLC, ohne Anmeldung. Ist der Zugang für andere Geräte an, trägt ein auf diesem Computer kopierter Link die Adresse im Heimnetz, dann öffnen ihn auch Handy und TV; sonst gilt er nur auf diesem Computer, und die Seite sagt das.
- **Löschen ist endgültig, bei jeder Cloud gleich:** nach einer Frage ist die Datei oder der Ordner weg, so schnell wie beim Löschen auf dem Laufwerk: ein Aufruf an die Cloud (manche Cloud hebt es noch eine Weile in ihrem eigenen Papierkorb auf). Die Tresore haben keinen eigenen Papierkorb mehr; bis 0.26 verschob Löschen in einen versteckten Papierkorb im Tresor, und bei manchen Clouds (pCloud auf einem Server) hielt das nicht und die Datei blieb. Was frühere Versionen dort liegen ließen, wird beim Öffnen des Tresors entfernt.
- **Weiterschauen:** Filme gehen da weiter, wo du aufgehört hast, auch nach einem Neustart; jeder angefangene Film zeigt in seinem Ordner, wie weit du bist. *Liste leeren* räumt die Reihe auf der Startseite leer, *Darstellung* blendet sie aus.
- **Suche:** Teile eines Namens reichen, in der Reihenfolge, in der du sie tippst; Groß- und Kleinschreibung und Akzente sind egal, Punkt, Leerzeichen, Unterstrich und Bindestrich zählen gleich (`break bad` findet `Breaking.Bad.S01E01.mkv`). Jedes andere Zeichen zählt so, wie getippt: `(1).mp4` findet `video.(1).mp4` und `video (1).mp4`, nicht `abc1.mp4`. `"genauer Text"` in Anführungszeichen, `-sample` lässt aus, `*` und `?` stehen für beliebig viele Zeichen oder eines, und Filter grenzen ein: `typ:video` (musik, bild, text, pdf, untertitel, ordner, datei), `endung:ts` oder `endung:mp4,mkv`, `größe>1gb` (`<`, `>=`, `<=`, KB bis TB); englische Wörter gehen auch (`type:image`, `ext:ts`, `size>1gb`). Das **?** im Suchfeld erklärt es, das **×** leert es. Ein Treffer aus einem anderen Ordner hat *Ordner öffnen*, das diesen Ordner mit der Datei im Blick zeigt. In einem Ordner sucht sie auch in seinen Unterordnern (der Schalter *Auch Unterordner* neben der Sortierung schaltet das ab, jedes Gerät merkt sich deine Wahl); auf der Startseite geht sie durch alle Tresore auf einmal, jeder Treffer mit Tresor und Ordner.
- **Namen bereinigen, wie ShrinkForge (früher CloudForge) seine Filme benennt:** *Namen bereinigen* im Menü einer Zeile (oder in der Leiste der markierten Zeilen) zeigt für jede Datei und jeden Ordner alten und neuen Namen, bevor sich etwas ändert: Leerzeichen und Sonderzeichen werden zu Punkten, ein Punkt zwischen den Teilen, die Endung klein (`Note (1).TXT` wird `Note.1.txt`). Ein Video wird nach dem benannt, was wirklich drin ist: Auflösung (unter 720p nach der Höhe, ab 720p nach der Klasse, 1920x800 ist also 1080p), Codec, HDR wenn vorhanden und die Endung seines echten Behälters, so wird ein falsch benanntes `video.h265.mp4.av1.mkv` zu `video.1080p.h265.mp4`. Ein Name behält nur seinen Titel (mit Jahr oder Folge), dahinter Auflösung, `hdr` und Codec, jedes einmal am Ende: Release-Angaben wie `WEB-DL`, `BluRay`, `German`, `DDP5.1` oder eine Gruppe wie `-GRP` fallen weg (`Charlottes Web 2006 German DL 1080p WEB-DL x264-GRP.mkv` wird `Charlottes.Web.2006.1080p.h264.mkv`), ein Wort des Titels nie. Die Liste der Wörter, die wegfallen, steht unter *Einstellungen*, *Namen bereinigen: Wörter, die wegfallen* (nur der Besitzer). MP4, MOV, MKV und WebM liest das Programm selbst; für `.ts`, `.avi` und den Rest bietet es an, FFmpeg einmal zu laden. *Auch alles in den Ordnern* geht durch alle Unterordner. In einer Cloud liest das Programm mehrere Videos und benennt mehrere Dateien gleichzeitig um, aber jede Antwort der Cloud braucht einen Moment, auch auf einem Server im Rechenzentrum. Was bleiben soll, nimmst du einfach raus; ein Name, den es schon gibt, wird nie überschrieben, der Eintrag behält dann seinen Namen. Für den Besitzer und Administratoren.
- **Videos in H.265 oder AV1 umwandeln, wie ShrinkForge (früher CloudForge) es macht:** *In H.265 oder AV1 umwandeln* im Menü einer Zeile (oder in der Leiste der markierten Zeilen, auch für Ordner, mit *Auch die Videos in den Unterordnern*) zeigt erst, welche Videos umgewandelt werden und welche bleiben, wie sie sind, und warum (schon H.265, zu klein, zu wenig zu holen, Dolby Vision 5 ...). Jedes Video wird erst gemessen: CloudForges Auto-CQ probiert ein paar Qualitätsstufen an kurzen Stücken des Films (an seinen schwersten Szenen, in Sekunden an der Größe der Pakete gefunden, wie es NVENCForge macht; verfehlt selbst die bessere Stufe das Ziel, geht es tiefer, solange jede Stufe noch genug Qualität bringt) und nimmt die kleinste Datei, die im Mittel VMAF 95 hält und in den schlechtesten 5 % der Bilder 92; dann wird umgewandelt, geprüft (Bild, Tonspuren, Untertitel und die Zahl der Bilder gegen das Original) und neben dem Original mit sauberem Namen abgelegt (`Big.Film.2024.1080p.h265.mp4`). Ist es nicht mindestens 7 % kleiner, bleibt das Original, nichts Neues entsteht, und es bekommt seinen bereinigten Namen mit CloudForges Zeichen `.cf` (`Big.Film.2024.cf.1080p.h264.mp4`): Beim nächsten Mal wird es nicht noch einmal gemessen. Wer es trotzdem messen will, hakt es in der Liste an (*Schon einmal gemessen*) oder nimmt das `cf` aus dem Namen. Ein Ergebnis trägt nie das Zeichen. Eine Live-Anzeige unter *Laufende Aufgaben* zeigt Schritt, gemessene Qualitätsstufen, Prozent, Tempo, Restzeit, erwartete Größe und am Ende, was gespart wurde; alles zum Video, das gerade läuft, steht oben, *Fertige Videos zeigen* listet die anderen, das neueste zuerst. Es läuft mit niedrigster Priorität, ein Video nach dem anderen, und geht mit geschlossener Seite weiter; während jemand einen Film streamt, liest es selbst langsamer aus der Cloud, damit der Film vorgeht. Die Einstellungen (Besitzer und Administratoren, im Menü unter *Videos umwandeln* oder über *Einstellungen* im Startfenster): H.265 oder AV1, MP4 oder MKV, Qualität, Mindestersparnis, Auflösung (wie die Quelle oder herunter auf 2160p, 1440p, 1080p, 720p), Hauptsprache des Tons, was mit dem Ton passiert (AAC-Stereo vorn und alle Originalspuren 1:1 dahinter, nur kopieren oder nur AAC), 10 oder 8 bit, die NVIDIA-Grafikkarte, wo sie läuft, oder nur der Prozessor, und das Tempo des Encoders (langsamer heißt kleiner bei gleicher Qualität); der Rest von CloudForges Werten unter *Für Fortgeschrittene*, mit *Zurück auf Standard*. *Original löschen, wenn das Ergebnis geprüft und abgelegt ist* ist aus, solange du es nicht anhakst. Mit einer NVIDIA-Grafikkarte (Windows oder Linux, mit ihrem Treiber) wandelt die Karte in H.265 um, ab der RTX-40-Reihe auch in AV1, mit den in NVENCForge gemessenen Einstellungen: eigene Qualitätsskala der Karte, Lookahead, B-Bilder, AQ, Entpacken auf der Karte (H.264, H.265, AV1 und VP9 bis 50 Mbit/s, scheitert das, übernimmt der Prozessor) und Verkleinern auf der Karte. *Nach dem Verkleinern nachschärfen* unter *Für Fortgeschrittene* ist aus: es kostet viel Zeit. Was eine ältere Karte nicht kann, wird einzeln gefragt und weggelassen. Qualitätsziel, Mindestersparnis, Ton, Prüfungen und Namen bleiben genau gleich; das Tempo der Karte (p1 bis p7, normal p5) steht unter *Für Fortgeschrittene*. Braucht FFmpeg mit seinem ffprobe; die Seite bietet an, beides zu laden. Für den Besitzer und Administratoren.
- **Eine Ansicht, zum Arbeiten gemacht:** jeder Ordner ist eine Tabelle, deren Kopf oben stehen bleibt, zusammen mit dem Pfad und den Knöpfen darüber, egal wie lang der Ordner ist. Ein Klick auf einen Spaltenkopf sortiert danach (ein zweiter dreht die Reihenfolge um); Ordner bleiben oben und „Folge 2“ kommt vor „Folge 10“. Am Rand eines Spaltenkopfs ziehen macht die Spalte breiter oder schmaler (Doppelklick holt die Breite zurück), ⋮ am Ende des Kopfs blendet *Typ*, *Geändert* und *Größe* ein oder aus. Jedes Gerät merkt sich Breiten und Spalten. Eine Zeile *Hoch zu …* steht über den Dateien (Dateien darauf ziehen verschiebt sie einen Ordner hoch). Angefangene Filme zeigen das in ihrer Zeile: ein dünner Balken unten in der Zeile und die Zeit klein und grau neben dem Namen; ein zu Ende gesehener Film bekommt ein kleines ✓ und sein Name wird etwas blasser.
- **Tasten und Maus wie im Dateimanager:** ein Klick mit Strg nimmt eine Zeile zur Auswahl dazu, Umschalt wählt alles bis dahin, Strg+A den ganzen Ordner; ein Rechtsklick auf eine Zeile öffnet ihr Menü. Pfeiltasten, Bild auf und ab, Pos1 und Ende gehen durch die Liste, Umschalt mit Pfeil wählt unterwegs aus, Enter öffnet, **Leertaste markiert die Zeile oder nimmt die Markierung weg** (mit Umschalt alles ab der zuletzt markierten Zeile). Rücktaste oder Alt+↑ geht einen Ordner hoch, `/` springt in die Suche, Entf, F2, Strg+M und Strg+C löschen, benennen um, verschieben und kopieren, die markierten Zeilen oder, wenn nichts markiert ist, die Zeile unter der Maus (Entf fragt immer erst). Zeilen auf einen Ordner oder auf einen Teil des Pfads oben ziehen verschiebt sie dorthin (mit Strg kopiert).
- **Bilder, die passen:** ein Bild passt immer auf den Bildschirm. Mausrad oder zwei Finger zoomen dorthin, wo du zeigst, Ziehen verschiebt das Bild, 0 passt es wieder ein. Doppelklick oder F zeigt es im Vollbild, ohne Leiste; ein Doppelklick dort passt es wieder ein. Auf dem iPhone, wo Safari Vollbild nur Videos erlaubt, blendet die Seite selbst die Leiste aus und gibt dem Bild den ganzen Bildschirm (in der App auf dem Home-Bildschirm ist das das ganze Display); ein Tippen oder Esc holt die Leiste zurück. ← und → gehen zum Bild davor oder danach (das nächste wird vorgeladen, ist also sofort da), Esc schließt. *Diashow* (S) zeigt die Bilder des Ordners alle 3 Sekunden; nochmal S macht 5, dann 8 Sekunden, dann hört sie auf.
- **Vorschaubilder:** Fotos und Filme zeigen ein kleines Bild in ihrer Zeile und ein größeres, solange die Maus darauf ruht. Die Zeilen auf dem Bildschirm kommen zuerst, mehrere auf einmal, von oben nach unten; eine Zeile, die vor ihrer Reihe weggescrollt wird, fällt heraus, so kommen nach einem Sprung ans Ende eines Ordners mit Tausenden Dateien die Bilder, die du siehst, sofort. Haben alle sichtbaren Zeilen ihr Bild, folgt der Rest des Ordners von selbst, ein paar auf einmal; das Programm macht immer zuerst die Bilder der Zeilen, die gerade jemand ansieht, auf jedem Gerät, der Rest macht sofort Platz; ein Film braucht FFmpeg (dasselbe wie für *In MP4 umwandeln*). Von einem Film werden nur die paar MB rund um dieses Bild aus der Cloud gelesen. Antwortet die Cloud mal nicht, fragt die Seite von selbst noch einmal nach dem Bild. Das Programm verwahrt sie verschlüsselt mit dem Schlüssel deines Schlüsselbunds (Namen und Bilder liegen nie offen auf der Platte), höchstens 300 MB, auf dem Computer oder Server, auf dem es läuft, nie im Tresor. Ein Bild gehört zur Größe und Zeit seiner Datei, nicht zu Ordner und Name: verschoben, umbenannt oder kopiert (die Zeit bleibt), behält eine Datei ihr Bild sofort; geändert bekommt sie ein neues. ⋮ im Kopf eines Ordners macht die Bilder dieses Ordners neu, *Menü > Darstellung* zeigt ihren Platz, löscht alle und schaltet sie aus. *Vorschaubild* in der Leiste des Players (oder *Diese Stelle als Vorschaubild nehmen* beim Schneiden) wählt das Bild dieses Films an der gezeigten Stelle.
- **Tresore auf einen anderen Computer bringen:** *Menü > Tresore exportieren und importieren* schreibt die gewählten Tresore in eine Datei, verschlüsselt mit einem eigenen Passwort (Argon2id und AES-256-GCM; vorher wird das Master-Passwort abgefragt). Die Datei enthält die Schlüssel der Tresore, ihre Cloud-Verbindungen mit Anmeldung, eigener App und Namen der Verbindung, und das Tuning jedes Tresors. Auf dem anderen Computer zeigt *Importieren*, was drin ist; ein Tresor, der schon da ist, wird markiert, eine Verbindung gleichen Namens wird genutzt, wenn sie dieselben Tresore öffnet, sonst bekommt sie einen eigenen Namen. Konten für andere Geräte, Portal-Logins, Laufwerksbuchstaben und *beim Start verbinden* bleiben auf dem Computer, zu dem sie gehören. OneDrive und Dropbox erneuern ihre Anmeldung ab und zu: lehnt eine Cloud nach einer Weile auf einem der beiden Computer ab, dort *Neu anmelden*.
- **Prüft, bevor es vertraut:** Passwort und Salt werden am Tresor getestet, bevor er hinzukommt. Ein falscher Schlüssel zeigt nie einen leeren Tresor, als wäre alles richtig.
- **Zerstört nie einen Tresor:** ein neuer Tresor wird nur in einem leeren oder neuen Ordner angelegt. Ein Ordner, in dem irgendetwas liegt, auch nur eine versteckte Datei, wird abgelehnt, und es wird nichts geschrieben.
- **Kompatibel:** dieselben Tresore wie [CryptBridge](https://github.com/burnersen/CryptBridge) und rclone, mit denselben Einstellungen und derselben Prüfdatei (`.cryptbridge-vault`).
- **Geschützt mit Masterpasswort:** die Schlüssel deiner Tresore und die Anmeldungen deiner Clouds liegen nur in einem verschlüsselten Schlüsselbund (Argon2id und AES-256-GCM). Nach 15 Minuten ohne Benutzung sperrt sich die Seite von selbst; laufende Filme spielen weiter.
- **Wartet im Tray und startet mit dem Computer:** ein Symbol im Infobereich (Windows) oder im Tray des Desktops (Linux) öffnet die Seite, sperrt sie oder beendet das Programm. Ein Punkt am Symbol zeigt den Zustand: grün, solange Laufwerke verbunden sind, orange, solange Dateien unterwegs sind (Computer anlassen; das zählt auch die Uploads der Seite ab ihrem ersten Stück), rot, wenn etwas einen Blick braucht. *Mit dem Computer starten* (im Tray-Menü oder in den Einstellungen) holt es nach jedem Neustart zurück, gesperrt im Tray wartend.
- **Als App installierbar:** in Chrome oder Edge legt *Menü > Als App installieren* es auf Desktop und Startmenü.
- **Deutsch und Englisch, hell, dunkel und schwarz** (reines Schwarz für OLED-Bildschirme).
- **Das Aussehen gehört dir:** *Menü > Darstellung*, für den Besitzer und für jedes Konto: die Größe der ganzen Seite mit einem Schieber (70 bis 150 %, pro Gerät, weil Bildschirme verschieden sind), eine Akzentfarbe (acht zum Anklicken oder jede eigene Farbe), die obere Leiste in der Akzentfarbe oder dunkel, runde oder eckige Ecken, die Größe der Zeilen (klein, normal, groß, sehr groß: die Vorschaubilder wachsen mit), Vorschaubilder an oder aus. Das Aussehen hängt an deiner Anmeldung, jedes Gerät, auf dem du dich anmeldest, sieht also gleich aus; ein Gerät kann auch ein eigenes behalten. Die Seite zoomt auf dem Handy nicht mehr aus Versehen (schnelles Doppeltippen auf *10 s vor*).

## 🚀 Aufruf

```
cryptbridge-v2 [Optionen]
```

| Option | Was sie macht |
|---|---|
| `-version` | Version ausgeben und beenden |
| `-no-browser` | Browser nicht öffnen; die Adresse wird angezeigt |
| `-debug` | Mehr Einzelheiten ins Log schreiben, auch die von rclone |
| `-autostart` | Beim Anmelden gestartet: im Tray warten, keinen Browser öffnen |
| `-no-tray` | Kein Symbol im Tray |

Das Programm läuft, bis du im Tray-Menü *Beenden* oder auf der Seite *Menü > Programm beenden* wählst oder im Terminal Strg+C drückst. Ein zweiter Start öffnet die Seite des laufenden Programms; unter Linux im Terminal öffnet er stattdessen das Menü des laufenden Programms.

**Befehle unter Linux** (für das laufende Programm, vor allem auf einem Server; mehr unter [Linux-Server](docs/linux-server.md#the-command-cryptbridge-v2), Englisch):

| Befehl | Was er macht |
|---|---|
| `cryptbridge-v2 install` | Linux-Desktop: nach `~/.local/bin` und ins Startmenü, dann startet es (ohne sudo) |
| `cryptbridge-v2 uninstall` | Nimmt das wieder heraus (Schlüsselbund, Einstellungen und Tresore bleiben); auf einem Server das Deinstallieren des Setups |
| `cryptbridge-v2 setup [BEFEHL]` | Das Server-Setup, das das Programm mitbringt (siehe [Linux-Server](docs/linux-server.md)) |
| `cryptbridge-v2 menu` | Das Menü: Status, Verkehr, Tresore an und aus, Streaming, Setup |
| `cryptbridge-v2 status` | Der Status jedes Tresors und des Streamings |
| `cryptbridge-v2 traffic` | Was gerade zu den Clouds hoch- und von ihnen runtergeht, live |
| `cryptbridge-v2 vault on\|off NAME` | Den Ordner eines Tresors an oder aus, auch nach einem Neustart |
| `cryptbridge-v2 vault remove NAME` | Einen Tresor von diesem Computer entfernen (die Cloud bleibt unberührt) |
| `cryptbridge-v2 vault export DATEI [NAME ...]` | Tresore mit ihren Cloud-Verbindungen in eine verschlüsselte Datei (ohne Namen alle; fragt nach Master-Passwort und einem Passwort der Datei) |
| `cryptbridge-v2 vault import DATEI` | Die Tresore so einer Datei auf diesen Computer |
| `cryptbridge-v2 streaming on\|off` | Den Zugang von anderen Geräten (Seite und WebDAV) |
| `cryptbridge-v2 open` | Die Seite im Browser |
| `cryptbridge-v2 tray` | Das Tray-Symbol auf dem Desktop eines Servers |
| `cryptbridge-v2 uploads` | Wartet, bis jede Datei in ihren Tresor hochgeladen ist |
| `cryptbridge-v2 report` | Speichert einen Problembericht für den Entwickler (siehe Rückmeldung) |
| `cryptbridge-v2 import DATEI` | Die Clouds und Tresore einer rclone-Konfiguration (`-` liest sie von der Eingabe) |

Das Menü spricht Deutsch, wenn das System Deutsch spricht (`LANG=de_…`). Unter Windows hat es kein eigenes Fenster; aus einem Terminal gestartet schreibt es dorthin, und ein Fehler beim Start erscheint in einem Meldungsfenster.

**Tray unter Linux:** KDE, Xfce, Cinnamon, MATE und Ubuntu zeigen das Symbol von selbst; reines GNOME braucht die Erweiterung *AppIndicator and KStatusNotifierItem Support*. Ohne Tray läuft das Programm genauso, nur das Symbol fehlt.

**Exit-Codes** für Skripte: `0` normal beendet, `1` Fehler (die Meldung sagt, was zu tun ist), `2` falscher Aufruf, `3` abgebrochen, bevor die Seite lief, `10` läuft schon, seine Seite wurde geöffnet.

## ⚙️ Einstellungen

Die meisten Einstellungen sind auf der Seite (*Menü > Einstellungen* und ⋯ an jedem Tresor). Ein paar Einstellungen des Programms selbst stehen in einer Einstellungsdatei, die beim ersten Start mit allen Werten, ihren Standards und einem Kommentar geschrieben wird. Wert ändern, speichern, neu starten. Ein ungültiger Wert wird gemeldet und sein Standard genommen; deine Zeile bleibt, wie du sie geschrieben hast.

| Einstellung | Standard | Bedeutung |
|---|---|---|
| `port` | `47823` | Port der Seite auf diesem Computer. Die installierte App hängt daran. |
| `openBrowser` | `true` | Beim Start die Seite im Browser öffnen |
| `cacheMaxGB` | `10` | Größter Cache für Tresore, die direkt aus einer Cloud gelesen werden |
| `remoteAddress` | leer | Zugang von anderen Geräten an einer festen Adresse; geht vor dem Schalter auf der Seite. Leer: wird auf der Seite geschaltet. Für einen Server hinter Caddy: `127.0.0.1:47824` mit `trustProxy = true`. |
| `remoteHosts` | leer | Hostnamen, die andere Geräte außer IP-Adressen benutzen dürfen, mit Kommas getrennt (zum Beispiel der Name deines eigenen Servers hinter Caddy) |
| `trustProxy` | `false` | `true`, wenn ein Reverse Proxy auf diesem Computer (Caddy) die Anfragen weiterreicht und HTTPS dazugibt |
| `ownerFromOtherDevices` | `false` | `true`: der Besitzer meldet sich auch von anderen Geräten mit dem Masterpasswort an, um einen Server ohne Bildschirm zu verwalten. Nur über HTTPS (hinter Caddy mit `trustProxy = true`); das [Server-Setup](docs/linux-server.md) setzt es. |

**Wie viel vorausgelesen wird**, hängt von der Verwendung des Tresors ab: *Filme und große Dateien*, *Gemischt*, *Dokumente und kleine Dateien* (dieselben Profile wie in CryptBridge) oder eigene Werte. Die ersten beiden laden einen Film aus einer Cloud mit bis zu 4 Verbindungen: eine fängt an, damit das Bild sofort kommt, die anderen kommen dazu, während Daten fließen. Nach einem Sprung hört das Laden der alten Stelle sofort auf.

## 📁 Wo die Dateien liegen

| Was | Windows | Linux |
|---|---|---|
| Einstellungen | `%APPDATA%\CryptBridge-v2\CryptBridge-v2.ini` | `~/.config/cryptbridge-v2/cryptbridge-v2.ini` |
| Schlüsselbund, Positionen, Cache | `%LOCALAPPDATA%\CryptBridge-v2\` | `~/.local/state/cryptbridge-v2/` |
| Log | `%LOCALAPPDATA%\CryptBridge-v2\logs\cryptbridge-v2.log` | `~/.local/state/cryptbridge-v2/cryptbridge-v2.log` |
| Laufwerke | ein Laufwerksbuchstabe nach Wahl | `~/CryptBridge-v2/NAME` (oder ein Ordner nach Wahl) |
| FFmpeg (nach dem ersten *In MP4 umwandeln* oder *Schneiden*) | `%LOCALAPPDATA%\CryptBridge-v2\ffmpeg\` | `~/.local/state/cryptbridge-v2/ffmpeg/` |
| Deno (nach der ersten YouTube-Adresse) | `%LOCALAPPDATA%\CryptBridge-v2\deno\` | `~/.local/state/cryptbridge-v2/deno/` |
| yt-dlp (nach der ersten Seite eines Videoportals) | `%LOCALAPPDATA%\CryptBridge-v2\yt-dlp\` | `~/.local/state/cryptbridge-v2/yt-dlp/` |

**Portabel:** leg eine leere Datei `portable.txt` neben das Programm, dann bleibt alles in diesem Ordner. Das Log wird nie größer als 2 MB; drei ältere Teile bleiben aufgehoben.

**Masterpasswort vergessen?** *Masterpasswort vergessen?* auf dem Sperrbildschirm legt den alten Schlüsselbund beiseite (er wird umbenannt, nie gelöscht) und du fängst neu an. Deine Tresore bleiben unberührt; füg sie mit Passwort und Salt vom Notfallblatt wieder hinzu.

## 🔒 Sicherheit

- Die Seite ist nur von diesem Computer aus erreichbar (`127.0.0.1`), mit einem Zufallsschlüssel, den das Programm deinem Browser von selbst gibt; andere Webseiten können sie nicht benutzen. Du musst den Schlüssel nie eintippen oder aufheben: `http://127.0.0.1:47823/` reicht. Nur ein kopierter Link geht ohne ihn auf, für seine eine Datei und 30 Minuten, länger nur, solange er genutzt wird. Ein Browser ohne den Schlüssel bekommt eine kleine Seite, die nach dem Masterpasswort fragt; sie nimmt das Formular nur von sich selbst an, und falsche Versuche bremsen.
- Das Masterpasswort wird nie gespeichert. Der Schlüsselbund ist mit einem daraus abgeleiteten Schlüssel verschlüsselt (Argon2id, 64 MiB, 3 Durchläufe); eine Kopie des vorigen Stands liegt als `.bak` daneben.
- Falsche Masterpasswörter bremsen: ab dem fünften falschen Versuch wartet jeder Versuch länger.
- Andere Geräte (nur solange der Zugang eingeschaltet ist) melden sich mit einem Konto an, im Browser mit einem Sitzungs-Cookie, Videoplayer über WebDAV mit Name und Passwort bei jeder Anfrage (einmal geprüft, dann 10 Minuten als gesalzener Hash im Speicher behalten). Passwörter der Konten liegen als Argon2id-Hashes im Schlüsselbund; falsche Versuche bremsen pro Name und pro Gerät; das Sitzungs-Cookie gilt nur für diese Seite (HttpOnly, SameSite Strict, über HTTPS auch Secure) und endet nach 30 Tagen ohne Nutzung, wenn das Programm endet, und sofort, wenn das Passwort sich ändert oder das Konto entfernt wird. Ein Konto erreicht nur, was dafür angehakt ist, geprüft vom Programm bei jeder Anfrage, nicht nur auf der Seite versteckt. Ein Download, den die App auf dem iPhone an Safari weitergibt, bekommt einen eigenen Link, für diese eine Datei und 30 Minuten, nie die Sitzung. Im Heimnetz ist die Verbindung einfaches HTTP: den Zugriff aus dem Internet nur hinter einem Reverse Proxy mit HTTPS (Caddy) benutzen.
- Auf einem Server (`ownerFromOtherDevices = true`) meldet sich der Besitzer von anderen Geräten mit dem Masterpasswort an, nur über HTTPS; falsche Versuche bremsen pro Gerät, und fail2ban sperrt eine Adresse nach 8 abgewiesenen Anmeldungen in 10 Minuten. Das Masterpasswort für den Start nach einem Neustart ist ein verschlüsseltes systemd-Credential (TPM, sonst ein Schlüssel, den nur root lesen kann); siehe [Linux-Server](docs/linux-server.md#after-a-reboot).
- Sicherheitsupdates kommen von selbst: einmal am Tag sucht ein Workflow (`.github/workflows/guard.yml`) nach bekannten Lücken in Go und den Bibliotheken des Programms; gibt es für eine die Korrektur, aktualisiert er, lässt die Tests laufen und veröffentlicht eine Patch-Version mit Release-Notizen. Scheitert etwas, veröffentlicht er nichts und legt ein Issue an. Deine Kopie aktualisiert sich nur, wenn du auf *Installieren* klickst.
- Nichts wird irgendwohin geschickt außer zu den Clouds, die du verbindest. Keine Telemetrie, kein Konto, keine Werbung. Das Programm lädt nur vier Dinge herunter, jeweils auf einen Klick und geprüft: WinFsp für Laufwerke unter Windows, FFmpeg für *In MP4 umwandeln* und *Schneiden* und Deno für YouTube (alle drei fest über ihre SHA-256) sowie yt-dlp für Seiten von Videoportalen (die neueste Version, nur mit gültiger Signatur ihrer Macher). Videos, die du aus dem Internet lädst, kommen von der Adresse, die du angibst.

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
go build -tags cmount -o cryptbridge-v2.exe .
```

Unter Windows bringt das Tag `cmount` die Laufwerksbuchstaben über WinFsp mit. Bau ohne cgo (`set CGO_ENABLED=0`, der Standard, wenn kein C-Compiler installiert ist), sonst will es die Header von WinFsp. Linux braucht kein Tag.

Ein eigener Build nennt sich Version `dev`; die Veröffentlichungen bekommen ihre Version vom Tag. Die Programme anderer Projekte, die es enthält, stehen in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## 📜 Lizenz

GPL-3.0-only, siehe [LICENSE](LICENSE). Frei nutzbar, privat und im Beruf.

## 💬 Rückmeldung

Fehler gefunden oder eine Idee? [Schreib ein Issue](https://github.com/burnersen/cryptbridge-v2/issues) und sag, was du gemacht hast und was passiert ist. Häng bitte einen Problembericht an: *Menü > Updates > Fehlerbericht speichern* oder `cryptbridge-v2 report` im Terminal eines Servers. Er enthält die Version, das Ende des Logs und worauf jeder Teil des Programms gerade wartet (das zeigt, wo es hängt); Namen von Dateien, Ordnern, Clouds und Konten, Adressen und Pfade sind herausgenommen. Lies ihn, bevor du ihn schickst; das Programm schickt selbst nichts.
