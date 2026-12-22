# Configuration and Connections

## 設定ファイル

`config\guacwin.json` (インストーラ版は `C:\ProgramData\GuacWin\config\guacwin.json`)。
管理コンソールの「設定」画面から編集するのが簡単です。
手で編集した場合は GuacWin を再起動してください。

パスは GuacWin のルートからの相対パスで保存されます。
絶対パス (`C:\...`) を書くこともできます。

```json
{
  "dataDir": "data",
  "runtimeDir": "runtime",
  "logDir": "data/logs",
  "consoleAddr": "127.0.0.1",
  "consoleBindMode": "loopback",
  "consolePort": 38180,
  "openBrowser": true,
  "autoStart": true,
  "memoryProfile": 2,
  "vm": {
    "enabled": true,
    "qemuExe": "runtime/qemu/qemu-system-x86_64.exe",
    "kernelPath": "runtime/vm/vmlinuz-virt",
    "initrdPath": "runtime/vm/guacd-initramfs.cpio.gz",
    "memoryMB": 384,
    "cpus": 2,
    "guacdPort": 34822,
    "accel": "auto",
    "offlineGuacd": false,
    "extraArgs": []
  },
  "tomcat": {
    "home": "runtime/tomcat",
    "javaExe": "runtime/jre/bin/java.exe",
    "port": 38080,
    "shutdownPort": 38005,
    "heapMB": 384,
    "warPath": "runtime/tomcat/webapps/guacamole.war",
    "bindAddr": "127.0.0.1"
  },
  "guac": {
    "port": 38080,
    "contextPath": "guacamole",
    "homeDir": "data/guacamole",
    "hostname": "127.0.0.1",
    "ssl": false
  }
}
```

### 主な項目

| キー | 既定 | 説明 |
| --- | --- | --- |
| `consolePort` | 38180 | 管理コンソールのポート |
| `consoleBindMode` | `loopback` | 管理コンソールの公開範囲 (下の 3 モード) |
| `consoleAddr` | `127.0.0.1` | `consoleBindMode` に合わせて自動で書き換わる旧項目 |
| `autoStart` | true | コンソール起動時にスタックも起動する |
| `openBrowser` | true | 起動時にブラウザを開く |
| `tomcat.port` | 38080 | Guacamole の URL のポート |
| `tomcat.bindAddr` | 127.0.0.1 | `0.0.0.0` にすると LAN に公開 |
| `tomcat.heapMB` | 384 | java の最大ヒープ (起動時は 32 MB から。512 MB 以下は SerialGC、512 MB 超は G1GC + 定期 GC) |
| `vm.memoryMB` | 384 | guacd ゲストのメモリ (3 接続同時で使用約 190 MB、6 接続同時でも余裕あり) |
| `memoryProfile` | 2 | 既定メモリ値の移行世代 (v1.1.10 で追加) |
| `vm.cpus` | 2 | ゲストの vCPU 数 |
| `vm.guacdPort` | 34822 | ホスト側 guacd ポート |
| `vm.accel` | auto | `auto` / `whpx` / `tcg` |
| `vm.offlineGuacd` | false | initramfs に guacd を同梱した場合に true |
| `vm.enabled` | false で外部 guacd | 既存の guacd に接続する場合 |
| `autoStartMode` | (未設定) | `none` / `before_logon` / `before_logon_delayed` / `after_logon` |
| `autoStartDelaySeconds` | 30 | ログオン後の自動起動で待つ秒数 (0〜86400) |

ポートは 1〜65535 で、相互に重複できません (保存時に検証されます)。

`vm.memoryMB` と `tomcat.heapMB` の既定値は v1.1.10 から 384 MB です (v1.1.9 以前は
512 MB / 768 MB)。v1.1.9 以前の既定値のままの `guacwin.json` は、初回起動時に一度だけ
384 MB へ移行し、`memoryProfile`: 2 を書き込みます。1024 MB や 2048 MB に変更した値は
そのまま残ります (`memoryProfile`: 2 が書かれた後に 512 / 768 へ戻した場合も、もう移行しません)。

