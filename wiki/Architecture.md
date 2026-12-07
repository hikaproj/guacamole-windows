# Architecture

GuacWin は 3 つのプロセスで構成されます。すべて Windows 上で動き、WSL も Docker も使いません。

```mermaid
flowchart LR
    subgraph PC["Windows PC"]
        B["ブラウザ<br/>Edge / Chrome / Firefox"]
        subgraph GW["guacwin.exe"]
            W["管理コンソール<br/>127.0.0.1:38180"]
            S["スーパーバイザ<br/>(起動・停止・監視)"]
        end
        T["Tomcat 9<br/>java.exe<br/>127.0.0.1:38080"]
        Q["QEMU<br/>qemu-system-x86_64.exe"]
        subgraph VM["Alpine Linux 3.25 (RAM ディスク)"]
            G["guacd 1.6.0<br/>0.0.0.0:4822"]
        end
        D[("data\\guacamole<br/>user-mapping.xml<br/>guacamole.properties")]
    end
    R["RDP / VNC / SSH の<br/>接続先"]

    B -->|HTTP| W
    B -->|HTTP/WebSocket| T
    W -->|状態・操作| S
    S -->|起動・停止| T
    S -->|起動・停止| Q
    T --> D
    T -->|guacd プロトコル<br/>127.0.0.1:34822| Q
    Q -.->|hostfwd tcp:127.0.0.1:34822-:4822| G
    G -->|RDP 3389 / VNC 5900 / SSH 22| R
```

## 自動起動とサービス

`guacwin-autostart.exe` は Win32 API だけで作った設定アプリです。マニフェストで
`requireAdministrator` を要求し、サービスと自動起動を 1 画面で操作します。
管理コンソールの「設定」と通知領域のメニューからも開けます。

自動起動は 4 方式です。

| 方式 | 実体 |
| --- | --- |
| なし | 何も登録しない |
| ログオン前 (自動) | サービス `GuacWin`、`start=auto` |
| ログオン前 (遅延自動) | サービス `GuacWin`、`start=delayed-auto` |
| ログオン後 | HKCU の Run キー、`guacwin-tray.exe --autostart-delay N` |

## プロセスとポート

| プロセス | 実行ファイル | 待ち受け | 備考 |
| --- | --- | --- | --- |
| 管理コンソール | `guacwin.exe` (サービス / トレイ / console) | `127.0.0.1:38180` | ループバックのみ。Host 検証 + トークン |
| Tomcat | `runtime\jre\bin\java.exe` | `127.0.0.1:38080` | 設定で `0.0.0.0` に変更可能 |
| セッションゲートウェイ | 同じ `guacwin.exe` プロセス | `127.0.0.1:38080` (公開) | ユーザーごとの期限があるときだけ。Tomcat は +1000 の内部ポート |
| guacd | QEMU ゲスト | ホスト `127.0.0.1:34822` | ゲスト内は `0.0.0.0:4822` |
| Tomcat 停止用 | (同一 JVM) | `127.0.0.1:38005` | `SHUTDOWN` コマンドのみ |

ポートは `config\guacwin.json` で変更できます。重複するポート番号は保存時に拒否されます。

## サービスの管理コンソール

サービスは管理コンソールも同じプロセスで起動します。`/api/status` に `product`、
`version`、`service` を含めて返し、後から起動したトレイや `guacwin console` は
`data\console.token` のトークンを使ってそのコンソールを操作します。管理コンソールが
起動できなくてもスタックは止めません。

## 仮想化のフォールバック

QEMU は `accel=auto` のとき `-accel help` で WHPX の有無を調べます。しかし、
WHPX の API があっても実際には使えない環境 (入れ子の仮想化がない VM、機能を削った
Windows IoT / Embedded など) では起動に失敗します。GuacWin はその場合、ログに理由を
残して `accel=tcg` で自動的に再試行します。`accel=whpx` を明示した場合も同じです。

## 起動シーケンス

1. 設定を読み、`data\` `runtime\` `config\` の存在を確認する。
2. QEMU を起動し、シリアルコンソールを管理コンソールのログに流す。
3. ゲストの `/init` が NIC ドライバ (virtio_net / e1000 / e1000e / vmxnet3) を読み込み、
   インターフェースの出現を待ってから DHCP、失敗時は `10.0.2.15/24` と既定経路
   `10.0.2.2` を設定し、`10.0.2.2` への ping で疎通を確認する。
4. `guacd` が同梱されていなければ、Alpine のリポジトリから `guacamole-server` を導入する。
5. ホストが `127.0.0.1:34822` の待ち受けを確認する (最大 300 秒)。
6. Tomcat の `CATALINA_BASE` を用意し、`guacamole.war` をデプロイして java を起動する。
7. `http://127.0.0.1:38080/guacamole/` が応答するまで待つ (最大 240 秒)。
8. 状態を「稼働中」に更新する。

停止は逆順です。Tomcat には停止ポートへ `SHUTDOWN` を送ってから待ち、
QEMU はステートレスなのでプロセスツリーごと終了します (taskkill /T /F)。

## なぜ guacd だけ仮想マシンなのか

`guacd` は Linux 前提でビルドされており、Windows ネイティブのバイナリは公式に提供されていません。
GuacWin はこの 1 点だけを仮想マシンで解決し、それ以外 (Web アプリ、Servlet コンテナ、JRE) は
すべて Windows ネイティブで動かします。

| 方法 | 採否 | 理由 |
| --- | --- | --- |
| WSL2 | 不採用 | ユーザーの制約。Hyper-V とカーネルの導入が必要 |
| Docker Desktop | 不採用 | 同上。ライセンスと常駐負荷も大きい |
| QEMU + Alpine RAM ディスク | 採用 | 追加ドライバ不要、ステートレス、1 ファイルで完結 |

