# GuacWin - Windows 原生 Apache Guacamole 執行器

[English](README.en.md) | [日本語](../../README.md) | [简体中文](README.zh-CN.md) | **繁體中文** | [한국어](README.ko.md) | [Español](README.es.md) | [Français](README.fr.md) | [Deutsch](README.de.md)

GuacWin 讓 [Apache Guacamole](https://guacamole.apache.org/) 直接在 Windows 上執行。
**不需要 WSL，也不需要 Docker。** 它以 Windows 原生的 Tomcat 提供官方 `guacamole.war`，
並在 QEMU 裡的小型 Alpine Linux 裝置中執行官方 `guacd`。

- 只使用官方發行版：Guacamole 1.6.0、Tomcat 9、Temurin JRE 21、Alpine 3.25、QEMU、SDL3
- 三種安裝方式：系統管理員安裝程式、免 UAC 的目前使用者安裝程式、可攜版
- `guacwin-autostart.exe`：在一個視窗中管理 Windows 服務與自動啟動
- 管理主控台：127.0.0.1:38180
- 安裝程式支援 8 種語言，全專案不使用表情符號，發行者 **Hikaproj**，授權 **MIT**

![架構](../../assets/diagrams/architecture.svg)

## 特色

| 項目 | 內容 |
| --- | --- |
| 系統需求 | Windows 10 1809 以上、Windows 11、Server 2019+、IoT/Embedded/LTSC（64 位元） |
| 虛擬化 | 有 WHPX 時使用；無法啟動時 QEMU 自動切換為 TCG |
| 管理 | 啟動、停止、重新啟動、即時狀態與日誌、連線編輯（RDP/VNC/SSH/Telnet/Kubernetes）、Guacamole 設定、Monaco XML 編輯器 |
| 自動啟動 | 服務自動 / 服務延遲自動 / 登入後，可從圖形介面、主控台、系統匣選單或安裝頁面設定 |
| 系統匣 | `guacwin-tray.exe`，純 Win32，檔案總管重新啟動後會自動重新註冊圖示 |
| 嵌入式 Windows | 不使用 `wmic`；Go 使用 Win32 API，PowerShell 使用 `Get-CimInstance`；zip 解壓縮有三段備援 |
| 相依性 | 僅 Go 標準函式庫（無 cgo、無外部 DLL） |
| 臨時來賓 SSH | 預設關閉；主控台可用一次性密碼開啟 15/30/60 分鐘或 3 小時，僅監聽回環，並在 Guacamole 中加入指向該設備的 SSH 連線 |
| 網路診斷 | 主控台讀取設備的 `ip addr`、路由與 DNS，並從來賓內部測試目標位址（10.0.2.2 是本機） |

## 三種版本

| | 系統管理員安裝程式 | 目前使用者安裝程式 | 可攜版 |
| --- | --- | --- | --- |
| 檔案 | `GuacWin-Setup-1.1.10.exe` | `GuacWin-Setup-User-1.1.10.exe` | `GuacWin-Portable-1.1.10.zip` |
| UAC | 需要 | **完全不需要** | **不需要** |
| 程式位置 | `C:\Program Files\GuacWin` | `%LOCALAPPDATA%\Programs\GuacWin` | 解壓縮後的資料夾 |
| 資料與設定 | `%ProgramData%\GuacWin` | `%LOCALAPPDATA%\GuacWin` | 資料夾內的 `data\` |
| 登錄檔 | HKLM 解除安裝資訊 | 僅 HKCU | 不寫入 |
| 自動啟動 | 服務（自動/延遲）或登入後 | 登入後（HKCU Run） | 設定頁面的登入後 |
| Windows 服務 | 可註冊 | 不使用 | 不使用 |
| 解除安裝 | 開始功能表 / 應用程式 | 開始功能表 / 應用程式（HKCU） | 刪除資料夾 |

## 快速開始

### 系統管理員安裝程式

1. 執行 `GuacWin-Setup-1.1.10.exe`，在 UAC 提示中選「是」。
2. 選擇安裝語言（8 種），授權頁面也會跟著切換。
3. 在「自動啟動與 Windows 服務」頁面選擇啟動時機：保持目前設定、不自動啟動、
   登入前（服務自動或延遲自動）、登入後（延遲 0/15/30/60/120 秒或任意秒數）。
4. 如有需要，勾選「安裝後註冊並啟動 Windows 服務」。
5. 安裝程式會下載執行環境（約 250 MB），完成後即可使用。

選擇的內容也會寫入 `guacwin.json`，因此主控台與 `guacwin-autostart.exe` 顯示的狀態一致。
升級時，舊版本會原地覆寫；相同或更新版本會先解除安裝再安裝，`runtime\` 與設定會保留。

靜默安裝：

```
GuacWin-Setup-1.1.10.exe /S /AUTOSTART=service /START_SERVICE
GuacWin-Setup-User-1.1.10.exe /S /AUTOSTART=logon /AUTOSTART_DELAY=30
```

也支援 `/SKIP_RUNTIME`、`/CLEAN_RUNTIME`、`/REMOVE_DATA`。

### 目前使用者安裝程式（免 UAC）

1. 執行 `GuacWin-Setup-User-1.1.10.exe`，不需要系統管理員密碼，也不會出現 UAC。
2. 程式安裝到 `%LOCALAPPDATA%\Programs\GuacWin`，資料保存在 `%LOCALAPPDATA%\GuacWin`。
3. 只能選擇「登入後」自動啟動，不註冊 Windows 服務。
4. 解除安裝時會刪除 HKCU 登錄資訊與程式資料夾，並詢問是否保留資料資料夾。

### 可攜版

1. 將 `GuacWin-Portable-1.1.10.zip` 解壓縮到任意資料夾（USB 隨身碟也可以）。
2. 執行 `GuacWin-Portable.exe` 或 `guacwin-tray.exe`。
3. 會在資料夾內建立 `data\`、`runtime\`、`logs\`，不需要系統管理員權限，也不寫登錄檔。
4. 首次執行可用 `scripts\fetch-runtime.ps1` 或依主控台提示取得執行環境。

## 自動啟動與 Windows 服務

`guacwin-autostart.exe` 是專用視窗（資訊清單要求系統管理員權限，因此會顯示 UAC）。
視窗顯示服務的註冊狀態、執行狀態與啟動類型、目前的自動啟動方式、設定是否一致，
以及正在使用的檔案。選擇四種時機之一後按「套用並儲存」。其他按鈕可以註冊、啟動、
停止、解除服務，或開啟管理主控台。所有操作都是冪等的：對已註冊的服務再按「註冊」，
或對已停止的服務按「停止」，只會顯示目前狀態，不會發生錯誤。

可從開始功能表、主控台的「設定」頁面，或系統匣右鍵選單開啟它。

| 模式 | 機制 | 權限 |
| --- | --- | --- |
| 不自動啟動 | 不註冊任何內容 | - |
| 登入前（服務） | Windows 服務 `GuacWin`，`start=auto` | 系統管理員 |
| 登入前（延遲服務） | Windows 服務，`start=delayed-auto` | 系統管理員 |
| 登入後 | HKCU Run 值 `guacwin-tray.exe --autostart-delay N` | 使用者 |

## 管理主控台

預設位址 <http://127.0.0.1:38180/>。頁面包括：儀表板、連線、Guacamole 設定、
XML 編輯器（Monaco）、即時日誌、設定（含自動啟動應用程式按鈕與路徑）、關於
（版本、發行者 Hikaproj、授權、元件）。只監聽本機，每次變更都需要本次執行的表單權杖。每個連線都是大卡片，點擊標題列即可折疊
（另有全部展開和全部摺疊按鈕）。

## 管理主控台公開範圍

可在設定頁面、安裝程式頁面或 `guacwin console-bind` 中選擇三種模式：
`loopback`（僅 127.0.0.1，忽略代理標頭，預設值）、`loopback_proxy`（僅 127.0.0.1，
但允許本機的反向代理傳遞 `X-Forwarded-*` / `Forwarded`，例如 Nginx、Caddy、IIS、
Cloudflare Tunnel、Tailscale Serve）以及 `all`（0.0.0.0，區域網路內可存取，不比較 Host 與
Origin）。0.0.0.0 只是監聽介面，系統匣、服務與捷徑一律開啟
http://127.0.0.1:38180/。變更在下次啟動時生效（如果服務正在執行主控台，請重新啟動服務）。

## 嵌入式 Windows

不使用 `wmic`。Go 使用 Win32 API、PowerShell 使用 `Get-CimInstance` 查看處理程序。
`fetch-runtime.ps1` 支援 PowerShell 3.0 以上：zip 解壓縮依序嘗試 `Expand-Archive`、
`ZipFile`、`Shell.Application`；明確啟用 TLS 1.2（可用時 1.3）；支援 Proxy（`-Proxy`）
與離線快取（`runtime\cache\downloads`、`-Offline`）。含空白或日文的路徑依
`CommandLineToArgvW` 規則加引號，並有單元測試。防火牆規則新增失敗不會中斷安裝。

## 授權

GuacWin 本體以 **MIT License**（`Copyright (c) 2026 Hikaproj`）發布，見
[LICENSE](../../LICENSE)。執行時使用的第三方軟體依各自的授權，版本、授權、
下載位址與原始碼取得方式見 [THIRD-PARTY-NOTICES.md](../../THIRD-PARTY-NOTICES.md)。

## 更多

- [日本語 README](../../README.md)
- [Wiki](https://github.com/hikaproj/guacamole-windows/wiki)
- [CHANGELOG](../../CHANGELOG.md)
