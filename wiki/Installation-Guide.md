# Installation Guide

## 前提条件

- Windows 10 ビルド 1809 以降、または Windows 11 (64 bit)
- 空きディスク 約 700 MB
- インターネット接続 (初回の実行環境取得)
- インストーラ版のみ: 管理者権限

WSL、Docker、Hyper-V の機能追加は不要です。

## 方法 1: NSIS インストーラ (GuacWin-Setup.exe)

1. `GuacWin-Setup.exe` を実行します。
   SmartScreen の警告が出た場合は「詳細情報」から「実行」を選びます
   (署名がないため。ビルド元が不明な場合は実行しないでください)。
2. コンポーネントを選びます。

   | コンポーネント | 既定 | 説明 |
   | --- | --- | --- |
   | GuacWin 本体 | 必須 | 実行ファイルとドキュメントを Program Files に配置 |
   | スタートメニューのショートカット | 選択 | 管理コンソール・トレイ・README |
   | デスクトップにショートカット | 任意 | |
   | Windows ファイアウォール規則 | 任意 | TCP 38080 をプライベートネットワークに開放 |
   | Windows サービスとして登録 | 任意 | ログオンしていなくても動作 |
   | ログオン時に自動起動 | 任意 | 通知領域へ常駐 |

3. 完了画面で「GuacWin の管理コンソールを起動する」を選ぶと `http://127.0.0.1:38180/` が開きます。

配置先は `C:\Program Files\GuacWin`、データは `C:\ProgramData\GuacWin` です。
インストール先は任意のフォルダーを選べます (空白を含むパスも可)。
インストーラは完了前に `runtime\` へ実行環境 (約 250 MB) を自動で取得します。
オフラインで入れたい場合は `GuacWin-Setup.exe /SKIP_RUNTIME` で省略できます。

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

1. 新しい `GuacWin-Setup.exe` を実行して上書きインストールします
   (既存のインストールを検出して確認します)。
2. `data` と `runtime` はそのまま残ります。`guacamole.war` だけ入れ替えたい場合は
   `runtime\tomcat\webapps\guacamole.war` を置き換えてください。

## アンインストール

- 「設定 > アプリ > インストールされているアプリ」から `GuacWin` を選びます。
- または `installer\Uninstall-GuacWin.ps1` を管理者として実行します。
  設定と実行環境を残すかどうかを確認されます (`-RemoveData` で完全削除)。

## うまくいかないとき

[ Troubleshooting ](Troubleshooting) を参照してください。
`guacwin doctor` で不足しているファイルを一覧できます。
