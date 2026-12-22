# GuacWin - lanceur natif d'Apache Guacamole pour Windows

[English](README.en.md) | [日本語](../../README.md) | [简体中文](README.zh-CN.md) | [繁體中文](README.zh-TW.md) | [한국어](README.ko.md) | [Español](README.es.md) | **Français** | [Deutsch](README.de.md)

GuacWin fait tourner [Apache Guacamole](https://guacamole.apache.org/) directement sous Windows.
**Ni WSL ni Docker.** Il sert le `guacamole.war` officiel depuis un Tomcat natif Windows et
exécute le `guacd` officiel dans une petite appliance Alpine Linux sous QEMU.

- Distributions officielles uniquement : Guacamole 1.6.0, Tomcat 9, Temurin JRE 21, Alpine 3.25, QEMU, SDL3
- Trois éditions : installateur administrateur, installateur par utilisateur sans UAC, version portable
- `guacwin-autostart.exe` : une fenêtre dédiée au service Windows et au démarrage automatique
- Console d'administration sur 127.0.0.1:38180
- Installateurs en 8 langues, aucun emoji, éditeur **Hikaproj**, licence **MIT**

![Architecture](../../assets/diagrams/architecture.svg)

## Caractéristiques

| Élément | Détail |
| --- | --- |
| Configuration | Windows 10 1809 ou ultérieur, Windows 11, Server 2019+, IoT/Embedded/LTSC, 64 bits |
| Virtualisation | WHPX si disponible ; sinon QEMU bascule automatiquement sur TCG |
| Gestion | Démarrer, arrêter, redémarrer, état et journaux en direct, éditeur de connexions (RDP/VNC/SSH/Telnet/Kubernetes), propriétés Guacamole, éditeur XML Monaco |
| Démarrage automatique | Service automatique ou différé, ou après ouverture de session ; depuis l'interface, la console, le menu de la zone de notification ou l'installateur |
| Zone de notification | `guacwin-tray.exe`, Win32 pur, réenregistre l'icône après un redémarrage de l'Explorateur |
| Windows embarqué | Pas de `wmic` ; API Win32 en Go, `Get-CimInstance` en PowerShell ; trois solutions de secours pour les zip |
| Dépendances | Bibliothèque standard Go uniquement (sans cgo, sans DLL externe) |
| SSH temporaire dans l'invité | Désactivé par défaut ; la console l'active pour 15/30/60 minutes ou 3 heures avec un mot de passe unique, en loopback uniquement, et ajoute une connexion SSH Guacamole vers l'appliance |
| Diagnostic réseau | La console demande à l'appliance ses `ip addr`, routes et DNS et teste une cible depuis l'invité (10.0.2.2 est ce PC) |

## Les trois éditions

| | Installateur administrateur | Installateur par utilisateur | Portable |
| --- | --- | --- | --- |
| Fichier | `GuacWin-Setup-1.1.10.exe` | `GuacWin-Setup-User-1.1.10.exe` | `GuacWin-Portable-1.1.10.zip` |
| UAC | Requis | **Aucun** | **Aucun** |
| Programmes | `C:\Program Files\GuacWin` | `%LOCALAPPDATA%\Programs\GuacWin` | le dossier décompressé |
| Données | `%ProgramData%\GuacWin` | `%LOCALAPPDATA%\GuacWin` | `data\` dans le dossier |
| Registre | Entrée HKLM | HKCU seulement | Aucun |
| Démarrage auto | Service (auto ou différé) ou après session | Après session (Run de HKCU) | Après session depuis les réglages |
| Service Windows | Oui | Non | Non |
| Désinstallation | Menu Démarrer / Applications | Menu Démarrer / Applications (HKCU) | Supprimer le dossier |

## Démarrage rapide

### Installateur administrateur

1. Lancez `GuacWin-Setup-1.1.10.exe` et répondez Oui à l'UAC.
2. Choisissez la langue de l'installateur (8 langues) ; la licence suit ce choix.
3. Sur la page « Démarrage automatique et service Windows », choisissez le moment :
   conserver le réglage actuel, ne pas démarrer automatiquement, avant l'ouverture de
   session (service automatique ou différé), ou après l'ouverture de session avec un
   délai de 0/15/30/60/120 secondes ou celui que vous saisissez.
4. Cochez si besoin « Enregistrer et démarrer le service Windows après l'installation ».
5. L'installateur télécharge l'environnement (environ 250 Mo) puis se termine.

Le choix est aussi écrit dans `guacwin.json`, donc la console et `guacwin-autostart.exe`
affichent le même état. Une version plus ancienne est mise à jour sur place ; une version
égale ou plus récente est désinstallée puis réinstallée, en conservant `runtime\` et les réglages.

Installation silencieuse :

```
GuacWin-Setup-1.1.10.exe /S /AUTOSTART=service /START_SERVICE
GuacWin-Setup-User-1.1.10.exe /S /AUTOSTART=logon /AUTOSTART_DELAY=30
```

`/SKIP_RUNTIME`, `/CLEAN_RUNTIME` et `/REMOVE_DATA` sont aussi acceptés.

### Installateur par utilisateur (sans UAC)

1. Lancez `GuacWin-Setup-User-1.1.10.exe`. Aucun mot de passe administrateur, aucun UAC.
2. Les programmes vont dans `%LOCALAPPDATA%\Programs\GuacWin`, les données dans `%LOCALAPPDATA%\GuacWin`.
3. Seul le démarrage après ouverture de session est proposé ; le service Windows n'est pas utilisé.
4. Le désinstallateur supprime l'entrée HKCU et le dossier des programmes et demande
   s'il faut conserver les données.

### Portable

1. Décompressez `GuacWin-Portable-1.1.10.zip` où vous voulez, même sur une clé USB.
2. Lancez `GuacWin-Portable.exe` ou `guacwin-tray.exe`.
3. `data\`, `runtime\` et `logs\` sont créés dans le dossier. Ni droits d'administrateur
   ni registre.
4. La première fois, exécutez `scripts\fetch-runtime.ps1` ou suivez les indications de la console.

## Démarrage automatique et service Windows

`guacwin-autostart.exe` est la fenêtre dédiée (son manifeste demande les droits d'administrateur,
d'où l'UAC). Elle affiche l'enregistrement du service, son état et son type de démarrage, le
démarrage automatique actuel de Windows, la concordance avec les réglages et les fichiers utilisés.
Choisissez l'un des quatre moments et cliquez sur « Appliquer et enregistrer ». Les autres boutons
enregistrent, démarrent, arrêtent et suppriment le service, ou ouvrent la console. Toutes les
actions sont idempotentes : enregistrer un service déjà enregistré, ou arrêter un service déjà
arrêté, indique simplement l'état.

Elle s'ouvre depuis le menu Démarrer, depuis la page « Réglages » de la console ou depuis le
menu de la zone de notification.

| Mode | Mécanisme | Droits |
| --- | --- | --- |
| Ne pas démarrer | rien d'enregistré | - |
| Avant session (service) | Service `GuacWin`, `start=auto` | administrateur |
| Avant session (différé) | Service, `start=delayed-auto` | administrateur |
| Après session | Valeur Run de HKCU, `guacwin-tray.exe --autostart-delay N` | utilisateur |

## Console d'administration

Par défaut <http://127.0.0.1:38180/>. Pages : tableau de bord, connexions, propriétés Guacamole,
éditeur XML (Monaco), journaux en direct, réglages (avec le bouton de l'application de démarrage
automatique et les chemins) et À propos (version, éditeur Hikaproj, licence, composants).
Elle n'écoute qu'en boucle locale et exige un jeton de formulaire par exécution pour chaque changement.
Chaque connexion est une grande carte qui se replie d'un clic sur son en-tete
(avec des boutons tout ouvrir et tout fermer).

## Portee de la console

Trois modes, choisis dans les reglages, sur la page de l'installateur ou avec
`guacwin console-bind` : `loopback` (127.0.0.1 uniquement, en-tetes de proxy
ignores ; par defaut), `loopback_proxy` (127.0.0.1 uniquement, mais un proxy
inverse local peut envoyer `X-Forwarded-*` / `Forwarded`, par exemple Nginx,
Caddy, IIS, Cloudflare Tunnel ou Tailscale Serve) et `all` (0.0.0.0, accessible
depuis le reseau local ; les en-tetes Host et Origin ne sont pas compares). 0.0.0.0 n'est que
l'interface d'ecoute : la zone de notification, le service et les raccourcis
ouvrent toujours http://127.0.0.1:38180/. Le changement s'applique au prochain
demarrage (redemarrez le service s'il heberge la console).

## Windows embarqué

Pas de `wmic`. Les processus sont examinés avec les API Win32 (Go) et `Get-CimInstance` (PowerShell).
`fetch-runtime.ps1` fonctionne avec PowerShell 3.0 ou ultérieur : il essaie `Expand-Archive`, puis
`ZipFile`, puis `Shell.Application` ; il active TLS 1.2 (et 1.3 si disponible) ; il accepte un proxy
(`-Proxy`) et un cache hors ligne (`runtime\cache\downloads`, `-Offline`). Les chemins contenant des
espaces ou des caractères japonais sont mis entre guillemets selon `CommandLineToArgvW` et couverts
par des tests unitaires. Un échec de la règle de pare-feu n'arrête jamais l'installation.

## Licence

GuacWin est distribué sous **MIT License**, `Copyright (c) 2026 Hikaproj`
(voir [LICENSE](../../LICENSE)). Les logiciels tiers utilisés à l'exécution conservent leur propre
licence ; versions, licences, adresses de téléchargement et disponibilité du code source sont
indiquées dans [THIRD-PARTY-NOTICES.md](../../THIRD-PARTY-NOTICES.md).

## Pour aller plus loin

- [日本語 README](../../README.md)
- [Wiki](https://github.com/hikaproj/guacamole-windows/wiki)
- [CHANGELOG](../../CHANGELOG.md)
