# Troubleshooting

まず `guacwin doctor` を実行してください。設定ファイル、JRE、Tomcat、guacamole.war、
QEMU、カーネル、initramfs、user-mapping.xml の有無を一覧します。

```
GuacWin 1.0.7 環境チェック
----------------------------------------------------------------
  [OK] 設定ファイル        C:\ProgramData\GuacWin\config\guacwin.json
  [OK] Java (JRE)          C:\ProgramData\GuacWin\runtime\jre\bin\java.exe
  [OK] JRE の jvm.cfg      C:\ProgramData\GuacWin\runtime\jre\lib\jvm.cfg
  JRE の実行      : OK (java -version が成功)
  ...
```

## 管理コンソールの操作

| 症状 | 確認すること |
| --- | --- |
| 「別のサイトからの操作は拒否しました (Origin/Referer: null)」と出る | v1.1.7 で、この拒否自体をなくしました。`Origin` / `Referer` / `Sec-Fetch-Site` / `Host` ではもう 403 になりません。v1.1.6 以前の版を使っている場合は v1.1.7 へ更新してください。403 が出るのはフォームトークンが合わないとき (画面を開き直すと新しいトークンになります) だけです |
| 操作すると 403 になる | 画面を再読み込みしてから操作してください (トークンは起動ごとに変わります)。サービスを再起動した直後も同じです |

## guacd・接続

| 症状 | 確認すること |
| --- | --- |
| 起動は成功するのに Guacamole から接続できない | ダッシュボードの「guacd の応答を確認」を押す。応答なしならゲストで guacd が起動していません。「アプライアンス内のネットワーク診断」で `ip addr` / `route` / DNS を確認 |
| RDP が 1 秒未満で切れ、ログに `Security negotiation failed (wrong security type?)` と出る | v1.1.8 で修正しました。v1.1.7 までは新しい RDP 接続に `security=nla` を固定で書き込んでいたため、NLA を受け付けないサーバー (xrdp、NLA を無効にした Windows、macOS など) では接続要求の直後に拒否されていました。v1.1.8 は既定を「サーバーとネゴシエーション (any)」にし、既存の `security=nla` は起動時に自動で外します。`nla-ext` / `tls` / `rdp` を明示した接続はそのままです |
| VNC がつながらない (`Unable to connect to VNC server.`) | 「接続」ページの各 VNC 接続にある **接続診断** を押してください。サーバーが提示する認証方式を読んで、つながるかどうかをその場で表示します (パスワードは送りません)。v1.1.9 のアプライアンスが使えるのは **認証なし (1)** / **VNC パスワード (2 / VncAuth)** / **TightVNC (16)** です。**RealVNC の暗号化 (RSA-AES / 5・6)** や **UltraVNC の MS-Logon II** だけのサーバーは libvncclient が実装していないため接続できません (RealVNC は「認証: VNC パスワード」「暗号化: オフ/可能ならオン」に変更してください)。**VeNCrypt (19) だけ**のサーバーも、自己署名証明書だと TLS の検証で失敗します (サーバー側で VNC パスワードも有効にしてください)。パスワード違いでも同じメッセージで即座に切れます |
| 応答テストは成功するのに接続できない | 「アプライアンス内のネットワーク診断」で接続先の IP とポートを指定して `NETTEST` を実行。`127.0.0.1` は `10.0.2.2` に読み替えられます |
| SSH の接続が `Aborted. See logs.` で切れる | v1.1.7 で修正しました。v1.1.6 までのアプライアンスにはフォントが無く、ターミナルの初期化 (`Unable to set initial font \"monospace\"`) に失敗していました。v1.1.7 のアプライアンスを `guacwin vm prepare --force` で入れ直してください |
| SSH が `PTY request failed` / `Unable to allocate PTY` で失敗する | v1.1.7 で修正しました。`/init` が `devpts` をマウントできておらず PTY を作れませんでした。v1.1.7 のアプライアンスに入れ直してください |
| 単独 IP モードで TAP アダプターがない | 管理コンソール「設定」の「TAP ドライバを導入」、`guacwin network install-tap`、`scripts\fetch-runtime.ps1 -InstallTapDriver` のどれかで OpenVPN 公式の TAP-Windows ドライバを導入し、「TAP アダプターを検出」で接続名を選びます |
| 現在の VM IP が「取得中...」のまま | スタックが起動しているか確認します。起動直後は数秒かかります。QEMU が動いていれば「アプライアンス内のネットワーク診断」で `iface=` と `mode=` を確認できます |
| 単独 IP モードで起動しない | TAP アダプター名が Windows の接続名と一致しているか、物理 NIC とブリッジされているか。ログに QEMU のエラーが出ます |
| 単独 IP (DHCP) でアドレスが取れない | ルーターの DHCP とブリッジを確認。取得したアドレスはダッシュボードに出ます。静的 IP に切り替えるのも有効です |
| 再起動後に SSH が閉じている | 設定画面の「再起動後も維持する」が有効か。有効なら起動のたびに自動で開きます |

