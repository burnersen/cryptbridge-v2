// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only
//
// Languages. The page and the program write English source texts; T()
// gives them in the chosen language. Texts in the page are marked with
// data-t (content) and data-t-placeholder. Arguments are written {name}.
// TestEveryTextIsTranslated checks that every text has its German line.
"use strict";

const I18N = (() => {
  const LANGS = ["en", "de"];

  /* german begin */
  const DE = {
    // page and lock screen
    "Master password": "Masterpasswort",
    "Repeat the master password": "Masterpasswort wiederholen",
    "Forgot the master password?": "Masterpasswort vergessen?",
    "Choose a master password. It protects the keys of your vaults on this computer. At least {n} characters.": "Wähle ein Masterpasswort. Es schützt die Schlüssel deiner Tresore auf diesem Computer. Mindestens {n} Zeichen.",
    "Locked. Enter the master password.": "Gesperrt. Gib das Masterpasswort ein.",
    "Start": "Starten",
    "Unlock": "Entsperren",
    "Checking …": "Prüfe …",
    "Your vaults, everywhere": "Deine Tresore, überall",
    "The two passwords differ.": "Die beiden Passwörter sind verschieden.",
    "Type the same master password twice.": "Gib zweimal dasselbe Masterpasswort ein.",
    "Started again. Choose a new master password.": "Neu angefangen. Wähle ein neues Masterpasswort.",
    "Add vault": "Tresor hinzufügen",
    "Menu": "Menü",
    "Continue watching": "Weiterschauen",
    "Vaults": "Tresore",
    "No vault yet. Add one with \"Add vault\": a folder on this computer, a folder of a cloud app such as pCloud Drive or MEGA, or a cloud connection.": "Noch kein Tresor. Füge einen mit „Tresor hinzufügen“ hinzu: einen Ordner auf diesem Computer, einen Ordner einer Cloud-App wie pCloud Drive oder MEGA, oder eine Cloud-Verbindung.",
    "Whole vault": "Ganzer Tresor",
    "List": "Liste",
    "Tiles": "Kacheln",
    "Read afresh": "Neu einlesen",
    "Read afresh.": "Neu eingelesen.",
    "Install as app": "Als App installieren",
    "Lock now": "Jetzt sperren",
    "End the program": "Programm beenden",
    "Search in this folder": "In diesem Ordner suchen",
    "Download": "Herunterladen",
    "Close": "Schließen",
    "Cloud connections": "Cloud-Verbindungen",
    "Settings": "Einstellungen",
    "Theme: {name}": "Aussehen: {name}",
    "Like the system": "Wie das System",
    "Light": "Hell",
    "Dark": "Dunkel",
    "Black": "Schwarz",

    // start page and folders
    "Vault settings": "Tresor-Einstellungen",
    "Remove from the list": "Aus der Liste entfernen",
    "Reading …": "Lese …",
    "{n} found": "{n} gefunden",
    "{dirs} folders, {files} files": "{dirs} Ordner, {files} Dateien",
    "Nothing found.": "Nichts gefunden.",
    "This folder is empty.": "Dieser Ordner ist leer.",
    "in {folder}": "in {folder}",
    "Searching …": "Suche …",
    "Stopped early: there may be more. Make the search more exact.": "Vorzeitig beendet: es kann mehr geben. Such genauer.",
    "End the program?": "Programm beenden?",
    "Playing films stop. Start CryptBridge-v2 again to come back.": "Laufende Filme halten an. Starte CryptBridge-v2 neu, um zurückzukommen.",
    "End": "Beenden",
    "The program has ended. You can close this window.": "Das Programm ist beendet. Du kannst dieses Fenster schließen.",

    // viewer
    "Opening …": "Öffne …",
    "This kind of file cannot be shown here.": "Diese Art Datei kann hier nicht angezeigt werden.",
    "Continues at {time}": "Geht weiter bei {time}",
    "Only the first megabyte is shown.": "Nur das erste Megabyte wird angezeigt.",
    "This file does not play in this browser.": "Diese Datei spielt in diesem Browser nicht.",
    "The browser cannot read its format (often MKV with AC-3 or DTS sound, AVI or WMV). Download it and play it with VLC.": "Der Browser kann ihr Format nicht lesen (oft MKV mit AC-3- oder DTS-Ton, AVI oder WMV). Lade sie herunter und spiel sie mit VLC ab.",

    // dialogs
    "Cancel": "Abbrechen",
    "for example Films": "zum Beispiel Filme",
    "Cloud connection": "Cloud-Verbindung",
    "for example P:\\Vault or /home/me/pCloudDrive/Vault": "zum Beispiel P:\\Tresor oder /home/ich/pCloudDrive/Tresor",
    "folder in the cloud, for example Vault": "Ordner in der Cloud, zum Beispiel Tresor",
    "Choose …": "Auswählen …",
    "Make a salt": "Salt erzeugen",
    "standard (recommended)": "standard (empfohlen)",
    "base32 (recommended)": "base32 (empfohlen)",
    "Check": "Prüfen",
    "Write down password and salt now, for example on paper. Without both, nobody can ever open the vault again, not even you.": "Schreib Passwort und Salt jetzt auf, zum Beispiel auf Papier. Ohne beide kann niemand den Tresor je wieder öffnen, auch du nicht.",
    "Folder on this computer": "Ordner auf diesem Computer",
    "Add existing vault": "Vorhandenen Tresor hinzufügen",
    "Create a new vault": "Neuen Tresor anlegen",
    "A new vault goes into an empty or new folder. Nothing is written into a folder that holds anything.": "Ein neuer Tresor kommt in einen leeren oder neuen Ordner. In einen Ordner, in dem etwas liegt, wird nichts geschrieben.",
    "Choose the folder of the vault and enter its password and salt. They are checked before the vault is added.": "Wähle den Ordner des Tresors und gib Passwort und Salt ein. Sie werden geprüft, bevor der Tresor hinzukommt.",
    "Create vault": "Tresor anlegen",
    "No cloud connection yet. Add one in the menu under Cloud connections.": "Noch keine Cloud-Verbindung. Leg eine im Menü unter Cloud-Verbindungen an.",
    "Folders below that look like vaults:": "Ordner darunter, die wie Tresore aussehen:",
    "vault": "Tresor",
    "Name in the list": "Name in der Liste",
    "Leave it empty to use the name of the folder.": "Leer lassen, dann gilt der Name des Ordners.",
    "Folder": "Ordner",
    "Password": "Passwort",
    "Salt (password2)": "Salt (password2)",
    "Leave it empty if the vault has none.": "Leer lassen, wenn der Tresor keins hat.",
    "Show password and salt": "Passwort und Salt zeigen",
    "Encryption settings (only if the vault was made with other settings)": "Verschlüsselung (nur, wenn der Tresor mit anderen Einstellungen gemacht wurde)",
    "File name encryption": "Dateinamen verschlüsseln",
    "File name encoding": "Kodierung der Dateinamen",
    "Encrypt folder names": "Ordnernamen verschlüsseln",
    "File ending (only with file name encryption off)": "Dateiendung (nur mit Dateinamen-Verschlüsselung off)",
    "Use": "Verwendung",
    "Creating …": "Lege an …",
    "Vault created.": "Tresor angelegt.",
    "Vault added.": "Tresor hinzugefügt.",
    "Nothing in this folder can prove the keys.": "Nichts in diesem Ordner kann die Schlüssel bestätigen.",
    "The folder has neither the check file nor encrypted names. If password or salt are wrong, the vault looks empty. Add it anyway?": "Der Ordner hat weder die Prüfdatei noch verschlüsselte Namen. Sind Passwort oder Salt falsch, sieht der Tresor leer aus. Trotzdem hinzufügen?",
    "Add anyway": "Trotzdem hinzufügen",
    "Password and salt fit this vault.": "Passwort und Salt passen zu diesem Tresor.",
    "This folder is empty: there is no vault in it yet. Use \"Create a new vault\" to make one here.": "Dieser Ordner ist leer: es ist noch kein Tresor darin. Mit „Neuen Tresor anlegen“ machst du hier einen.",
    "Password or salt do not fit this vault.": "Passwort oder Salt passen nicht zu diesem Tresor.",
    "This folder holds ordinary files, not a vault.": "In diesem Ordner liegen normale Dateien, kein Tresor.",
    "Up": "Hoch",
    "No folders in here.": "Keine Ordner hier drin.",
    "Choose a folder": "Ordner auswählen",
    "Folders of the cloud connection {name}.": "Ordner der Cloud-Verbindung {name}.",
    "Drives and folders of this computer. Folders of cloud apps (pCloud Drive, MEGA, network drives) are here too.": "Laufwerke und Ordner dieses Computers. Ordner von Cloud-Apps (pCloud Drive, MEGA, Netzlaufwerke) sind auch hier.",
    "For a new vault you can add the name of a new folder at the end.": "Für einen neuen Tresor kannst du am Ende den Namen eines neuen Ordners anhängen.",
    "Use this folder": "Diesen Ordner nehmen",
    "Own values": "Eigene Werte",
    "First read size": "Erste Lesegröße",
    "Largest read size": "Größte Lesegröße",
    "Read ahead (cloud connections)": "Vorauslesen (Cloud-Verbindungen)",
    "Parallel downloads per file": "Parallele Downloads pro Datei",
    "Wait before uploading": "Warten vor dem Hochladen",
    "Time in the cache": "Zeit im Cache",
    "Your own rclone values. Sizes like 64M or 1G, times like 5s, 1h or 7d.": "Deine eigenen rclone-Werte. Größen wie 64M oder 1G, Zeiten wie 5s, 1h oder 7d.",
    "Save": "Speichern",
    "Saving …": "Speichere …",
    "Saved.": "Gespeichert.",
    "The values decide how much is read at once and kept on this computer. A change takes effect when the vault is opened next.": "Die Werte bestimmen, wie viel auf einmal gelesen und auf diesem Computer gehalten wird. Eine Änderung gilt, wenn der Tresor das nächste Mal geöffnet wird.",
    "Emergency sheet": "Notfallblatt",
    "Remove {name} from the list?": "{name} aus der Liste entfernen?",
    "Only the entry goes: the files of the vault stay where they are, untouched. To add it again you need its password and salt.": "Nur der Eintrag geht: die Dateien des Tresors bleiben, wo sie sind, unberührt. Um ihn wieder hinzuzufügen, brauchst du Passwort und Salt.",
    "Remove": "Entfernen",
    "Removed from the list.": "Aus der Liste entfernt.",
    "Removed.": "Entfernt.",
    "Show": "Zeigen",
    "It shows password and salt of the vault. Enter the master password again.": "Es zeigt Passwort und Salt des Tresors. Gib das Masterpasswort noch einmal ein.",
    "Emergency sheet: {name}": "Notfallblatt: {name}",
    "Print it or write it down and keep it safe, away from the computer. With these values the vault opens in CryptBridge-v2, the first CryptBridge or plain rclone, also without this computer.": "Druck es aus oder schreib es ab und bewahr es sicher auf, nicht beim Computer. Mit diesen Werten öffnet sich der Tresor in CryptBridge-v2, dem ersten CryptBridge oder rclone, auch ohne diesen Computer.",
    "Vault": "Tresor",
    "none": "keins",
    "Made": "Erstellt",
    "rclone: rclone config create myvault crypt remote=\"{where}\" password=\"...\" password2=\"...\" --obscure": "rclone: rclone config create meintresor crypt remote=\"{where}\" password=\"...\" password2=\"...\" --obscure",
    "Print": "Drucken",
    "Remove the connection {name}?": "Verbindung {name} entfernen?",
    "Its login is deleted from the keyring. Files in the cloud are not touched.": "Ihre Anmeldung wird aus dem Schlüsselbund gelöscht. Dateien in der Cloud bleiben unberührt.",
    "No cloud connection yet.": "Noch keine Cloud-Verbindung.",
    "For vaults the program reads directly from a cloud, without a cloud app. Logins and tokens are kept in the encrypted keyring only. A folder a cloud app provides (pCloud Drive, MEGA) needs no connection: choose it as a folder on this computer.": "Für Tresore, die das Programm direkt aus einer Cloud liest, ohne Cloud-App. Anmeldungen und Tokens liegen nur im verschlüsselten Schlüsselbund. Ein Ordner, den eine Cloud-App bereitstellt (pCloud Drive, MEGA), braucht keine Verbindung: wähl ihn als Ordner auf diesem Computer.",
    "Import rclone.conf": "rclone.conf importieren",
    "New connection": "Neue Verbindung",
    "Import": "Importieren",
    "Importing …": "Importiere …",
    "{clouds} connections and {vaults} vaults taken over.": "{clouds} Verbindungen und {vaults} Tresore übernommen.",
    "Paste the content of rclone.conf or choose the file. Cloud connections are taken over; crypt remotes become vaults after their keys were checked. The file itself is not kept.": "Füg den Inhalt der rclone.conf ein oder wähl die Datei. Cloud-Verbindungen werden übernommen; crypt-Remotes werden zu Tresoren, nachdem ihre Schlüssel geprüft wurden. Die Datei selbst wird nicht aufbewahrt.",
    "File": "Datei",
    "Content": "Inhalt",
    "Back": "Zurück",
    "After \"Connect\" the browser opens the login page of the cloud. Log in there and allow access; then come back here.": "Nach „Verbinden“ öffnet der Browser die Anmeldeseite der Cloud. Melde dich dort an und erlaube den Zugriff; dann komm hierher zurück.",
    "(default)": "(Standard)",
    "Connect": "Verbinden",
    "Connecting … (up to 5 minutes for a login)": "Verbinde … (bis zu 5 Minuten für eine Anmeldung)",
    "Connection added.": "Verbindung hinzugefügt.",
    "Kind of cloud": "Art der Cloud",
    "Name": "Name",
    "Short, without spaces, for example pcloud.": "Kurz, ohne Leerzeichen, zum Beispiel pcloud.",
    "Options": "Optionen",
    "Never": "Nie",
    "{n} minutes": "{n} Minuten",
    "Change master password": "Masterpasswort ändern",
    "Master password changed.": "Masterpasswort geändert.",
    "Lock the page after": "Seite sperren nach",
    "Only the page locks: films keep playing, the vaults stay open. Unlock with the master password.": "Nur die Seite sperrt: Filme laufen weiter, die Tresore bleiben offen. Entsperren mit dem Masterpasswort.",
    "Look": "Aussehen",
    "Language": "Sprache",
    "Current master password": "Aktuelles Masterpasswort",
    "New master password": "Neues Masterpasswort",
    "Repeat the new master password": "Neues Masterpasswort wiederholen",
    "The two new passwords differ.": "Die beiden neuen Passwörter sind verschieden.",
    "Type the new master password twice the same way.": "Gib das neue Masterpasswort zweimal gleich ein.",
    "Without it the saved vaults and cloud connections cannot be read. You can start again with a new master password: the old keyring is set aside, not deleted. Your vaults are not touched; add them again with their password and salt (emergency sheet).": "Ohne es lassen sich die gespeicherten Tresore und Cloud-Verbindungen nicht lesen. Du kannst mit einem neuen Masterpasswort neu anfangen: der alte Schlüsselbund wird beiseitegelegt, nicht gelöscht. Deine Tresore bleiben unberührt; füg sie mit Passwort und Salt (Notfallblatt) wieder hinzu.",
    "Start again": "Neu anfangen",
    "Type RESET to confirm.": "Tippe RESET zur Bestätigung.",

    // messages of the program
    "Something went wrong.": "Etwas ist schiefgegangen.",
    "The log file has the details.": "Die Logdatei hat die Einzelheiten.",
    "The log has the details.": "Das Log hat die Einzelheiten.",
    "The program does not answer.": "Das Programm antwortet nicht.",
    "Check that CryptBridge-v2 is still running, or start it again.": "Prüf, ob CryptBridge-v2 noch läuft, oder starte es neu.",
    "Too many wrong tries.": "Zu viele falsche Versuche.",
    "Wait {seconds} seconds, then try again.": "Warte {seconds} Sekunden, dann versuch es noch mal.",
    "The request is not valid.": "Die Anfrage ist ungültig.",
    "Reload the page.": "Lade die Seite neu.",
    "This folder could not be read.": "Dieser Ordner konnte nicht gelesen werden.",
    "It may have been moved or deleted. Go one folder up or read afresh.": "Vielleicht wurde er verschoben oder gelöscht. Geh einen Ordner hoch oder lies neu ein.",
    "This file was not found.": "Diese Datei wurde nicht gefunden.",
    "It may have been moved or deleted. Read the folder afresh.": "Vielleicht wurde sie verschoben oder gelöscht. Lies den Ordner neu ein.",
    "The file could not be read.": "Die Datei konnte nicht gelesen werden.",
    "Check the connection and try again.": "Prüf die Verbindung und versuch es noch mal.",
    "The position could not be saved.": "Die Stelle konnte nicht gespeichert werden.",
    "The lock time must be between 0 and 1440 minutes.": "Die Sperrzeit muss zwischen 0 und 1440 Minuten liegen.",
    "0 means: never lock by itself.": "0 heißt: nie von selbst sperren.",
    "The settings could not be saved.": "Die Einstellungen konnten nicht gespeichert werden.",
    "The master password is too short.": "Das Masterpasswort ist zu kurz.",
    "Use at least 8 characters, better a sentence you can remember.": "Nimm mindestens 8 Zeichen, besser einen Satz, den du dir merken kannst.",
    "A master password exists already.": "Es gibt schon ein Masterpasswort.",
    "Reload the page and unlock with it.": "Lade die Seite neu und entsperre damit.",
    "The keyring could not be saved.": "Der Schlüsselbund konnte nicht gespeichert werden.",
    "Check that the program may write to its data folder. The log has the details.": "Prüf, ob das Programm in seinen Datenordner schreiben darf. Das Log hat die Einzelheiten.",
    "There is no master password yet.": "Es gibt noch kein Masterpasswort.",
    "Reload the page to choose one.": "Lade die Seite neu, um eins zu wählen.",
    "The keyring could not be opened.": "Der Schlüsselbund konnte nicht geöffnet werden.",
    "The log has the details. A copy of the previous state is next to it as keyring.json.bak.": "Das Log hat die Einzelheiten. Eine Kopie des vorigen Stands liegt daneben als keyring.json.bak.",
    "Wrong master password.": "Falsches Masterpasswort.",
    "Check the keyboard layout and Caps Lock.": "Prüf das Tastaturlayout und die Feststelltaste.",
    "The list of positions could not be read.": "Die Liste der Stellen konnte nicht gelesen werden.",
    "The program is locked.": "Das Programm ist gesperrt.",
    "Unlock it with the master password.": "Entsperre es mit dem Masterpasswort.",
    "The old master password still works. The log has the details.": "Das alte Masterpasswort gilt weiter. Das Log hat die Einzelheiten.",
    "The program is unlocked.": "Das Programm ist entsperrt.",
    "Change the master password in the settings instead.": "Ändere das Masterpasswort stattdessen in den Einstellungen.",
    "The keyring could not be moved aside.": "Der Schlüsselbund konnte nicht beiseitegelegt werden.",
    "This vault is not known.": "Dieser Tresor ist nicht bekannt.",
    "The folder was not found.": "Der Ordner wurde nicht gefunden.",
    "Check that the drive or the cloud app is running and the folder still exists: {where}": "Prüf, ob das Laufwerk oder die Cloud-App läuft und der Ordner noch da ist: {where}",
    "Check that the drive or the cloud app is running: {where}": "Prüf, ob das Laufwerk oder die Cloud-App läuft: {where}",
    "The cloud connection of this vault is missing.": "Die Cloud-Verbindung dieses Tresors fehlt.",
    "Add the connection again under Cloud connections.": "Leg die Verbindung unter Cloud-Verbindungen neu an.",
    "The folder could not be read.": "Der Ordner konnte nicht gelesen werden.",
    "Check the connection and that the folder is reachable: {where}. The log has the details.": "Prüf die Verbindung und ob der Ordner erreichbar ist: {where}. Das Log hat die Einzelheiten.",
    "This cloud connection does not exist.": "Diese Cloud-Verbindung gibt es nicht.",
    "Add it under Cloud connections first.": "Leg sie zuerst unter Cloud-Verbindungen an.",
    "This rclone configuration is encrypted.": "Diese rclone-Konfiguration ist verschlüsselt.",
    "Show it unencrypted with \"rclone config show\" and paste that, or remove the configuration password with \"rclone config\".": "Zeig sie unverschlüsselt mit „rclone config show“ an und füg das ein, oder entferne das Konfigurationspasswort mit „rclone config“.",
    "This is not an rclone configuration.": "Das ist keine rclone-Konfiguration.",
    "Paste the content of rclone.conf, starting with a [name] line.": "Füg den Inhalt der rclone.conf ein, beginnend mit einer [name]-Zeile.",
    "A vault in this configuration cannot be read.": "Ein Tresor in dieser Konfiguration kann nicht gelesen werden.",
    "Check that the file is complete. The log names the remote.": "Prüf, ob die Datei vollständig ist. Das Log nennt das Remote.",
    "Choose a name without spaces, colons and slashes.": "Wähl einen Namen ohne Leerzeichen, Doppelpunkte und Schrägstriche.",
    "For example pcloud or my-nas.": "Zum Beispiel pcloud oder mein-nas.",
    "A connection of this name exists already.": "Eine Verbindung mit diesem Namen gibt es schon.",
    "Choose another name.": "Wähl einen anderen Namen.",
    "Unknown kind of cloud.": "Unbekannte Art von Cloud.",
    "Choose one of the list.": "Wähl eine aus der Liste.",
    "The connection could not be made.": "Die Verbindung konnte nicht hergestellt werden.",
    "Check the values and, for a login in the browser, finish it within 5 minutes. The log has the details.": "Prüf die Werte und schließ eine Anmeldung im Browser innerhalb von 5 Minuten ab. Das Log hat die Einzelheiten.",
    "The connection was made but does not answer.": "Die Verbindung steht, antwortet aber nicht.",
    "Check the values. The log has the details.": "Prüf die Werte. Das Log hat die Einzelheiten.",
    "A vault uses this connection.": "Ein Tresor nutzt diese Verbindung.",
    "Remove the vault {name} from the list first.": "Entferne zuerst den Tresor {name} aus der Liste.",
    "Its cloud connection is not in the configuration.": "Seine Cloud-Verbindung ist nicht in der Konfiguration.",
    "A vault inside a vault is not supported.": "Ein Tresor in einem Tresor wird nicht unterstützt.",
    "Its settings are not valid.": "Seine Einstellungen sind ungültig.",
    "Its folder could not be reached. Import again when the connection works.": "Sein Ordner war nicht erreichbar. Importier noch mal, wenn die Verbindung geht.",
    "Its keys do not fit the folder.": "Seine Schlüssel passen nicht zum Ordner.",
    "It is in the list already.": "Er ist schon in der Liste.",
    "Choose the folder of the vault.": "Wähl den Ordner des Tresors.",
    "A folder on this computer needs its full path, like P:\\Vault or /home/me/Vault.": "Ein Ordner auf diesem Computer braucht seinen vollen Pfad, wie P:\\Tresor oder /home/ich/Tresor.",
    "The encryption settings are not valid.": "Die Verschlüsselungseinstellungen sind ungültig.",
    "Leave them as they are unless the vault was made with other settings.": "Lass sie, wie sie sind, außer der Tresor wurde mit anderen Einstellungen gemacht.",
    "Unknown profile.": "Unbekannte Verwendung.",
    "Enter the password of the vault.": "Gib das Passwort des Tresors ein.",
    "It is on the emergency sheet of the vault.": "Es steht auf dem Notfallblatt des Tresors.",
    "This folder is empty: there is no vault in it yet.": "Dieser Ordner ist leer: es ist noch kein Tresor darin.",
    "Use \"Create a new vault\" to make one here.": "Mit „Neuen Tresor anlegen“ machst du hier einen.",
    "Check both, also upper and lower case. Nothing was written.": "Prüf beide, auch Groß- und Kleinschreibung. Es wurde nichts geschrieben.",
    "Choose the folder of the vault itself.": "Wähl den Ordner des Tresors selbst.",
    "Add it only if you are sure that password and salt are right.": "Füg ihn nur hinzu, wenn du sicher bist, dass Passwort und Salt stimmen.",
    "A new vault needs an empty folder.": "Ein neuer Tresor braucht einen leeren Ordner.",
    "This folder holds something. Nothing was written. Choose an empty or new folder, or add the vault that is there.": "In diesem Ordner liegt etwas. Es wurde nichts geschrieben. Wähl einen leeren oder neuen Ordner, oder füg den Tresor hinzu, der dort ist.",
    "The top of a drive cannot hold a vault.": "Die oberste Ebene eines Laufwerks kann keinen Tresor aufnehmen.",
    "Choose or name a folder below it.": "Wähl oder benenne einen Ordner darunter.",
    "Enter a password for the vault.": "Gib ein Passwort für den Tresor ein.",
    "Write it down together with the salt: without both, nobody can open the vault again.": "Schreib es zusammen mit dem Salt auf: ohne beide kann niemand den Tresor wieder öffnen.",
    "The new vault did not open with its keys.": "Der neue Tresor ließ sich mit seinen Schlüsseln nicht öffnen.",
    "Nothing else was touched. The log has the details.": "Sonst wurde nichts angefasst. Das Log hat die Einzelheiten.",
    "This vault is in the list already.": "Dieser Tresor ist schon in der Liste.",
    "It is called {name}.": "Er heißt {name}.",
    "The name must not be empty.": "Der Name darf nicht leer sein.",
    "Enter your own values.": "Gib deine eigenen Werte ein.",

    // rclone values and profiles
    "The first read size must be between 1M and 1G.": "Die erste Lesegröße muss zwischen 1M und 1G liegen.",
    "Write it like \"64M\".": "Schreib sie wie „64M“.",
    "The largest read size must be at least the first read size and at most 16G.": "Die größte Lesegröße muss mindestens die erste Lesegröße und höchstens 16G sein.",
    "Write it like \"1G\".": "Schreib sie wie „1G“.",
    "Read ahead must be between 0 and 4G.": "Vorauslesen muss zwischen 0 und 4G liegen.",
    "Write it like \"128M\".": "Schreib es wie „128M“.",
    "Parallel downloads per file must be between 0 and 16.": "Parallele Downloads pro Datei müssen zwischen 0 und 16 liegen.",
    "0 switches them off.": "0 schaltet sie ab.",
    "Parallel downloads keep their parts in memory: that is more than 512M per open file.": "Parallele Downloads halten ihre Teile im Speicher: das ist mehr als 512M pro offener Datei.",
    "Choose fewer downloads or a smaller first read size.": "Wähl weniger Downloads oder eine kleinere erste Lesegröße.",
    "The wait before uploading must be between 1s and 1h.": "Das Warten vor dem Hochladen muss zwischen 1s und 1h liegen.",
    "Write it like \"5s\" or \"2m\".": "Schreib es wie „5s“ oder „2m“.",
    "The time files stay in the cache must be between 1m and 365d.": "Die Zeit im Cache muss zwischen 1m und 365d liegen.",
    "Write it like \"1h\" or \"7d\".": "Schreib sie wie „1h“ oder „7d“.",
    "Films and large files": "Filme und große Dateien",
    "For streaming films, also in 4K, and for large files that are read from start to end. Reads far ahead, so playback does not stutter.": "Zum Streamen von Filmen, auch in 4K, und für große Dateien, die von vorn bis hinten gelesen werden. Liest weit voraus, damit nichts ruckelt.",
    "Mixed": "Gemischt",
    "For a vault with a bit of everything: photos, music, documents and a film now and then. Films still play well, and opening a file fetches less than with the film profile.": "Für einen Tresor mit allem etwas: Fotos, Musik, Dokumente und ab und zu ein Film. Filme laufen trotzdem gut, und das Öffnen einer Datei holt weniger als beim Filmprofil.",
    "Documents and small files": "Dokumente und kleine Dateien",
    "For texts, spreadsheets, photos and other small files you open and save often. Fetches little more than what is asked for, waits for the last save before uploading, and keeps used files on this computer for a week so that they open at once.": "Für Texte, Tabellen, Fotos und andere kleine Dateien, die du oft öffnest und speicherst. Holt kaum mehr als verlangt, wartet vor dem Hochladen auf das letzte Speichern und hält benutzte Dateien eine Woche auf diesem Computer, damit sie sofort aufgehen.",
  };
  /* german end */

  const TABLES = { de: DE };

  function cookie(name) {
    const m = document.cookie.match(new RegExp("(?:^|; )" + name + "=([^;]*)"));
    return m ? decodeURIComponent(m[1]) : "";
  }

  // The program writes the language into <html lang> from the cookie or
  // the browser, so the first paint is right.
  let current = LANGS.includes(document.documentElement.lang) ? document.documentElement.lang : "en";

  function T(text, args) {
    const table = TABLES[current];
    let out = (table && table[text]) || text;
    if (args) out = out.replace(/\{(\w+)\}/g, (m, k) => (k in args ? String(args[k]) : m));
    return out;
  }

  // Puts the texts of the page in the chosen language. The English source
  // stays in a data attribute, so switching back and forth works.
  function apply() {
    document.querySelectorAll("[data-t]").forEach((e) => {
      if (!e.dataset.tSource) e.dataset.tSource = e.textContent.trim();
      e.textContent = T(e.dataset.tSource);
    });
    document.querySelectorAll("[data-t-placeholder]").forEach((e) => {
      e.placeholder = T(e.dataset.tPlaceholder);
    });
    document.querySelectorAll("[data-lang]").forEach((b) => b.classList.toggle("active", b.dataset.lang === current));
  }

  function set(lang) {
    if (!LANGS.includes(lang)) return;
    current = lang;
    document.documentElement.lang = lang;
    document.cookie = "cb2_lang=" + lang + "; path=/; max-age=34560000; samesite=strict";
    apply();
  }

  window.T = T;
  return { lang: () => current, set, apply, cookie };
})();
