# GuacWin - ejecutor nativo de Apache Guacamole para Windows

[English](README.en.md) | [日本語](../../README.md) | [简体中文](README.zh-CN.md) | [繁體中文](README.zh-TW.md) | [한국어](README.ko.md) | **Español** | [Français](README.fr.md) | [Deutsch](README.de.md)

GuacWin ejecuta [Apache Guacamole](https://guacamole.apache.org/) directamente en Windows.
**Sin WSL y sin Docker.** Sirve el `guacamole.war` oficial desde un Tomcat nativo de Windows
y ejecuta el `guacd` oficial dentro de un pequeño dispositivo Alpine Linux con QEMU.

- Solo distribuciones oficiales: Guacamole 1.6.0, Tomcat 9, Temurin JRE 21, Alpine 3.25, QEMU, SDL3
- Tres ediciones: instalador de administrador, instalador por usuario sin UAC y versión portátil
- `guacwin-autostart.exe`: una ventana dedicada para el servicio de Windows y el inicio automático
- Consola de administración en 127.0.0.1:38180
- Instaladores en 8 idiomas, sin emojis, editor **Hikaproj**, licencia **MIT**

![Arquitectura](../../assets/diagrams/architecture.svg)

## Características

| Elemento | Detalle |
| --- | --- |
| Requisitos | Windows 10 1809 o posterior, Windows 11, Server 2019+, IoT/Embedded/LTSC, 64 bits |
| Virtualización | WHPX si está disponible; si no arranca, QEMU pasa a TCG automáticamente |
| Gestión | Iniciar, detener, reiniciar, estado y registro en vivo, editor de conexiones (RDP/VNC/SSH/Telnet/Kubernetes), propiedades de Guacamole, editor XML Monaco |
| Inicio automático | Servicio automático o diferido, o tras el inicio de sesión; desde la GUI, la consola, el menú de la bandeja o el instalador |
| Bandeja | `guacwin-tray.exe`, Win32 puro, vuelve a registrar el icono si se reinicia el Explorador |
| Windows integrado | Sin `wmic`; API Win32 en Go y `Get-CimInstance` en PowerShell; tres alternativas para descomprimir |
| Dependencias | Solo la biblioteca estándar de Go (sin cgo, sin DLL externas) |
| SSH temporal en la invitada | Desactivado por defecto; la consola lo activa durante 15/30/60 minutos o 3 horas con una contraseña de un solo uso, solo en loopback, y agrega una conexión SSH de Guacamole al appliance |
| Diagnóstico de red | La consola pide al appliance sus `ip addr`, rutas y DNS y prueba un destino desde la invitada (10.0.2.2 es este PC) |

## Las tres ediciones

| | Instalador de administrador | Instalador por usuario | Portátil |
| --- | --- | --- | --- |
| Archivo | `GuacWin-Setup-1.1.10.exe` | `GuacWin-Setup-User-1.1.10.exe` | `GuacWin-Portable-1.1.10.zip` |
| UAC | Necesario | **Ninguno** | **Ninguno** |
| Programa | `C:\Program Files\GuacWin` | `%LOCALAPPDATA%\Programs\GuacWin` | la carpeta descomprimida |
| Datos | `%ProgramData%\GuacWin` | `%LOCALAPPDATA%\GuacWin` | `data\` en la carpeta |
| Registro | Entrada HKLM | Solo HKCU | Ninguno |
| Inicio automático | Servicio (automático o diferido) o tras iniciar sesión | Tras iniciar sesión (Run de HKCU) | Tras iniciar sesión desde la configuración |
| Servicio de Windows | Sí | No | No |
| Desinstalación | Menú Inicio / Aplicaciones | Menú Inicio / Aplicaciones (HKCU) | Borrar la carpeta |

## Inicio rápido

### Instalador de administrador

1. Ejecute `GuacWin-Setup-1.1.10.exe` y responda Sí al UAC.
2. Elija el idioma del instalador (8 idiomas); la licencia sigue esa elección.
3. En la página "Inicio automático y servicio de Windows" elija el momento:
   mantener la configuración actual, no iniciar automáticamente, antes de iniciar
   sesión (servicio automático o diferido) o después de iniciar sesión con un retraso
   de 0/15/30/60/120 segundos o el que escriba.
4. Opcionalmente marque "Registrar e iniciar el servicio de Windows después de la instalación".
5. El instalador descarga el entorno (unos 250 MB) y termina.

La elección también se guarda en `guacwin.json`, de modo que la consola y
`guacwin-autostart.exe` muestran el mismo estado. Una versión anterior se actualiza en el
mismo lugar; una igual o más reciente se desinstala y se instala de nuevo, conservando
`runtime\` y la configuración.

Instalación silenciosa:

```
GuacWin-Setup-1.1.10.exe /S /AUTOSTART=service /START_SERVICE
GuacWin-Setup-User-1.1.10.exe /S /AUTOSTART=logon /AUTOSTART_DELAY=30
```

También se aceptan `/SKIP_RUNTIME`, `/CLEAN_RUNTIME` y `/REMOVE_DATA`.

### Instalador por usuario (sin UAC)

1. Ejecute `GuacWin-Setup-User-1.1.10.exe`. Sin contraseña de administrador y sin UAC.
2. El programa va a `%LOCALAPPDATA%\Programs\GuacWin` y los datos a `%LOCALAPPDATA%\GuacWin`.
3. Solo se ofrece el inicio tras iniciar sesión; no se usa el servicio de Windows.
4. El desinstalador borra la entrada HKCU y la carpeta del programa y pregunta si conservar los datos.

### Portátil

1. Descomprima `GuacWin-Portable-1.1.10.zip` donde quiera, incluso en un USB.
2. Ejecute `GuacWin-Portable.exe` o `guacwin-tray.exe`.
3. Se crean `data\`, `runtime\` y `logs\` dentro de la carpeta. Sin permisos de administrador
   y sin registro.
4. La primera vez, ejecute `scripts\fetch-runtime.ps1` o siga las indicaciones de la consola.

## Inicio automático y servicio de Windows

`guacwin-autostart.exe` es la ventana dedicada (pide permisos de administrador en su manifiesto,
por eso aparece el UAC). Muestra el registro del servicio, su estado y tipo de inicio, el inicio
automático actual del sistema, si la configuración coincide y los archivos en uso. Elija uno de
los cuatro momentos y pulse "Aplicar y guardar". Los demás botones registran, inician, detienen y
eliminan el servicio, o abren la consola. Todas las acciones se pueden repetir sin error: registrar
un servicio ya registrado, o detener uno ya detenido, solo informa del estado.

Se abre desde el menú Inicio, desde la página "Configuración" de la consola o desde el menú de la bandeja.

| Modo | Mecanismo | Permisos |
| --- | --- | --- |
| No iniciar | nada registrado | - |
| Antes de iniciar sesión (servicio) | Servicio `GuacWin`, `start=auto` | administrador |
| Antes de iniciar sesión (diferido) | Servicio, `start=delayed-auto` | administrador |
| Tras iniciar sesión | Valor Run de HKCU, `guacwin-tray.exe --autostart-delay N` | usuario |

## Consola de administración

Por defecto <http://127.0.0.1:38180/>. Pantallas: panel, conexiones, propiedades de Guacamole,
editor XML (Monaco), registro en vivo, configuración (con el botón de la aplicación de inicio
automático y las rutas) y Acerca de (versión, editor Hikaproj, licencia, componentes). Solo escucha
en loopback y exige un token de formulario por ejecución para cada cambio.
Cada conexión es una tarjeta grande que se pliega con un clic en su cabecera
(hay botones para abrir o cerrar todas).

## Alcance de la consola

Tres modos, elegidos en la pagina de ajustes, en la pagina del instalador o con
`guacwin console-bind`: `loopback` (solo 127.0.0.1, las cabeceras de proxy se ignoran;
predeterminado), `loopback_proxy` (solo 127.0.0.1, pero un proxy inverso local
puede enviar `X-Forwarded-*` / `Forwarded`, por ejemplo Nginx, Caddy, IIS,
Cloudflare Tunnel o Tailscale Serve) y `all` (0.0.0.0, accesible desde la LAN;
las cabeceras Host y Origin no se comparan). 0.0.0.0 es solo la interfaz de escucha: la
bandeja, el servicio y los accesos directos siempre abren http://127.0.0.1:38180/.
El cambio se aplica en el siguiente inicio (reinicie el servicio si ejecuta la
consola).

## Windows integrado

Sin `wmic`. Los procesos se consultan con API Win32 (Go) y `Get-CimInstance` (PowerShell).
`fetch-runtime.ps1` funciona con PowerShell 3.0 o posterior: intenta `Expand-Archive`, luego
`ZipFile` y luego `Shell.Application`; activa TLS 1.2 (y 1.3 si existe); admite proxy (`-Proxy`)
y caché sin conexión (`runtime\cache\downloads`, `-Offline`). Las rutas con espacios o caracteres
japoneses se citan con las reglas de `CommandLineToArgvW` y están cubiertas por pruebas unitarias.
Un fallo al añadir la regla de firewall nunca detiene la instalación.

## Licencia

GuacWin se distribuye con la **MIT License**, `Copyright (c) 2026 Hikaproj`
(vea [LICENSE](../../LICENSE)). El software de terceros usado en ejecución conserva su propia
licencia; las versiones, licencias, direcciones de descarga y disponibilidad del código fuente
están en [THIRD-PARTY-NOTICES.md](../../THIRD-PARTY-NOTICES.md).

## Más

- [日本語 README](../../README.md)
- [Wiki](https://github.com/hikaproj/guacamole-windows/wiki)
- [CHANGELOG](../../CHANGELOG.md)