### 管理コンソールの公開範囲 (v1.1.2)

| `consoleBindMode` | 待ち受け | アクセスできる相手 | プロキシヘッダー |
| --- | --- | --- | --- |
| `loopback` (既定) | `127.0.0.1:38180` | この PC のブラウザだけ | `X-Forwarded-*` / `Forwarded` を付けた要求は 403 |
| `loopback_proxy` | `127.0.0.1:38180` | この PC 上のリバースプロキシ経由 | `X-Forwarded-Host` / `X-Forwarded-Proto` / `X-Forwarded-For` / `Forwarded` を信頼 |
| `all` | `0.0.0.0:38180` | LAN の他の端末 | 信頼しない (ブラウザの Host を使う) |

`consoleBindMode` を省略した古い `guacwin.json` は、`consoleAddr` が `0.0.0.0` なら `all`、
それ以外は `loopback` として読みます。`guacwin.json` の `consoleAddr` はモードに合わせて
自動で書き換わります (`loopback` / `loopback_proxy` → `127.0.0.1`、`all` → `0.0.0.0`)。

設定画面の「管理コンソールの公開範囲」、インストーラの同名ページ、コマンドラインの
`guacwin console-bind` のどれでも同じ値にできます。変更は次回の起動 (サービス使用時は
サービス再起動) から反映されます。

- `loopback` と `loopback_proxy` は `127.0.0.1` だけで待ち受けるため、そもそも他の端末からは
  届きません。`loopback_proxy` では `X-Forwarded-Host` (なければ `Forwarded` の `host=`) を
  画面表示とリンクに使います。プロキシは `127.0.0.1` に転送してください (HTTPS 終端可)。
  ログにはプロキシ経由の host / proto / client が 1 回記録され、設定画面に
  「この画面へのアクセス」として表示されます。
- `all` は `0.0.0.0` で待ち受けます。`Host` / `Origin` / `Referer` は照合しません。LAN から
  使う場合はファイアウォールで TCP 38180 を許可してください
  (`guacwin firewall console-add`、管理者用インストーラは自動)。
- v1.1.7 以降、`Origin` / `Referer` / `Sec-Fetch-Site` / `Host` を理由に 403 を返すことは
  ありません。状態を変える操作は、起動ごとに変わるフォームトークンで守られています。
- どのモードでも、接続先 URL (トレイ、2 つ目のコンソール、サービス、ショートカット、
  `/api/status` の `consoleUrl`) は `http://127.0.0.1:38180/` のままです。

## アプライアンスのネットワーク (v1.1.6)

`vm` の次の項目で、アプライアンスの繋ぎ方を選びます。

| 項目 | 値 | 説明 |
| --- | --- | --- |
| `networkMode` | `nat` / `bridged` | `nat` は QEMU ユーザーモード (既定)。`bridged` は TAP アダプター経由で LAN の単独 IP |
| `tapAdapter` | 例 `GuacWin-TAP` | `bridged` で使う Windows の TAP アダプターの接続名 (**半角英数字**) |
| `macAddress` | 例 `52:54:00:12:34:56` | `bridged` の MAC (省略時はこの値) |
| `ipMode` | `dhcp` / `static` | `bridged` のアドレス取得方法 |
| `ipAddress` | `192.168.1.50` | 静的 IP |
| `prefixLength` / `netmask` | `24` / `255.255.255.0` | サブネット (どちらか) |
| `gateway` | `192.168.1.1` | デフォルトゲートウェイ。疎通確認の対象にもなります |
| `dns` | `192.168.1.1,8.8.8.8` | DNS (カンマ区切り) |

`nat` では `127.0.0.1:<guacdPort>` にポートフォワードし、`bridged` ではアプライアンスの
アドレスの 22 / 4822 番へ直接つなぎます。起動時に `guacamole.properties` の
`guacd-hostname` / `guacd-port` を実際の接続先へ合わせます (外部 guacd を指している
ファイルは書き換えず、警告だけ出します)。

### 現在の IP の取得と表示

