# Portable Edition

ポータブル版は、フォルダーを置くだけで動く GuacWin です。

- レジストリを書きません
- 管理者権限が不要です
- 設定・接続・ログ・VM の状態はすべて `.\data\` に保存されます
- ドライブレターが変わっても動作します (パスはすべて相対)

## 入手

`GuacWin-Portable-1.0.7.zip` を展開すると次の構成になります。

```
GuacWin-Portable\
  GuacWin-Portable.exe     ランチャー (guacwin.exe のコピー)
  guacwin-tray.exe         通知領域版 (任意)
  GuacWin.ps1              PowerShell ランチャー (exe が無い場合の案内)
  GuacWin-Tray.ps1         PowerShell 版の通知領域ランチャー
  Start-GuacWin.bat        管理コンソールを起動
  Stop-GuacWin.bat         停止
  README.txt
  assets\guacwin.ico
  config\guacwin.json
  data\
    guacamole\
      guacamole.properties  (雛形)
      user-mapping.xml      (雛形)
    logs\
  runtime\
    README.txt
```

## 作られるフォルダー

展開先に次の 3 つを作って完結します。管理者権限もレジストリも不要です。

```
GuacWin-Portable\
  data\    接続先、guacamole.properties、user-mapping.xml
  runtime\ Tomcat / JRE / QEMU / Alpine (初回に取得)
  logs\    ログ
```

## 使い方

1. 任意のフォルダー (例: `D:\Tools\GuacWin-Portable` や USB メモリ) に展開します。
2. `Start-GuacWin.bat` を実行します。管理コンソールが開きます。
3. 初回は実行環境が必要です。次のいずれかで取得します。

   ```powershell
   powershell -ExecutionPolicy Bypass -File scripts\fetch-runtime.ps1 -Root "D:\Tools\GuacWin-Portable"
   ```

   または管理コンソールの「アプライアンスを取得」と
   `GuacWin-Portable.exe setup --root .` を組み合わせます。

4. 「起動」を押すと guacd と Tomcat が立ち上がります。
5. 終了するときは `Stop-GuacWin.bat` を実行します。

## 通知領域で使う

```
GuacWin-Tray.ps1   PowerShell 実装 (Windows PowerShell 5.1 で動作)
guacwin-tray.exe   Go 実装 (Win32 API を直接使用、追加ランタイム不要)
```

どちらも右クリックのメニューから管理コンソール、Guacamole、起動、停止、再起動、終了を選べます。
PowerShell 版は `-STA` を付けて起動してください。

```powershell
powershell -ExecutionPolicy Bypass -STA -File GuacWin-Tray.ps1
```

## USB メモリで使う場合の注意

| 項目 | 注意 |
| --- | --- |
| ドライブレター | 変わっても動作します。ショートカットは作らず `.bat` を使ってください |
| 速度 | QEMU のディスク I/O は USB 2.0 だと遅くなります。USB 3.0 以上を推奨 |
| 空き容量 | 実行環境を含めて約 700 MB |
| 同時起動 | 同じフォルダーを 2 つの PC で同時に使わないでください (ポートとデータが競合します) |
| ウイルス対策 | QEMU の実行ファイルが検査対象になることがあります。除外設定を検討してください |

## 設定の持ち運び

`config\guacwin.json` と `data\guacamole\user-mapping.xml` をコピーすれば、
別の PC でも同じ接続先とパスワードで使えます。
`runtime\` はサイズが大きいので、必要になった PC で個別に取得するのが簡単です。

## アンインストール

フォルダーを削除するだけです。レジストリもスタートメニューも変更していません。
実行中のプロセスが残っている場合は `Stop-GuacWin.bat` を先に実行してください。

## 制限

- Windows サービスとしては登録できません (レジストリを使わないため)。
  常駐させたい場合は `guacwin-tray.exe` をスタートアップに置いてください。
- Program Files の下に置くと書き込み権限がありません。
  `data\` が作れない場合は `%ProgramData%\GuacWin` に切り替わりますが、
  ポータブルの利点は失われます。書き込み可能なフォルダーに置いてください。
