# GuacWin - nativer Apache-Guacamole-Runner fuer Windows

[English](README.en.md) | [日本語](../../README.md) | [简体中文](README.zh-CN.md) | [繁體中文](README.zh-TW.md) | [한국어](README.ko.md) | [Español](README.es.md) | [Français](README.fr.md) | **Deutsch**

GuacWin betreibt [Apache Guacamole](https://guacamole.apache.org/) direkt unter Windows.
**Kein WSL, kein Docker.** Die offizielle `guacamole.war` wird von einem nativen
Windows-Tomcat ausgeliefert, und der offizielle `guacd` laeuft in einer kleinen
Alpine-Linux-Appliance unter QEMU.

- Nur offizielle Distributionen: Guacamole 1.6.0, Tomcat 9, Temurin JRE 21, Alpine 3.25, QEMU, SDL3
- Drei Editionen: Administrator-Installer, Benutzer-Installer ohne UAC, portable Fassung
- `guacwin-autostart.exe`: ein eigenes Fenster fuer Windows-Dienst und automatischen Start
- Verwaltungskonsole auf 127.0.0.1:38180
- Installer in 8 Sprachen, keine Emojis, Herausgeber **Hikaproj**, Lizenz **MIT**

![Aufbau](../../assets/diagrams/architecture.svg)

## Eigenschaften

| Punkt | Inhalt |
| --- | --- |
| Voraussetzungen | Windows 10 1809 oder neuer, Windows 11, Server 2019+, IoT/Embedded/LTSC, 64 Bit |
| Virtualisierung | WHPX wenn verfuegbar; startet QEMU damit nicht, wird automatisch auf TCG gewechselt |
| Verwaltung | Starten, stoppen, neu starten, Live-Status und Protokoll, Verbindungseditor (RDP/VNC/SSH/Telnet/Kubernetes), Guacamole-Einstellungen, Monaco-XML-Editor |
| Autostart | Dienst automatisch oder verzoegert, oder nach der Anmeldung; ueber GUI, Konsole, Infobereich oder Installer |
| Infobereich | `guacwin-tray.exe`, reines Win32, registriert das Symbol nach einem Explorer-Neustart erneut |
| Eingebettetes Windows | Kein `wmic`; Win32-APIs in Go, `Get-CimInstance` in PowerShell; drei Zip-Ersatzwege |
| Abhaengigkeiten | Nur Go-Standardbibliothek (kein cgo, keine externen DLLs) |
| Temporäres Gast-SSH | Standardmäßig aus; die Konsole schaltet es für 15/30/60 Minuten oder 3 Stunden mit Einmalpasswort ein, nur über Loopback, und legt eine Guacamole-SSH-Verbindung zur Appliance an |
| Netzwerkdiagnose | Die Konsole fragt die Appliance nach `ip addr`, Routen und DNS und testet ein Ziel aus dem Gast heraus (10.0.2.2 ist dieser PC) |

## Die drei Editionen

| | Administrator-Installer | Benutzer-Installer | Portabel |
| --- | --- | --- | --- |
| Datei | `GuacWin-Setup-1.1.10.exe` | `GuacWin-Setup-User-1.1.10.exe` | `GuacWin-Portable-1.1.10.zip` |
| UAC | Erforderlich | **Keine** | **Keine** |
| Programme | `C:\Program Files\GuacWin` | `%LOCALAPPDATA%\Programs\GuacWin` | der entpackte Ordner |
| Daten | `%ProgramData%\GuacWin` | `%LOCALAPPDATA%\GuacWin` | `data\` im Ordner |
| Registrierung | HKLM-Deinstallationseintrag | Nur HKCU | Keine |
| Autostart | Dienst (automatisch/verzoegert) oder nach Anmeldung | Nach Anmeldung (HKCU Run) | Nach Anmeldung ueber die Einstellungen |
| Windows-Dienst | Ja | Nein | Nein |
| Deinstallation | Startmenue / Apps | Startmenue / Apps (HKCU) | Ordner loeschen |

## Schnellstart

### Administrator-Installer

1. `GuacWin-Setup-1.1.10.exe` starten und die UAC-Abfrage mit Ja beantworten.
2. Die Sprache des Installers waehlen (8 Sprachen); die Lizenzseite folgt dieser Wahl.
3. Auf der Seite "Automatischer Start und Windows-Dienst" den Zeitpunkt waehlen:
   aktuelle Einstellung behalten, nicht automatisch starten, vor der Anmeldung
   (Dienst automatisch oder verzoegert) oder nach der Anmeldung mit 0/15/30/60/120
   Sekunden oder einer eigenen Zahl.
4. Bei Bedarf "Windows-Dienst nach der Installation registrieren und starten" ankreuzen.
5. Der Installer laedt die Laufzeitumgebung (etwa 250 MB) und ist danach fertig.

Die Wahl wird auch in `guacwin.json` gespeichert, damit Konsole und
`guacwin-autostart.exe` denselben Zustand zeigen. Eine aeltere Version wird an Ort und
Stelle aktualisiert; eine gleich alte oder neuere wird entfernt und neu installiert,
wobei `runtime\` und die Einstellungen erhalten bleiben.

Stille Installation:

```
GuacWin-Setup-1.1.10.exe /S /AUTOSTART=service /START_SERVICE
GuacWin-Setup-User-1.1.10.exe /S /AUTOSTART=logon /AUTOSTART_DELAY=30
```

`/SKIP_RUNTIME`, `/CLEAN_RUNTIME` und `/REMOVE_DATA` werden ebenfalls akzeptiert.

### Benutzer-Installer (ohne UAC)

1. `GuacWin-Setup-User-1.1.10.exe` starten. Kein Administratorkennwort, keine UAC-Abfrage.
2. Programme nach `%LOCALAPPDATA%\Programs\GuacWin`, Daten nach `%LOCALAPPDATA%\GuacWin`.
3. Es wird nur der Start nach der Anmeldung angeboten; der Windows-Dienst wird nicht verwendet.
4. Der Deinstaller entfernt den HKCU-Eintrag und den Programmordner und fragt, ob die Daten bleiben sollen.

### Portabel

1. `GuacWin-Portable-1.1.10.zip` an einen beliebigen Ort entpacken, auch auf einen USB-Stick.
2. `GuacWin-Portable.exe` oder `guacwin-tray.exe` starten.
3. Im Ordner entstehen `data\`, `runtime\` und `logs\`. Keine Administratorrechte, keine Registrierung.
4. Beim ersten Mal `scripts\fetch-runtime.ps1` ausfuehren oder den Hinweisen der Konsole folgen.

## Automatischer Start und Windows-Dienst

`guacwin-autostart.exe` ist das eigene Fenster (das Manifest verlangt Administratorrechte,
daher erscheint die UAC-Abfrage). Es zeigt die Dienstreistrierung, ihren Zustand und Starttyp,
den aktuellen automatischen Start von Windows, die Uebereinstimmung mit den Einstellungen und
die verwendeten Dateien. Einen der vier Zeitpunkte waehlen und "Anwenden und speichern" druecken.
Die anderen Schaltflaechen registrieren, starten, stoppen und entfernen den Dienst oder oeffnen
die Konsole. Jede Aktion ist wiederholbar: ein bereits registrierter Dienst oder ein bereits
gestoppter Dienst meldet nur den Zustand, statt einen Fehler zu zeigen.

Zu oeffnen ueber das Startmenue, die Seite "Einstellungen" der Konsole oder das Menue im Infobereich.

| Modus | Mechanismus | Rechte |
| --- | --- | --- |
| Nicht starten | nichts registriert | - |
| Vor der Anmeldung (Dienst) | Dienst `GuacWin`, `start=auto` | Administrator |
| Vor der Anmeldung (verzoegert) | Dienst, `start=delayed-auto` | Administrator |
| Nach der Anmeldung | HKCU-Run-Wert, `guacwin-tray.exe --autostart-delay N` | Benutzer |

## Verwaltungskonsole

Standardmaessig <http://127.0.0.1:38180/>. Seiten: Uebersicht, Verbindungen,
Guacamole-Einstellungen, XML-Editor (Monaco), Live-Protokoll, Einstellungen (mit der
Schaltflaeche fuer das Autostart-Programm und den Pfaden) und Info (Version, Herausgeber
Hikaproj, Lizenz, Komponenten). Sie lauscht nur auf Loopback und verlangt fuer jede Aenderung einen
Formular-Token pro Lauf. Jede Verbindung ist eine grosse Karte, die sich mit
einem Klick auf die Kopfzeile zuklappen laesst (mit Alle-oeffnen und
Alle-schliessen).

## Erreichbarkeit der Verwaltungskonsole

Drei Modi, waehlbar in den Einstellungen, auf der Installerseite oder mit
`guacwin console-bind`: `loopback` (nur 127.0.0.1, Proxy-Header werden ignoriert;
Standard), `loopback_proxy` (nur 127.0.0.1, aber ein lokaler Reverse-Proxy darf
`X-Forwarded-*` / `Forwarded` setzen, z. B. Nginx, Caddy, IIS, Cloudflare Tunnel
oder Tailscale Serve) und `all` (0.0.0.0, aus dem LAN erreichbar; Host und Origin
werden nicht verglichen). 0.0.0.0 ist nur die Lauschadresse: Infobereich, Dienst und
Verknuepfungen oeffnen immer http://127.0.0.1:38180/. Eine Aenderung gilt ab dem
naechsten Start (Dienst neu starten, wenn er die Konsole betreibt).

## Eingebettetes Windows

Kein `wmic`. Prozesse werden mit Win32-APIs (Go) und `Get-CimInstance` (PowerShell) geprueft.
`fetch-runtime.ps1` laeuft ab PowerShell 3.0: Es versucht `Expand-Archive`, dann `ZipFile`,
dann `Shell.Application`; es setzt TLS 1.2 (und 1.3, wenn vorhanden); es unterstuetzt Proxy
(`-Proxy`) und Offline-Cache (`runtime\cache\downloads`, `-Offline`). Pfade mit Leerzeichen
oder japanischen Zeichen werden nach den Regeln von `CommandLineToArgvW` in Anfuehrungszeichen
gesetzt und sind durch Unit-Tests abgedeckt. Eine fehlgeschlagene Firewallregel bricht die
Installation nie ab.

## Lizenz

GuacWin steht unter der **MIT License**, `Copyright (c) 2026 Hikaproj`
(siehe [LICENSE](../../LICENSE)). Fremdsoftware zur Laufzeit behaelt ihre eigene Lizenz;
Versionen, Lizenzen, Download-Adressen und die Verfuegbarkeit des Quellcodes stehen in
[THIRD-PARTY-NOTICES.md](../../THIRD-PARTY-NOTICES.md).

## Mehr

- [日本語 README](../../README.md)
- [Wiki](https://github.com/hikaproj/guacamole-windows/wiki)
- [CHANGELOG](../../CHANGELOG.md)
