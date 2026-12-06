# Changelog

このプロジェクトの変更履歴です。書式は [Keep a Changelog](https://keepachangelog.com/ja/1.1.0/)、
バージョンは [Semantic Versioning](https://semver.org/lang/ja/) に従います。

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
