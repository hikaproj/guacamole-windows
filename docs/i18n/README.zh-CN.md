# GuacWin - Windows 原生 Apache Guacamole 运行器

[English](README.en.md) | [日本語](../../README.md) | **简体中文** | [繁體中文](README.zh-TW.md) | [한국어](README.ko.md) | [Español](README.es.md) | [Français](README.fr.md) | [Deutsch](README.de.md)

GuacWin 让 [Apache Guacamole](https://guacamole.apache.org/) 直接在 Windows 上运行。
**不需要 WSL，也不需要 Docker。** 它用 Windows 原生的 Tomcat 提供官方 `guacamole.war`，
并在 QEMU 里的小型 Alpine Linux 设备中运行官方 `guacd`。

- 只使用官方发行版：Guacamole 1.6.0、Tomcat 9、Temurin JRE 21、Alpine 3.25、QEMU、SDL3
- 三种安装方式：管理员安装程序、无需 UAC 的当前用户安装程序、便携版
- `guacwin-autostart.exe`：在一个窗口里管理 Windows 服务和自动启动
- 管理控制台：127.0.0.1:38180
- 安装程序支持 8 种语言，全项目不使用表情符号，发布者 **Hikaproj**，许可证 **MIT**

![架构](../../assets/diagrams/architecture.svg)

## 特点

| 项目 | 内容 |
| --- | --- |
| 系统要求 | Windows 10 1809 及以上、Windows 11、Server 2019+、IoT/Embedded/LTSC（64 位） |
| 虚拟化 | 有 WHPX 时使用；无法启动时 QEMU 自动切换到 TCG |
| 管理 | 启动、停止、重启、实时状态与日志、连接编辑（RDP/VNC/SSH/Telnet/Kubernetes）、Guacamole 设置、Monaco XML 编辑器 |
| 自动启动 | 服务自动 / 服务延迟自动 / 登录后，可在图形界面、控制台、托盘菜单或安装页面设置 |
| 托盘 | `guacwin-tray.exe`，纯 Win32，资源管理器重启后会自动重新注册图标 |
| 嵌入式 Windows | 不使用 `wmic`；Go 使用 Win32 API，PowerShell 使用 `Get-CimInstance`；zip 解压有三级回退 |
| 依赖 | 仅 Go 标准库（无 cgo、无外部 DLL） |
| 临时来宾 SSH | 默认关闭；控制台可用一次性密码开启 15/30/60 分钟或 3 小时，仅监听回环，并在 Guacamole 中添加指向该设备的 SSH 连接 |
| 网络诊断 | 控制台读取设备的 `ip addr`、路由和 DNS，并从来宾内部测试目标地址（10.0.2.2 是本机） |

## 三种版本

| | 管理员安装程序 | 当前用户安装程序 | 便携版 |
| --- | --- | --- | --- |
| 文件 | `GuacWin-Setup-1.1.10.exe` | `GuacWin-Setup-User-1.1.10.exe` | `GuacWin-Portable-1.1.10.zip` |
| UAC | 需要 | **完全不需要** | **不需要** |
| 程序位置 | `C:\Program Files\GuacWin` | `%LOCALAPPDATA%\Programs\GuacWin` | 解压后的文件夹 |
| 数据和设置 | `%ProgramData%\GuacWin` | `%LOCALAPPDATA%\GuacWin` | 文件夹内的 `data\` |
| 注册表 | HKLM 卸载信息 | 仅 HKCU | 不写入 |
| 自动启动 | 服务（自动/延迟）或登录后 | 登录后（HKCU Run） | 设置页面里的登录后 |
| Windows 服务 | 可以注册 | 不使用 | 不使用 |
| 卸载 | 开始菜单 / 应用 | 开始菜单 / 应用（HKCU） | 删除文件夹 |

## 快速开始

### 管理员安装程序

1. 运行 `GuacWin-Setup-1.1.10.exe`，在 UAC 提示中选“是”。
2. 选择安装语言（8 种），许可证页面也会随之切换。
3. 在“自动启动与 Windows 服务”页面选择启动时机：保持当前设置、不自动启动、
   登录前（服务自动或延迟自动）、登录后（延迟 0/15/30/60/120 秒或任意秒数）。
4. 如有需要，勾选“安装后注册并启动 Windows 服务”。
5. 安装程序会下载运行环境（约 250 MB），完成后即可使用。

选择的内容同时写入 `guacwin.json`，因此控制台和 `guacwin-autostart.exe` 显示的状态一致。
升级时，旧版本会原地覆盖；相同或更新版本会先卸载再安装，`runtime\` 和设置会保留。

静默安装：

```
GuacWin-Setup-1.1.10.exe /S /AUTOSTART=service /START_SERVICE
GuacWin-Setup-User-1.1.10.exe /S /AUTOSTART=logon /AUTOSTART_DELAY=30
```

还支持 `/SKIP_RUNTIME`、`/CLEAN_RUNTIME`、`/REMOVE_DATA`。

### 当前用户安装程序（无 UAC）

1. 运行 `GuacWin-Setup-User-1.1.10.exe`，不需要管理员密码，也不会出现 UAC。
2. 程序安装到 `%LOCALAPPDATA%\Programs\GuacWin`，数据保存在 `%LOCALAPPDATA%\GuacWin`。
3. 只能选择“登录后”自动启动，不注册 Windows 服务。
4. 卸载时会删除 HKCU 注册信息和程序文件夹，并询问是否保留数据文件夹。

### 便携版

1. 将 `GuacWin-Portable-1.1.10.zip` 解压到任意文件夹（U 盘也可以）。
2. 运行 `GuacWin-Portable.exe` 或 `guacwin-tray.exe`。
3. 会在文件夹内创建 `data\`、`runtime\`、`logs\`，不需要管理员权限，也不写注册表。
4. 首次运行可用 `scripts\fetch-runtime.ps1` 或按控制台提示获取运行环境。

## 自动启动与 Windows 服务

`guacwin-autostart.exe` 是专用窗口（清单中要求管理员权限，因此会显示 UAC）。
窗口显示服务的注册状态、运行状态和启动类型、当前的自动启动方式、设置是否一致，
以及正在使用的文件。选择四种时机之一后按“应用并保存”。其他按钮可以注册、启动、
停止、解除服务，或打开管理控制台。所有操作都是幂等的：对已注册的服务再点“注册”，
或对已停止的服务点“停止”，只会显示当前状态，不会报错。

可以从开始菜单、控制台的“设置”页面，或托盘右键菜单打开它。

| 模式 | 机制 | 权限 |
| --- | --- | --- |
| 不自动启动 | 不注册任何内容 | - |
| 登录前（服务） | Windows 服务 `GuacWin`，`start=auto` | 管理员 |
| 登录前（延迟服务） | Windows 服务，`start=delayed-auto` | 管理员 |
| 登录后 | HKCU Run 值 `guacwin-tray.exe --autostart-delay N` | 用户 |

## 管理控制台

默认地址 <http://127.0.0.1:38180/>。页面包括：仪表板、连接、Guacamole 设置、
XML 编辑器（Monaco）、实时日志、设置（含自动启动应用按钮和路径）、关于
（版本、发布者 Hikaproj、许可证、组件）。只监听本机，每次更改都需要本次运行的表单令牌。每个连接都是大卡片，点击标题栏即可折叠
（另有全部展开和全部折叠按钮）。

## 管理控制台公开范围

可在设置页面、安装程序页面或 `guacwin console-bind` 中选择三种模式：
`loopback`（仅 127.0.0.1，忽略代理标头，默认值）、`loopback_proxy`（仅 127.0.0.1，
但允许本机的反向代理传递 `X-Forwarded-*` / `Forwarded`，例如 Nginx、Caddy、IIS、
Cloudflare Tunnel、Tailscale Serve）以及 `all`（0.0.0.0，局域网内可访问，不比较 Host 与
Origin）。0.0.0.0 只是监听接口，托盘、服务和快捷方式始终打开
http://127.0.0.1:38180/。更改在下次启动时生效（如果服务正在运行控制台，请重启服务）。

## 嵌入式 Windows

不使用 `wmic`。Go 用 Win32 API、PowerShell 用 `Get-CimInstance` 查看进程。
`fetch-runtime.ps1` 支持 PowerShell 3.0 及以上：zip 解压依次尝试 `Expand-Archive`、
`ZipFile`、`Shell.Application`；显式启用 TLS 1.2（可用时 1.3）；支持代理（`-Proxy`）
和离线缓存（`runtime\cache\downloads`、`-Offline`）。包含空格或日文的路径按
`CommandLineToArgvW` 规则加引号，并有单元测试。防火墙规则添加失败不会中断安装。

## 许可证

GuacWin 本体以 **MIT License**（`Copyright (c) 2026 Hikaproj`）发布，见
[LICENSE](../../LICENSE)。运行时使用的第三方软件遵循各自的许可证，版本、许可证、
下载地址和源码获取方式见 [THIRD-PARTY-NOTICES.md](../../THIRD-PARTY-NOTICES.md)。

## 更多

- [日本語 README](../../README.md)
- [Wiki](https://github.com/hikaproj/guacamole-windows/wiki)
- [CHANGELOG](../../CHANGELOG.md)