アプライアンスが実際に持っているアドレスは、制御チャネル (2 本目のシリアル) の `NET`
レポート (`ip -o addr` / `ip route` / `/etc/resolv.conf`) から取得します。起動時、10 秒ごと、
`/api/status` の表示時に更新され、次の場所に同じ値が出ます。

- ダッシュボードの guacd カード: 「現在の VM IP」「ゲートウェイ (VM)」「DNS (VM)」
- 設定画面のネットワーク表: 現在の VM IP・取得時刻・一時 SSH の接続先
- `guacwin status` / `guacwin doctor`
- 「QEMU 内デバッグ SSH」の接続先

`bridged` の guacd 接続先と SSH 接続先は、設定値ではなくこの値です。静的 IP の設定と実際の
アドレスが違うときは実際のアドレスを使い、ログに警告を出します。DHCP でアドレスが変わった
ときは `guacamole.properties` を更新し、再起動が必要なことをログに残します。まだ取得して
いないときは「取得中...」と表示します。

### TAP-Windows ドライバの導入

単独 IP モードには TAP アダプターが必要です。OpenVPN 公式の
`tap-windows-9.24.7-I601-Win10.exe` を取得して導入できます。

```
guacwin network install-tap
guacwin network tap-adapters
guacwin network tap-adapters --json
```

- HTTPS で取得し、SHA-256
  (`1c44e77ab148ddfb174de8041100efc38c4f23500183faff88f9badac5782e3c`) を確認してから
  `/S` でインストールします。管理者でない場合は UAC の確認が開きます。
- 管理コンソール「設定」の「TAP アダプターを検出」「TAP ドライバを導入 (UAC 昇格)」でも
  同じ処理を行います。導入後は検出した接続名を TAP アダプター名に選べます。
- `scripts\fetch-runtime.ps1 -InstallTapDriver` でも導入できます。

### 接続名は半角にする (QEMU が日本語名を開けない理由)

QEMU の Windows TAP バックエンドは、レジストリから接続名を `RegQueryValueExA` で ANSI
コードページの文字列として読み、コマンド ラインの UTF-8 文字列と `strcmp` で比較します。
そのため「イーサネット 2」「ローカル エリア接続」のような日本語の名前は決して一致せず、
QEMU は `tap: Could not open 'イーサネット 2'` を出して **ネットワークなしで起動** します。
GuacWin からは「DHCP のアドレスが取れない」ように見えていました。

v1.1.6 はドライバ導入時に TAP アダプターを `GuacWin-TAP` (使用中なら `GuacWin-TAP-2` …) へ
自動で変更します。既にある日本語名のアダプターは次で変更できます (UAC 昇格)。

```
guacwin network tap-rename                    # 検出した日本語名を GuacWin-TAP に変更
guacwin network tap-rename --old "イーサネット 2" --new GuacWin-TAP
guacwin network tap-adapters --first --rename # 必要なら変更してから接続名を出力
```

管理コンソール「設定」の「半角の名前に変更」も同じです。名前を変えてもアダプターの実体は
同じなので、ブリッジ接続はそのまま使えます。

### ブリッジ接続と起動前の点検

TAP アダプターと物理 NIC を「ブリッジ接続」にしないと、QEMU は起動してもアプライアンスが
LAN に出られず、DHCP の応答もありません。v1.1.6 は QEMU を起動する前に次を点検します。

- TAP アダプター名が空でないか
- その名前を QEMU が開けるか (半角英数字か)
- その名前のアダプターが Windows にあるか
- 「ネットワーク ブリッジ」に入っているか (`Get-NetAdapterBinding -ComponentID ms_bridge`)

名前が使えない・見つからない場合は、DHCP の 5 分待ちをせずに理由と直し方を表示して停止します。
ブリッジ未接続は警告として表示し、起動は続けます (`ncpa.cpl` で後からブリッジを作れば、
アプライアンスを再起動するだけで使えます)。

設定は `guacwin network` でも行えます。

```
guacwin network nat
guacwin network bridged --tap "GuacWin TAP" --ip-mode dhcp
guacwin network bridged --tap "GuacWin TAP" --ip-mode static --ip 192.168.1.50 --prefix 24 --gateway 192.168.1.1 --dns 192.168.1.1,8.8.8.8
```

