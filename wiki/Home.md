# GuacWin - Windows ネイティブ Apache Guacamole ランナー

GuacWin は、Apache Guacamole を Windows でそのまま使えるようにするランチャーです。
WSL も Docker も使わず、公式の `guacamole.war` を Windows ネイティブの Tomcat で配信し、
公式 `guacd` を QEMU 上の小さな Alpine Linux アプライアンスで動かします。

## 最初に読むページ

| 目的 | ページ |
| --- | --- |
| 仕組みを知りたい | [Architecture](Architecture) |
| インストールしたい | [Installation Guide](Installation-Guide) |
| 自動起動とサービスを設定したい | [Auto-Start and Service](Auto-Start-and-Service) |
| USB メモリで持ち歩きたい | [Portable Edition](Portable-Edition) |
| 接続先を追加したい | [Configuration and Connections](Configuration-and-Connections) |
| 自分でビルドしたい | [Building from Source](Building-from-Source) |
| 動かない | [Troubleshooting](Troubleshooting) |
| セキュリティを確認したい | [Security](Security) |

## 3 分でわかる全体像

```
ブラウザ --> Tomcat (java.exe) --> guacd (QEMU ゲスト) --> RDP/VNC/SSH の接続先
            guacamole.war          Alpine Linux 3.25
            127.0.0.1:38080        127.0.0.1:34822
```

1. `guacwin.exe` が管理コンソール (`http://127.0.0.1:38180/`) を開きます。
2. 「起動」を押すと、QEMU が Alpine の RAM ディスクを起動して `guacd` を待ち受けます。
3. 続いて Tomcat が `guacamole.war` を展開し、`guacd` に接続します。
4. ブラウザで `http://127.0.0.1:38080/guacamole/` を開くと、接続の一覧が表示されます。

## この版 (v1.1.10) のポイント

メモリ使用量を実測ベースで下げました。機能を減らさず、安定性も落としていません。

- **guacd VM の既定メモリを 512 MB → 384 MB に変更。** 3 接続を同時に開いても
  ゲストの使用量は約 190 MB で、6 接続を同時に開くテストでも余裕があり OOM は起きません。
  256 MB では 6 接続時に OOM killer が guacd を終了したため、384 MB を採用しています。
- **Tomcat のヒープを既定 768 MB → 384 MB、起動時の確保を 256 MB → 32 MB に変更。**
  必要に応じて広がり、ヒープが 512 MB 以下なら SerialGC、512 MB を超えるなら G1GC と
  定期 GC を使います。設定画面で 1024〜2048 MB に増やしている値はそのままです。
- **TCG 実行時の QEMU 翻訳キャッシュ (tb-size) を 32 MB に上限指定。** 実測で約 45 MB
  減り、起動時間は同じでした。WHPX には付けません。
- **既存設定の一度きりの移行。** v1.1.9 以前の既定値 (512 MB / 768 MB) のままの
  `guacwin.json` は、初回起動時に新しい既定値 (384 MB / 384 MB) へ自動で切り替わります。
  設定画面などでユーザーが変更した値は上書きしません。

## v1.1.9 の修正

VNC の切り分け、インストーラーのサービス登録、完了画面、自動起動設定の権限判定を直しました。

- **VNC の「接続診断」を追加。** 「接続」ページの各接続にボタンが付き、その接続先にこの PC から
  届くか、VNC ならサーバーが提示する認証方式までを読み取って結果を表示します (パスワードは
  送りません)。`Unable to connect to VNC server.` の 1 行だけで終わらせず、RealVNC の
  暗号化 (RSA-AES) なのか、VeNCrypt だけのサーバーなのか、単に届いていないのかが分かります。
  アプライアンスの VNC クライアント (libvncclient 0.9.15) が確実に使えるのは **認証なし** /
  **VNC パスワード (VncAuth)** / **TightVNC** です。
