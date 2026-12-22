# Installation Guide

## 前提条件

- Windows 10 ビルド 1809 以降、または Windows 11 (64 bit)
- 空きディスク 約 700 MB
- インターネット接続 (初回の実行環境取得)
- インストーラ版のみ: 管理者権限

WSL、Docker、Hyper-V の機能追加は不要です。

## 方法 1: 管理者用インストーラ (GuacWin-Setup-1.1.10.exe)

1. `GuacWin-Setup-1.1.10.exe` を実行します。
   SmartScreen の警告が出た場合は「詳細情報」から「実行」を選びます
   (署名がないため。ビルド元が不明な場合は実行しないでください)。
2. コンポーネントを選びます。

   | コンポーネント | 既定 | 説明 |
   | --- | --- | --- |
   | GuacWin 本体 | 必須 | 実行ファイルとドキュメントを Program Files に配置 |
   | 実行環境を取得 | 選択 | Tomcat / JRE / QEMU / guacd を `runtime\` へダウンロード |
   | スタートメニューのショートカット | 選択 | 管理コンソール・トレイ・README |
   | デスクトップにショートカット | 任意 | |
   | Windows ファイアウォール規則 | 任意 | TCP 38080 をプライベートネットワークに開放 |
   | Windows サービスとして登録 | 任意 | ログオンしていなくても動作 |

   インストーラの最初の画面で言語 (日本語 / English / 简体中文 / 繁體中文 / 한국어 /
   Español / Français / Deutsch) を選びます。ライセンスページも選んだ言語になります。

3. 「管理コンソールの公開範囲」ページで、どこから管理画面を開けるかを選びます。

   | 選択肢 | 内容 |
   | --- | --- |
   | 現在の設定を変更しない | 既存の `guacwin.json` をそのまま残します (アップグレード時の既定) |
   | 127.0.0.1 (この PC のみ / プロキシ不可) | 新規インストールの既定。もっとも安全 |
   | 127.0.0.1 (内部でのリバースプロキシ許可) | ローカルの Nginx / Caddy / IIS / Cloudflare Tunnel / Tailscale Serve 経由を許可 |
   | 0.0.0.0 (LAN の他の端末からアクセス可能) | ファイアウォールで TCP 38180 を許可します (管理者用のみ) |

   0.0.0.0 は待ち受けるインターフェースで、トレイやショートカットが開く URL は常に
   `http://127.0.0.1:38180/` です。詳しくは
   [Configuration and Connections](Configuration-and-Connections) を参照してください。

4. 「guacd アプライアンスのネットワーク」ページで、標準 NAT か単独 IP (TAP / ブリッジ) を
   選びます。単独 IP を選んだ場合は、TAP アダプター名の横の「TAP を検出」で今ある接続名を
   入れるか、「TAP を導入」で OpenVPN 公式の TAP-Windows ドライバをインストールできます
   (「未導入なら自動で導入する」にチェックしておくと、名前が空のときに自動で行います)。
   静的 IP を使う場合は IP・プレフィックス長・ゲートウェイ・DNS も入力します。

5. 「自動起動と Windows サービス」ページで起動のタイミングを選びます。

   | 選択肢 | 内容 |
   | --- | --- |
   | 現在の設定を変更しない | 既存の登録をそのまま使います |
   | 自動起動しない | サービスもスタートアップも登録しません |
   | ログオン前 (サービス / 自動) | Windows サービスを `start=auto` で登録 |
   | ログオン前 (サービス / 遅延自動) | Windows サービスを `start=delayed-auto` で登録 |
   | ログオン後 | HKCU の Run キーに登録。遅延は 0 / 15 / 30 / 60 / 120 秒または任意 |

   「インストール後に Windows サービスを登録して開始する」も選べます。詳しくは
   [Auto-Start and Service](Auto-Start-and-Service) を参照してください。

6. 完了画面で「GuacWin の管理コンソールを起動する」を選ぶと `http://127.0.0.1:38180/` が開きます
   (既定ではチェックされていません。管理者権限のままブラウザーを開かないためです)。

配置先は `C:\Program Files\GuacWin`、データは `C:\ProgramData\GuacWin` です。
インストール先は任意のフォルダーを選べます (空白を含むパスも可)。
既に GuacWin が入っている場合は、インストール済みのバージョンと比べて自動で選びます。

