<p align="center"><img src="assets/guacwin.ico" width="72" height="72" alt="GuacWin"></p>

# GuacWin - Windows ネイティブ Apache Guacamole ランナー

<p>
  <img src="assets/badges/version.svg" alt="version 1.1.10">
  <img src="assets/badges/license.svg" alt="license MIT">
  <img src="assets/badges/platform.svg" alt="platform Windows x64">
  <img src="assets/badges/guacamole.svg" alt="Guacamole 1.6.0">
  <img src="assets/badges/dependencies.svg" alt="dependencies none">
</p>

**日本語** | [English](docs/i18n/README.en.md) | [简体中文](docs/i18n/README.zh-CN.md) | [繁體中文](docs/i18n/README.zh-TW.md) | [한국어](docs/i18n/README.ko.md) | [Español](docs/i18n/README.es.md) | [Français](docs/i18n/README.fr.md) | [Deutsch](docs/i18n/README.de.md)

Windows 上で [Apache Guacamole](https://guacamole.apache.org/) をそのまま動かすためのランチャーです。
**WSL も Docker も使いません。** 公式の `guacamole.war` を Windows ネイティブの Tomcat で配信し、
公式 `guacd` は QEMU の小さな Alpine Linux アプライアンスの中で透過的に動かします。

- 公式配布物のみを使用 (Guacamole 1.6.0 / Tomcat 9 / Temurin JRE 21 / Alpine 3.25 / QEMU / SDL3)
- **3 つの入り方**: 管理者用インストーラ、管理者権限不要のローカルユーザー用インストーラ、ポータブル版
- **専用のデスクトップアプリ** `guacwin-autostart.exe` で、Windows サービスと自動起動を 1 画面で操作
- ブラウザで使う管理コンソール (127.0.0.1:38180) で起動・停止・接続編集・ログ閲覧
- 8 言語のインストーラ (日本語 / English / 简体中文 / 繁體中文 / 한국어 / Español / Français / Deutsch)
- UI・ドキュメント・コード中に絵文字を一切使わない (アイコンは自作 SVG と `.ico`)
- 制作元 / Publisher はすべて **Hikaproj**、ライセンスは **MIT**

> GuacWin は Apache Guacamole を Windows ネイティブで動かすための非公式ランナーです。
> 本家 `apache/guacamole-server` のソースコードを改変したものではなく、公式の配布物をそのまま利用します。
> Apache Software Foundation とは関係なく、承認や後援を受けていません。

![GuacWin の構成](assets/diagrams/architecture.svg)

Mermaid 版は [wiki/Architecture.md](wiki/Architecture.md) にあります。

---

## 特長

| 項目 | 内容 |
| --- | --- |
| WSL / Docker | 不要。Hyper-V の有効化も必須ではありません (WHPX があれば使い、起動できなければ TCG へ自動で切り替え) |
| 公式ソフトウェア | Guacamole 1.6.0、guacd 1.6.0 (Alpine の公式パッケージ)、Tomcat 9、Temurin JRE 21、Alpine 3.25、QEMU、SDL3 |
| 管理コンソール | 状態表示、起動・停止・再起動、複数アカウントと接続 (RDP/VNC/SSH/Telnet/Kubernetes) の編集、Guacamole 設定、Monaco XML エディタ、ライブログ、GuacWin 設定、自動起動の詳細設定 |
| 自動起動 | 専用 GUI (`guacwin-autostart.exe`)、管理コンソールのボタン、通知領域のメニュー、インストーラの専用ページの 4 か所から同じ設定を操作 |
| ネットワーク | 標準は QEMU のユーザーモード (NAT)。TAP アダプターを使えばアプライアンスに `192.168.x.x` などの単独 IP を持たせられます (DHCP / 静的 IP)。現在の VM IP・ゲートウェイ・DNS は制御チャネルから取得して常に表示し、OpenVPN 公式の TAP-Windows ドライバはインストーラー・設定画面・CLI から導入できます |
| 通知領域 | `guacwin-tray.exe` (Win32 API 直叩き、追加ランタイム不要)。Explorer 再起動後もアイコンを登録し直します |
| 組み込み Windows | `wmic` を使いません。プロセスは Win32 API、PowerShell は `Get-CimInstance` / `Get-Process`。zip 展開は 3 段階フォールバック |
| 絵文字 | 0 個。すべて 24x24 の自作 SVG アイコンと生成した `.ico` |
| 依存関係 | Go の標準ライブラリのみ (cgo なし、外部 DLL なし)。ビルドは `go build` だけ |
| 制作元 | すべての実行ファイルとインストーラの `CompanyName` / `Publisher` = `Hikaproj` |
| ライセンス | GuacWin 本体は MIT License (`Copyright (c) 2026 Hikaproj`)。同梱・取得するサードパーティは各自的ライセンス ([THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md)) |

---

## 3 つの入り方

| | 管理者用インストーラ | ローカルユーザー用インストーラ | ポータブル版 |
| --- | --- | --- | --- |
| ファイル | `GuacWin-Setup-1.1.10.exe` | `GuacWin-Setup-User-1.1.10.exe` | `GuacWin-Portable-1.1.10.zip` |
| UAC | 必要 (インストール時とサービス操作時) | **不要** (一切出ません) | **不要** |
| インストール先 | `C:\Program Files\GuacWin` | `%LOCALAPPDATA%\Programs\GuacWin` | zip を展開したフォルダー |
| 設定とデータ | `%ProgramData%\GuacWin` | `%LOCALAPPDATA%\GuacWin` | 展開先の `data\` |
| レジストリ | HKLM (アンインストール情報) | HKCU のみ | 書きません |
| 自動起動 | ログオン前 (サービス 自動 / 遅延)、ログオン後 | ログオン後 (HKCU の Run) | ログオン後 (設定画面から) |
| Windows サービス | 登録できる | 使わない | 使わない |
| ファイアウォール規則 | 任意で追加 (LAN 公開時) | 追加しない | 追加しない |
| アンインストール | スタートメニュー / アプリと機能 | スタートメニュー / アプリと機能 (HKCU) | フォルダーを削除するだけ |
| 向いている用途 | 1 台を共用、ログオン前から Guacamole を動かす | 自分のアカウントだけで使う、管理者に頼めない | USB メモリで持ち運ぶ、試す |

### 何がインストールされるか

```
GuacWin\
  guacwin.exe                管理コンソール / ランチャー (コマンドライン)
  guacwin-tray.exe           通知領域のアイコン
  guacwin-autostart.exe      GuacWin 自動起動設定 (管理者用のみ。UAC あり)
  assets\                    アイコン (SVG / .ico)
  scripts\                   fetch-runtime.ps1 / verify-install.ps1 / build-launcher.ps1
  vm\                        guacd アプライアンスのビルドと起動スクリプト
  wiki\                      オフラインで読めるドキュメント
  runtime\                   実行環境 (初回に取得)
    tomcat\  jre\  qemu\  vm\  cache\
```

設定・接続・ログは `runtime\` とは別の場所 (ProgramData / LOCALAPPDATA / 展開先の `data\`) に置きます。
`runtime\` は壊れたら取り直せるキャッシュ、データは残すもの、という分け方です。

---

## 必要なもの

- Windows 10 ビルド 1809 以降 / Windows 11 / Windows Server 2019 以降 / Windows IoT・Embedded・LTSC (64 bit)
- 空きディスク 約 700 MB (実行環境 約 250 MB + ログ・一時ファイル)
- メモリ 4 GB 以上を推奨 (guacd VM 384 MB + Tomcat ヒープ 384 MB の上限で動作)
- インターネット接続 (初回の実行環境取得。オフライン運用は `runtime\cache\downloads` か `-Offline` を使用)
- ビルドする場合のみ Go 1.21 以降

Microsoft Edge / Google Chrome / Firefox の最新版で動作します。

---

## 配布ファイル (v1.1.10)

すべてのファイル名にバージョンを付けています。同じフォルダーに複数の版を置いても取り違えません。

| ファイル | 内容 |
| --- | --- |
| `GuacWin-Setup-1.1.10.exe` | 管理者用インストーラ (UAC あり、Program Files、サービス対応) |
| `GuacWin-Setup-User-1.1.10.exe` | ローカルユーザー用インストーラ (UAC なし、LOCALAPPDATA、Run キー) |
| `GuacWin-Installer-1.1.10.zip` | インストーラの元 (ペイロード、NSIS スクリプト、ライセンス、両方の setup) |
| `GuacWin-Portable-1.1.10.zip` | ポータブル版 |
| `GuacWin-Guacd-Appliance-1.1.10.zip` | ビルド済み guacd アプライアンス (カーネル + initramfs) |
| `GuacWin-Full-Source-1.1.10.zip` | 完全なソースツリー |

---

## クイックスタート

### 1. 管理者用インストーラ

1. `GuacWin-Setup-1.1.10.exe` を実行し、UAC の確認で「はい」を押します。
2. 最初の画面でインストーラの言語を選びます (8 言語)。ライセンスは選んだ言語で表示されます。
3. 「管理コンソールの公開範囲」ページで、`127.0.0.1` / `127.0.0.1 (内部でのプロキシ許可)` /
   `0.0.0.0` から選びます (既存の設定があるときは「現在の設定を変更しない」が既定)。
   `0.0.0.0` を選ぶと TCP 38180 のファイアウォール規則も追加します。
4. 「自動起動と Windows サービス」ページで、起動のタイミングを選びます。
   - 現在の設定を変更しない
   - 自動起動しない
   - ログオン前 (Windows サービス / 自動開始)
   - ログオン前 (Windows サービス / 遅延自動開始)
   - ログオン後 (スタートアップに登録、遅延 0 / 15 / 30 / 60 / 120 秒または任意)
5. 必要なら「インストール後に Windows サービスを登録して開始する」を選びます。
6. 実行環境 (約 250 MB) の取得が終わると完了です。「GuacWin の管理コンソールを起動する」で開きます。

インストール中に選んだ内容は `guacwin.json` にも保存され、あとから管理コンソールや
`guacwin-autostart.exe` で変更できます。既存の版がある場合は、古い版ならそのまま上書き、
同じか新しい版なら一度アンインストールしてから入れ直します (設定と `runtime\` は残ります)。

### 2. ローカルユーザー用インストーラ (UAC なし)

1. `GuacWin-Setup-User-1.1.10.exe` を実行します。管理者のパスワードも UAC も不要です。
2. インストール先は `%LOCALAPPDATA%\Programs\GuacWin`、データは `%LOCALAPPDATA%\GuacWin` です。
3. 「管理コンソールの公開範囲」も選べます。ただしこの版はファイアウォール規則を追加できないため、
   `0.0.0.0` を LAN で使うには管理者に TCP 38180 の許可を依頼してください。
4. 自動起動は「ログオン後」だけ選べます (HKCU の Run キー)。Windows サービスは登録しません。
5. アンインストールはスタートメニューの「GuacWin をアンインストール」から。HKCU の登録と
   `%LOCALAPPDATA%\Programs\GuacWin` を削除し、データを残すかどうかを確認します。

### 3. ポータブル版

1. `GuacWin-Portable-1.1.10.zip` を任意のフォルダー (USB メモリでも可) に展開します。
2. `GuacWin-Portable.exe` または `guacwin-tray.exe` を実行します。
3. 展開先に `data\`、`runtime\`、`logs\` を作って完結します。管理者権限もレジストリも不要です。
4. 初回は `scripts\fetch-runtime.ps1` を実行するか、管理コンソールの案内に従って実行環境を取得します。

---

## 自動起動と Windows サービス

### `guacwin-autostart.exe` (専用 GUI)

管理者用インストーラに含まれる小さなデスクトップアプリです。起動すると Windows の UAC の確認が
表示され (マニフェストで `requireAdministrator`)、次の画面が開きます。

- **現在の状態**: サービスの登録 (未登録 / 登録済み)、状態 (実行中 / 停止中)、開始方法 (自動 / 自動 (遅延) / 手動 / 無効)、OS の自動起動、設定との一致、設定ファイルと実行ファイルの場所、管理者権限
- **自動起動のタイミング**: 自動起動しない / ログオン前 (サービス 自動) / ログオン前 (サービス 遅延自動) / ログオン後 (遅延 0 / 15 / 30 / 60 / 120 秒または任意)
- **ボタン**: 適用して保存、サービス登録、サービス開始、サービス停止、サービス解除、管理コンソールを開く、閉じる

どの状態から押してもエラーにならず、結果はログ欄に表示されます。たとえば「サービス登録」は
登録済みでも安全にやり直し、「サービス停止」は停止済みなら「既に停止しています」と表示します。

開き方は 3 通りあります。

- スタートメニューの「GuacWin 自動起動設定」
- 管理コンソールの「設定」画面にある「GuacWin 自動起動設定を開く」ボタン
- 通知領域の GuacWin アイコンを右クリック → 「GuacWin 自動起動設定...」

`--root` と `--config` を受け付けます (`--config` は `guacwin.json` かインストール先フォルダー)。

### 自動起動の 4 つのモード

| モード | 仕組み | 管理者権限 | 向いている場面 |
| --- | --- | --- | --- |
| 自動起動しない | 何も登録しません | 不要 | 手動で起動したい |
| ログオン前 (サービス 自動) | Windows サービス `GuacWin` を `start=auto` で登録 | 必要 | 再起動後すぐ Guacamole を使いたい |
| ログオン前 (サービス 遅延自動) | 同じサービスを `start=delayed-auto` で登録 | 必要 | 起動の遅いディスクで負荷を分散したい |
| ログオン後 (スタートアップ) | HKCU の Run キーに `guacwin-tray.exe --autostart-delay N` を登録 | 不要 | 自分のログオン後にだけ動かしたい |

切り替えるときは、以前のサービス・Run キー・スタートアップのショートカット・
スケジュールタスクを自動で片付けます。管理コンソールから切り替える場合、ユーザー側
(HKCU) はその場で、コンピューター側 (サービスなど) だけを UAC で適用します。

### サービスと管理コンソール

Windows サービスは guacd と Tomcat だけでなく、**管理コンソールも同じプロセスで**
起動します。サービスが動いていれば、ログオンしていなくても
<http://127.0.0.1:38180/> でダッシュボード・接続・設定・XML エディタ・ログ・
起動 / 停止 / 再起動が使えます。

- `guacwin-tray.exe` や `guacwin.exe console` を後から起動しても、既に動いている
  管理コンソールを見つけて接続します (二重起動しません)。トレイのメニューは
  そのコンソールの API を呼びます。
- 管理コンソールのポートが他のプログラムに使われていて起動できない場合でも、
  guacd と Tomcat は動作を続けます。理由は `logs\guacwin.log` に残ります。
- サービス (セッション 0) からはブラウザを開けないため、「ブラウザで開く」は
  画面側で新しいタブを開きます。

### インストーラの専用ページ

管理者用インストーラは「自動起動と Windows サービス」ページでタイミングとサービス開始を
選べます。選んだ内容はインストール直後に `guacwin autostart apply --save` で適用されるので、
設定ファイルと Windows の状態が最初から一致します。サイレントインストールでは次の引数を使えます。

```
GuacWin-Setup-1.1.10.exe /S /CONSOLE_BIND=loopback_proxy /AUTOSTART=service /START_SERVICE
GuacWin-Setup-User-1.1.10.exe /S /CONSOLE_BIND=all /AUTOSTART=logon /AUTOSTART_DELAY=30
```

`/CONSOLE_BIND` は `loopback` / `loopback_proxy` / `all` (省略すると既存の `guacwin.json` を
そのまま残す)、`/AUTOSTART` は `none` / `service` / `service-delayed` / `logon` / `keep`、
`/AUTOSTART_DELAY` は秒数、`/SKIP_RUNTIME` は実行環境の取得を省略、`/CLEAN_RUNTIME` は
実行環境を取り直す、`/REMOVE_DATA` はアンインストール時にデータも削除します。

---

## 管理コンソール

既定では <http://127.0.0.1:38180/> で待ち受けます。すべての画面が同じナビゲーションに
入っており、状態は 2 秒ごとに更新されます。

| 画面 | できること |
| --- | --- |
| ダッシュボード | 全体の状態、guacd と Tomcat の状態、起動・停止・再起動、最近のログ、Guacamole を開く |
| 接続 | 複数アカウントと接続の追加・編集・削除。RDP / VNC / SSH / Telnet / Kubernetes の項目がプロトコルに合わせて切り替わる。各接続は見出しバーのクリックでカードごと大きく折りたためる (すべて開く / すべて閉じる付き)。**接続診断** は、その接続先にこの PC から届くか、VNC ならサーバーが提示する認証方式まで確認して結果を表示する (パスワードは送らない) |
| Guacamole 設定 | `guacamole.properties` の標準項目を日本語の説明付きで編集 |
| XML エディタ | `user-mapping.xml` を Monaco Editor で編集 (構文強調、整形、保存前検証、`.bak` 作成) |
| ログ | guacd と Tomcat のライブログ (Server-Sent Events) |
| 設定 | ポート、管理コンソールの公開範囲 (3 モード)、待ち受けアドレス、メモリ、CPU、アクセラレータ、ヒープ、自動起動、ログインセッションの期限 (標準)、パス、GuacWin 自動起動設定を開くボタン |
| このアプリについて | バージョン、ビルド、制作元 (Hikaproj)、ライセンス (MIT)、構成コンポーネント |

ポートを変えた場合は、保存後に「再起動」で反映されます。管理コンソールは待ち受けアドレス
(公開範囲) と、起動ごとに変わるフォームトークンで保護されています。

### 管理コンソールの公開範囲 (3 モード)

管理コンソールをどこから開けるかを、設定画面・インストーラ・コマンドラインの 3 か所から
同じ値で選べます (`guacwin.json` の `consoleBindMode`)。変更は次回の起動 (Windows サービス
使用時はサービスの再起動) から反映されます。

| モード | 待ち受け | アクセスできる相手 | プロキシヘッダー |
| --- | --- | --- | --- |
| `loopback` (既定) | `127.0.0.1:38180` | この PC のブラウザだけ | 使わない (付いていても無視) |
| `loopback_proxy` | `127.0.0.1:38180` | この PC 上のリバースプロキシ経由 (Nginx / Caddy / IIS / Cloudflare Tunnel / Tailscale Serve など) | `X-Forwarded-Host` / `X-Forwarded-Proto` / `X-Forwarded-For` / `Forwarded` を信頼 |
| `all` | `0.0.0.0:38180` | LAN の他の端末 (`http://このPCのIP:38180/`) | 信頼しない (ブラウザの Host を使う) |

- `loopback` はローカル直結専用です。プロキシヘッダーは画面表示に使わず、付いていても
  拒否しません (ブラウザが開いた `Host` で表示します)。
- `loopback_proxy` はソケットを `127.0.0.1` に保ったまま、HTTPS を終端するローカル
  リバースプロキシ越しのアクセスを許可します。`X-Forwarded-Host` (または `Forwarded` の
  `host=`) を画面表示とリンクに使うため、`https://guac.example.com` のような外部名でも
  フォーム・API・XML 保存・起動 / 停止が通ります。ログにはプロキシ経由のホスト・スキーム・
  クライアントが残り、設定画面には「この画面へのアクセス」として表示されます。
  SSE (`/api/logs`) には `X-Accel-Buffering: no` と `Cache-Control: no-cache` を付けます。
- `all` は `0.0.0.0` で待ち受けます。`Host` や `Origin` は照合しません。状態変更には
  フォームトークンが必要です。**`0.0.0.0` は待ち受けるインターフェースで、
  接続先ではありません。** トレイ、2 つ目のコンソール、サービス、ショートカットが使う URL は
  常に `http://127.0.0.1:38180/` です。LAN から使うには Windows ファイアウォールで
  TCP 38180 の許可が必要です (管理者用インストーラで `0.0.0.0` を選ぶと自動で追加、
  または `guacwin firewall console-add`)。

v1.1.7 以降、`Origin` / `Referer` / `Sec-Fetch-Site` による拒否はありません。v1.1.4〜v1.1.6 は
これらを照合していたため、ブラウザの種類・ローカル HTTP フィルター・リバースプロキシの
違いで正しい操作まで 403 になっていました。

旧バージョンの `guacwin.json` (`consoleAddr` だけ) は、`0.0.0.0` なら `all`、それ以外は
`loopback` として読み込みます。既存のインストールを黙って狭めたり広げたりしません。

### ログインセッションの期限 (標準 / ユーザーごと)

Guacamole のログインセッションは、無操作のまま一定時間が過ぎると切れます。

- **標準 (全ユーザー共通)**: 「設定」画面の「ログインセッションの期限」で分数を指定するか、
  「無期限」を選びます。値は `guacamole.properties` の `api-session-timeout` に書き込まれます。
- **ユーザーごと**: 「接続」画面のアカウント設定で「標準に従う」「個別に指定 (分)」
  「無期限」から選びます。設定は `GUACAMOLE_HOME\guacwin-session-timeouts.json` に保存されます。

Guacamole 1.6.0 の期限は全ユーザー共通の 1 つだけです。個別の期限があるときは、GuacWin が
`api-session-timeout` をいちばん長い期限まで自動で広げ、Tomcat を内部ポート (公開ポート + 1000)
で待ち受けさせ、公開ポートのセッションゲートウェイがユーザーごとの無操作時間を適用します。
接続中のデスクトップ (WebSocket のトンネルが開いている間) は操作中として扱います。期限が
切れるとログイン画面に戻り、トークンは Tomcat 側でも破棄されます。全ユーザーが標準に従う
ときはゲートウェイを使わず、Guacamole 本体だけで動作します。

`api-session-timeout` に 0 を入れるとセッションがほぼ即時に切れる (Guacamole の仕様) ため、
画面では 1 分以上を必須にしています。

---

## コマンドライン

```
guacwin [console] [options]   管理コンソールを起動します (既定)
guacwin tray                  通知領域のアイコンとして常駐します
guacwin start [--wait]        スタックを起動します
guacwin stop                  スタックを停止します
guacwin restart               再起動します
guacwin status [--json]       状態を表示します
guacwin open                  Guacamole をブラウザで開きます
guacwin setup                 設定ファイルと CATALINA_BASE を作成します
guacwin vm prepare [--force]  guacd アプライアンスを取得・作成します
guacwin doctor                環境を点検します
guacwin firewall add|remove   Windows ファイアウォール規則を操作します
guacwin firewall console-add|console-remove
                              管理コンソールのポートの規則を操作します
guacwin console-bind [MODE]   管理コンソールの公開範囲を表示・変更します (loopback / loopback_proxy / all)
guacwin service <command>     Windows サービスを操作します (install / uninstall / start / stop / status / run)
guacwin autostart <command>   自動起動の OS 登録を確認・適用します (status / apply)
guacwin-autostart.exe         GuacWin 自動起動設定の GUI (UAC あり)
```

共通オプション: `--root DIR` / `--port N` / `--console-bind MODE` / `--no-browser` / `--no-autostart` / `--json`。

`guacwin console-bind` は引数なしで現在のモード・待ち受け・LAN の URL を表示し、
`guacwin console-bind all` のように指定すると `guacwin.json` に保存します (`all` で
管理者権限ならファイアウォール規則も追加)。インストーラはこのコマンドを呼ぶため、
画面・コマンド・インストーラで保存のしかたが 1 つです。

`guacwin autostart apply --mode before_logon --delay 30 --save --scope all` のように、
インストーラや GUI と同じ処理をコマンドからも実行できます (`--scope user` なら UAC 不要)。

---

## 組み込み Windows / 機能を削減した環境

Windows IoT Enterprise、Windows Embedded、LTSC、Windows Server Core のような環境でも
止まらないように、次の対策を入れてあります。

1. **`wmic` を使いません。** Go 側は `CreateToolhelp32Snapshot` と `QueryFullProcessImageNameW`、
   PowerShell 側は `Get-CimInstance` (無ければ `Get-Process`) でプロセスを調べます。
2. **PowerShell の古い環境**: `fetch-runtime.ps1` は PowerShell 3.0 以上で動きます。
   `Expand-Archive` が無い・壊れている場合は `System.IO.Compression.ZipFile`、
   さらに `Shell.Application` の順に試します。TLS 1.2 (と使えれば 1.3) を明示し、
   プロキシ (`-Proxy`) とオフラインキャッシュ (`runtime\cache\downloads`、`-Offline`) に対応します。
3. **WHPX が使えない場合**: `accel=whpx` で QEMU が起動できなければ、自動で `accel=tcg` に
   切り替えて再試行します。ログに「accel=tcg に切り替えて再試行します」と残ります。
4. **ファイアウォールサービスが停止している場合**や、規則の追加に失敗してもインストールは続行します
   (LAN 公開を使う場合だけ必要です)。
5. **日本語・空白を含むパス**: すべてのコマンドラインを `CommandLineToArgvW` の規則で
   引用符処理し、`C:\Program Files` や `C:\ユーザー\...` でも動くことを単体テストで確認しています。
6. **外部 DLL に依存しません。** 3 つの exe はすべて `CGO_ENABLED=0` の純 Go です。

---

## 接続先とローカル IP (QEMU 内の guacd)

guacd は QEMU の仮想マシン (Alpine Linux) の中で動き、その外側の Windows とは
QEMU のユーザーモードネットワーク (SLIRP, `10.0.2.0/24`) でつながっています。

| 接続先として書く値 | guacd から見た意味 | そのまま使えるか |
| --- | --- | --- |
| `192.168.x.x` / `10.x.x.x` / `172.16-31.x.x` | ホストが届く LAN の機器 | 使えます (NAT 経由) |
| `169.254.x.x` | リンクローカル | ホストが届けば使えます |
| ホスト名 (`desktop.lan` など) | ホストの DNS で解決 | 使えます |
| `10.0.2.2` | **この Windows PC 自身** (ホストのループバック) | 使えます |
| `127.0.0.1` / `localhost` / `::1` | 仮想マシン自身 | そのままではこの PC に届きません |

このため、接続先に `127.0.0.1` や `localhost` を入れて保存すると、GuacWin が
`10.0.2.2` に自動で変換します (「接続」画面に変換の案内が出ます)。既存の接続は
「接続」画面の「すべて 10.0.2.2 に変換」でまとめて直せます。`guacwin doctor` でも
該当する接続を一覧できます。

`-netdev user` は `restrict=off` を明示しており、VM 内にファイアウォールや到達制限は
ありません。`10.0.2.0/24` を LAN で実際に使っている場合だけ、そのセグメントの機器とは
アドレスが重なるため、ホスト名か別のセグメントの IP を使ってください。

### 繋がらないときは「アプライアンス内のネットワーク診断」

ダッシュボードの「アプライアンス内のネットワーク診断」は、guacd が動いている Alpine の
中で `ip addr` / `ip route` / `/etc/resolv.conf` を読み、指定した接続先へ TCP で届くかを
確かめます。診断は QEMU のシリアル (制御チャネル) 経由なので、ゲストのネットワークが
落ちていても動きます。

- `iface=none` と出る: NIC ドライバか `-device` の問題です。ログの `[guacd-net]` 行を見てください。
- アドレスはあるのに `NETTEST` が `unreachable`: ゲストから先 (ホストのルーティング、
  LAN、相手側のファイアウォール) を確認してください。`10.0.2.2` は常にこの PC です。
- `127.0.0.1` を入れた場合は、guacd から見たこの PC の `10.0.2.2` に読み替えて試します。

### QEMU 内デバッグ SSH (既定 OFF)

ダッシュボードの「QEMU 内 SSH」を有効にすると、guacd が動いている Alpine に `root` で
ログインできます。診断だけでは分からないときに使います。

- 接続先は、標準 NAT では `127.0.0.1:34823` (この PC のループバックのみ)、単独 IP モードでは
  アプライアンスの LAN アドレスの 22 番です。
- パスワードは「ランダム」(有効にするたびに 14 文字を発行) と「固定」(設定画面で決めた値を
  保存して使い回す) から選べます。
- 有効期限は 15 分 / 30 分 / 60 分 / 3 時間 / **無期限** から選べます。時間が来るか、スタックを
  停止すると `dropbear` が止まり、Guacamole の接続エントリも削除されます。
- 設定画面の「再起動後も維持する」を有効にすると、GuacWin や PC を再起動しても起動時に
  自動で SSH が開き、固定パスワードでそのまま入れます。
- あわせて Guacamole に接続 `QEMU Debug SSH` が追加されます (プロトコル SSH、ホスト
  `127.0.0.1`、ユーザー `root`、発行したパスワード)。Guacamole にログインし直すと一覧に出ます。

CLI でも設定できます。

```
guacwin ssh set --password-mode fixed --password "Example-Pass-1234" --lifetime indefinite --persist on
```

### guacd が応答しているかを確かめる

「Guacamole に繋がらない」ときは、ダッシュボードの guacd カードにある
「guacd の応答を確認」を押してください。この PC から guacd へ Guacamole プロトコルの
ハンドシェイクを行い、結果を表示します (`POST /api/guacd-probe`)。TCP が開いただけでは
判定しないので、ゲストがまだ guacd を起動していない場合は「応答なし」になります。

---

## 単独 IP (ブリッジ / TAP) モード

標準の NAT では、アプライアンスは QEMU の中の `10.0.2.15` で、Windows からは
`127.0.0.1:34822` に見えます。単独 IP モードでは、TAP 仮想アダプターを通して
アプライアンス自身が LAN 上の 1 台 (`192.168.x.x` など) になります。

準備:

1. TAP 仮想アダプターを用意します。GuacWin には OpenVPN 公式の TAP-Windows ドライバ
   (`tap-windows-9.24.7-I601-Win10.exe`) を取得して導入する機能があります。
   - 管理コンソール「設定」→「TAP ドライバを導入 (UAC 昇格)」
   - `guacwin network install-tap`
   - `scripts\fetch-runtime.ps1 -InstallTapDriver`
   - 管理者用インストーラーの「guacd アプライアンスのネットワーク」ページ (「TAP を導入」、
     または「未導入なら自動で導入する」)
   いずれも HTTPS で取得し、SHA-256 を確認してから `/S` でインストールします。
2. そのアダプターと物理 NIC を Windows の「ブリッジ接続」でつなぎます。
3. アダプターの「接続名」(例: `GuacWin-TAP`) を設定します。`guacwin network tap-adapters`
   または設定画面の「TAP アダプターを検出」で、今ある接続名を選べます。
   **接続名は半角英数字にしてください。** QEMU は接続名を ANSI コードページで読むため、
   「イーサネット 2」「ローカル エリア接続」のような日本語の名前は開けません
   (`tap: Could not open`)。v1.1.6 はドライバ導入時に半角名へ自動で変更します。既にある
   日本語名のアダプターは `guacwin network tap-rename` または設定画面の「半角の名前に変更」で
   変更できます (UAC 昇格)。

設定 (どれでも同じ `guacwin.json` を更新します):

- インストーラーの「guacd アプライアンスのネットワーク」ページ
- 管理コンソールの「設定」→「アプライアンスのネットワーク」
- `guacwin network bridged --tap "GuacWin TAP" --ip-mode static --ip 192.168.1.50 --prefix 24 --gateway 192.168.1.1 --dns 192.168.1.1,8.8.8.8`
- `guacwin.json` の `vm.networkMode` / `tapAdapter` / `ipMode` / `ipAddress` / `prefixLength` / `gateway` / `dns`

DHCP を選ぶと、起動時にルーターからアドレスを取得します。反映にはスタックの再起動が必要です。

### 現在の VM IP の表示

アプライアンスが実際に持っている IPv4 アドレス・プレフィックス長・デフォルトゲートウェイ・DNS は、
2 本目のシリアル (制御チャネル) の `NET` レポートから取得します。起動時、10 秒ごと、
`/api/status` の表示時に更新され、次の場所に同じ値が出ます。

- ダッシュボードの guacd カード: 「現在の VM IP」「ゲートウェイ (VM)」「DNS (VM)」
- 設定画面のネットワーク表: 現在の VM IP・取得時刻・一時 SSH の接続先
- `guacwin status`: ネットワークモード、現在の VM IP、guacd と SSH の接続先
- `guacwin doctor`: ネットワークモード、TAP の検出結果、現在の VM IP
- 「QEMU 内デバッグ SSH」の接続先

NAT では `10.0.2.15` (QEMU ユーザーモードの内部アドレス)、単独 IP では `192.168.x.x` などが
出ます。まだ取得できていないときは「取得中...」と表示し、設定値で代用しません。静的 IP の設定と
実際のアドレスが違う場合は、実際のアドレスを使い、ログに警告を出します。DHCP でアドレスが
変わった場合は `guacamole.properties` を更新し、再起動が必要なことをログに残します。

TAP アダプターの検出と導入だけを CLI で行う場合:

```
guacwin network tap-adapters
guacwin network tap-adapters --json
guacwin network tap-adapters --first            # QEMU が開ける接続名を 1 つ出力
guacwin network tap-adapters --first --rename   # 必要なら半角名に変更してから出力
guacwin network tap-rename                      # 検出した日本語名を GuacWin-TAP に変更
guacwin network install-tap
guacwin network install-tap --file C:\path\tap-windows-9.24.7-I601-Win10.exe
```

`tap-adapters --json` は `qemuSafe` (その名前を QEMU が開けるか)、`suggestedName`、
`bridges`、`bridgeMembers`、`bridged` (その TAP がブリッジに入っているか) も返します。
起動前にも同じ点検を行い、名前が使えない・アダプターが見つからない場合は、DHCP を待たずに
理由と対処を表示して停止します。

サイレントインストールでは `/NETWORK=bridged /TAP="GuacWin TAP" /IP_MODE=static /IP=192.168.1.50
/PREFIX=24 /GATEWAY=192.168.1.1 /DNS=192.168.1.1,8.8.8.8` を使います。

---

## トラブルシューティング

| 症状 | 確認すること |
| --- | --- |
| RDP が 1 秒未満で切れ、ログに `Security negotiation failed (wrong security type?)` と出る | v1.1.8 で修正しました。v1.1.7 までは新しい RDP 接続に `security=nla` を固定で書き込んでいたため、NLA を受け付けないサーバー (xrdp、NLA を無効にした Windows、macOS など) では接続要求の直後に拒否されていました。v1.1.8 は既定を「サーバーとネゴシエーション (any)」にし、既存の `security=nla` は起動時に自動で外します。`nla-ext` / `tls` / `rdp` を明示した接続はそのままです |
| VNC がつながらない (`Unable to connect to VNC server.`) | 「接続」ページの各 VNC 接続にある **接続診断** を押してください。サーバーが提示する認証方式を読んで、つながるかどうかをその場で表示します (パスワードは送りません)。v1.1.9 のアプライアンスが使えるのは **認証なし (1)** / **VNC パスワード (2 / VncAuth)** / **TightVNC (16)** です。**RealVNC の暗号化 (RSA-AES / 5・6)** や **UltraVNC の MS-Logon II** だけのサーバーは libvncclient が実装していないため接続できません (RealVNC は「認証: VNC パスワード」「暗号化: オフ/可能ならオン」に変更してください)。**VeNCrypt (19) だけ**のサーバーも、自己署名証明書だと TLS の検証で失敗します (サーバー側で VNC パスワードも有効にしてください)。パスワード違いでも同じメッセージで即座に切れます |
| 「別のサイトからの操作は拒否しました (Origin/Referer: null)」と出る | v1.1.7 で、この拒否自体をなくしました。Origin / Referer / Sec-Fetch-Site / Host ではもう 403 になりません。v1.1.6 以前の版を使っている場合は v1.1.7 へ更新してください。403 が出るのはフォームトークンが合わないとき (画面を開き直すと新しいトークンになります) だけです |
| SSH の接続が `Aborted. See logs.` / `PTY request failed` で切れる | v1.1.7 で修正しました。v1.1.6 までのアプライアンスはフォントが無く (ターミナルの初期化に失敗)、`devpts` のマウント漏れで PTY も作れませんでした。v1.1.7 のアプライアンスへ入れ直してください (`guacwin vm prepare --force`) |
| 単独 IP モードで TAP アダプターがない | 管理コンソール「設定」の「TAP ドライバを導入」を押すか、`guacwin network install-tap` を実行します。導入後は「TAP アダプターを検出」で接続名を選びます |
| 単独 IP モードで DHCP のアドレスが取れない | `guacwin doctor` の「TAP の設定」「TAP のブリッジ」を確認します。TAP 名が「イーサネット 2」のような日本語だと QEMU は開けません (v1.1.6 は導入時に `GuacWin-TAP` へ変更します。既存のものは `guacwin network tap-rename`)。TAP と物理 NIC が「ブリッジ接続」になっているかも確認してください |
| 現在の VM IP が「取得中...」のまま | スタックが起動しているか確認します。起動直後は数秒かかります。QEMU が動いていれば「アプライアンス内のネットワーク診断」で `iface=` と `mode=` を確認できます |
| 起動しても Guacamole から接続できない | ダッシュボードの「guacd の応答を確認」を押す。応答なしなら guacd が起動していません。「アプライアンス内のネットワーク診断」でゲスト側の IP・経路を確認 |
| 管理コンソールが開かない | `guacwin status` で状態を確認。ポート 38180 が他のプログラムに使われていないか |
| 「実行環境が未取得です」 | `scripts\fetch-runtime.ps1` を実行するか、インストーラの「実行環境の取得を再実行」 |
| QEMU がすぐ終了する | `runtime\qemu` に `SDL3.dll`、`bios-256k.bin`、`linuxboot_dma.bin` があるか。`guacwin doctor` が点検します |
| WHPX で起動しない | 自動で TCG に切り替わります。ログで確認してください。`guacwin doctor` は検出したアクセラレータを表示します |
| ログイン後に画面が止まる | 接続名に日本語を使っていないか (Guacamole 1.6.0 の制約)。接続画面が半角名の候補を提示します |
| サービスが開始しない | `guacwin-autostart.exe` で状態を確認。`sc query GuacWin` の STATE と開始方法。開始方法が「無効」になっていないかも確認します |
| インストーラーで「Windows サービス GuacWin を登録できませんでした」と出る | v1.1.9 で、登録は `sc.exe` ではなく Windows のサービス API を直接呼ぶようにしました (パスに空白があっても崩れず、32bit のインストーラーからでも 64bit のサービス マネージャーに届きます)。Windows が返した内容は `インストール先\installer\service-install.log` に残ります。権限不足 (`FAILED 5` / アクセス拒否) のときだけ「管理者として実行」が必要で、削除待ち (1072)・既に存在 (1073)・タイムアウトは時間をおけば通ります。スタートメニューの「GuacWin 自動起動設定」からも登録できます |
| 管理者として開いているのに「管理者権限がありません」と出る | v1.1.9 で修正しました。v1.1.8 までは管理者グループの SID を作る `AllocateAndInitializeSid` に引数が 1 つ足りず、スタックの内容しだいで「管理者ではない」と判定されることがありました。v1.1.9 は昇格トークン (`TokenElevation`) と所属グループの両方を見て、読めなかったときは「読めませんでした」と理由をログに出します |
| 自動起動設定アプリが固まる / 閉じても直らない | v1.1.6 で状態の読み取りを背景実行にし、`sc.exe` / `schtasks.exe` / `reg.exe` に 15 秒のタイムアウトを付けました。8 秒で読めない項目は「読み取りの注意」として表示し、画面は操作できます。「状態を再読み込み」で再取得、固まったウィンドウはもう一度起動すると新しいウィンドウが開きます |
| アンインストールでデータを残した | 再インストールすると `runtime\` と設定を再利用します。完全に消すには `/REMOVE_DATA` |
| 画面の文字が小さい | 3 つの exe は Per-Monitor V2 の DPI 対応です。Windows の表示設定に従います |

ログは `%ProgramData%\GuacWin\logs` (管理者用)、`%LOCALAPPDATA%\GuacWin\logs`
(ローカルユーザー用)、展開先の `data\logs` (ポータブル) にあります。

---

## セキュリティ

- 管理コンソールは `127.0.0.1` でのみ待ち受け、Host ヘッダーとフォームトークンで保護します。
- guacd は標準 NAT では `127.0.0.1` にのみポートフォワードされます。LAN から直接 guacd に接続することはできません。単独 IP モードは、利用者が TAP アダプターを用意して明示的に有効にしたときだけ使われます。
- Guacamole の待ち受けアドレスは既定で `127.0.0.1` です。LAN 公開は設定画面で明示的に切り替えます。
- `user-mapping.xml` はデータフォルダー内に作成され、権限は現在のユーザーのみです。
- リモート先のパスワードは、必要に応じて SHA-256 ハッシュで保存できます。
- ダウンロードする実行環境は公式配布元のみです。`guacamole.war` は SHA-512 を検証します。

---

## ディレクトリ構成 (ソース)

```
src\
  app\        コマンドラインと各モードの組み立て (console / tray / service / autostart)
  cmd\        guacwin / guacwin-tray / guacwin-autostart の main
  config\     guacwin.json の読み書き、ルート解決 (.installed / .userinstall)
  console\    管理コンソール (HTTP、テンプレート、静的ファイル、Monaco)
  gui\        GuacWin 自動起動設定の Win32 GUI
  guacxml\    guacamole.properties と user-mapping.xml
  platform\   Win32 API (プロセス、サービス、自動起動、UAC、ポート)
  supervisor\ guacd と Tomcat の起動・停止・監視 (アクセラレータのフォールバック)
  tomcat\     Tomcat と JRE の準備、MIME 設定
  tray\       通知領域
  vm\         guacd アプライアンスの取得・組み立て
installer\    NSIS (管理者用 / ユーザー用)、言語、ライセンス
build\winres\ 実行ファイルのリソース定義 (バージョン情報、マニフェスト、アイコン)
assets\       アイコン、バッジ、構成図
docs\i18n\    ほかの言語の README
scripts\      ビルド、取得、点検、スモークテスト
wiki\         GitHub Wiki の元
```

---

## ビルドとテスト

```bash
# 3 つの exe (Windows/amd64、CGO 無効)
./scripts/build-launcher.sh

# 実行ファイルのリソース (バージョン情報・マニフェスト・アイコン) を作り直す
go install github.com/tc-hib/go-winres@latest
./scripts/make-winres.sh

# 配布物 (両方のインストーラ、zip 一式)
./scripts/make-dist.sh

# 点検
go vet ./...
go test ./... -count=1
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./...
python3 scripts/check-emoji.py
python3 scripts/check-powershell.py
python3 scripts/dev-smoke-test.py --binary ./dist/guacwin-linux
```

`dev-smoke-test.py` は Linux 版のバイナリで管理コンソールの画面と API を一通り動かします
(QEMU と Tomcat は起動しません)。ポータブル版の動作は `data\`、`runtime\`、`logs\` を
展開先に作ること、`doctor` がポータブルのパスで動くことを同じテストで確認します。

---

## ライセンス

GuacWin 本体は **MIT License** (`Copyright (c) 2026 Hikaproj`) です。全文は [LICENSE](LICENSE)。

実行時に利用するサードパーティ (Apache Guacamole / Apache Tomcat / Eclipse Temurin /
QEMU / SDL3 / Alpine Linux / Monaco Editor) は、それぞれのライセンスに従います。
バージョン、ライセンス、取得元、ソースコードの入手先は
[THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md) にまとめています。

---

## ドキュメント

- [English](docs/i18n/README.en.md) / [简体中文](docs/i18n/README.zh-CN.md) / [繁體中文](docs/i18n/README.zh-TW.md) / [한국어](docs/i18n/README.ko.md) / [Español](docs/i18n/README.es.md) / [Français](docs/i18n/README.fr.md) / [Deutsch](docs/i18n/README.de.md)
- [Wiki](https://github.com/hikaproj/guacamole-windows/wiki): インストール、構成、設定と接続、ポータブル版、セキュリティ、トラブルシューティング、ソースからのビルド
- [CHANGELOG.md](CHANGELOG.md)
- [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md)