## QEMU 内 SSH の設定 (v1.1.6)

`ssh` の次の項目で、一時 SSH の動きを決めます。

| 項目 | 値 | 説明 |
| --- | --- | --- |
| `passwordMode` | `random` / `fixed` | 有効にするたびに発行するか、保存した固定パスワードか |
| `fixedPassword` | 8 文字以上 (空白不可) | 固定パスワード |
| `lifetimeMinutes` | `15` / `30` / `60` / `180` / `0` | `0` は無期限 |
| `persist` | `true` / `false` | 起動のたびに自動で SSH を開く (PC 再起動後も維持) |

```
guacwin ssh set --password-mode fixed --password "Example-Pass-1234" --lifetime indefinite --persist on
```

`persist` が有効なら、起動時にゲスト側で `dropbear` が起動し、Guacamole の
`QEMU Debug SSH` 接続も登録し直します。無期限 (`lifetimeMinutes: 0`) は、明示的に OFF に
するかスタックを停止するまで開いたままです。

## 自動起動

設定画面の「自動起動」で、Windows 起動時に GuacWin をどう開始するかを選べます。

| モード | 動作 |
| --- | --- |
| `none` | 自動起動しません |
| `after_logon` | スタートアップ (Run キー) に通知領域の GuacWin を登録し、ログオン後に起動します。スタックの開始は指定秒後 (0〜86400 秒、既定 30 秒) |
| `before_logon` | Windows サービス GuacWin を `start=auto` で登録します。ログオン前から guacd と Tomcat が動きます |
| `before_logon_delayed` | 同じサービスを `start=delayed-auto` で登録し、起動直後の負荷を避けます |

- ログオン前のモードには管理者権限が必要です。設定を保存すると Windows の UAC の
  確認が表示され、「はい」を押すとその場で適用されます。管理者として GuacWin を
  起動し直す必要はありません。
- 適用は `guacwin autostart apply` を昇格プロセスとして起動して行います。この
  コマンドは自動起動の登録だけを変更し、管理コンソールは起動しません。開いている
  コンソールとポートで競合することはありません。
- UAC をキャンセルした場合は「UAC がキャンセルされました」と表示され、設定は保存
  されたまま残ります。このとき表の「設定との一致」が「不一致」になり、
  「管理者権限で適用」ボタンから何度でも再試行できます。
- GuacWin 自身が管理者権限、または Windows サービス (LocalSystem) で動いている
  場合は、UAC を出さずにそのまま適用します。
- 設定を変えると、以前のサービス、スタートアップ (Run キー)、スタートアップの
  ショートカット (`GuacWin.lnk`)、スケジュールタスク `GuacWin` を片付けてから
  登録します。
- 設定画面には、現在のサービス状態・開始方法・スタートアップの有無と、設定との
  一致が表示されます。設定と実際の状態が違う場合は、この表で確認できます。
- ログオン後の遅延は `guacwin-tray.exe --autostart-delay <秒>` で渡されます。
  手動でトレイを起動したときは、待たずにすぐ開始します。
- インストーラ版は管理コンソールが Windows サービス (SYSTEM) として動くため、
  `after_logon` はコンピューターの Run キー (HKLM) に登録します。ポータブル版や
  手動起動ではユーザーの Run キー (HKCU) に登録します。

### 自動起動の適用のしくみ (v1.0.7)

自動起動の適用は、権限の持ち主で 2 つに分かれています。

| 部分 | 変更するもの | 実行するプロセス |
| --- | --- | --- |
| ユーザー側 | HKCU の Run キー、ユーザーのスタートアップ | 管理コンソール自身 (UAC 不要) |
| コンピューター側 | サービス、HKLM の Run キー、全ユーザーのスタートアップ、スケジュールタスク | UAC で起動する `guacwin autostart apply --scope machine` |

ユーザー側をコンソール自身が処理するため、UAC の確認に別の管理者アカウントを
入力しても、ログオン時の起動は操作している本人のプロファイルに登録されます。
コンピューター側は昇格プロセスが先に終わり、そのあとユーザー側を適用します。
UAC をキャンセルした場合はどちらも変更されません。