- **インストーラーのサービス登録を根本修正。** 登録は `sc.exe` ではなく Windows のサービス API
  (`CreateService` / `ChangeServiceConfig` / `DeleteService`) を直接呼ぶようにしました。パスに
  空白があってもコマンドラインが二重に解釈されず、32bit のインストーラーからでも 64bit の
  サービス マネージャーに同じように届きます。失敗の種類 (権限不足 / 削除待ち / 既に存在 /
  タイムアウト) を分けて表示し、Windows が返した内容は
  `インストール先\installer\service-install.log` に残します。
- **完了画面に「GuacWin 自動起動設定を開く」を追加。** 「管理コンソールを起動」「README を開く」と
  並ぶ独立したチェックボックスで、8 言語に対応しています。
- **「管理者として開いているのに管理者権限がないと言われる」を修正。** 管理者グループの SID を
  作る `AllocateAndInitializeSid` の引数が 1 つ足りず、スタックの内容しだいで「管理者ではない」
  と判定されることがありました。昇格トークン (`TokenElevation`) とグループ所属の両方で判定し、
  読めなかったときは理由を表示するようにしました。

## v1.1.8 の修正

RDP が 1 秒もたたずに切れる原因を特定して修正しました。

- **RDP のセキュリティモードが NLA 固定で保存されていた。** v1.1.7 までは、管理コンソールで
  新しく作る RDP 接続に `security=nla` を必ず書き込んでいました (サンプル接続も同じ)。
  FreeRDP はサーバーとネゴシエーションする前に NLA を要求するため、NLA を受け付けない
  サーバー (xrdp、NLA を無効にした Windows、macOS など) は接続要求をその場で拒否し、guacd は
  0.4 秒ほどで `RDP server closed/refused connection: Security negotiation failed
  (wrong security type?)` を出して切断していました。ポートは開いていて他のクライアントからは
  繋がるのに GuacWin だけ即座に戻る、という症状になります。
- **既定を「既定 (any) = サーバーとネゴシエーション」に変更。** サーバーが NLA を要求すれば
  そのまま NLA、TLS だけなら TLS、どちらも無ければ RDP 暗号化を使います。NLA が必要な
  Windows サーバーでも従来どおり繋がります。
- **既存の `security=nla` は起動時に自動で外します。** `nla-ext` / `tls` / `rdp` /
  `vmconnect` など明示的に選んだ値はそのまま残します。外した接続名はログに 1 行ずつ出ます。
- **VNC の切り分け結果を明記。** パスワード認証 (VncAuth) の VNC サーバーへは、アプライアンス
  経由でも画面が届くことを TigerVNC で確認しました。パスワード違いや VeNCrypt / MS-Logon の
  サーバーでは `Unable to connect to VNC server.` で即座に失敗します (Guacamole の VNC
  クライアントの制約)。VNC が 1 秒で切れるときは、サーバー側の認証方式とパスワードを
  確認してください。

### v1.1.7 の修正

- 管理コンソールの Origin / Referer / Sec-Fetch-Site / Host による拒否を廃止しました
  (保護は待ち受けアドレスとフォームトークンのみ)。`Origin: null`、別サイトの Origin、
  `Sec-Fetch-Site: cross-site`、別ホスト名の `Host` でも画面と操作はそのまま動きます。
- SSH / Telnet / Kubernetes のターミナルが起動できなかった問題を修正しました。アプライアンスに
  フォントが無く `Unable to set initial font` で接続が中断していました (`font-dejavu` を同梱)。
  あわせて `devtmpfs` の後に `/dev/pts` を作らず `devpts` をマウントしていたため PTY を
  作れなかった問題 (`PTY request failed` / `Unable to allocate PTY`) も直しました。
  古いアプライアンスは `guacwin vm prepare --force` で入れ直してください。

### v1.1.6 までの修正

- **単独 IP モードで TAP が動かなかった原因を修正。** QEMU の Windows TAP バックエンドは
  接続名を ANSI コードページで読み、UTF-8 の引数と `strcmp` で比べます。日本語 Windows が
  付ける「イーサネット 2」「ローカル エリア接続」は決して一致せず、QEMU は
  `tap: Could not open` を出してネットワークなしで起動していました。v1.1.6 はドライバ導入時に
  TAP アダプターを `GuacWin-TAP` のような半角名へ自動で変更し、既存の日本語名も
  `guacwin network tap-rename` で変更できます。起動前の点検で、名前・存在・ブリッジ接続を
  確かめてから QEMU を起動します。