| 状態 | 動作 |
| --- | --- |
| 未インストール | 新規インストール |
| 既存が今回より古い | サービス・コンソール・トレイ・QEMU・JRE を停止して上書きアップデート |
| 既存が今回と同じか新しい | アンインストールしてからインストール |

どちらの場合も「既にインストールされています」というダイアログは出ません。
既存の検出は 64 ビット / 32 ビットのレジストリ、`App Paths`、`Program Files` と
`Program Files (x86)`、`VERSION` ファイルから行います。アンインストールは新しい
インストーラ自身が行うため、古い `Uninstall-GuacWin.exe` が壊れていても削除できます。
`%ProgramData%\GuacWin` の設定と `runtime` は残り、実行環境は足りない分だけ補います。

インストーラは完了前に `runtime\` へ実行環境 (約 250 MB) を自動で取得します。
オフラインで入れたい場合は `GuacWin-Setup-1.1.10.exe /SKIP_RUNTIME` で省略できます。
サイレントインストールでは `/CONSOLE_BIND=loopback|loopback_proxy|all`、
`/AUTOSTART=none|service|service-delayed|logon|keep`、`/AUTOSTART_DELAY=秒`、
`/START_SERVICE` も使えます。`/CONSOLE_BIND` を省くと既存の設定を残します。
`/CLEAN_RUNTIME` を付けると、ダウンロード済みの `runtime` も削除して取り直します。
取得の経過は `%ProgramData%\GuacWin\logs\fetch-runtime.log` に残ります。
取得に失敗してもインストーラはエラーで止まらず、インストールを完了して、
ログのパスと「実行環境の取得を再実行」ボタン、実行するコマンドを画面に表示します。
自動で最後まで終わった場合はこの画面は出ません。

## 方法 1-B: ローカルユーザー用インストーラ (GuacWin-Setup-User-1.1.10.exe)

管理者権限も UAC も使わず、現在のユーザーだけにインストールします。

1. `GuacWin-Setup-User-1.1.10.exe` を実行します。
2. インストール先は `%LOCALAPPDATA%\Programs\GuacWin`、データは `%LOCALAPPDATA%\GuacWin` です。
3. 管理コンソールの公開範囲も選べます。この版はファイアウォール規則を追加しないため、
   `0.0.0.0` を LAN で使うには管理者に TCP 38180 の許可を依頼してください。
4. 自動起動は「変更しない / 自動起動しない / ログオン後」から選びます (HKCU の Run キー)。
5. レジストリは `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\GuacWin` だけを
   使います。Windows サービスとファイアウォール規則は登録しません。
6. アンインストールはスタートメニューの「GuacWin をアンインストール」から。HKCU の登録と
   プログラムフォルダーを削除し、データを残すか確認します。

`.userinstall` マーカーにより、データは必ず `%LOCALAPPDATA%\GuacWin` に置かれます。
ProgramData へのアクセス権エラーは起きません。

## 方法 2: PowerShell インストーラ

管理者として PowerShell を開き、次を実行します。

```powershell
powershell -ExecutionPolicy Bypass -File installer\Install-GuacWin.ps1
```

オプション:

| オプション | 効果 |
| --- | --- |
| `-Root D:\Apps\GuacWin` | インストール先を変更 |
| `-NoShortcuts` | ショートカットを作らない |
| `-NoFirewall` | ファイアウォール規則を追加しない |
| `-NoService` | サービスを登録しない |
| `-StartMenuStartup` | ログオン時の自動起動を追加 |
| `-SkipRuntime` | 実行環境のダウンロードを省略 |

ダブルクリックで使う場合は `installer\Install.cmd` を実行します (UAC で昇格します)。

## 方法 3: ポータブル版

[Portable Edition](Portable-Edition) を参照してください。管理者権限は不要です。

## 初回セットアップ

インストーラ版はインストール中に実行環境を取得するため、追加の操作は不要です。
`/SKIP_RUNTIME` で省略した場合と、ポータブル版だけ次を実行します。

```powershell
# インストーラ版で省略した場合
powershell -ExecutionPolicy Bypass -File "C:\Program Files\GuacWin\scripts\fetch-runtime.ps1" -Root "C:\Program Files\GuacWin"