コマンドから直接適用することもできます (管理者として実行してください)。

```powershell
guacwin autostart status            # 現在の登録状態
guacwin autostart status --json
guacwin autostart apply --mode before_logon_delayed --delay 30
```

## 接続 (user-mapping.xml)

`data\guacamole\user-mapping.xml` は Guacamole 標準の XML 認証ファイルです。
管理コンソールの「接続」画面では、プロトコルごとの全パラメータを日本語の説明付きで
編集できます。RDP / VNC / SSH / Telnet / Kubernetes に対応し、プロトコルを変えると
フォームの項目が切り替わります。独自のパラメータは「その他のパラメータ」に残せます。

「XML エディタ」画面では、同梱の Monaco Editor でファイル全体を直接編集できます。
保存前に XML の妥当性を確認し、以前の内容を `user-mapping.xml.bak` に残します。

```xml
<?xml version="1.0" encoding="UTF-8"?>
<user-mapping>
  <authorize username="guacadmin" password="…" encoding="sha256">
    <connection name="Dev-Server-RDP">
      <protocol>rdp</protocol>
      <param name="hostname">192.168.0.10</param>
      <param name="port">3389</param>
      <param name="username">devuser</param>
      <param name="password">…</param>
      <!-- security は書かない: 既定 (any) でサーバーとネゴシエーションする -->
      <param name="ignore-cert">true</param>
      <param name="resize-method">display-update</param>
      <param name="color-depth">32</param>
    </connection>
  </authorize>
  <authorize username="viewer" password="…" encoding="sha256">
    <connection name="Office-PC">
      <protocol>rdp</protocol>
      <param name="hostname">192.168.0.20</param>
    </connection>
  </authorize>
</user-mapping>
```

- `<authorize>` 1 つが 1 アカウントです。管理コンソールの「接続」画面では
  アカウントのタブで切り替え、アカウントごとに接続を追加・編集・削除できます。
  接続は必ず選択中のアカウントの中だけに保存され、他のアカウントには影響しません。
  `http://127.0.0.1:38180/connections?account=viewer` のように URL でも選べます。
- アカウントの追加・名前変更・削除ができます。ユーザー名は重複できません
  (大文字小文字は区別しません)。最後の 1 アカウントは、ログインできなくなるため
  削除できません。
- `encoding="sha256"` のときは `password` に SHA-256 (16 進小文字) を保存します。
  管理コンソールで選べます。アカウントごとに設定できます。
- 接続名には半角英数字と記号 (スペースを含む、U+0020〜U+007E) だけを使います。
  Guacamole 1.6.0 の XML 認証は接続名をそのまま識別子にし、クライアントが
  `window.btoa()` で Base64 化するため、日本語などの全角文字があるとログイン後に
  `DOMException: String contains an invalid character` で画面が止まります。
  日本語の接続名が既にある場合は「接続」画面が警告し、半角の候補から 1 クリックで
  名前だけを変更できます。
- 接続を追加・変更したら、Guacamole クライアントを再読み込みしてください
  (Tomcat の再起動は不要です)。

## ログインセッションの期限

| 設定 | 場所 | 内容 |
| --- | --- | --- |
| 標準 | 管理コンソール「設定」 | 全ユーザー共通の無操作時間 (分) または無期限。`api-session-timeout` に反映 |
| ユーザーごと | 管理コンソール「接続」のアカウント設定 | 標準に従う / 個別に指定 (分) / 無期限 |

ユーザーごとの設定は `GUACAMOLE_HOME\guacwin-session-timeouts.json` に保存されます。
Guacamole 1.6.0 は全ユーザー共通の期限しか持たないため、個別設定があるときは GuacWin が
`api-session-timeout` をいちばん長い期限まで広げ、公開ポートのセッションゲートウェイで
各ユーザーの無操作時間を適用します (Tomcat は公開ポート + 1000 の内部ポート)。
トンネルが開いている間は操作中として扱い、期限が切れるとログイン画面に戻ります。
全ユーザーが標準ならゲートウェイは使いません。変更はスタックの再起動後に反映されます。