- **自動起動設定アプリが固まる問題を修正。** 状態表示を UI スレッドで行い、`sc.exe` /
  `schtasks.exe` / `reg.exe` にタイムアウトがなかったため、Windows が応答しないと
  ウィンドウが固まり、開き直しても同じところで固まっていました。すべての外部コマンドに
  15 秒のタイムアウトを付け、状態は 8 秒の予算でバックグラウンドで読み、`PostMessage` で
  UI に反映します。ウィンドウとメッセージ ループは `runtime.LockOSThread()` で同じ
  スレッドに固定し、閉じるときは確実に終了します。設定ファイルが壊れていても画面は開きます。

v1.1.5 までの機能 (アプライアンスの現在 IP の表示、OpenVPN 公式 TAP-Windows ドライバの導入、
単独 IP モード、QEMU 内デバッグ SSH、管理コンソールの 3 つの公開範囲、ユーザーごとの
セッション期限) はそのまま使えます。

## 動作環境

| 項目 | 要件 |
| --- | --- |
| OS | Windows 10 (1809 以降) / Windows 11、64 bit |
| メモリ | 4 GB 以上を推奨 |
| ディスク | 約 700 MB |
| 権限 | ポータブル版とローカルユーザー版は不要、管理者用インストーラは管理者 |
| 仮想化 | 任意。WHPX が有効なら高速、無効でも TCG で動作 |

## 構成コンポーネント

| コンポーネント | バージョン | 役割 |
| --- | --- | --- |
| Apache Guacamole (`guacamole.war`) | 1.6.0 | ブラウザ側のクライアント |
| guacd (`guacamole-server`) | 1.6.0 | RDP/VNC/SSH をプロキシするデーモン |
| Apache Tomcat | 9.0.x | `guacamole.war` を配信するサーブレットコンテナ |
| Eclipse Temurin JRE | 21 | Tomcat の実行環境 |
| Alpine Linux | 3.25 | guacd を動かすゲスト OS (RAM ディスク) |
| QEMU | 10.x | ゲストの実行 |

いずれも公式配布物を `scripts\fetch-runtime.ps1` で取得します。

## よく使うコマンド

```powershell
guacwin console          # 管理コンソール (既定)
guacwin tray             # 通知領域に常駐
guacwin start --wait     # 前面で起動
guacwin stop             # 停止
guacwin status           # 状態
guacwin doctor           # 環境の点検
guacwin vm prepare       # guacd アプライアンスの作成
```

## 3 つの入り方

| | 管理者用インストーラ | ローカルユーザー用インストーラ | ポータブル版 |
| --- | --- | --- | --- |
| ファイル | `GuacWin-Setup-1.1.2.exe` | `GuacWin-Setup-User-1.1.2.exe` | `GuacWin-Portable-1.1.2.zip` |
| UAC | 必要 | 不要 | 不要 |
| プログラム | `C:\Program Files\GuacWin` | `%LOCALAPPDATA%\Programs\GuacWin` | 展開先 |
| データ | `%ProgramData%\GuacWin` | `%LOCALAPPDATA%\GuacWin` | `data\` |
| サービス | 登録できる | 使わない | 使わない |
| 自動起動 | ログオン前 / ログオン後 | ログオン後 | ログオン後 |

## ライセンスと帰属

GuacWin 本体は MIT License (`Copyright (c) 2026 Hikaproj`) です。
Apache Guacamole / Apache Tomcat は Apache License 2.0、QEMU と Alpine のカーネルは GPL-2.0、
Eclipse Temurin は GPL-2.0 + Classpath Exception、SDL3 は zlib、Monaco Editor は MIT です。
バージョンと取得元は `THIRD-PARTY-NOTICES.md` にまとめています。
本プロジェクトは Apache Software Foundation とは関係ありません。