# ポータブル版 (展開先を指定)
powershell -ExecutionPolicy Bypass -File "D:\Tools\GuacWin-Portable\scripts\fetch-runtime.ps1" -Root "D:\Tools\GuacWin-Portable"
```

`fetch-runtime.ps1` は QEMU の `SDL3.dll` とファームウェア (`bios-256k.bin` など) を
自動で補い、`qemu-system-x86_64.exe --version` で起動を確認します。

取得されるもの (合計 約 250 MB):

| 内容 | 目安 |
| --- | --- |
| `guacamole-1.6.0.war` | 8 MB |
| Apache Tomcat 9 (zip) | 12 MB |
| Temurin JRE 21 | 45 MB |
| QEMU for Windows | 150 MB |
| Alpine カーネル + initramfs | 23 MB |

続いて `guacwin vm prepare` がアプライアンスを組み立てます。
取得が終わったら「起動」を押してください。

## 初回ログイン

- ユーザー名: `guacadmin`
- パスワード: `data\guacamole\user-mapping.xml` の `password="..."` に生成されます
  (インストーラ版は `C:\ProgramData\GuacWin\data\guacamole\user-mapping.xml`)。
  管理コンソールのログにも表示されます。

管理コンソールの「接続」画面でパスワードを変更してください。
SHA-256 で保存する場合は「保存形式」で選べます (変更後は元に戻せません)。

## LAN の他の端末から使う

1. 管理コンソールの「設定」で待ち受けアドレスを `0.0.0.0` に変更して保存します。
2. ファイアウォール規則を追加します (インストーラで選択しなかった場合)。

   ```powershell
   netsh advfirewall firewall add rule name="GuacWin (Guacamole HTTP)" dir=in action=allow protocol=TCP localport=38080 profile=private
   ```

3. 再起動し、他の端末から `http://<この PC の IP>:38080/guacamole/` を開きます。

インターネットに直接公開しないでください。必要ならリバースプロキシと TLS を前段に置きます。

## Windows サービスとして動かす

```powershell
guacwin service install
sc.exe start GuacWin
guacwin service status
```

管理コンソールは `http://127.0.0.1:38180/` で引き続き利用できます。
サービスはログオン中のユーザーに依存しないため、`%ProgramData%\GuacWin` を使います。

## 更新

1. 新しい `GuacWin-Setup-<version>.exe` を実行します。既存のインストール先を
   自動で引き継ぎ、確認なしで上書きします。
2. `%ProgramData%\GuacWin` の設定と `runtime` はそのまま残ります。
   `guacamole.war` だけ入れ替えたい場合は
   `runtime\tomcat\webapps\guacamole.war` を置き換えてください。

## アンインストール

- 「設定 > アプリ > インストールされているアプリ」(Windows 10 は「アプリと機能」) から
  `GuacWin` を選びます。`installer\Uninstall-GuacWin.exe` が起動します。
- スタートメニューの「GuacWin > アンインストール」からも実行できます。
- コマンドで行う場合:

  ```powershell
  "C:\Program Files\GuacWin\installer\Uninstall-GuacWin.exe" /S
  ```

`.ps1` 版 (v1.0.0 / 1.0.1 / 1.0.2 / 1.0.3 / 1.0.4 / 1.0.5 / 1.0.6 / 1.0.7 のすべてに対応) を使う場合:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File "C:\Program Files\GuacWin\installer\Uninstall-GuacWin.ps1" -Force
```

オプション:

| オプション | 効果 |
| --- | --- |
| `-Root D:\Apps\GuacWin` | インストール先を指定 (省略時はレジストリと既定の場所から探す) |
| `-RemoveData` | `%ProgramData%\GuacWin` も削除 |
| `-Force` (`-Yes`) | 確認の入力を省略 |

NSIS 版は `/S` (サイレント) と `/S /REMOVE_DATA` (設定も削除) に対応します。
サイレント実行で `/REMOVE_DATA` を付けない場合は設定を残します。

アンインストーラはサービス、`guacwin.exe`、`guacwin-tray.exe`、そのインストールの
`runtime\qemu` の QEMU、`runtime\jre` の `java.exe` を停止してから、
`runtime` を含むすべてのファイル、ショートカット (全ユーザーと現在のユーザー)、
レジストリ (64 ビットと WOW6432Node) を削除します。

古いバージョンが「アプリと機能」から消せない場合は、`GuacWin-Setup-1.0.7.exe` を
一度実行してから上の操作を行ってください。

## うまくいかないとき

[ Troubleshooting ](Troubleshooting) を参照してください。
`guacwin doctor` で不足しているファイルを一覧できます。