## アプライアンスの作り方

`guacwin vm prepare` は次の 2 ファイルを `runtime\vm\` に作ります。

| ファイル | 内容 |
| --- | --- |
| `vmlinuz-virt` | Alpine の netboot カーネル (約 13 MB) |
| `guacd-initramfs.cpio.gz` | Alpine の `initramfs-virt` に `/init`、`etc/apk/repositories`、`etc/guacwin-appliance` (バージョン) を追加したもの (netinstall 版で約 9.5 MB、guacd・プラグイン・フォントを同梱したオフライン版で約 33 MB) |
| `.appliance` | その initramfs を作った GuacWin のバージョン。`guacwin vm prepare` が古いかどうかを判定する |

`/init` は `vm\guacd-init.sh` です。proc/sys/dev をマウントし (`devtmpfs` が `/dev` を
覆うため、`/dev/pts` を作り直してから `devpts` をマウントします。これがないと PTY を
作れず、SSH の対話セッションが `PTY request failed` で失敗します)、2 本目のシリアル
(`/dev/ttyS1`) で制御チャネルを開き、NIC ドライバを読み込んでインターフェースを待ち、
QEMU のユーザーモードネットワーク (`10.0.2.15/24`、GW `10.0.2.2`、DNS `10.0.2.3`) を
設定してから `guacd -f -b 0.0.0.0 -l 4822` を前面で実行します。ログはすべてシリアル
コンソールに出るため、管理コンソールのログ欄にそのまま現れます。

### 制御チャネル (シリアル)

QEMU の 2 本目のシリアルを `127.0.0.1:34824` の TCP で開き、ゲストの `/init` が
`/dev/ttyS1` から 1 行ずつコマンドを読みます。起動ごとにランダムなトークンをカーネル
コマンドライン (`guacwin.ctrl=...`) で渡し、一致しないコマンドは `ERR unauthorized` で
拒否します。ネットワークが落ちていても使えるのが要点です。

| コマンド | 返答 |
| --- | --- |
| `PING` | `RESULT ok <appliance version> <kernel>` |
| `NET` | `NET-BEGIN` ... `NET-END` (ip addr / route / resolv.conf / ssh 状態) |
| `PINGHOST <host>` | `RESULT ok|fail` |
| `NETTEST <host> <port>` | `RESULT ok|fail` (ゲストからの TCP 接続) |
| `DNS <name>` | `RESULT ok|fail` |
| `SSH ON <user> <pw> <ttl>` | `RESULT ok 22 <ttl>` |
| `SSH OFF` / `SSH STATUS` | `RESULT ok off` / `on|off` |

### 一時 SSH

オフライン版のアプライアンスには `dropbear` を同梱しています (netinstall 版は初回起動時に
`guacamole-server` と一緒に導入します)。`dropbear` は既定では停止しており、制御チャネルで
`SSH ON` を受けたときだけ、`/etc/shadow` に一時パスワードを書いて 22 番で起動します。
`-P /run/dropbear.pid` で PID を残し、有効時間が来たらゲスト自身が `kill` します。

### プロトコル プラグインとフォント

オフライン版には `guacamole-server-rdp` / `-ssh` / `-vnc`、`font-dejavu`、`dropbear` を
同梱しています。Alpine のサブパッケージは `libguac-client-ssh.so.0` のようなバージョン付き
ファイルしか持たない一方、guacd は `libguac-client-ssh.so` という名前で開くため、`/init` が
起動のたびにバージョンなしのシンボリックリンクを作ります。

フォントも必須です。SSH / Telnet / Kubernetes のターミナルは Pango と cairo で描画するため、
フォントが 1 つも無いと `Unable to set initial font` で接続が中断します。オフライン版は
`font-dejavu` を同梱し、古いアプライアンスでは起動時に導入を試みます。

オフライン版は `vm/build-guacd-image.sh --offline` (Linux) で作成します。
`apk.static` を `--usermode` で使い、`guacamole-server` をあらかじめ rootfs に展開してから
cpio に詰め直します。起動時のダウンロードが無くなるため、起動は数秒になります。

## ディレクトリの役割

```
<root>\
  guacwin.exe            管理コンソールとスーパーバイザ
  config\guacwin.json    設定 (相対パスで保存)
  data\
    guacamole\           GUACAMOLE_HOME
      guacamole.properties
      user-mapping.xml
    tomcat\              CATALINA_BASE (conf, logs, temp, webapps, work)
    vm\                  アプライアンスのキャッシュ
    logs\
  runtime\
    tomcat\              CATALINA_HOME (読み取り専用)
    jre\
    qemu\
    vm\                  カーネルと initramfs
    cache\               ダウンロードしたアーカイブ
```

`CATALINA_HOME` は書き換えず、書き込みが必要なものはすべて `data\tomcat` に置きます。
これによりポータブル版はフォルダーを移動しても、インストーラ版は Program Files を
汚さずに動作します。

## 状態モデル

| 状態 | 意味 |
| --- | --- |
| `stopped` | 停止 |
| `starting` | 起動処理中 (VM のブート、Tomcat のデプロイを含む) |
| `running` | guacd と Tomcat の両方が応答 |
| `stopping` | 停止処理中 |
| `error` | いずれかのプロセスが予期せず終了、または準備不足 |

状態は管理コンソールの `/api/status` で JSON として取得できます。
起動・停止は非同期で、二重実行は「別の起動・停止処理を実行中です」として拒否されます。
