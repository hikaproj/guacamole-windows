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
| 管理コンソール | 状態表示、起動・停止・再起動、接続 (RDP/VNC/SSH/Telnet) の編集、ライブログ、設定 |
| ポータブル | `data\` にすべて保存。USB メモリで持ち運べる。レジストリを書かない |
| インストーラ | Program Files へ配置、スタートメニュー、アンインストーラ、任意でファイアウォール規則と Windows サービス |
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

## クイックスタート (インストーラ版)

1. `GuacWin-Setup.exe` を実行します (管理者権限)。
   `installer\Install.cmd` から PowerShell 版インストーラを使うこともできます。
2. セットアップ完了時に「管理コンソールを起動する」を選ぶと
   `http://127.0.0.1:38180/` が開きます。
3. ダッシュボードの「実行環境の準備」に従い、PowerShell で次を実行します。

   ```powershell
   powershell -ExecutionPolicy Bypass -File "C:\Program Files\GuacWin\scripts\fetch-runtime.ps1"
   ```

   約 250 MB をダウンロードし、`guacd` アプライアンスまで自動で組み立てます。
4. 「起動」を押し、状態が「稼働中」になったら「Guacamole を開く」を押します。
5. 初回のユーザー名は `guacadmin`、パスワードは
   `data\guacamole\user-mapping.xml` に生成されます。
   管理コンソールの「接続」画面から変更してください。

## クイックスタート (ポータブル版)

1. `GuacWin-Portable.zip` を任意のフォルダーに展開します (例: `D:\Tools\GuacWin-Portable`)。
2. `Start-GuacWin.bat` を実行します。
3. 初回は `scripts\fetch-runtime.ps1 -Root "<展開先>"` で実行環境を取得します。
4. 以降は `Start-GuacWin.bat` / `Stop-GuacWin.bat` だけで運用できます。

レジストリもスタートメニューも変更しません。フォルダーを削除すれば元に戻ります。

---

## 使い方

### 管理コンソール

| 画面 | できること |
| --- | --- |
| ダッシュボード | 全体の状態、guacd / Tomcat の状態と PID、起動・停止・再起動、最新ログ |
| 接続 | ログインユーザーとパスワード、RDP / VNC / SSH / Telnet の接続先の追加・編集・削除 |
| 設定 | ポート番号、待ち受けアドレス (LAN 公開)、VM のメモリ・CPU・アクセラレータ、ヒープ |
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
guacwin version              バージョン表示
```

共通オプション: `--root DIR` / `--port N` / `--no-browser` / `--no-autostart` / `--json`

### 接続の追加

「接続」画面でプロトコルを選び、ホスト名・ポート・ユーザー名・パスワードを入力します。
保存後、Guacamole クライアントを再読み込みすると接続の一覧に現れます。

追加パラメータは 1 行 1 つ `key=value` 形式で指定できます。よく使うもの:

| プロトコル | パラメータ | 意味 |
| --- | --- | --- |
| RDP | `security=nla` / `tls` / `rdp` | セキュリティ層 |
| RDP | `ignore-cert=true` | 自己署名証明書を受け入れる |
| RDP | `enable-drive=true` / `drive-name=GuacWin` | ローカルフォルダーの共有 |
| RDP | `resize-method=display-update` | ウィンドウに合わせて解像度を変更 |
| VNC | `color-depth=32` | 色深度 |
| SSH | `font-size=14` / `terminal-type=xterm-256color` | 端末の見た目 |

---

## セキュリティ

- 管理コンソールは `127.0.0.1` でのみ待ち受け、Host ヘッダー検証とリクエストトークンで保護します。
- guacd はホストの `127.0.0.1:34822` にのみポートフォワードされます。LAN から直接は届きません。
- Tomcat の待ち受けは既定で `127.0.0.1` です。LAN 公開は設定画面で明示的に切り替えます。
- `user-mapping.xml` は `data\guacamole\` に作成され、現在のユーザーだけが読めます。
- パスワードは平文のほか SHA-256 ハッシュでも保存できます。
- 管理コンソールの CSP は `default-src 'self'` で、外部リソースを読み込みません。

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

`dist\GuacWin-Setup.exe`、`dist\GuacWin-Installer.zip`、`dist\GuacWin-Portable.zip`、
`dist\GuacWin-Full-Source.zip` を作成します (NSIS が必要)。
`runtime\vm\` にアプライアンスがビルド済みの場合は `dist\GuacWin-Guacd-Appliance.zip`
(guacd 同梱の initramfs とカーネル) も作成します。

### guacd アプライアンス

通常は `guacwin vm prepare` が Alpine の公式 netboot を取り寄せて initramfs を組み立てます。
オフライン版 (guacd を同梱し、起動時にダウンロードしない) は Linux で次を実行します。

```bash
./vm/build-guacd-image.sh --offline
```

できた `runtime/vm/` の 2 ファイルは `dist/GuacWin-Guacd-Appliance.zip` としてまとめられ、
Windows 側の同じ場所に展開すれば起動時のダウンロードが無くなります。

---

## トラブルシューティング

| 症状 | 確認すること |
| --- | --- |
| 「実行環境が未取得です」 | `scripts\fetch-runtime.ps1` を実行したか。`guacwin doctor` で不足を確認 |
| guacd が起動しない | ログに `guacd-appliance` の行が出ているか。QEMU のパスと `runtime\vm\` の 2 ファイルを確認 |
| 起動が遅い (1〜2 分) | netinstall 版は初回に Alpine のリポジトリから guacamole-server を取得します。オフライン版なら数秒です |
| Tomcat が起動しない | ポート 38080 の競合、`runtime\jre\bin\java.exe` の有無、ヒープサイズ |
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