## 自動起動・サービス

| 症状 | 確認すること |
| --- | --- |
| UAC で「いいえ」を押した | 何も変更されません。`guacwin-autostart.exe` をもう一度開いて「はい」 |
| サービスが開始しない | `sc.exe query GuacWin` の STATE と、イベントビューアーの Windows ログ。開始方法が「無効」になっていないかも確認します |
| インストーラーで「Windows サービス GuacWin を登録できませんでした」と出る | v1.1.9 で、登録は `sc.exe` ではなく Windows のサービス API を直接呼ぶようにしました (パスに空白があっても崩れず、32bit のインストーラーからでも 64bit のサービス マネージャーに届きます)。Windows が返した内容は `インストール先\installer\service-install.log` に残ります。権限不足 (`FAILED 5` / アクセス拒否) のときだけ「管理者として実行」が必要で、削除待ち (1072)・既に存在 (1073)・タイムアウトは時間をおけば通ります。スタートメニューの「GuacWin 自動起動設定」からも登録できます |
| 管理者として開いているのに「管理者権限がありません」と出る | v1.1.9 で修正しました。v1.1.8 までは管理者グループの SID を作る `AllocateAndInitializeSid` に引数が 1 つ足りず、スタックの内容しだいで「管理者ではない」と判定されることがありました。v1.1.9 は昇格トークン (`TokenElevation`) と所属グループの両方を見て、読めなかったときは「読めませんでした」と理由をログに出します |
| ログオン後にトレイが出ない | HKCU の `Software\Microsoft\Windows\CurrentVersion\Run` の `GuacWin` |
| 設定と OS が一致しない | 管理コンソールの「設定」で「管理者権限で適用」、または `guacwin-autostart.exe` で「適用して保存」 |
| ローカルユーザー版で ProgramData のエラー | データは `%LOCALAPPDATA%\GuacWin` です。`.userinstall` があるか確認 |
| WHPX で QEMU が終了する | 自動で TCG に切り替わります。ログの「accel=tcg に切り替えて再試行します」を確認 |
| `Expand-Archive` が見つからない | PowerShell 3.0 でも動きます。`System.IO.Compression.ZipFile` と `Shell.Application` に自動で切り替わります |

## サービスと管理コンソール

| 症状 | 確認すること |
| --- | --- |
| サービスは動くが管理コンソールが開かない | `logs\guacwin.log` に「管理コンソールを起動できませんでした」が出ていないか。ポート 38180 を他のプログラムが使っていないか (設定で変更できます) |
| トレイの起動 / 停止が効かない | トレイが既存のコンソールに接続しているか。`logs\guacwin.log` を確認 |
| 「ブラウザで開く」で何も起きない | サービスからはブラウザを開けません。画面のタブで開きます |

## 症状別

### 接続先 127.0.0.1 につながらない

guacd は QEMU の仮想マシン内で動くため、`127.0.0.1` / `localhost` は仮想マシン自身を
指します。この PC の RDP / VNC / SSH につなぐには `10.0.2.2` を指定します。GuacWin は
接続の保存時に自動で変換し、「接続」画面の「すべて 10.0.2.2 に変換」で既存の接続も
直せます。LAN の IP とホスト名はそのまま使えます。