## 接続先とローカル IP

guacd は QEMU の仮想マシン内で動くため、`127.0.0.1` / `localhost` は仮想マシン自身を
指します。この PC を指すのは `10.0.2.2` です。接続の保存時に自動で変換され、
「接続」画面に既存の該当接続と「すべて 10.0.2.2 に変換」ボタンが出ます。
LAN の IP (`192.168.x.x`、`10.x.x.x`、`172.16-31.x.x`、`169.254.x.x`) とホスト名は
そのまま使えます (`restrict=off` の SLIRP NAT 経由)。`guacwin doctor` でも検出できます。

### 繋がらないときの確認 (アプライアンス内のネットワーク診断)

ダッシュボードの「アプライアンス内のネットワーク診断」は、guacd が動いている Alpine の
中で `ip addr` / `ip route` / `/etc/resolv.conf` を読み、指定したホストとポートへ TCP で
届くかを試します。診断は QEMU のシリアル (制御チャネル) 経由なので、ゲストのネットワークが
落ちていても動きます。

- `iface=none`: NIC が見えていません。ログの `[guacd-net]` 行を確認してください。
- アドレスはあるが `unreachable`: ホスト側のルーティング、LAN、相手のファイアウォールを
  確認してください。`10.0.2.2` は常にこの PC です。
- 接続先に `127.0.0.1` を入れた場合は `10.0.2.2` に読み替えて試します。

### QEMU 内デバッグ SSH (一時的)

ダッシュボードの「QEMU 内デバッグ SSH」を有効にすると、guacd の Alpine に `root` で
ログインできます。接続先は `127.0.0.1:34823` (ループバックのみ)、有効時間は
15 分 / 30 分 / 60 分 / 3 時間です。パスワードは有効にするたびに発行され、時間の経過か
スタックの停止で `dropbear` が止まり、Guacamole の接続 `QEMU Debug SSH` も削除されます。
これらのポート (34823 / 34824) が他のプログラムに使われている場合は、次の空きポートへ
自動で移ります。設定画面には実際に使うポートが表示されます。

## Guacamole 設定 (guacamole.properties)

管理コンソールの「Guacamole 設定」画面で、Guacamole 1.6.0 の標準オプションを
編集できます。

| プロパティ | 説明 |
| --- | --- |
| `guacd-hostname` / `guacd-port` / `guacd-ssl` | guacd の接続先と暗号化 |
| `api-session-timeout` | ログインセッションの有効期間 (分) |
| `api-max-request-size` | HTTP リクエスト本文の上限 (バイト) |
| `allowed-languages` | 表示できる言語の一覧 |
| `case-sensitivity` | ユーザー名・グループ名の大文字小文字 |
| `enable-environment-properties` | 環境変数による上書き |
| `extension-priority` | 拡張機能の読み込み順 |
| `log-level` | ログの詳細度 |
| `skip-if-unavailable` | 失敗を無視する認証プロバイダー |

コメント行と未知のプロパティは保存しても残ります。`guacd-port` を変更すると、
QEMU のポートフォワードも同じ番号に合わせます。

## プロトコル別のパラメータ

### RDP

| パラメータ | 例 | 説明 |
| --- | --- | --- |
| `hostname` | `192.168.0.10` | 必須 |
| `port` | `3389` | |
| `username` / `password` | | リモート側の資格情報 |
| `domain` | `CORP` | AD ドメイン |
| `security` | `nla` / `tls` / `rdp` / `any` | セキュリティ層。**書かない (既定) ならサーバーとネゴシエーションする。** `nla` を固定すると、NLA を受け付けないサーバー (xrdp、NLA 無効の Windows、macOS) では `Security negotiation failed (wrong security type?)` で即座に切れる。NLA が必要なサーバーは既定のままで NLA が使われる |
| `ignore-cert` | `true` | 証明書エラーを無視 |
| `enable-drive` | `true` | フォルダー共有を有効化 |
| `drive-name` | `GuacWin` | 共有名 (Guacamole 内の表示) |
| `resize-method` | `display-update` | 画面サイズの追従 |
| `color-depth` | `16` / `24` / `32` | |
| `width` / `height` | `1280` / `800` | 初期解像度 |

