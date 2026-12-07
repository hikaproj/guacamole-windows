# 自動起動とサービス

GuacWin を「いつ起動するか」は、1 つの専用アプリ `guacwin-autostart.exe` で設定します。
管理コンソール、通知領域、インストーラからも同じ設定を操作できます。

## 4 つのモード

| モード | 仕組み | 管理者権限 | 向いている場面 |
| --- | --- | --- | --- |
| 自動起動しない | 何も登録しない | 不要 | 手動で起動したい |
| ログオン前 (サービス / 自動) | Windows サービス `GuacWin`、`start=auto` | 必要 | 再起動後すぐ Guacamole を使いたい |
| ログオン前 (サービス / 遅延自動) | 同じサービス、`start=delayed-auto` | 必要 | 起動の遅いディスクで負荷を分散したい |
| ログオン後 (スタートアップ) | HKCU の Run キーに `guacwin-tray.exe --autostart-delay N` | 不要 | 自分のログオン後にだけ動かしたい |

モードを切り替えると、以前のサービス・Run キー・スタートアップのショートカット・
スケジュールタスクを自動で片付けます。二重に起動することはありません。

## guacwin-autostart.exe

管理者用インストーラに含まれる専用のデスクトップアプリです。

- マニフェストで `requireAdministrator` を要求するため、起動時に UAC の確認が出ます。
- 画面には次を表示します。
  - サービス: 未登録 / 登録済み、実行中 / 停止中、開始方法 (自動 / 自動 (遅延) / 手動 / 無効)
  - 自動起動 (OS): 現在 Windows が行っている方式
  - 設定との一致: 一致 / 不一致 (「適用して保存」で反映)
  - 設定ファイル、実行ファイル、管理者権限
- ボタン: 適用して保存、サービス登録、サービス開始、サービス停止、サービス解除、
  管理コンソールを開く、閉じる
- どの状態から押してもエラーになりません。登録済みへの「サービス登録」はやり直し、
  停止済みへの「サービス停止」は「既に停止しています」と表示します。
- 時間のかかる処理は別スレッドで動くため、画面が固まりません。結果はログ欄に残ります。
- `--root` と `--config` を受け付けます (`--config` は `guacwin.json` かインストール先)。

開き方:

1. スタートメニューの「GuacWin > GuacWin 自動起動設定」
2. 管理コンソールの「設定」画面の「GuacWin 自動起動設定を開く」
3. 通知領域の GuacWin アイコンを右クリック → 「GuacWin 自動起動設定...」

## 管理コンソールから

「設定」画面の「自動起動」で方式を選んで保存すると、次のように適用されます。

- ユーザー側 (HKCU の Run キーとユーザーのスタートアップ) はその場で適用
- コンピューター側 (サービス、HKLM、全ユーザーのスタートアップ、タスク) は UAC を
  経由して適用

UAC をキャンセルした場合は「設定は保存しましたが、自動起動は OS に反映していません」と
表示され、「管理者権限で適用」から何度でも再試行できます。

## インストーラから

管理者用インストーラには「自動起動と Windows サービス」ページがあります。

- 現在の設定を変更しない / 自動起動しない / ログオン前 (自動) / ログオン前 (遅延自動) /
  ログオン後 (遅延 0・15・30・60・120 秒または任意)
- 「インストール後に Windows サービスを登録して開始する」

選んだ内容はインストール直後に `guacwin autostart apply --save` で適用され、
`guacwin.json` と Windows の状態が一致します。アップグレードでサービスを止めた場合、
「変更しない」を選んでいればインストール後に開始し直します。

ローカルユーザー用インストーラは「変更しない / 自動起動しない / ログオン後」だけを
提供し、HKCU の Run キーに登録します。UAC は出ません。

サイレントインストールの引数:

```
GuacWin-Setup-1.1.2.exe /S /AUTOSTART=service /START_SERVICE
GuacWin-Setup-1.1.2.exe /S /AUTOSTART=logon /AUTOSTART_DELAY=30
GuacWin-Setup-User-1.1.2.exe /S /AUTOSTART=logon /AUTOSTART_DELAY=30
```

`/AUTOSTART` は `none` / `service` / `service-delayed` / `logon` / `keep` です。

## コマンドライン

```powershell
guacwin autostart status            # OS の登録状態を表示
guacwin autostart status --json     # 機械可読
guacwin autostart apply --mode before_logon --delay 30 --save --scope all
guacwin autostart apply --mode after_logon --delay 30 --save --scope user
guacwin service install
guacwin service start
guacwin service stop
guacwin service uninstall
```

`--scope user` は HKCU だけで完結するため UAC が不要です。`--scope machine` は
サービスと HKLM を扱うため管理者権限が必要です。

## サービスと管理コンソール

サービスは guacd と Tomcat に加えて、管理コンソール (`http://127.0.0.1:38180/`) も
同じプロセスで起動します。ログオンしていなくても、ダッシュボード・接続・設定・
XML エディタ・ログ・起動 / 停止 / 再起動が使えます。

- サービス起動中に `guacwin-tray.exe` や `guacwin.exe console` を起動すると、
  既存の管理コンソールに接続します (二重起動しません)。トレイの起動 / 停止 / 再起動は
  そのコンソールの API を呼びます。
- Windows サービスが RUNNING なのに管理コンソールがまだ答えない場合は、最大 20 秒
  待ってから判断します (起動直後や更新直後の競合を避けるため)。
- 管理コンソールのポートが他のプログラムに使われていると、コンソールだけが起動できません。
  その場合も guacd と Tomcat は動作し、理由は `logs\guacwin.log` に残ります。
- サービスにはデスクトップがないため、「ブラウザで開く」は画面のタブで開きます。

## サービスの確認

```powershell
sc.exe query GuacWin
sc.exe qc GuacWin
```

`STATE` が `RUNNING`、`START_TYPE` が `AUTO_START` (遅延なら `AUTO_START (DELAYED)`)
であれば、ログオン前から動いています。設定と違う場合は `guacwin-autostart.exe` で
「適用して保存」を押してください。

## うまくいかないとき

| 症状 | 確認すること |
| --- | --- |
| UAC で「いいえ」を押した | 何も変更されません。もう一度開いて「はい」を押します |
| サービスが開始しない | `sc.exe query GuacWin` の STATE、イベントビューアーの Windows ログ |
| ログオン後にトレイが出ない | HKCU の `...\\CurrentVersion\\Run` の `GuacWin` の値 |
| サービスと設定が一致しない | 「適用して保存」で反映。管理コンソールの「管理者権限で適用」でも可 |
| サービスを解除したのに設定が残る | 自動起動の方式が「ログオン前」のままです。「適用して保存」で別の方式に変えてください |