### 10.0.2.2 や LAN の IP につながらない

まずダッシュボードの「アプライアンス内のネットワーク診断」を実行してください。
`ip addr` に `10.0.2.15/24` があり、`route` に `default via 10.0.2.2` があり、
接続先への `[接続テスト]` が `reachable` なら、ゲストからは届いています。相手側の
サービス (RDP が有効か、ファイアウォール、ポート番号) を確認してください。

`iface=none` や `unreachable` になる場合は、ログの `[guacd-net]` 行を見てください。
v1.1.4 は NIC ドライバを複数試し、DHCP がだめでも固定アドレスを設定し、`10.0.2.2` への
ping が通るまでリンクを上げ直します。アプライアンスが古いまま (v1.1.2 以前) だと
この処理が入らないため、ダッシュボードに「アプライアンスを更新してください」が出たら
更新してください。

### 更新したら「Error opening file for writing」で止まった

v1.1.1 以降は、インストーラがサービスを停止して `STOPPED` を待ち、`guacwin.exe` などの
ファイルが実際に書き込み可能になるまで待ってから上書きします。古い版から更新する場合は、
サービスとトレイを手動で停止してから新しいインストーラを実行してください。
自動起動の設定とサービスの登録は更新後も引き継がれます。

### 「実行環境が未取得です」と表示される

`runtime\` に必要なファイルがありません。

```powershell
powershell -ExecutionPolicy Bypass -File scripts\fetch-runtime.ps1
guacwin vm prepare
```

### guacd が起動しない / 状態がエラーのまま

1. 「ログ」画面で `guacd-appliance` の行を探します。
2. 次のメッセージ別に対処します。

| ログ | 原因と対処 |
| --- | --- |
| `guacd-appliance ERROR: could not install guacamole-server` | ゲストからインターネットに出られません。プロキシ環境では `GUACWIN_ALPINE_MIRROR` で社内ミラーを指定するか、オフライン版 (`vm/build-guacd-image.sh --offline`) を使ってください |
| `guacd-appliance ERROR: apk.static not found` | `guacwin vm prepare` で initramfs を作り直してください |
| 何も出ない | QEMU 自体が起動していません。`guacwin doctor` で QEMU のパスを確認し、`vm\start-guacd-vm.ps1` を直接実行してエラーを見てください |
| `QEMU を起動できません` | ウイルス対策ソフトが QEMU をブロックしている可能性があります。除外設定を追加してください |

3. QEMU を単体で試します。

   ```powershell
   powershell -ExecutionPolicy Bypass -File vm\start-guacd-vm.ps1 -Accel tcg
   ```

   シリアルコンソールの出力がそのまま表示されます。

### 起動に 1〜2 分かかる

netinstall 版のアプライアンスは、起動のたびに `guacamole-server` (約 26 MB) を
Alpine のリポジトリから導入します。頻繁に再起動する場合はオフライン版を作ってください。

```bash
./vm/build-guacd-image.sh --offline     # Linux で実行
```

できた `runtime/vm/guacd-initramfs.cpio.gz` を Windows 側の同じ場所にコピーし、
設定の「guacd を initramfs に同梱済み」を有効にします。

### 加速度 (WHPX) が使えない

`guacwin doctor` の「アクセラレータ」が `tcg` の場合は WHPX が無効です。
機能を有効にするには管理者 PowerShell で次を実行し、再起動します。

```powershell
Enable-WindowsOptionalFeature -Online -FeatureName HypervisorPlatform -All
```

有効にできない環境 (仮想マシンの中など) では TCG のままで構いません。
起動は遅くなりますが動作に差はありません。

### Tomcat が起動しない

| 確認 | 対処 |
| --- | --- |
| ポート 38080 の競合 | `netstat -ano | findstr :38080` で確認し、設定画面でポートを変える |
| ヒープ不足 | 設定のヒープサイズを 512〜1024 MB に調整 |
| `Tomcat が見つかりません` | `runtime\tomcat\bin\bootstrap.jar` の有無。`fetch-runtime.ps1 -SkipJava -SkipQemu` で再取得 |
| java が即終了 | ログに `Error occurred during initialization of VM` が出ていないか。32 bit の JRE を混在させていないか |

### Guacamole の画面が真っ白 / 接続が切れる

- ブラウザの開発者ツール (F12) の Console と Network を確認します。
- WebSocket (`ws://127.0.0.1:38080/guacamole/websocket-tunnel`) が失敗している場合、
  プロキシやセキュリティソフトが WebSocket を遮断しています。`127.0.0.1` を除外してください。