### VNC

| パラメータ | 例 | 説明 |
| --- | --- | --- |
| `hostname` / `port` | `192.168.0.20` / `5900` | |
| `password` | | VNC パスワード |
| `color-depth` | `32` | |
| `clipboard-encoding` | `ISO8859-1` | 文字化け対策 |

#### 接続診断 (v1.1.9)

「接続」ページの各接続にある **接続診断** は、保存済みの設定で次のことを確かめます。

- RDP / SSH / Telnet: そのホストとポートにこの PC から TCP で届くか
- VNC: 届くかに加えて、RFB の最初のやり取りで **サーバーが提示する認証方式** を読み取る
  (パスワードは送らないため、サーバー側に失敗のログは残りません)

アプライアンスの VNC クライアント (libvncclient 0.9.15) が確実に使えるのは次の 3 つです。

| 認証方式 | 番号 | 結果 |
| --- | --- | --- |
| 認証なし | 1 | 接続できます |
| VNC パスワード (VncAuth) | 2 | 接続できます (TightVNC / UltraVNC / RealVNC の「VNC パスワード」) |
| TightVNC | 16 | 接続できます |

次の方式だけのサーバーは接続できません。サーバー側の設定を変えてください。

| 認証方式 | 番号 | 対処 |
| --- | --- | --- |
| RealVNC の暗号化 (RSA-AES) | 5 / 6 | RealVNC の「認証: VNC パスワード」「暗号化: オフ / 可能ならオン」に変更する |
| UltraVNC の MS-Logon II | (拡張) | VNC パスワード方式に変更する |
| VeNCrypt | 19 | 自己署名証明書だと TLS の検証で失敗します。VNC パスワードも有効にする |

`127.0.0.1` / `localhost` は guacd の仮想マシン自身を指すため、この PC のサーバーには
`10.0.2.2` を指定します (診断は `10.0.2.2` を「この PC」と解釈して `127.0.0.1` を調べます)。

### SSH

| パラメータ | 例 | 説明 |
| --- | --- | --- |
| `hostname` / `port` | `192.168.0.30` / `22` | |
| `username` / `password` | | |
| `font-size` | `14` | 文字サイズ |
| `terminal-type` | `xterm-256color` | |
| `scrollback` | `1000` | 行数 |

### Telnet

| パラメータ | 例 |
| --- | --- |
| `hostname` / `port` | `192.168.0.40` / `23` |
| `username` / `password` | |

## 画面録画

`guacamole.properties` の次の 2 行のコメントを外すと、セッションが
`data\guacamole\recordings\` に保存されます。

```properties
recording-search-path: ${GUACAMOLE_HOME}/recordings
create-recording-path: true
```

再生には Guacamole の `guacenc` が必要です (この配布物には含まれません)。
録画ファイルは `.guac` 形式で、テキストエディタでは開けません。

## 外部の guacd を使う

別のマシンで guacd を動かしている場合は、VM を無効にできます。

```json
"vm": { "enabled": false, "guacdPort": 34822 }
```

`guacamole.properties` の `guacd-hostname` は `127.0.0.1` 固定で生成されるため、
外部ホストを使う場合は `guacamole.properties` を直接編集し、
`tomcat` を再起動してください (設定画面から guacd のホスト名は変更できません)。

## 環境変数

| 変数 | 効果 |
| --- | --- |
| `GUACWIN_ROOT` | ルートフォルダーの上書き (`--root` と同じ) |
| `GUACWIN_ALPINE_MIRROR` | Alpine のミラー URL を変更 (社内ミラーを使う場合) |

## ログ

- 管理コンソールの「ログ」: guacd (`guacd |`)、Tomcat (`tomcat |`)、GuacWin (`[guacwin]`)
- Tomcat の詳細ログ: `data\tomcat\logs\`
- アクセスログ: `data\tomcat\logs\access.*.log`
