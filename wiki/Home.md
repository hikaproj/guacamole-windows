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

## この版 (v1.1.7) のポイント

管理コンソールの Origin / Referer 制限を削除しました。

- **「別のサイトからの操作は拒否しました (Origin が管理コンソールのアドレスと一致しません)」を廃止。**
  v1.1.4〜v1.1.6 は、状態を変える POST の `Origin` / `Referer` / `Sec-Fetch-Site` を Host と
  照合し、一致しなければ 403 を返していました。ブラウザのフォーム送信 (`Origin: null`)、
  ローカルの HTTP フィルター、リバースプロキシなど、環境によって正しい操作まで弾かれました。
  v1.1.7 はこれらを理由に要求を拒否しません。`Origin: null`、別サイトの Origin、
  `Sec-Fetch-Site: cross-site`、別ホスト名の `Host`、`X-Forwarded-Host` / `Forwarded` の
  いずれでも、画面と操作はそのまま動きます。保護は待ち受けアドレス (公開範囲) と、
  起動ごとに変わるフォームトークンです。トークンなし・不一致の状態変更は従来どおり 403 です。

### アプライアンスの SSH ターミナル

- **SSH / Telnet / Kubernetes のターミナルが起動できなかった問題を修正。** アプライアンスに
  フォントが無く、`Unable to set initial font` で接続が中断していました。`font-dejavu` を
  同梱しました。あわせて `devtmpfs` の後に `/dev/pts` を作らず `devpts` をマウントしていた
  ため PTY を作れなかった問題 (`PTY request failed` / `Unable to allocate PTY`) も直しました。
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