- リバースプロキシ経由の場合は `Upgrade` と `Connection` ヘッダーの転送が必要です。

### CSS が読み込まれない (MIME タイプが application/octet-stream)

ブラウザのコンソールに次のように出る場合、Tomcat が `app.css` を CSS として
返していません。

```
MIME タイプが "text/css" ではなく "application/octet-stream" となっているため、
スタイルシート http://127.0.0.1:38080/guacamole/app.css は読み込まれていません。
```

v1.0.6 は起動時に `data\tomcat\conf\web.xml` へ `text/css`、
`application/javascript`、`image/svg+xml`、`font/woff2` などの MIME マッピングを
自動で追加します。管理コンソールで一度停止して起動し直すか、`guacwin setup` を
実行すると反映されます。

確認方法:

```powershell
guacwin doctor
```

「Tomcat の MIME 設定」が `[OK]` になっていることを確認してください。手で
`web.xml` を編集した場合は、`<!-- GuacWin: MIME mappings -->` のブロックを
消さないでください (次の起動時に作り直されます)。

### ログイン後に画面が止まる (DOMException: String contains an invalid character)

Guacamole 1.6.0 の XML 認証は `<connection name="...">` の値をそのまま接続の
識別子にします。クライアントはこれを `window.btoa()` で Base64 にしますが、
`btoa()` は U+00FF を超える文字 (日本語など) で
`DOMException: String contains an invalid character` を投げます。そのため
ログインは成功しても、接続の一覧を読み込むところで画面が止まります。

v1.0.6 は初期接続名を `Sample Windows Desktop` (半角) にし、接続の追加・編集で
日本語の接続名を拒否します。既存の `user-mapping.xml` に日本語の接続名がある
場合は、起動時のログ、`guacwin doctor`、管理コンソールの「接続」画面で
アカウントごとに警告します。

直し方:

1. 管理コンソールの「接続」を開きます。
2. 「接続名を半角にしてください」の一覧で、候補 (かなをローマ字にしたもの) を
   確認します。必要なら書き換えます。
3. 「修正」を押します。名前だけが変わり、接続先やパラメータは変わりません。

すべてのアカウントの接続名が半角になると警告は消えます。接続名に使えるのは
半角英数字と記号 (スペースを含む、U+0020〜U+007E) です。

### 「Guacamole の応答がありません」で止まる

Tomcat は起動しているが `guacamole.war` のデプロイに失敗している可能性があります。
`data\tomcat\logs\localhost.*.log` を確認してください。
`runtime\tomcat\webapps\guacamole.war` が壊れている場合は再取得します。

```powershell
powershell -ExecutionPolicy Bypass -File scripts\fetch-runtime.ps1 -SkipJava -SkipQemu -Force
```

### RDP で証明書エラーになる

接続の追加パラメータに `ignore-cert=true` を入れます。
ドメイン環境で NLA が必要な場合は `security=nla`、`domain=CORP` も指定します。

### 文字化けする (日本語入力・表示)

- RDP: `enable-drive` は関係ありません。Windows 側のキーボードレイアウトと
  `ignore-cert` の設定を確認してください。
- SSH: `terminal-type=xterm-256color` と `font-size` を調整します。

### 単独 IP モードで DHCP のアドレスが取れない / TAP が動かない

