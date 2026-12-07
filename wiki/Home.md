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

## この版 (v1.1.3) のポイント

- **QEMU 内のネットワーク疎通を根本から直しました。** NIC ドライバの読み込みと
  インターフェースの出現を待ち、DHCP がだめでも SLIRP の固定アドレス (`10.0.2.15/24`、
  GW `10.0.2.2`、DNS `10.0.2.3`) を設定し、`10.0.2.2` への ping が通るまでリンクを
  上げ直して確認します。`10.0.2.2` (この PC) も `192.168.x.x` / `10.x.x.x` (LAN) も
  そのまま使えます。
- **アプライアンス内のネットワーク診断**をダッシュボードに追加しました。guacd から見た
  アドレス・経路・DNS と、接続先への TCP 疎通を、シリアル経由で確認できます (ゲストの
  ネットワークが落ちていても動きます)。
- **QEMU 内デバッグ SSH** を追加しました。既定は OFF。コンソールで有効にすると 14 文字の
  一時パスワードを発行し、`127.0.0.1:34823` (ループバックのみ) から `root` でログインできます。
  有効時間の経過・スタック停止で自動的に閉じ、Guacamole の接続エントリも削除します。
- アプライアンスにバージョンを持たせ、`guacwin vm prepare` と起動時に古いイメージを
  自動で作り直すようにしました。v1.1.2 から上げても、古いアプライアンスが残って
  直らないことはありません。
- 管理コンソールの公開範囲 3 モード、Windows サービスからのコンソール起動、
  ユーザーごとのセッション期限はそのまま使えます。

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
