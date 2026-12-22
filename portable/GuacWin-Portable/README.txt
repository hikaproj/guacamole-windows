GuacWin ポータブル版
================================================================

WSL も Docker も使いません。レジストリを書かず、管理者権限も不要です。
設定と VM の状態はこのフォルダーの中 (.\data\)、ログは .\logs\ に保存されます。

使い方
  1. Start-GuacWin.bat を実行します (管理コンソールが開きます)
  2. 初回は「実行環境の準備」から scripts\fetch-runtime.ps1 を実行してください
  3. 「起動」を押すと guacd と Tomcat が立ち上がります
  4. 「Guacamole を開く」でリモートデスクトップの画面が開きます

  終了するときは Stop-GuacWin.bat を実行します。

ファイル
  GuacWin.ps1        PowerShell ランチャー (exe が無い場合の案内も兼ねる)
  GuacWin-Tray.ps1   通知領域に常駐する PowerShell 版トレイ
  Start-GuacWin.bat  管理コンソールを起動
  Stop-GuacWin.bat   停止
  config\            設定 (guacwin.json)
  data\              接続先・設定・作業ファイル
  logs\              ログ
  runtime\           Tomcat / JRE / QEMU / Alpine (初回に取得)

USB メモリで使う場合
  フォルダーをまるごとコピーしてください。ドライブレターが変わっても動作します
  (パスはすべてこのフォルダーからの相対パスです)。
