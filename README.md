# GuacWin - Windows ネイティブ Apache Guacamole ランナー

Windows 上で [Apache Guacamole](https://guacamole.apache.org/) をそのまま動かすためのランチャーです。
**WSL も Docker も使いません。** 公式の `guacamole.war` を Windows ネイティブの Tomcat で配信し、
公式 `guacd` は QEMU の小さな Alpine Linux アプライアンスの中で透過的に動かします。

- 公式配布物のみを使用 (Guacamole 1.6.0 / Tomcat 9 / Temurin JRE 21 / Alpine 3.25 / QEMU)
- 管理者権限・レジストリ不要のポータブル版と、スタートメニュー・アンインストーラ付きのインストーラ版
- ブラウザで使う管理コンソール (127.0.0.1:38180) で起動・停止・接続編集・ログ閲覧
- UI・ドキュメント・コード中に絵文字を一切使わない (アイコンは自作 SVG と `.ico`)

> このリポジトリについて
>
> 本リポジトリは https://github.com/apache/guacamole-server のフォークです。
> フォーク元のソースコードは含まず、Windows ネイティブで動かすためのランナー GuacWin の一式のみを置いています。
> フォーク元の履歴はこのリポジトリの履歴に残っています。

> このリポジトリについて
>
> GuacWin は Apache Guacamole を Windows ネイティブで動かすための非公式ランナーです。
> 本家 `apache/guacamole-server` のソースコードを改変したものではなく、公式の配布物をそのまま利用します。
> 本家は https://github.com/apache/guacamole-server を参照してください。

```
 ブラウザ
   |
   |  http://127.0.0.1:38080/guacamole/
   v
+---------------------------- Windows ----------------------------+
|  guacwin.exe (管理コンソール :38180)                            |
|    |                                                            |
|    +-- java.exe  Tomcat 9  +  guacamole.war                     |
|    |        |  guacd プロトコル (TCP 127.0.0.1:34822)           |
|    |        v                                                   |
|    +-- qemu-system-x86_64.exe  -->  Alpine Linux (RAM ディスク) |
|             guest: guacd 1.6.0  :4822                           |
|             hostfwd tcp:127.0.0.1:34822-:4822                   |
+-----------------------------------------------------------------+
                    |  RDP / VNC / SSH
                    v
              リモートデスクトップ
```

Mermaid 版は [wiki/Architecture.md](wiki/Architecture.md) にあります。

---

## 特長

| 項目 | 内容 |
| --- | --- |
| WSL / Docker | 不要。Hyper-V の有効化も必須ではありません (WHPX があれば使い、無ければ TCG) |
| 公式ソフトウェア | Guacamole 1.6.0、guacd 1.6.0 (Alpine の公式パッケージ)、Tomcat 9、Temurin JRE 21、Alpine 3.25、QEMU |
| 管理コンソール | 状態表示、起動・停止・再起動 (状態に応じてボタンが自動で切り替わる)、複数アカウントと接続 (RDP/VNC/SSH/Telnet/Kubernetes) の編集、Guacamole 設定、Monaco XML エディタ、ライブログ、GuacWin 設定、自動起動の詳細設定と UAC 昇格による適用 |
| ポータブル | `data\` にすべて保存。USB メモリで持ち運べる。レジストリを書かない |
| インストーラ | Program Files へ配置し、実行環境 (約 250 MB) をその場で取得。任意のインストール先、スタートメニュー、アンインストーラ、任意でファイアウォール規則と Windows サービス |
| 通知領域 | `guacwin-tray.exe` (Win32 API 直叩き、追加ランタイム不要) と PowerShell 版の両方 |
| 絵文字 | 0 個。すべて 24x24 の自作 SVG アイコンと生成した `.ico` |
| 依存関係 | Go の標準ライブラリのみ (cgo なし)。ビルドは `go build` だけ |

---

## 必要なもの

- Windows 10 ビルド 1809 以降 / Windows 11 (64 bit)
- 空きディスク 約 700 MB (実行環境 約 250 MB + ログ・一時ファイル)
- メモリ 4 GB 以上を推奨 (guacd VM 512 MB + Tomcat 768 MB)
- インターネット接続 (初回の実行環境取得と、guacd を netinstall 版で使う場合)
- ビルドする場合のみ Go 1.21 以降

Microsoft Edge / Google Chrome / Firefox の最新版で動作します。

---

## 配布ファイル (v1.0.7)

すべてのファイル名にバージョンを付けています。同じフォルダーに複数の版を置いても
取り違えません。

| ファイル | 内容 |
| --- | --- |
| `GuacWin-Setup-1.0.7.exe` | NSIS インストーラ (これ 1 つでインストールできます) |
| `GuacWin-Installer-1.0.7.zip` | インストーラと PowerShell 版インストーラの一式 |
| `GuacWin-Portable-1.0.7.zip` | レジストリを使わないポータブル版 |
| `GuacWin-Guacd-Appliance-1.0.7.zip` | guacd 同梱の initramfs とカーネル (オフライン用) |
| `GuacWin-Full-Source-1.0.7.zip` | ソースコード一式 |

## クイックスタート (インストーラ版)

1. `GuacWin-Setup-1.0.7.exe` を実行します (管理者権限)。
   `installer\Install.cmd` から PowerShell 版インストーラを使うこともできます。
   インストール先は任意のフォルダーを選べます (空白を含むパスも可)。
   既に GuacWin が入っている場合は、バージョンを比べて自動で選びます。
   古いバージョンならサービスとプロセスを停止して上書きアップデート、
   同じか新しいバージョンならアンインストールしてから入れ直します
   (`%ProgramData%\GuacWin` の設定と `runtime` は残ります)。ダイアログは出ません。
   インストーラはその場で `runtime\` に Tomcat / JRE / QEMU / `guacamole.war` /
   guacd アプライアンスを取得します (約 250 MB、数分)。完了時点で追加の
   PowerShell 操作は不要です。オフラインで入れたい場合は
   `GuacWin-Setup-1.0.7.exe /SKIP_RUNTIME` で取得を省略できます。
   ダウンロード済みの実行環境も削除して取り直したい場合は `/CLEAN_RUNTIME` を付けます。
   取得の経過と結果は `%ProgramData%\GuacWin\logs\fetch-runtime.log` に残ります。
   取得できなかった場合もエラーで止まらず、ログのパスと「実行環境の取得を再実行」
   ボタン、実行するコマンドを画面に表示します。
2. セットアップ完了時に「管理コンソールを起動する」を選ぶと
   `http://127.0.0.1:38180/` が開きます。
3. 「起動」を押し、状態が「稼働中」になったら「Guacamole を開く」を押します。
4. 初回のユーザー名は `guacadmin`、パスワードは
   `%ProgramData%\GuacWin\data\guacamole\user-mapping.xml` に生成されます
   (コンソールのログにも表示されます)。「接続」画面で変更してください。

## クイックスタート (ポータブル版)

1. `GuacWin-Portable-1.0.7.zip` を任意のフォルダーに展開します (例: `D:\Tools\GuacWin-Portable`)。
2. `Start-GuacWin.bat` を実行します。
3. 初回は `scripts\fetch-runtime.ps1 -Root "<展開先>"` で実行環境を取得します
   (すでに `GuacWin-Guacd-Appliance-1.0.7.zip` を展開した場合は `-SkipAppliance` で短縮できます)。
4. 以降は `Start-GuacWin.bat` / `Stop-GuacWin.bat` だけで運用できます。

レジストリもスタートメニューも変更しません。フォルダーを削除すれば元に戻ります。

## アンインストール

「設定 > アプリ > インストールされているアプリ」(Windows 10 は「アプリと機能」) から
`GuacWin` を選んで削除します。インストーラ版は次のどれでも削除できます。

- 「アプリと機能」の `GuacWin` (内部的には `installer\Uninstall-GuacWin.exe` を起動します)
- スタートメニューの「GuacWin > アンインストール」
- コマンド: `"C:\Program Files\GuacWin\installer\Uninstall-GuacWin.exe" /S`

`Uninstall-GuacWin.ps1` は v1.0.0 / 1.0.1 / 1.0.2 / 1.0.3 / 1.0.5 / 1.0.6 / 1.0.7 のすべてに対応しています。
古いバージョンが「アプリと機能」から消せない場合は、`GuacWin-Setup-1.0.7.exe` を
一度実行するか、次のコマンドで削除できます。

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File "C:\Program Files\GuacWin\installer\Uninstall-GuacWin.ps1" -Force
```

設定と実行環境 (`%ProgramData%\GuacWin`) は既定で残ります。完全に削除するには
`-RemoveData` を付けるか、アンインストール時の確認で「はい」を選んでください。
NSIS 版のアンインストーラを `/S` で実行した場合も設定は残ります。
完全に削除するときは `/S /REMOVE_DATA` を指定します。
QEMU と Java は、そのインストールの `runtime` から起動しているものだけを停止します。

---

## 使い方

### 管理コンソール

| 画面 | できること |
| --- | --- |
| ダッシュボード | 全体の状態、guacd / Tomcat の状態と PID、起動・停止・再起動、最新ログ |
| 接続 | ログインユーザーとパスワード、RDP / VNC / SSH / Telnet の接続先の追加・編集・削除 |
| 設定 | ポート番号、待ち受けアドレス (LAN 公開)、VM のメモリ・CPU・アクセラレータ、ヒープ、自動起動 (UAC の確認を経てその場で適用) |
| ログ | guacd のシリアルコンソールと Tomcat の標準出力のライブ表示、絞り込み、保存 |
| このソフトウェア | バージョン、構成コンポーネント、セキュリティの前提 |

### コマンドライン

```
guacwin                      管理コンソールを起動 (既定)
guacwin tray                 通知領域に常駐
guacwin start [--wait]       スタックを起動して前面で待機
guacwin stop                 停止
guacwin restart              再起動
guacwin status [--json]      状態の表示
guacwin open                 Guacamole をブラウザで開く
guacwin setup                設定ファイルと CATALINA_BASE の作成
guacwin vm prepare [--force] guacd アプライアンスの取得・作成
guacwin doctor               環境の点検
guacwin firewall add|remove  Windows ファイアウォール規則の操作 (管理者)
guacwin service install|uninstall|start|stop|status
guacwin autostart status     自動起動の OS 側の状態を表示
guacwin autostart apply      自動起動の OS 登録を適用 (管理者権限)
guacwin version              バージョン表示
```

共通オプション: `--root DIR` / `--port N` / `--no-browser` / `--no-autostart` / `--json`

### 接続の追加

「接続」画面でプロトコルを選ぶと、そのプロトコルの設定フォームに切り替わります。
ホスト名・ポート・認証・画面・ファイル転送・印刷・音声・パフォーマンス・
ゲートウェイ・RemoteApp・録画など、Guacamole 1.6.0 の全パラメータを
日本語の説明付きで編集できます。接続ごとの独自パラメータは
「その他のパラメータ」に `名前=値` で残せます。

対応プロトコル: RDP / VNC / SSH / Telnet / Kubernetes。

### Guacamole 設定 (guacamole.properties)

「Guacamole 設定」画面で、`guacd-hostname` `guacd-port` `guacd-ssl`
`api-session-timeout` `api-max-request-size` `allowed-languages`
`case-sensitivity` `enable-environment-properties` `extension-priority`
`log-level` `skip-if-unavailable` を編集できます。コメント行と未知のプロパティは
保存してもそのまま残ります。

### XML エディタ

「XML エディタ」画面では、同梱の Monaco Editor (オフライン、CDN 不要) で
`user-mapping.xml` を直接編集できます。XML の構文強調、行番号、整形、
保存前の妥当性検査に対応し、保存時は以前の内容を `user-mapping.xml.bak` に残します。

---

## セキュリティ

- 管理コンソールは `127.0.0.1` でのみ待ち受け、Host ヘッダー検証とリクエストトークンで保護します。
- guacd はホストの `127.0.0.1:34822` にのみポートフォワードされます。LAN から直接は届きません。
- Tomcat の待ち受けは既定で `127.0.0.1` です。LAN 公開は設定画面で明示的に切り替えます。
- `user-mapping.xml` は `data\guacamole\` に作成され、現在のユーザーだけが読めます。
- パスワードは平文のほか SHA-256 ハッシュでも保存できます。
- 管理コンソールの CSP は `default-src 'self'` で、外部リソースを読み込みません。Monaco Editor は同梱ファイルだけを使います。

詳細は [wiki/Security.md](wiki/Security.md) を参照してください。

---

## ディレクトリ構成

```
guacamole-windows-native\
  guacwin.exe                ランチャー兼管理コンソール (Go 製)
  guacwin-tray.exe           通知領域版
  assets\                    アイコン (SVG と ico) と生成スクリプト
  src\                       Go のソース
    app\ console\ supervisor\ tomcat\ vm\ config\ guacxml\ logbus\ platform\ tray\
  vm\                        guacd アプライアンスのビルドと起動スクリプト
  scripts\                   実行環境の取得、ビルド、点検、開発用テスト
  installer\                 NSIS と PowerShell のインストーラ
  portable\                  GuacWin-Portable の雛形
  wiki\                      GitHub Wiki 用ドキュメント
  runtime\                   実行環境 (初回に取得。配布物には含まない)
  data\                      設定・接続・ログ (初回起動時に作成)
  config\guacwin.json        設定ファイル
```

`--root` を指定しない場合、`guacwin.exe` と同じフォルダーに `data\` があり書き込み可能なら
そこを (ポータブル)、そうでなければ `%ProgramData%\GuacWin` を使います。

---

## ビルド

### Windows でビルド

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build-launcher.ps1
```

`dist\guacwin.exe` と `dist\guacwin-tray.exe` ができます (Go 1.21 以降が必要)。

### Linux / macOS でクロスビルド

```bash
./scripts/build-launcher.sh          # CGO 不要。GOOS=windows でビルド
go test ./...                        # 単体テスト
python3 scripts/dev-smoke-test.py --binary /path/to/guacwin-linux   # 管理コンソールの動作確認
```

### インストーラの作成

```powershell
powershell -ExecutionPolicy Bypass -File installer\build-installer.ps1
```

`dist\GuacWin-Setup-<version>.exe`、`dist\GuacWin-Installer-<version>.zip`、
`dist\GuacWin-Portable-<version>.zip`、`dist\GuacWin-Full-Source-<version>.zip` を
作成します (NSIS が必要)。
`runtime\vm\` にアプライアンスがビルド済みの場合は
`dist\GuacWin-Guacd-Appliance-<version>.zip` (guacd 同梱の initramfs とカーネル) も
作成します。

### guacd アプライアンス

通常は `guacwin vm prepare` が Alpine の公式 netboot を取り寄せて initramfs を組み立てます。
オフライン版 (guacd を同梱し、起動時にダウンロードしない) は Linux で次を実行します。

```bash
./vm/build-guacd-image.sh --offline
```

できた `runtime/vm/` の 2 ファイルは `dist/GuacWin-Guacd-Appliance-<version>.zip` としてまとめられ、
Windows 側の同じ場所に展開すれば起動時のダウンロードが無くなります。

---

## トラブルシューティング

| 症状 | 確認すること |
| --- | --- |
| 「実行環境が未取得です」 | `scripts\fetch-runtime.ps1` を実行したか。`guacwin doctor` で不足を確認 |
| guacd が起動しない | `guacwin doctor` で QEMU・カーネル・initramfs を確認。`runtime\qemu\` に `SDL3.dll` と `bios-256k.bin` があるか (fetch-runtime が自動で補います) |
| 起動が遅い (1〜2 分) | netinstall 版は初回に Alpine のリポジトリから guacamole-server を取得します。オフライン版なら数秒です |
| Tomcat が起動しない | ポート 38080 の競合、`runtime\jre\bin\java.exe` と `runtime\jre\lib\jvm.cfg` の有無、ヒープサイズ |
| `could not open ...\runtime\jre\lib\jvm.cfg` | JRE の展開が不完全です。`scripts\fetch-runtime.ps1` を実行すると中身を確認して取得し直します (v1.0.5) |
| `Could not set up host forwarding rule` | 前回の QEMU や java がポートを塞いでいます。v1.0.5 は起動前に自動で停止し、ポートの持ち主をログに出します |
| `MIME タイプが "text/css" ではなく "application/octet-stream"` | Tomcat の `conf\web.xml` に MIME マッピングがありません。v1.0.6 は起動時に `text/css` などを自動で追加します |
| ログイン後に画面が止まる (`DOMException: String contains an invalid character`) | 接続名に日本語が入っています。v1.0.6 は「接続」画面でアカウントごとに警告し、半角名へ 1 クリックで修正できます |
| ログオン前の自動起動にできない | 設定の「設定を保存」で UAC の確認が出ます。「はい」を押すと適用されます。キャンセルした場合は「設定との一致」が「不一致」になるので、「管理者権限で適用」からやり直せます (v1.0.7) |
| 画面が真っ白 | ブラウザの開発者ツールで WebSocket を確認。プロキシが WebSocket を遮断していないか |
| RDP で証明書エラー | 接続の追加パラメータに `ignore-cert=true` |
| 他の PC から使えない | 設定で待ち受けを `0.0.0.0` にし、ファイアウォール規則を追加 |

詳しくは [wiki/Troubleshooting.md](wiki/Troubleshooting.md)。

---

## ライセンス

GuacWin 本体は Apache License 2.0 です。同梱・取得するソフトウェアのライセンスは
[THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md) を参照してください。
Apache Guacamole、Apache Tomcat は The Apache Software Foundation のプロジェクトです。
本ソフトウェアは Apache Software Foundation とは関係のない非公式のランナーです。

## ドキュメント

GitHub Wiki: https://github.com/hikaproj/guacamole-windows/wiki

- [wiki/Home.md](wiki/Home.md) - 全体像
- [wiki/Architecture.md](wiki/Architecture.md) - アーキテクチャ
- [wiki/Installation-Guide.md](wiki/Installation-Guide.md) - インストール
- [wiki/Portable-Edition.md](wiki/Portable-Edition.md) - ポータブル版
- [wiki/Configuration-and-Connections.md](wiki/Configuration-and-Connections.md) - 設定と接続
- [wiki/Building-from-Source.md](wiki/Building-from-Source.md) - ビルド
- [wiki/Troubleshooting.md](wiki/Troubleshooting.md) - 困ったとき
- [wiki/Security.md](wiki/Security.md) - セキュリティ