原因はほとんどの場合、接続名かブリッジです。

1. `guacwin doctor` の「TAP の設定」「TAP のブリッジ」を見ます。
2. TAP の接続名が「イーサネット 2」「ローカル エリア接続」のような日本語だと、QEMU は
   開けません。QEMU は接続名を ANSI コードページで読み取り、UTF-8 の引数と `strcmp` で
   比べるためです。`guacwin network tap-rename` または管理コンソール「設定」の
   「半角の名前に変更」で `GuacWin-TAP` に変更し、設定の TAP アダプター名も合わせます。
   v1.1.6 はドライバ導入時に自動で変更します。
3. TAP アダプターと物理 NIC が Windows の「ブリッジ接続」になっているか確認します
   (`ncpa.cpl` → 2 つを選んで右クリック → 「ブリッジ接続」)。ブリッジがないと、QEMU は
   起動してもアプライアンスが LAN に出られず、DHCP の応答もありません。
4. ログに `tap: Could not open '...'` がある場合は 2 の名前の問題です。v1.1.6 は起動前に
   点検して、DHCP を待たずに理由を表示します。

### 自動起動設定アプリが固まる / 閉じても直らない

v1.1.6 で、状態の読み取りをバックグラウンドに移し、`sc.exe` / `schtasks.exe` / `reg.exe` に
15 秒のタイムアウトを付けました。8 秒で読めない項目は「読み取りの注意」として表示され、
画面は操作できます。

- もう一度 `guacwin-autostart.exe` を起動すると、固まった前のウィンドウは無視して新しい
  ウィンドウが開きます (応答するウィンドウがあれば、それが前面に出ます)。
- 「状態を再読み込み」で状態だけを取り直せます。
- 設定ファイルが壊れていても画面は開きます。壊れたファイルは削除せず
  `guacwin.json.broken-<日時>` として同じフォルダーに残します。

### 管理コンソールにアクセスできない

- URL は `http://127.0.0.1:38180/` です。`https` ではありません。
- `--port` で変更した場合はそのポートを使ってください。
- `127.0.0.1` 以外のアドレスでは応答しません (Host 検証で 403 になります)。
- 「別の起動・停止処理を実行中です」と出る場合は数秒待ってから操作してください。

### 設定を初期化したい

1. `Stop-GuacWin.bat` (または `guacwin stop`) で停止します。
2. `config\guacwin.json` を削除します (次回起動時に既定値で作り直されます)。
3. 接続も初期化する場合は `data\guacamole\user-mapping.xml` を削除します。
   初回起動時にランダムなパスワードで再生成されます。

### ログオン前の自動起動を設定できない (UAC をキャンセルした)

v1.0.7 では、設定画面の「設定を保存」で Windows の UAC の確認が表示されます。
「いいえ」を選ぶと設定だけが保存され、表の「設定との一致」が「不一致」になります。
もう一度適用するには、設定画面の「管理者権限で適用」を押してください。

```powershell
# コマンドから確認・適用する場合 (管理者として実行)
guacwin autostart status
guacwin autostart apply --mode before_logon_delayed --delay 30
```

UAC の確認に別の管理者アカウントを使っても、ログオン後の起動 (Run キー) は
操作している本人のプロファイルに登録されます (サービスなどのコンピューター側だけが
昇格プロセスで変更されます)。

### ポートが既に使われている

```powershell
netstat -ano | findstr :38180
netstat -ano | findstr :38080
netstat -ano | findstr :34822
```

設定画面で別のポートに変更するか、競合しているプロセスを停止してください。

## 「could not open ...\runtime\jre\lib\jvm.cfg」で Tomcat が終了する

v1.0.5 で修正済みです。JRE の展開が途中で止まり、`bin\java.exe` だけが残った
状態で「取得済み」と判定されていました。v1.0.5 以降は `lib\jvm.cfg` と
`java -version` まで確認し、欠けていれば自動で取得し直します。

古いバージョンを使っている場合は、JRE を消してから取得し直してください。

