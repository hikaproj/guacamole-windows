# Changelog

このプロジェクトの変更履歴です。書式は [Keep a Changelog](https://keepachangelog.com/ja/1.1.0/)、
バージョンは [Semantic Versioning](https://semver.org/lang/ja/) に従います。

## [1.1.6] - 2026-12-08

実機で報告された 3 つの不具合を、症状ではなく原因から直しました。管理コンソールのフォームが
「別のサイトからの操作は拒否しました (Origin/Referer: null)」で弾かれる問題、単独 IP モードで
TAP アダプターが動かない問題、自動起動設定アプリが固まって再インストールするまで直らない問題です。
あわせてコード全体を点検し、タイムアウトのない外部コマンド、UI スレッド上のブロッキング処理、
壊れた設定ファイルで起動できなくなる箇所を修正しました。

### 修正

- **フォームの送信が「Origin/Referer: null」で 403 になる**
  - 原因: 管理コンソールがすべての応答に `Referrer-Policy: no-referrer` を付けていました。
    Chrome と Edge は、この方針のページから **フォームの POST (ページ遷移)** を送るときに
    `Origin: null` を送り、`Referer` も落とします。1.1.4 で入れた Origin 照合は `null` を
    「他所からの操作」として拒否していたため、設定の保存・接続の保存・アカウントの保存・
    自動起動の適用・名前変更など、フォームのボタンがすべて 403 になっていました。
    同じ画面の `fetch()` は本物の Origin を送るため、ボタンによって動くものと動かないものが
    分かれていました。
  - `Referrer-Policy` を `same-origin` に変更しました (同じコンソールへの POST には正しい
    Origin が付き、外部サイトへは参照元を渡しません)。
  - Origin が空または `null` のときは、Host がこの PC (`127.0.0.1` / `localhost` / `[::1]` /
    自 PC 名 / 自 IP) で、かつ `Sec-Fetch-Site` が `cross-site` でない場合だけ許可します。
    外部のオリジンが入っている要求と `cross-site` の要求は従来どおり 403 です。フォーム
    トークン (毎回変わる 128 bit) は引き続き必須です。
  - 403 の画面とログに `Origin` / `Referer` / `Sec-Fetch-Site` を個別に表示するようにしました。
    次に何かあっても、どのヘッダーが原因か分かります。
- **単独 IP モードで TAP アダプターが動かない**
  - 原因 1: QEMU の Windows TAP バックエンド (`net/tap-win32.c`) は接続名を
    `RegQueryValueExA` で ANSI コードページの文字列として読み、コマンド ラインの UTF-8 文字列と
    `strcmp` で比較します。日本語 Windows が付ける「イーサネット 2」「ローカル エリア接続」
    のような名前は決して一致せず、QEMU は
    `tap: Could not open 'イーサネット 2'` を出して **ネットワークなしで起動** していました。
    GuacWin からは「DHCP のアドレスが取れない」ように見えていました。
  - ドライバ導入後に TAP アダプターを ASCII 名 (`GuacWin-TAP`) へ自動で変更します
    (管理者用・ユーザー用インストーラー、`guacwin network install-tap`、管理コンソールの
    「TAP ドライバを導入」)。既に日本語名のアダプターがある場合は
    `guacwin network tap-rename` または管理コンソールの「半角の名前に変更」で変更できます
    (UAC 昇格)。`tap-adapters --first` は QEMU が開ける名前を返し、`--rename` を付けると
    必要に応じて変更します。サイレント インストールで `/TAP=` を省いた場合も、検出した
    アダプターを半角名にして使います。
  - PowerShell の出力を UTF-8 に固定しました。日本語の接続名が文字化けしたまま設定に
    保存される経路をなくしています。
  - 起動前の点検を追加しました。TAP 名が空・QEMU が開けない名前・アダプターが見つからない
    場合は、DHCP を 5 分待たずに理由と直し方を表示して停止します。ブリッジ未接続は警告として
    「ネットワーク接続 (ncpa.cpl) で TAP と物理 NIC をブリッジ接続してください」と案内します。
  - QEMU の `tap: Could not open ...` をログから拾い、起動失敗のメッセージにも
    「接続名を半角にする」対処を添えます。
  - `guacwin doctor` に「TAP の設定」「TAP のブリッジ」を追加しました。
    `guacwin network tap-adapters --json` は `qemuSafe` / `suggestedName` / `bridges` /
    `bridgeMembers` / `bridged` を返します。
  - TAP 名にカンマが含まれる場合の `-netdev tap,ifname=` をエスケープしました。
- **自動起動設定アプリ (`guacwin-autostart.exe`) が固まる / 再インストールするまで直らない**
  - 原因 1: 起動直後に「現在の状態」を **UI スレッドで** 読んでいました。`sc.exe` /
    `schtasks.exe` / `reg.exe` にはタイムアウトがなく、タスク スケジューラやサービス コントロール
    マネージャーが応答しない状態では、メッセージ ループに入る前にウィンドウが固まりました。
    閉じても開き直すと同じコマンドでまた固まるため、「再インストールするまで変わらない」状態に
    なっていました。
  - すべてのヘルパー コマンドに既定 15 秒のタイムアウトを付けました (`platform.RunTimeout`)。
    `tasklist` / `netstat` / `taskkill` / `netsh` / `sc` / `reg` / `schtasks` が対象です。
  - 状態の読み取りは 8 秒の予算 (`InspectAutoStartWithin`) でバックグラウンド実行し、
    `PostMessage` で UI に反映します。読めなかった項目は「読み取りの注意」として表示し、
    画面は操作できるままです。
  - `runtime.LockOSThread()` で、ウィンドウを作ったスレッドと `GetMessage` ループを固定しました。
  - 二重起動は既存のウィンドウを前面に出します。既存のウィンドウが 1 秒以内に応答しない場合は
    新しいウィンドウを開きます (固まったウィンドウに閉じ込められません)。
    `WM_CLOSE` では新しい処理を止めて確実に終了し、`PostQuitMessage` まで通します。
  - 「状態を再読み込み」ボタンを追加しました。
  - 設定ファイルが壊れている、または値が不正でも画面が開くようにしました。壊れたファイルは
    削除せず `guacwin.json.broken-<日時>` に退避し、既定値で開いてログに残します。
- **制御チャネル**: `NET` ブロックの読み取りに 2000 行の上限を付けました。ゲストが話し続けても
  管理コンソールの要求が終わらないことがありません。

### テスト

- `Origin: null` + `Referer: null` × `Sec-Fetch-Site` (same-origin / same-site / none / 空 /
  cross-site) の 6 通りと、外部オリジン・トークンなしの拒否。`Referrer-Policy: same-origin`
  の回帰テスト。
- 管理コンソールの実プロセス (guacwin-linux) に対する HTTP テスト: `Origin: null` +
  `Sec-Fetch-Site: same-origin` のフォーム POST が 303、`cross-site` が 403、Origin なしが
  303、外部オリジンが 403、トークンなしが 403。
- TAP: QEMU が開ける名前の判定、日本語名の検出と代替名、ブリッジ情報の解析、
  起動前点検 (名前なし / 日本語名 / 見つからない / ブリッジ未接続)、QEMU の
  `tap: Could not open` の検出。
- 設定: 値が不正な設定ファイルを許容して読み込むこと。

## [1.1.5] - 2026-12-07

アプライアンスが「今」持っている IP を、ダッシュボード・設定画面・`guacwin status` /
`guacwin doctor`・SSH の案内のすべてに表示するようにしました。単独 IP モードで DHCP の
アドレスが変わっても、設定した静的 IP と実際のアドレスが食い違っても、実際の値が正しく出ます。
あわせて、単独 IP モードに必要な OpenVPN 公式の TAP-Windows ドライバを、インストーラー・
CLI・管理コンソールから導入できるようにしました。

### 修正

- **現在の VM IP をリアルタイムに表示**
  - 制御チャネル (2 本目のシリアル) の `NET` レポートから、ゲストが実際に持っている
    IPv4 アドレス・プレフィックス長・デフォルトゲートウェイ・DNS を取得します。
    NAT (`10.0.2.15`)、単独 IP (DHCP)、単独 IP (静的) のすべてで同じ方法を使います。
  - 取得は起動時、10 秒ごとのバックグラウンド更新、`/api/status` の表示時に更新します。
    まだ取得できていないときは「取得中...」と明示し、古い値や設定値でごまかしません。
  - ダッシュボードの guacd カードと設定画面の表に「現在の VM IP」「ゲートウェイ (VM)」
    「DNS (VM)」「VM からの取得時刻」を追加しました。表示は 2 秒ごとの状態更新で
    書き換わります。
  - `guacwin status` は、管理コンソールが動いていればその `/api/status` から同じ値を
    表示します。`guacwin doctor` にもネットワークモード・現在の VM IP・TAP の検出結果を
    出します。
- **単独 IP モードの接続先を実際のアドレスに**
  - guacd の接続先と「QEMU Debug SSH」の接続先 (この PC から見たホスト名) を、設定値では
    なくゲストが報告した現在のアドレスにしました。TAP モードのように hostfwd が無い
    構成では、これが正しくないと接続できません。
  - 静的 IP が設定と違うアドレスで立ち上がった場合は、実際のアドレスを使い、警告を
    ログに出します。
  - DHCP でアドレスが変わったときは `guacamole.properties` を新しいアドレスに更新し、
    反映にはスタックの再起動が必要なことをログに残します。
- **制御チャネルの直列化**
  - ページの状態更新・SSH の切り替え・NET 診断が同時に走っても、QEMU のシリアル
    ソケットを取り合わないようにしました。
- **PC の LAN IP 一覧**
  - 管理コンソールの公開範囲 (all モード) が表示する URL は、表示のたびに OS から
    現在のインターフェースを読み直します。リンクローカル (`169.254.x.x`) は除外します。

### 追加

- **OpenVPN 公式 TAP-Windows ドライバの自動導入**
  - 管理コンソール「設定」の単独 IP 欄に「TAP アダプターを検出」と「TAP ドライバを導入
    (UAC 昇格)」ボタンを追加しました。`https://build.openvpn.net/downloads/releases/`
    が公開している `tap-windows-9.24.7-I601-Win10.exe` を取得し、SHA-256
    (`1c44e77ab148ddfb174de8041100efc38c4f23500183faff88f9badac5782e3c`) を確認して
    から `/S` でインストールします。導入後は検出した接続名が候補に入ります。
  - `guacwin network install-tap` と `guacwin network tap-adapters` を追加しました。
    管理者でない場合は UAC の確認を出し、管理者として同じ処理を実行します。
    `--json` で結果を機械可読にできます。
  - `scripts\Install-TapDriver.ps1` を追加しました。`scripts\fetch-runtime.ps1 -InstallTapDriver`
    からも同じ処理を実行できます。
  - 管理者用・ユーザー用インストーラーのネットワークページに「TAP を検出」「TAP を導入」
    ボタンと「未導入なら自動で導入する」チェックを追加しました。TAP アダプター名が空でも、
    導入後に検出した名前で続行できます。

### テスト

- 制御チャネルの `NET` 解析 (NAT / DHCP / 静的、ループバックとリンクローカルの除外)、
  `192.168.1.77` を報告したときに guacd と SSH の接続先が設定値ではなく実際の値を
  使うこと、NAT でも `10.0.2.15` を表示すること、取得に失敗しても直前の値を保つこと。
- `/api/status` にネットワーク情報が載ること、ダッシュボードと設定画面に「現在の VM IP」
  「取得中...」が出ること、TAP の検出・導入ボタンとエンドポイントの存在。
- TAP ドライバの SHA-256 検証 (一致・不一致・HTTP エラー)、PowerShell の JSON 解析、
  アダプター検出の時間制限。



## [1.1.4] - 2026-12-07

`127.0.0.1` から操作しているのに「別のサイトからの操作は拒否しました」と出る問題を直しました。
原因は、管理コンソールの Origin 照合が `http://127.0.0.1:38180` / `http://localhost:38180` /
`http://[::1]:38180` を別のサイトとして扱っていたことです。ブラウザのタブを localhost で開いた、
ブックマークが [::1] だった、ローカルの HTTP フィルター (ウイルス対策の Web シールドなど) が
Host を PC 名に書き換えた、といっただけで操作がすべて弾かれていました。

あわせて、「まだ Guacamole に繋がらない」原因を特定して直しました。QEMU の hostfwd は QEMU が
起動した時点で TCP を受け付けるため、これまではゲストがまだ guacd を起動していなくても
「guacd が応答しました」と判定して Tomcat を起動していました。現在は Guacamole プロトコルの
ハンドシェイク (`select`) が返るまで待ちます。

さらに、アプライアンスに LAN の単独 IP (`192.168.x.x` など) を持たせるモード、インストーラーの
利用規約画面 (MIT の翻訳ではなく利用規約 + MIT 原文)、自動起動設定ツールの名前、QEMU 内 SSH の
固定パスワード・無期限・再起動後の維持を追加しました。

### 修正

- **管理コンソールの Origin 照合 (`127.0.0.1` なのに別サイト扱い)**
  - `127.0.0.1` / `localhost` / `[::1]` を「この PC」の同じサイトとして扱います。ポートが
    違う場合は別サイトのままです。
  - PC 名や LAN の IP も「この PC」として扱うため、ローカルの HTTP フィルターが Host を
    書き換えても操作できます。
  - `X-Forwarded-For` だけが付いた要求は拒否しないようにしました (Host を変えないため)。
    `X-Forwarded-Host` / `Forwarded` はこれまでどおり loopback モードでは拒否します。
  - 拒否したときは Host / Origin / モードをログに残すので、ダッシュボードの「ログ」で
    何が起きたか分かります。
- **guacd の応答判定 (「まだ繋がらへん」)**
  - 起動時の待機を TCP 接続ではなく Guacamole ハンドシェイク (`6.select,3.ssh;` に
    `4.args` / `5.error` が返るか) で行います。hostfwd が受け付けただけの空接続では
    「応答あり」になりません。
  - ダッシュボードに「guacd の応答を確認」ボタンを追加し、`/api/guacd-probe` で
    いつでも実際のハンドシェイクを試せます。
  - `guacamole.properties` の `guacd-hostname` / `guacd-port` を起動時に実際の
    アプライアンスへ合わせます (単独 IP に変えたときに古い 127.0.0.1 を向いたままに
    ならないように)。外部 guacd を意図して設定しているファイルは書き換えず警告します。
  - ダッシュボードの guacd カードに待ち受け先・ネットワーク・応答テストを表示します。

### 追加

- **アプライアンスの単独 IP (ブリッジ / TAP)**
  - `guacwin.json` の `vm` に `networkMode` (`nat` / `bridged`)、`tapAdapter`、`macAddress`、
    `ipMode` (`dhcp` / `static`)、`ipAddress`、`prefixLength` / `netmask`、`gateway`、`dns`
    を追加しました。
  - `guacwin network [nat|bridged] --tap NAME --ip-mode dhcp|static --ip ... --prefix ...
    --gateway ... --dns ...` で設定できます。
  - 管理コンソールの「設定」にネットワークのカードを追加し、インストーラー (管理者用・
    ユーザー用) にもネットワークのページを追加しました。サイレントインストールは
    `/NETWORK= /TAP= /IP_MODE= /IP= /PREFIX= /GATEWAY= /DNS=` を使います。
  - QEMU は `-netdev tap,ifname=<TAP アダプター>,script=no,downscript=no` で起動し、
    ゲストはカーネルコマンドライン (`guacwin.net=static ...`) からアドレスを設定します。
    DHCP は `udhcpc` の自前スクリプトで設定し、取得したアドレスを管理コンソールが表示します。
  - 疎通確認の対象も `10.0.2.2` 固定ではなく、設定されたゲートウェイ (または最初の DNS)
    になりました。
- **インストーラーの利用規約**
  - 8 言語すべてで、MIT ライセンスの翻訳ではなく「GuacWin 利用規約」(対象ソフトウェア、
    利用条件、禁止事項、外部ソフトウェア、免責・無保証、準拠法) を表示し、その下に
    MIT ライセンス原文とサードパーティ表記を掲載するようにしました。
- **GuacWin 自動起動設定**
  - `guacwin-autostart.exe` のウィンドウタイトル、アプリ名、バージョン情報、スタートメニュー、
    管理コンソールの表記を、すべて `GuacWin` で始まる名前に統一しました
    (日本語 `GuacWin 自動起動設定` / 英語 `GuacWin Autostart Settings`)。
- **QEMU 内 SSH の固定パスワード・無期限・再起動後の維持**
  - `guacwin.json` の `ssh` に `passwordMode` (`random` / `fixed`)、`fixedPassword`、
    `lifetimeMinutes` (0 = 無期限)、`persist` を追加しました。
  - `guacwin ssh set --password-mode fixed --password PW --lifetime indefinite --persist on`
    で設定できます (固定パスワードは 8 文字以上、空白不可)。
  - 管理コンソールの「設定」で方式・パスワード・有効期限 (15/30/60 分、3 時間、無期限)・
    再起動後の維持を選べます。ダッシュボードの SSH カードにも「無期限」を追加しました。
  - `persist` が有効なら、起動のたびに (PC 再起動後も) 自動で SSH を開き、Guacamole の
    `QEMU Debug SSH` 接続も登録し直します。ゲスト側は無期限 (`SSH ON ... 0`) を受け付け、
    明示的な OFF かスタック停止まで開いたままにします。
  - 単独 IP モードでは SSH の接続先もアプライアンスの LAN アドレスになります。

### 改善

- 設定画面の保存で、ネットワークモードを変えたときに「再起動が必要」と表示します。
- `guacwin network` / `guacwin ssh` は `--json` で機械可読な出力を返します (インストーラーと
  スクリプト用)。

## [1.1.3] - 2026-12-07

QEMU 内の guacd から `10.0.2.2` や LAN の `192.168.x.x` / `10.x.x.x` に繋がらない問題を、
アプライアンスの起動処理から作り直して直しました。管理コンソールには「QEMU 内デバッグ SSH」
(既定 OFF、一時的に ON) と「アプライアンス内のネットワーク診断」を追加し、アップグレード時に
古いアプライアンスが残って直らないことがないよう、アプライアンスにバージョンを持たせて
自動で入れ替えるようにしました。

### 修正

- **QEMU 内のネットワーク疎通 (根本修正)**
  - アプライアンスの `/init` が NIC ドライバ (virtio_net / e1000 / e1000e / vmxnet3) を
    まとめて読み込み、`/sys/class/net` に現れるインターフェースを待ってから設定するように
    なりました。`eth0` が決め打ちではなくなり、ドライバの読み込みが遅い環境でも取りこぼしません。
  - DHCP (`udhcpc`) を先に試し、失敗しても SLIRP の固定アドレス (`10.0.2.15/24`、GW
    `10.0.2.2`、DNS `10.0.2.3`) を必ず設定します。udhcpc が諦めたときにインターフェースを
    DOWN のまま残す問題と、デフォルトルートが二重に入る問題も直しました。
  - アドレスが付いたことを「疎通した」と見なさず、`10.0.2.2` への ping が通るまで
    (最大 10 秒) リンクを上げ直しながら確認します。NIC によってはリンクアップが数秒遅れる
    ためで、ここで通らない場合はログに警告を残します。
  - 起動ログに `[guacd-net] interface / address / default gateway / dns / host reachable`
    を出すようにしました。管理コンソールの「ログ」だけで、ゲスト側の IP と経路が分かります。
  - `restrict=off` はそのまま (LAN の `192.168/16`・`10/8`・`172.16/12` へ出られます)。
    `10.0.2.2` はこの PC、`10.0.2.15` がゲストです。
- **古いアプライアンスが残る問題**
  - initramfs の隣の `.appliance` と、イメージ内の `/etc/guacwin-appliance` に
    `version=` を記録するようにしました。`guacwin vm prepare` はバージョンが違えば
    自動で作り直し、起動時にも古いアプライアンスを見つけたら 1 回だけ更新します
    (オフラインで更新できない場合は既存のイメージで起動を続けます)。
  - 管理コンソールのダッシュボードに「アプライアンスを更新してください」カードを出し、
    その場からも更新できるようにしました。
  - オフライン版のアプライアンスから更新したときは、同梱の guacd を残したまま `/init`
    だけを入れ替えます (毎回ダウンロードする netinstall 版に変わってしまわないように)。
    そのイメージに `dropbear` が無い場合は、一時 SSH を有効にしたときに 1 回だけ導入します。
  - デバッグ SSH と制御チャネルのポートが他のプログラムに使われている場合は、
    `127.0.0.1` の次の空きポートへ自動で移します (QEMU はシリアルのバインドに失敗すると
    起動しないため、スタック全体が止まらないように)。

### 追加

- **QEMU 内デバッグ SSH (既定 OFF)**
  - アプライアンスに `dropbear` を同梱しました。起動しても停止したままで、管理コンソールの
    「QEMU 内デバッグ SSH」で有効にしたときだけ動きます。
  - 有効にすると 14 文字のランダムな一時パスワードを発行し、`root` でログインできます。
    接続先は `127.0.0.1:34823` (ループバックのみ) で、待ち受けはゲスト内の 22 番です。
  - 有効時間 (15 分 / 30 分 / 60 分 / 3 時間) を選べます。時間が来るとゲスト側が自分で
    dropbear を停止し、GuacWin も接続エントリを片付けます。スタックを停止したときも同様です。
  - 有効にすると Guacamole に接続 `QEMU Debug SSH` (プロトコル SSH、ホスト `127.0.0.1`、
    ユーザー `root`、発行したパスワード) を追加します。guacd はゲスト内で動くため、
    `127.0.0.1` はゲスト自身を指します。無効にすると追加した接続だけを削除します
    (同じ名前のユーザー接続は残します)。
- **アプライアンス内のネットワーク診断**
  - ダッシュボードから、ゲストの `ip addr` / `ip route` / `/etc/resolv.conf` と、
    接続先 (ホスト + ポート) への TCP 疎通を確認できます。診断は QEMU のシリアル
    (制御チャネル) 経由なので、ゲストのネットワークが落ちていても動きます。
  - `127.0.0.1` を指定したときは、guacd から見たこの PC の `10.0.2.2` に読み替えます。
- **制御チャネル**
  - QEMU の 2 本目のシリアルポートを `127.0.0.1:34824` で開き、1 行 1 コマンドの
    プロトコルでゲストを操作します。起動ごとに変わるトークンをカーネルコマンドラインで
    渡し、トークンが一致しないコマンドは拒否します。
  - 設定画面に「デバッグ SSH ポート」「制御チャネル ポート」を追加しました (どちらも
    `127.0.0.1` のみ、重複チェック付き)。

### テスト

- QEMU 11.1.4 (TCG) で、実際にアプライアンスを起動して確認しました。
  - `virtio-net-pci` と `e1000` の両方で、ゲストが `10.0.2.15/24` と既定経路を取得し、
    `10.0.2.2` への ping、ホストの TCP サービスへの接続、DNS 解決が通ること。
  - 制御チャネルの `PING` / `NET` / `PINGHOST` / `NETTEST` / `DNS` / `SSH ON|OFF|STATUS`
    と、トークン不一致の拒否。
  - 有効にした SSH に `root` + 一時パスワードで実際にログインできること、`SSH OFF` と
    有効時間の経過で閉じること。
  - 管理コンソールの HTTP API から同じ操作を行い、SSH ログインと Guacamole の接続
    エントリの追加・削除まで通ること。
- `go vet` (Linux / windows)、`go test ./...`、`GOOS=windows go build ./...`、
  `dev-smoke-test.py` (デバッグ SSH とネットワーク診断の API / 画面を含む)、
  `check-emoji.py`、`check-powershell.py`。

### ドキュメント

- README (日本語・7 言語)、Wiki (Home / Architecture / Configuration and Connections /
  Security / Troubleshooting / Installation Guide / Building from Source) を更新しました。

## [1.1.2] - 2026-12-07

管理コンソールをどこから開けるかを、`127.0.0.1` / `127.0.0.1 (内部でのリバースプロキシ
許可)` / `0.0.0.0` の 3 つから選べるようにしました。設定画面・インストーラ (管理者用 /
ローカルユーザー用)・コマンドラインのどれでも同じ値にでき、`0.0.0.0` を選んでもトレイや
サービスが接続する URL は `127.0.0.1` のままです。

### 追加

- 管理コンソールの公開範囲 (3 モード)
  - `guacwin.json` に `consoleBindMode` を追加しました。`loopback` (既定) /
    `loopback_proxy` / `all` の 3 つで、`consoleAddr` はモードに合わせて自動で
    書き換わります。旧バージョンの `consoleAddr` だけのファイルは、`0.0.0.0` なら
    `all`、それ以外は `loopback` として読むため、アップグレードで公開範囲が黙って
    変わったり、公開中のコンソールが閉じたりしません。
  - `loopback` は `127.0.0.1` のみで待ち受け、`X-Forwarded-Host` /
    `X-Forwarded-Proto` / `X-Forwarded-For` / `Forwarded` が付いたリクエストを 403 に
    します。ローカル直結のブラウザ専用です。
  - `loopback_proxy` は `127.0.0.1` のみで待ち受けつつ、直接の接続元がループバック
    であることを確認したうえでプロキシヘッダーを信頼します。`X-Forwarded-Host`
    (または `Forwarded` の `host=`) をブラウザの Host として Origin / Referer を検証
    するため、HTTPS を終端する Nginx / Caddy / IIS / Cloudflare Tunnel /
    Tailscale Serve 越しでもフォーム・API・XML 保存・起動 / 停止が通ります。
    プロキシ経由の host / proto / client はログに 1 回記録し、設定画面の
    「この画面へのアクセス」にも表示します。SSE (`/api/logs`) には
    `X-Accel-Buffering: no` と `Cache-Control: no-cache` を付けます。
  - `all` は `0.0.0.0` で待ち受け、LAN の他端末から `http://<IP>:38180/` で開けます。
    ブラウザが開いた `Host` と `Origin` / `Referer` が一致するときだけ状態変更を
    受け付けます (トークンは従来どおり必須)。
  - **接続先 URL の正規化**: `0.0.0.0` は待ち受けるインターフェースであり、接続先では
    ありません。トレイ (`guacwin-tray.exe`)、`guacwin console`、`guacwin-autostart.exe`、
    サービスのコンソール検出 (`consoleclient`)、`/api/status` の `consoleUrl` は常に
    `127.0.0.1:<port>` を使います。
  - 設定画面に「管理コンソールの公開範囲」カードを追加しました。日本語の説明と
    セキュリティ上の注意、実行中のモードと待ち受け、この画面へのアクセス (プロキシ
    経由かどうか)、LAN 用の URL、再起動で反映される旨を表示します。変更は次回の
    起動 (Windows サービス使用時はサービス再起動) から反映されます。
  - コマンドラインに `guacwin console-bind [loopback|loopback_proxy|all]` を追加
    (引数なしで表示、`--json` 可)。共通オプション `--console-bind MODE` も使えます。
    `all` を管理者権限で設定すると、管理コンソールのポートの Windows ファイアウォール
    規則も追加します。
- インストーラ (管理者用・ローカルユーザー用の両方)
  - インストール時に「管理コンソールの公開範囲」を 4 択 (現在の設定を変更しない /
    `127.0.0.1` / `127.0.0.1 (内部でのプロキシ許可)` / `0.0.0.0`) から選べます。
    8 言語に対応し、既存の設定があるときは「変更しない」が既定です。
  - サイレントインストール用の引数 `/CONSOLE_BIND=loopback|loopback_proxy|all` を
    追加しました。省略すると既存の `guacwin.json` をそのまま残します。
  - 管理者用インストーラで `0.0.0.0` を選ぶと、TCP 38180 のファイアウォール規則を
    プライベートネットワークに追加します。ファイアウォールサービスが停止している
    場合は警告だけを残して続行します (非致命的)。アンインストール時には規則を削除します。
  - 保存は管理コンソールと同じ `guacwin console-bind` を呼ぶため、画面・コマンド・
    インストーラで保存のしかたが 1 つです。
- テスト
  - 3 モードの待ち受けアドレス、`0.0.0.0` 時のクライアント接続先 `127.0.0.1` 正規化、
    旧 `consoleAddr` からのモード導出、保存・読込を単体テストで追加。
  - 実 HTTP で、外部 Host / `X-Forwarded-Host` の拒否、HTTPS 終端プロキシ相当の
    `X-Forwarded-Host` + `Origin` でのフォーム保存、`Forwarded` ヘッダー、
    別サイト Origin の拒否、LAN Host での動作、SSE のプロキシ用ヘッダーを検証。
  - `dev-smoke-test.py` に 3 モードの実 HTTP チェックと `console-bind` の CLI チェックを追加。
- ドキュメント
  - README (日本語・7 言語)、Wiki (Configuration and Connections / Security /
    Installation Guide / Home / Building from Source)、CHANGELOG を更新しました。

## [1.1.1] - 2026-12-06

Windows サービスから管理コンソールを使えるようにし、Guacamole のログインセッションの
期限を標準とユーザーごとの両方で設定できるようにしました。QEMU 内の guacd から見た
ローカル IP の扱いを点検して、127.0.0.1 の接続を自動で直します。サービスが動いたまま
新しいバージョンをインストールしても、ファイルロックで失敗しないようにしました。

### 追加

- Windows サービスの管理コンソール統合
  - `guacwin service-run` (および `guacwin service run`) が、guacd と Tomcat に加えて
    管理コンソール (既定 `127.0.0.1:38180`) を同じプロセスで起動します。ダッシュボード、
    接続、設定、guacamole.properties、XML エディタ、ログ、起動 / 停止 / 再起動が、
    サービス起動中でもそのまま使えます。
  - 管理コンソールが起動できなくても (ポートを別のプログラムが使っているなど)、
    guacd と Tomcat は動作を続けます。サービスごと停止して Guacamole まで止まることは
    ありません。
  - `guacwin-tray.exe` と `guacwin.exe console` は、既に動いている管理コンソール
    (サービス側) を見つけると、二重起動せずにそのコンソールへ接続します。トレイの
    「起動」「停止」「再起動」は既存コンソールの API を呼び、「管理パネルを開く」は
    その画面を開きます。Windows サービスが RUNNING のときは、そのコンソールが答え始める
    まで最大 20 秒待ってから判断します。
  - `/api/status` に `product` / `version` / `service` を追加し、他のプロセスが
    GuacWin のコンソールかどうかを判別できるようにしました。管理コンソールの
    トークンは `data\console.token` に書き出し、後から起動したトレイが利用します。
  - サービス (セッション 0) ではブラウザを開けないため、ダッシュボードの
    「ブラウザで開く」は URL を返し、ページがユーザーのセッションで開くようにしました。
  - すべてのモードでログを `logs\guacwin.log` に書き出すようにしました (4 MB で
    `guacwin.log.1` へ 1 回ローテーション)。サービスの起動失敗を後から確認できます。
- ログインセッションの期限
  - 「設定」画面に「ログインセッションの期限」を追加しました。標準 (全ユーザー共通) の
    分数と、標準を無期限にするかを設定できます。これは `guacamole.properties` の
    `api-session-timeout` に反映されます。
  - 「接続」画面のアカウント設定に「ログインセッションの期限」を追加しました。
    「標準に従う」「個別に指定 (分)」「無期限」から選べます。設定は
    `GUACAMOLE_HOME\guacwin-session-timeouts.json` に保存し、アカウント名の変更や削除にも
    追従します。
  - Guacamole 1.6.0 の期限は全ユーザー共通の 1 つだけです (`HashTokenSessionMap` が
    単一の `api-session-timeout` で全セッションを消去します)。個別の期限があるときは、
    GuacWin が `api-session-timeout` をいちばん長い期限まで自動で広げ、Tomcat を内部
    ポート (公開ポート + 1000) に移して、公開ポートの「セッションゲートウェイ」が
    ユーザーごとの無操作時間を適用します。`/api/tokens` の応答からトークンとユーザーの
    対応を学び、WebSocket のトンネルが開いている間は操作中として扱い、期限が切れたら
    401 を返してログイン画面に戻し、トークンも Tomcat 側で破棄します。
  - 全ユーザーが標準に従うときはゲートウェイを起動せず、Guacamole 本体の期限だけで
    動作します (従来どおりの経路)。
  - `api-session-timeout` に 0 を指定するとセッションがほぼ即時に切れる (Guacamole の
    仕様) ため、画面では 1 分以上を必須にし、説明文にも明記しました。
- QEMU 内 guacd からのローカル IP
  - `-netdev user` に `restrict=off` を明示し、LAN の `192.168.0.0/16`、`10.0.0.0/8`、
    `172.16.0.0/12`、`169.254.0.0/16` へ SLIRP 経由でそのまま到達できることを確認・
    明文化しました。VM 内にファイアウォールや到達制限はありません。
  - 接続先が `127.0.0.1` / `localhost` / `::1` の場合は、guacd から見ると仮想マシン
    自身を指すため、この PC を指す `10.0.2.2` に自動で変換します (接続の保存時)。
    「接続」画面に既存の該当接続の一覧と「すべて 10.0.2.2 に変換」ボタンを追加し、
    `guacwin doctor` でも検出します。
- アップデートの安全性
  - サービスが動いたまま新しいバージョンをインストールしても、ファイルロックで
    「Error opening file for writing」が出ないようにしました。
  - `Stop-GuacWinProcesses.ps1` が `guacwin-autostart.exe` も停止し、サービスが
    `STOPPED` になるまで待ったうえで、`guacwin.exe` / `guacwin-tray.exe` /
    `guacwin-autostart.exe` / `runtime	omcatinootstrap.jar` /
    `guacamole.war` / `runtime\jrein\java.exe` が実際に書き込み可能になるまで
    待つようにしました。内部ポート 39080 もポート所有者の確認に加えました。
  - サイレントアップデート (`/S`) で引数がない場合も、インストール前に動いていた
    Windows サービスを開始し直します。対話インストールでは従来どおり自動起動ページが
    再開します。
  - 更新後は新しい `guacwin.exe` でサービスを登録し直すため、v1.1.0 以前の
    (管理コンソールを含まない) サービスから更新しても、管理コンソール込みで起動します。

### 修正

- サービスから「ブラウザで開く」を押したときに、見えないセッション 0 でブラウザが
  起動していた問題を修正しました。
- 管理コンソールの `/api/status` が他の GuacWin プロセスから判別できなかった問題を
  修正しました。
- 設定画面の「Tomcat ポート」を変更したときに、セッションゲートウェイの内部ポートが
  他のポートと重なる場合は起動前に分かりやすくエラーを出すようにしました。

## [1.1.0] - 2026-12-06

自動起動とサービスを専用のデスクトップアプリで操作できるようにし、管理者権限が不要な
ローカルユーザー用インストーラと、8 言語のインストーラを追加しました。制作元を
Hikaproj に統一し、ライセンスを MIT に変更しています。

### 追加

- `guacwin-autostart.exe` (自動起動・サービス設定アプリ)
  - `CGO_ENABLED=0` の純 Go と Win32 API だけで作ったネイティブ GUI。外部 DLL も
    ランタイムも不要で、組み込み Windows でも動きます。
  - マニフェストで `requireAdministrator` を要求するため、起動時にインストーラと
    同じ UAC の確認が表示されます。
  - VersionInfo は `CompanyName` = `Hikaproj`、`LegalCopyright` =
    `Copyright (c) 2026 Hikaproj`、`FileDescription` = `GuacWin Auto-Start &
    Service Manager`、アイコンは `assets/guacwin.ico` です。
  - 現在の状態 (サービスの未登録 / 停止中 / 実行中、開始方法、OS の自動起動、設定との
    一致、設定ファイル、実行ファイル、管理者権限) を表示します。
  - 自動起動のタイミング (無効 / ログオン前 サービス自動 / ログオン前 サービス遅延自動 /
    ログオン後 0・15・30・60・120 秒または任意) を選べます。
  - 「適用して保存」「サービス登録」「サービス開始」「サービス停止」「サービス解除」
    「管理コンソールを開く」「閉じる」を備え、どの状態から押してもエラーにならない
    冪等な実装です。時間のかかる処理は別スレッドで実行し、画面が固まりません。
  - `--root` / `--config` に対応。管理コンソールの「設定」と通知領域の右クリック
    メニューから UAC 経由で開けます。
- ローカルユーザー用インストーラ `GuacWin-Setup-User-<version>.exe`
  - `RequestExecutionLevel user`。UAC を一切出さず、`%LOCALAPPDATA%\Programs\GuacWin`
    にインストールします。
  - データは `%LOCALAPPDATA%\GuacWin`。`.userinstall` マーカーと書き込み可能な
    フォルダーの判定により、ProgramData の権限エラーは起きません。
  - レジストリは `HKCU\...\Uninstall\GuacWin` のみ。自動起動は「ログオン後」だけを
    提供し、HKCU の Run キーに登録します。
  - アンインストーラは HKCU の登録とプログラムフォルダーを削除し、データを残すか
    確認します。
- インストーラの自動起動ページ (管理者用)
  - 自動起動のタイミングと「インストール後に Windows サービスを登録して開始する」を
    選び、インストール直後に `guacwin autostart apply --save` で適用します。
  - サイレントインストール用に `/AUTOSTART`、`/AUTOSTART_DELAY`、`/START_SERVICE` を
    追加しました。
  - アップグレードで停止したサービスは、設定を変更しない場合に自動で開始し直します。
- インストーラの 8 言語対応 (日本語 / English / 简体中文 / 繁體中文 / 한국어 /
  Español / Français / Deutsch)。`MUI_LANGDLL` で言語を選ぶと、セクション名・説明・
  カスタムページ・ライセンスページ (各言語の MIT 本文とサードパーティ通知) が切り替わります。
- ライセンスを MIT License (`Copyright (c) 2026 Hikaproj`) に変更し、
  `THIRD-PARTY-NOTICES.md` にサードパーティのバージョン・ライセンス・取得元・
  ソースコードの入手先を明記しました。
- README を全面的に書き直し、SVG のバッジ・構成図・3 種のインストーラ比較表・
  画面機能一覧を追加しました。英語・簡体中文・繁體中文・韓国語・スペイン語・フランス語・
  ドイツ語の README を `docs/i18n/` に追加しました。
- `guacwin-autostart.exe` のリソース (バージョン情報・マニフェスト・アイコン) を
  `build/winres/` と `scripts/make-winres.sh` で生成するようにしました。
- PowerShell の構造検査 `scripts/check-powershell.py` を追加しました。

### 変更

- すべての実行ファイルとインストーラの制作元を `Hikaproj` に統一しました
  (`CompanyName` / `LegalCopyright` / `Publisher` / `BrandingText`)。
- 通知領域のメニューに「自動起動・サービス設定...」を追加し、メニューを開くたびに
  作り直すようにしました。Explorer の再起動 (`TaskbarCreated`) 後はアイコンを
  登録し直し、終了時にアイコンとウィンドウを確実に解放します。
- QEMU のアクセラレーションを自動フォールバックするようにしました。`accel=whpx` で
  QEMU が起動できない場合、ログに理由を残して `accel=tcg` で再試行します。
- `fetch-runtime.ps1` を PowerShell 3.0 以上で動くようにしました。
  `Expand-Archive` が無い・壊れている場合は `System.IO.Compression.ZipFile`、
  次に `Shell.Application` を使います。TLS 1.2 (と可能なら 1.3)、`-Proxy`、
  オフラインキャッシュ (`runtime\cache\downloads`、`-Offline`) に対応しました。
- ProgramData に書き込めない環境では、インストール版でも `%LOCALAPPDATA%\GuacWin` を
  使うようにしました (権限エラーで止まらない)。
- ドキュメントとアプリのライセンス表記を MIT に合わせ、Publisher を Hikaproj にしました。

### 修正

- 管理コンソールから自動起動を適用したとき、設定アプリと同じ処理を通るように統一しました。
- 通知領域のメニュー項目の有効・無効が、開いた時点の状態を反映するようにしました。
- インストーラのファイアウォール規則追加が失敗してもインストールを続行することを
  メッセージで明示しました。

## [1.0.7] - 2026-12-06

管理コンソールから、Windows の UAC の確認を経て自動起動をその場で適用できるように
しました。管理者として GuacWin を起動し直す必要はありません。

### 追加

- 管理コンソールからのワンクリック UAC 昇格 (自動起動の適用)
  - 「設定」画面でログオン前 (Windows サービス) など管理者権限が要るモードに
    切り替えて保存すると、Windows の UAC の確認が表示され、「はい」を押すと
    その場で適用が完了します。
  - 適用は専用の CLI (`guacwin autostart apply`) を昇格プロセスとして起動して
    行います。このコマンドは自動起動の登録だけを変更し、管理コンソールは起動
    しません。そのため、開いているコンソールとポートで競合しません。
  - 適用後、設定画面の「現在の登録状態」は応答と同時に最新になります。
  - UAC をキャンセルした場合 (ERROR_CANCELLED) は「UAC がキャンセルされました」と
    表示して止まりません。設定画面に「管理者権限で適用」ボタンが残り、そこから
    何度でも再試行できます。
  - GuacWin 自体が管理者権限、または Windows サービス (LocalSystem) で動いている
    場合は、UAC を出さずにそのまま適用します。
  - 自動起動の適用を「ユーザー側」(HKCU の Run キーとユーザーのスタートアップ) と
    「コンピューター側」(サービス、HKLM の Run キー、全ユーザーのスタートアップ、
    スケジュールタスク) に分けました。ユーザー側はコンソール自身が処理するため、
    UAC の確認に別の管理者アカウントを入力しても、ログオン時の起動は操作している
    本人のプロファイルに登録されます。
- `guacwin autostart status [--json]`
  - 自動起動の OS 側の登録状態 (サービス、Run キー、ショートカット、タスク) と、
    適用に管理者権限が要るかどうかを表示します。
- 設定画面の「設定との一致」
  - 設定と Windows の登録が違う場合は「不一致」と表示し、「管理者権限で適用」
    ボタンを出します。UAC をキャンセルした後や、サービスを手動で止めた後も
    ここからやり直せます。

### 修正

- ログオン後 (`after_logon`) の設定が Run キーだけに登録されている場合、設定画面の
  「現在の登録状態」が「未設定」と判定していた問題を修正しました。登録済みの遅延
  秒数が設定と違う場合も「不一致」として表示します。
- 通知領域版 (`guacwin-tray.exe`) から開いたコンソールで自動起動を適用すると、
  サービスと昇格処理が `guacwin-tray.exe` を指していた問題を修正しました。
  `guacwin.exe` があればそちらを使い、`guacwin-tray.exe` は渡されたコマンドを
  そのまま実行するようにしました。

## [1.0.6] - 2026-12-06

実機で報告された「ログイン後に画面が止まる」「CSS が読まれない」の 2 つを直し、
複数アカウント、画面の状態連動、自動起動の詳細設定を追加しました。

### 修正

- 日本語の接続名でログイン後に画面が止まる問題
  - Guacamole 1.6.0 の XML 認証は `<connection name="...">` をそのまま接続
    識別子にし、クライアントが `window.btoa()` で Base64 化します。`btoa()` は
    U+00FF を超える文字で `DOMException: String contains an invalid character`
    を投げるため、日本語の接続名ではログイン後に画面が遷移しませんでした。
  - 初期接続名を `Sample Windows Desktop` (半角) に変更しました。
  - 接続の追加・編集フォームは、半角英数字と記号以外の接続名をサーバー側で
    拒否し、入力中にもブラウザ側で理由を表示します。
  - 既存の `user-mapping.xml` に日本語の接続名がある場合は、起動時・`guacwin
doctor`・管理コンソールの「接続」画面で、アカウントごとに警告します。
  - 警告には半角名の候補 (かなをローマ字に変換) を入れ、1 クリックで名前だけを
    変更できます。接続先やパラメータは変わりません。
  - XML エディタから保存した場合も、保存後に警告を返します。
- `app.css` が `application/octet-stream` で配信され、画面が崩れる問題
  - Tomcat の `conf/web.xml` に MIME マッピングがないと、既定サーブレットが
    CSS / JavaScript を正しい Content-Type で返しませんでした。
  - 起動時に `CATALINA_BASE\conf\web.xml` へ `text/css`、
    `application/javascript`、`image/svg+xml`、`font/woff2`、`application/wasm`
    などのマッピングを追加するようにしました。既存の設定は残し、同じ拡張子の
    誤ったマッピングは後から書いたもので上書きします。
  - `conf/web.xml` 自体がない場合は、既定サーブレットと MIME マッピングを持つ
    `web.xml` を生成します。
  - `guacwin doctor` と `scripts\verify-install.ps1` でも MIME 設定を点検します。
- ページの読み込み中に見つけた問題 (壊れた `user-mapping.xml` など) が、
  クエリに `problem` がないと画面から消えていた問題を修正しました。

### 追加

- 複数アカウント (複数の `<authorize>`) の管理
  - 「接続」画面にアカウントのタブを追加し、アカウントごとに接続を表示・編集
    できるようにしました。`?account=<ユーザー名>` で選択が保たれます。
  - アカウントの追加 (ユーザー名の重複チェック、パスワード 8 文字以上、
    `plain` / `sha256` の選択)、名前の変更、削除ができます。
  - 保存形式だけを変える場合、平文から SHA-256 へはパスワードを再入力せずに
    変更できます。SHA-256 から平文へは戻せないため、新しいパスワードが必要です。
  - 最後の 1 アカウントは削除できません。削除すると Guacamole にログイン
    できなくなるためです。
  - 接続の追加・変更・削除は、選んでいるアカウントの中だけで完結します。
    別のアカウントの接続は変更も削除もされません。
  - アカウント名を変更しても、そのアカウントの接続はそのまま残ります。
  - 画面遷移しても選択中のアカウントが維持されます。
  - XML エディタでユーザー名が重複した場合は保存を拒否します。
  - アカウントがない URL や今までのフォームは、先頭のアカウントを編集する
    従来の動作のまま使えます。
- ダッシュボードの状態表示とボタンのリアルタイム連動
  - 停止中・失敗時は「起動」だけを押せ、稼働中は「停止」「再起動」
    「ブラウザで開く」を押せるようにしました。
  - 起動中・再起動中・停止中は状態を「起動中」「再起動中」「停止中」と表示し、
    二重操作を防ぐためすべての操作ボタンを無効にします。
  - 状態は 2 秒ごとのポーリングで更新し、操作直後にも更新します。
  - 再起動中を表す `restarting` 状態を追加しました。
- 自動起動の詳細設定 (設定画面)
  - `none` (自動起動しない)、`before_logon` (サービス / 自動開始)、
    `before_logon_delayed` (サービス / 遅延自動開始)、
    `after_logon` (ログオン後にスタートアップから起動) を選べます。
  - `after_logon` は遅延秒数 (0〜86400 秒、既定 30 秒) を指定でき、
    スタートアップ (Run キー) から `guacwin-tray.exe --autostart-delay <秒>` を
    起動してスタックの開始を遅らせます。サービスとして動いている場合は
    コンピューターの Run キー (HKLM) に登録し、通常のユーザーとして動いている
    場合はユーザーの Run キー (HKCU) に登録します。
  - 設定を切り替えると、以前のサービス・スタートアップ (Run キー)・
    スタートアップのショートカット・スケジュールタスクを先に片付けてから
    登録します。
  - 管理者権限がない場合も設定自体は保存し、OS に反映できなかった理由と
    対処 (管理者として実行) を画面に表示します。
  - 設定画面には、現在のサービス状態・サービスの開始方法・スタートアップ
    ショートカットの有無を表示します。
  - `guacwin.json` に `autoStartMode` と `autoStartDelaySeconds` を保存します。

### テスト

- 接続名の検証、ローマ字候補、全アカウントの警告、複数アカウントの
  追加・名前変更・削除・XML ラウンドトリップ・パスワード変更の単体テストを
  追加しました。
- Tomcat の `web.xml` に MIME マッピングが入ること、2 回実行しても増えないこと、
  誤ったマッピングを上書きすること、CATALINA_BASE に反映されることを
  単体テストで確認します。
- 自動起動の種類と遅延の検証、`sc qc` 出力の解析の単体テストを追加しました。
- `scripts\dev-smoke-test.py` に、アカウントの追加・切替・名前変更・削除、
  アカウントごとの接続の追加・削除、日本語接続名の拒否と警告からの修正、
  自動起動設定の保存、停止時と失敗時のボタン状態、起動失敗の状態反映、
  `web.xml` の MIME マッピングを追加し、全件成功することを確認しました。

## [1.0.5] - 2026-12-06

実機で報告された 2 つの起動失敗を根本から直しました。1 つは JRE が不完全なまま
「取得済み」と判定されていた問題、もう 1 つは前回の QEMU が残ってポートを塞ぎ、
待ち受け確認が別プロセスに繋がって誤判定していた問題です。管理コンソールのログが
同じ内容で 2 回表示される問題も直しています。

### 修正

- JRE を中身まで検証するようにした (`runtime\jre\lib\jvm.cfg` の欠落)
  - 実機では `Error: could not open 'C:\Program Files\GuacWin\runtime\jre\lib\jvm.cfg'`
    で Tomcat が即終了していた。`bin\java.exe` だけを見て「取得済み」と判定して
    いたため、欠けた JRE がそのまま残り続けていた。
  - `scripts\fetch-runtime.ps1` は `bin\java.exe`、`lib\jvm.cfg`、
    `java -version` の終了コード 0 まで確認し、1 つでも欠けていれば
    JRE を取得し直すようにした。
  - 使用中で削除できないときは `runtime\jre.incomplete-<日時>` に退避してから
    展開し直す (元のファイルは残る)。
  - 展開後の `java.exe` まで確認し、それでも不完全なら理由を明示して失敗する。
  - `runtime\jre\jdk-21...\bin\java.exe` のような二重階層を検出して 1 段上げる
    `Repair-SingleNest` を追加。Tomcat も同じように確認する。
  - 展開したアーカイブを `runtime\cache` に残し、ネットワークなしでも再展開できる。
  - `Merge` 時のコピー失敗を握りつぶさず、失敗したパスを報告するようにした。
  - Go 側は Tomcat 起動前に `lib\jvm.cfg` と `guacamole.war` を確認し、
    どちらが欠けているかをログに出す。`guacwin doctor` と
    `scripts\verify-install.ps1` も同じ点を点検する。
- 前回の QEMU / java.exe が残ってポートを塞ぐ問題
  - 実機では `Could not set up host forwarding rule 'tcp:127.0.0.1:34822-:4822'`
    で新しい QEMU が終了したのに、`127.0.0.1:34822` では古いプロセスが応答した
    ため「guacd が応答しました」と誤判定し、Tomcat の起動まで進んでいた。
  - 起動前に、この GuacWin の `runtime\qemu` / `runtime\jre` から起動した
    残存プロセス (古いインストールやサービスのものを含む) を停止し、
    ポートの解放を待つようにした。
  - ポートの持ち主を調べ、GuacWin 以外のプロセスなら停止せずに
    「どのポートをどのプロセスが使っているか」をログに出す。
  - Windows の予約済みポート範囲 (Hyper-V / WSL / Docker) に入っている場合は
    その旨と対処方法を出す。
  - QEMU / java の終了と待ち受け確認を連動させ、プロセスが終了した時点で
    「300 秒待機して応答なし」ではなく実際の終了理由を出す。
  - 管理コンソールのポートが既に使用中のときは、2 つ目のスタックを起動せずに
    「既に起動しています」と表示する。
  - `installer\Stop-GuacWinProcesses.ps1` と `Uninstall-GuacWin.ps1` は、
    `ExecutablePath` が取れないときに `CommandLine` で照合し、
    最後にポートの持ち主 (34822 / 38080 / 38005 / 38180) も確認する。
- 管理コンソールのログが 2 重に表示される問題
  - ページはサーバー側でログの末尾を描画し、その後 `tail=0` で購読していたが、
    `logbus.Tail(0)` が「全件」を返していたため、同じ行がもう一度流れていた。
  - `Tail(0)` は「履歴なし」に変更し、購読はページが表示している最後の行
    (`since`) より後だけを送るようにした。再接続時は `Last-Event-ID` で
    取りこぼした行だけを送る。
  - ログ行に通し番号 (`seq`) を付け、画面側でも二重表示を防ぐ。

### 追加

- `go test` に、残存プロセスの誤判定・ポートの持ち主の解析・JRE の不完全検出の
  回帰テストを追加。
- `scripts\dev-smoke-test.py` に、ログを 2 重に送らないことの確認を追加。

## [1.0.4] - 2026-12-06

実行環境の自動取得が動いていないように見えた問題を直し、インストール済みの
バージョンに応じて「アップデート」と「アンインストールしてから再インストール」を
自動で選ぶようにしました。すでに Tomcat / JRE / QEMU / サービス / 古い GuacWin が
入っている状態でも、エラーで止まりません。

### 修正

- 実行環境 (fetch-runtime.ps1) が自動で実行されないように見えた問題
  - NSIS は 32 ビットのプログラムなので、`$SYSDIR\WindowsPowerShell` を呼ぶと
    WOW64 の 32 ビット PowerShell が起動していた。64 ビット Windows では
    `$WINDIR\Sysnative\WindowsPowerShell\v1.0\powershell.exe` を使い、
    見つからない場合だけ `$SYSDIR` に戻すようにした。
  - `fetch-runtime.ps1` の経過とエラーをすべて
    `%ProgramData%\GuacWin\logs\fetch-runtime.log` に保存するようにした
    (`-LogPath` で変更可)。
  - 取得に失敗したときにエラーダイアログを出さず、ログのパスと
    「実行環境の取得を再実行」ボタン、「ログを開く」ボタンを表示するようにした。
    成功したときはこのページを出さず、最後まで自動で完了する。
- `fetch-runtime.ps1` を、既に色々入っている環境でも失敗しないようにした
  - ダウンロードは 1 ファイルにつき 3 回まで自動で再試行する。
  - 既存の Tomcat / JRE / QEMU / guacamole.war は再利用し、
    欠けているファイルだけを補う。
  - 置き換える前に、このインストールの `runtime\qemu` の QEMU と
    `runtime\jre` の java.exe を停止する (他の用途の QEMU / Java は停止しない)。
  - 削除・展開・移動をリトライし、ロック中のフォルダーは上書きに切り替える。
  - ことが起きても終了コードとログだけを返し、インストーラを止めない。
- インストール済みバージョンによる分岐 (NSIS と PowerShell 版の両方)
  - 未インストール: そのまま新規インストール。
  - 既存のバージョンが古い: サービスとプロセスを停止して上書きアップデート。
  - 既存のバージョンが同じか新しい: アンインストールしてからインストール。
  - 既存の検出は 64 ビットと 32 ビットのレジストリ (`Uninstall\GuacWin`、
    `App Paths\guacwin.exe`)、HKLM / HKCU、`Program Files` / `Program Files (x86)`、
    `VERSION` ファイルの順で行う。
  - アンインストールは新しいインストーラ自身が行うため、旧バージョンの
    `Uninstall-GuacWin.exe` が壊れていても確実に消せる。
  - 削除する前に、そのフォルダーが GuacWin のものか (guacwin.exe /
    .installed / installer / runtime の有無) を確認する。
  - `%ProgramData%\GuacWin` の設定と `runtime` は保持し、
    `fetch-runtime.ps1` で修復する (再ダウンロードを最小限にする)。
    `/CLEAN_RUNTIME` を付けた場合は `runtime` も削除して取り直す。
- Windows サービスの二重登録
  - `guacwin.exe service install` が、既に `GuacWin` サービスがあるときに
    `sc create` の 1073 (既に存在する) で失敗していた。停止・削除してから
    登録し、SCM が名前を手放すまで待って再試行するようにした。
  - `service uninstall` は、サービスが無くても正常終了するようにした。
  - `service install` / `uninstall` が設定ファイルを読み書きしないようにし、
    アンインストール中に `%ProgramData%\GuacWin` を作り直さないようにした。
- ファイアウォール規則、ショートカット、レジストリが既にある場合も、
  一度削除してから作り直すようにした。

## [1.0.3] - 2026-12-06

アンインストールできない問題、インストール中に表示されていたエラー、配布ファイル名を
修正しました。v1.0.0 から v1.0.2 までのどのバージョンが入っていても、上書きインストールと
アンインストールができます。

### 修正

- アンインストール
  - レジストリの `UninstallString` が `Uninstall-GuacWin.ps1` を指していたため、
    「アプリと機能」からアンインストールを起動できなかった問題を修正。
    `"<インストール先>\installer\Uninstall-GuacWin.exe"` を指し、
    `QuietUninstallString` も登録するようにした。
  - アンインストーラが `runtime` / `installer` を削除しておらずフォルダーが残っていた問題を修正。
  - サービス (`guacwin.exe service stop` / `uninstall`、`sc stop` / `sc delete`)、
    `guacwin.exe`、`guacwin-tray.exe`、そのインストールの `runtime\qemu` の QEMU、
    `runtime\jre` の java.exe を停止してから削除するようにした。
  - ショートカットを全ユーザーと現在のユーザーの両方から削除するようにした。
  - レジストリを 64 ビットビューと WOW6432Node の両方から削除するようにした。
  - `/S` (サイレント) 実行と `/REMOVE_DATA` に対応。対話時は
    `%ProgramData%\GuacWin` を削除するかを確認する。
  - `Uninstall-GuacWin.ps1` は v1.0.0 / 1.0.1 / 1.0.2 / 1.0.3 のすべてに対応。
    `-Root` を省略してもレジストリと既定の場所からインストール先を探し、
    `-Force` (`-Yes`) で対話なし、`-RemoveData` で設定も削除する。
  - 削除対象が GuacWin のフォルダーかどうかを確認してから削除する安全策を追加。
- インストール
  - 既存のバージョンがある場合に「既にインストールされています」というダイアログを
    出さず、そのフォルダーへ上書きするようにした。上書き前にサービスとプロセスを停止する。
  - 実行環境の取得に失敗したときにエラーダイアログを出していたのをやめ、
    インストールは完了させ、あとから実行するコマンドを画面に表示するようにした。
  - レジストリを 64 ビットビューに統一し (NSIS の既定は WOW6432Node)、
    `SetRegView` を明示した。
  - ショートカットを全ユーザー向けに作成し、以前のバージョンが現在のユーザー向けに
    作ったショートカットを片付けるようにした。
  - 完了ページの「管理コンソールを起動する」を既定でオフにした (管理者権限で
    ブラウザーを開かないため)。
  - `installer/Stop-GuacWinProcesses.ps1` を追加。インストールの上書きと
    アンインストールの前に、サービス・コンソール・トレイ・QEMU・JRE を停止する。
- `fetch-runtime.ps1`
  - PowerShell の厳格モード (`Set-StrictMode -Version 2.0`) で、要素が 1 つのときに
    `$x[-1]` や `.Count` が文字列の末尾 1 文字を返していた問題を修正
    (Tomcat と QEMU のバージョン解決)。必ず `@()` で配列にしてから参照する。
  - `Invoke-WebRequest` の `.Content` が `byte[]` になる場合に対応。
  - `$LASTEXITCODE` を参照前に初期化。
  - QEMU のセットアップ後に実行ファイルが現れるまで待つようにした。
  - ダウンロード中の `$ProgressPreference` を必ず元に戻すようにした。
- `verify-install.ps1`
  - インストール版で設定とデータを `%ProgramData%\GuacWin` から読むようにした
    (従来は `runtime` の隣を探して常に NG になっていた)。
  - 設定ファイルの項目が欠けていても厳格モードで止まらないようにした。
- `start-guacd-vm.ps1`
  - 単体起動でも `-vga none` と `-L <ファームウェア>` を付けるようにした。
- `stop-guacd-vm.ps1`
  - このインストールの QEMU だけを停止するようにした (`-Root` を追加)。
- 配布ファイル名
  - すべての配布物にバージョンを付けた: `GuacWin-Setup-1.0.3.exe`、
    `GuacWin-Installer-1.0.3.zip`、`GuacWin-Portable-1.0.3.zip`、
    `GuacWin-Guacd-Appliance-1.0.3.zip`、`GuacWin-Full-Source-1.0.3.zip`。
- `Install-GuacWin.ps1`
  - `UninstallString` を正しい引用符付きの `powershell.exe -NoProfile ...` 形式にし、
    `QuietUninstallString` も登録するようにした。
  - 既存のバージョンを停止してからファイルを上書きするようにした。
  - レジストリを 64 ビットビューと WOW6432Node の両方に登録し、HKCU の古い項目を削除。

## [1.0.2] - 2026-12-06

Windows 実機で見つかった起動障害の修正、インストールの自動化、Guacamole 設定の
全画面編集、Monaco Editor の同梱を行いました。

### 修正

- `fetch-runtime.ps1`
  - Tomcat を先に展開し、その後に `guacamole.war` を配置 (展開で消える問題を修正)
  - QEMU に `SDL3.dll` が無い場合、libsdl-org/SDL の公式リリースから取得して配置
  - `bios-256k.bin` `linuxboot_dma.bin` `kvmvapic.bin` を `runtime\qemu\` に用意
  - `qemu-system-x86_64.exe --version` を実行し、終了コード 0 を確認
  - `-Force` で QEMU を実際に入れ直すよう修正
  - インストール先が Program Files の場合、設定とデータを
    `%ProgramData%\GuacWin` に作成
- カスタム インストール先と `runtime\` の解決
  - `guacwin.exe` の隣の `runtime\` を優先し、設定とデータだけを
    Program Files 以外に置けるようにした (空白入りパスを含む)
  - `VM のカーネル / initramfs` の場所を `runtime\vm` に統一
- QEMU 起動引数
  - `-vga none` を常に付与し、VGA BIOS を不要にした
  - `-L <ファームウェアのフォルダー>` を自動で付与
- guacd アプライアンス
  - `/init` が busybox のアプレットリンク (`mkdir` `mount` `ip` `modprobe` など) を
    作成せず、virtio-net の設定に失敗して guacd が起動しない問題を修正
  - オフライン版 initramfs を再作成
- インストーラ
  - インストール中に `fetch-runtime.ps1 -Root "$INSTDIR"` を自動実行
    (`/SKIP_RUNTIME` で省略可能)
  - 任意のインストール先に対応し、`%ProgramData%\GuacWin` に
    ユーザーの書き込み権限を付与

### 追加

- 管理コンソールに「Guacamole 設定」画面を追加
  - `guacamole.properties` の標準オプションを日本語の説明付きで編集
  - コメント、並び順、未知のプロパティを保持
- 接続エディタを全面刷新
  - RDP / VNC / SSH / Telnet / Kubernetes の全パラメータをフォームで編集
  - プロトコルを変えると項目が切り替わる
  - 接続ごとの独自パラメータを保持
- 「XML エディタ」画面を追加
  - Monaco Editor 0.52.2 (XML) を同梱し、CDN なしで動作
  - 行番号、構文強調、整形、保存前の XML 妥当性検査
  - `GET/POST /api/user-mapping-xml`、保存時に `.bak` を作成
- `guacwin doctor` と管理コンソールの点検項目を新しいランタイム配置に対応

### 変更

- 管理コンソールの CSP に Monaco 用の `worker-src` / `style-src` を追加
- Guacamole 設定の保存時に `guacd-port` を QEMU のポートフォワードへ反映
- 開発用スモークテストを 40 項目に拡張 (Monaco、XML API、properties を含む)

### 配布物

- `guacwin.exe` / `guacwin-tray.exe` / `GuacWin-Setup.exe` /
  `GuacWin-Portable.zip` / `GuacWin-Installer.zip` /
  `GuacWin-Full-Source.zip` / `GuacWin-Guacd-Appliance.zip` を再ビルド

## [1.0.1] - 2026-12-05

既定のポートを、開発用ツールと衝突しにくい番号に変更しました。

### 変更

- 既定ポート
  - 管理コンソール: 18080 から 38180 へ
  - Guacamole (Tomcat HTTP): 8080 から 38080 へ
  - Tomcat 停止用: 8005 から 38005 へ
  - ホスト側 guacd: 4822 から 34822 へ (ゲスト内の guacd は 4822 のまま)
- 上記に合わせて、インストーラ、ポータブル版、設定ファイルの雛形、点検スクリプト、
  README、Wiki を更新
- GitHub Actions による自動ビルド (`.github/workflows/build.yml`) を追加

### 配布物

- すべての実行ファイルと配布アーカイブを新しい既定ポートで再ビルド

## [1.0.0] - 2026-12-05

初回リリース。

### 追加

- Windows ネイティブのランチャー `guacwin.exe`
  - 管理コンソール (127.0.0.1:18080): 状態表示、起動・停止・再起動、接続編集、ライブログ、設定
  - サブコマンド: `console` `tray` `start` `stop` `restart` `status` `open` `setup`
    `vm prepare` `doctor` `firewall` `service` `version`
  - 相対パスで保存する設定ファイル (`config/guacwin.json`)
  - ポータブル判定 (書き込み可能な `data/` があればポータブル)
- 通知領域版 `guacwin-tray.exe` (Win32 API を直接使用、追加ランタイム不要)
- guacd アプライアンス
  - Alpine netboot のカーネルと initramfs を取得し、`/init` を追記して組み立て
  - QEMU のユーザーモードネットワークで `127.0.0.1:34822` をゲストの guacd に転送
  - WHPX が使えれば使用、無ければ TCG に自動フォールバック
  - `vm/build-guacd-image.sh --offline` で guacd 同梱版 (オフライン起動) を作成
- 管理コンソールの UI
  - 絵文字ゼロ。32 個の自作 SVG アイコンと 8 サイズの `.ico`
  - Server-Sent Events によるライブログ、絞り込みと保存
  - リクエストトークン、Host 検証、CSP による保護
- 接続管理
  - RDP / VNC / SSH / Telnet の追加・編集・削除
  - `key=value` 形式の追加パラメータ
  - パスワードの平文 / SHA-256 保存
- インストーラ
  - NSIS スクリプト (`installer/guacwin.nsi`) と `GuacWin-Setup.exe`
  - PowerShell インストーラ (`Install-GuacWin.ps1` + `Install.cmd`)
  - スタートメニュー、デスクトップ、ファイアウォール、Windows サービス、自動起動
  - 「アプリと機能」への登録とアンインストーラ
- ポータブル版
  - `GuacWin-Portable.zip`、`Start-GuacWin.bat` / `Stop-GuacWin.bat`
  - PowerShell 版の通知領域ランチャー
- ドキュメント
  - `README.md` と GitHub Wiki 形式の `wiki/` (10 ページ)
- テスト
  - Go の単体テスト (config / guacxml / logbus / vm)
  - 管理コンソールの開発用スモークテスト (25 項目)

### 既知の制限

- 管理コンソールには認証がありません (ループバック限定で保護)
- Guacamole の TLS は同梱しません (前段のリバースプロキシを想定)
- guacd は Windows ネイティブでは動きません (QEMU ゲストで実行)
- WSUS や法人プロキシ環境では、初回の実行環境取得に追加設定が必要な場合があります

[1.0.0]: https://github.com/hikaproj/guacamole-windows/releases/tag/v1.0.0
[1.0.1]: https://github.com/hikaproj/guacamole-windows/releases/tag/v1.0.1
[1.0.2]: https://github.com/hikaproj/guacamole-windows/releases/tag/v1.0.2
[1.0.3]: https://github.com/hikaproj/guacamole-windows/releases/tag/v1.0.3
