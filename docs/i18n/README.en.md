# GuacWin - native Apache Guacamole runner for Windows

**English** | [日本語](../../README.md) | [简体中文](README.zh-CN.md) | [繁體中文](README.zh-TW.md) | [한국어](README.ko.md) | [Español](README.es.md) | [Français](README.fr.md) | [Deutsch](README.de.md)

GuacWin runs [Apache Guacamole](https://guacamole.apache.org/) directly on Windows.
**No WSL, no Docker.** It serves the official `guacamole.war` from a native Windows
Tomcat and runs the official `guacd` inside a small Alpine Linux appliance under QEMU.

- Official distributions only: Guacamole 1.6.0, Tomcat 9, Temurin JRE 21, Alpine 3.25, QEMU, SDL3
- Three editions: administrator installer, per-user installer without UAC, portable zip
- `guacwin-autostart.exe`: a small Win32 program that manages the Windows service and the automatic start
- Web management console on 127.0.0.1:38180
- Installers in 8 languages, no emoji anywhere, publisher **Hikaproj**, license **MIT**

![Architecture](../../assets/diagrams/architecture.svg)

## Features

| Item | Detail |
| --- | --- |
| Host requirements | Windows 10 1809 or later, Windows 11, Server 2019+, IoT/Embedded/LTSC, 64 bit |
| Virtualisation | WHPX when available, otherwise QEMU falls back to TCG automatically |
| Management | Start, stop, restart, live state and logs, connection editor (RDP/VNC/SSH/Telnet/Kubernetes), Guacamole properties, Monaco XML editor |
| Automatic start | Four modes, from the GUI, the console, the tray menu or the installer page |
| Tray | `guacwin-tray.exe`, pure Win32, re-registers itself after an Explorer restart |
| Embedded Windows | No `wmic`; Win32 process APIs and PowerShell `Get-CimInstance`; three zip fallbacks |
| Dependencies | Go standard library only (no cgo, no external DLL) |
| Temporary guest SSH | Off by default; the console switches it on for 15/30/60 minutes or 3 hours with a one-time password, on loopback only, and adds a Guacamole SSH connection to the appliance |
| Network diagnosis | The console asks the appliance for its `ip addr`, routes and DNS and tests a target from inside the guest (10.0.2.2 is this PC) |

## The three editions

| | Administrator installer | Per-user installer | Portable |
| --- | --- | --- | --- |
| File | `GuacWin-Setup-1.1.10.exe` | `GuacWin-Setup-User-1.1.10.exe` | `GuacWin-Portable-1.1.10.zip` |
| UAC | Required | **None** | **None** |
| Program folder | `C:\Program Files\GuacWin` | `%LOCALAPPDATA%\Programs\GuacWin` | the unzipped folder |
| Data folder | `%ProgramData%\GuacWin` | `%LOCALAPPDATA%\GuacWin` | `data\` in the folder |
| Registry | HKLM uninstall entry | HKCU only | none |
| Automatic start | Service (automatic or delayed), or logon entry | Logon entry (HKCU Run) | Logon entry from the settings page |
| Windows service | Yes | No | No |
| Uninstall | Start menu / Apps | Start menu / Apps (HKCU) | delete the folder |

## Quick start

### Administrator installer

1. Run `GuacWin-Setup-1.1.10.exe` and answer the UAC prompt with Yes.
2. Pick the installer language (8 languages); the license page follows it.
3. On the "Automatic start and Windows service" page choose the timing:
   keep the current setting, do not start automatically, before logon
   (service, automatic or delayed), or after logon with a delay of
   0/15/30/60/120 seconds or any number you type.
4. Optionally tick "Register and start the Windows service after installation".
5. The installer downloads the runtime (about 250 MB) and finishes.

The choice is written to `guacwin.json` as well, so the console and
`guacwin-autostart.exe` show the same state. Upgrades replace an older version in
place; an equal or newer version is uninstalled and installed again, keeping
`runtime\` and the settings.

Silent install:

```
GuacWin-Setup-1.1.10.exe /S /AUTOSTART=service /START_SERVICE
GuacWin-Setup-User-1.1.10.exe /S /AUTOSTART=logon /AUTOSTART_DELAY=30
```

`/SKIP_RUNTIME`, `/CLEAN_RUNTIME` and `/REMOVE_DATA` are also accepted.

### Per-user installer (no UAC)

1. Run `GuacWin-Setup-User-1.1.10.exe`. No administrator password, no UAC.
2. Programs go to `%LOCALAPPDATA%\Programs\GuacWin`, data to `%LOCALAPPDATA%\GuacWin`.
3. Only the logon entry is offered; the Windows service is not used.
4. The uninstaller removes the HKCU entry and the program folder and asks whether
   to keep the data folder.

### Portable

1. Unzip `GuacWin-Portable-1.1.10.zip` anywhere, including a USB stick.
2. Run `GuacWin-Portable.exe` or `guacwin-tray.exe`.
3. `data\`, `runtime\` and `logs\` are created inside the folder. No admin rights,
   no registry.
4. Fetch the runtime with `scripts\fetch-runtime.ps1` or from the console.

## Automatic start and the Windows service

`guacwin-autostart.exe` is the dedicated window (it asks for administrator rights
in its manifest). It shows the service registration, its state and start type, the
current OS automatic start, whether the settings agree, and the files in use.
Choose one of the four timings and press **Apply and save**. The other buttons
register, start, stop and remove the service, and open the management console.
Every action is idempotent: pressing "register" on a registered service, or
"stop" on a stopped one, reports the state instead of failing.

Open it from the Start menu, from the console's Settings page
("Open the auto-start and service settings app"), or from the tray menu.

| Mode | Mechanism | Rights |
| --- | --- | --- |
| None | nothing registered | - |
| Before logon (service) | Windows service `GuacWin`, `start=auto` | administrator |
| Before logon (delayed service) | Windows service, `start=delayed-auto` | administrator |
| After logon | HKCU Run value, `guacwin-tray.exe --autostart-delay N` | user |

## Management console

<http://127.0.0.1:38180/> by default. Screens: dashboard, connections, Guacamole
settings, XML editor (Monaco), live logs, settings (including the auto-start app
button and paths), and About (version, publisher Hikaproj, license, components).
It listens on loopback only and requires a per-run form token for every change.
Each connection is a large card that folds away with one click on its header
(there are all-open and all-closed buttons).

## Console exposure

Three modes, chosen in the settings page, the installer page or `guacwin console-bind`:
`loopback` (127.0.0.1 only, proxy headers ignored; default), `loopback_proxy`
(127.0.0.1 only, but a local reverse proxy may pass `X-Forwarded-*` / `Forwarded`,
so an HTTPS terminating proxy such as Nginx, Caddy, IIS, Cloudflare Tunnel or
Tailscale Serve works), and `all` (0.0.0.0, reachable from the LAN; the browser's
the Host and Origin headers are not compared). 0.0.0.0 is a listen address only: the tray, the
service and the shortcuts always open http://127.0.0.1:38180/. A mode change
applies at the next start (restart the service when it runs the console).

## Embedded Windows

No `wmic`. Processes are inspected with Win32 APIs (Go) and `Get-CimInstance`
(PowerShell). `fetch-runtime.ps1` works on PowerShell 3.0 or later: it falls back
from `Expand-Archive` to `ZipFile` and then to `Shell.Application`, sets TLS 1.2
(and 1.3 when available), and supports a proxy (`-Proxy`) and an offline cache
(`runtime\cache\downloads`, `-Offline`). Paths with spaces or Japanese characters
are quoted with the `CommandLineToArgvW` rules and covered by unit tests. A failed
firewall rule never stops an installation.

## License

GuacWin is released under the **MIT License**, `Copyright (c) 2026 Hikaproj`
(see [LICENSE](../../LICENSE)). Third-party software used at run time keeps its own
license; versions, licenses, download locations and source availability are listed
in [THIRD-PARTY-NOTICES.md](../../THIRD-PARTY-NOTICES.md).

## More

- [日本語 README](../../README.md)
- [Wiki](https://github.com/hikaproj/guacamole-windows/wiki)
- [CHANGELOG](../../CHANGELOG.md)