```powershell
Remove-Item "C:\Program Files\GuacWin\runtime\jre" -Recurse -Force
powershell -NoProfile -ExecutionPolicy Bypass -File "C:\Program Files\GuacWin\scripts\fetch-runtime.ps1" -Root "C:\Program Files\GuacWin"
```

## 「Could not set up host forwarding rule 'tcp:127.0.0.1:34822-:4822'」

v1.0.5 で修正済みです。前回の QEMU や java が残ってポートを塞いでいました。
v1.0.5 以降は起動前に残存プロセスを停止し、ポートの持ち主を調べます。
それでも出る場合は、そのポートを使っているのが GuacWin 以外のプロセスです。

```powershell
netstat -ano -p tcp | findstr ":34822"
tasklist /FI "PID eq <表示された PID>"
```

GuacWin のものだと確認できたら停止します。

```powershell
taskkill /PID <PID> /T /F
```

Windows の予約済み範囲に入っている場合は、次のように確認できます。

```powershell
netsh int ipv4 show excludedportrange protocol=tcp
```

Hyper-V / WSL / Docker が確保している範囲なら、
`%ProgramData%\GuacWin\config\guacwin.json` の `vm.guacdPort` を別の番号に変えるか、
`netsh int ipv4 set dynamicport tcp` で範囲を調整してください。

## 同じログ行が 2 回表示される

v1.0.5 で修正済みです。ページに表示済みの行を、購読開始時にもう一度送っていました。

## ログの読み方

| 接頭辞 | 出力元 |
| --- | --- |
| `guacd \|` | QEMU のシリアルコンソール (Alpine の起動、guacd のログ) |
| `tomcat \|` | java の標準出力・標準エラー (Tomcat、Guacamole の例外) |
| `[guacwin]` | GuacWin 自身 (起動・停止・設定変更・エラー) |

`data\tomcat\logs\` には Tomcat の詳細ログ (catalina、localhost、access) があります。

### アンインストールできない / フォルダーが残る

v1.0.3 で修正済みです。古いバージョンで「アプリと機能」から削除できない場合は、
次のどちらかで削除できます。

```powershell
# 1. 新しいインストーラを一度実行してから、アプリと機能から削除する
GuacWin-Setup-1.0.7.exe

# 2. 同梱の PowerShell 版アンインストーラ (v1.0.0 以降のすべてに対応)
powershell -NoProfile -ExecutionPolicy Bypass -File "C:\Program Files\GuacWin\installer\Uninstall-GuacWin.ps1" -Force
```

設定と実行環境も消す場合は `-RemoveData` を付けます。
`runtime` や `installer` が使用中で消せない場合は、QEMU と java を停止してから
再実行してください (`installer\Stop-GuacWinProcesses.ps1`)。

## 実行環境が自動で取得されない / インストールが途中で止まる

v1.0.4 で、インストーラは 64 ビットの PowerShell
(`%WINDIR%\Sysnative\WindowsPowerShell\v1.0\powershell.exe`) を使って
`fetch-runtime.ps1` を自動で実行するようになりました。それでも取得できない場合は、
次のログを確認してください。

```
%ProgramData%\GuacWin\logs\fetch-runtime.log
```

インストーラの最後の画面に「実行環境の取得を再実行」ボタンと「ログを開く」ボタンが
出ます。ネットワークに接続してから再実行してください。手動で実行する場合:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File "C:\Program Files\GuacWin\scripts\fetch-runtime.ps1" -Root "C:\Program Files\GuacWin"
```

プロキシが必要な環境では、先に `netsh winhttp set proxy` を設定します。
既に Tomcat / JRE / QEMU が入っている場合はそのまま使われ、足りないファイルだけを
取得します。ダウンロードは 3 回まで自動で再試行します。

## それでも解決しない場合

次の情報を添えて報告してください。

1. `guacwin doctor` の出力
2. `guacwin status --json` の出力
3. 管理コンソール「ログ」の内容 (保存ボタンでテキストにできます)
4. Windows のバージョンと、WHPX が有効かどうか
5. 使用しているウイルス対策ソフト
