# Changelog

このプロジェクトの変更履歴です。書式は [Keep a Changelog](https://keepachangelog.com/ja/1.1.0/)、
バージョンは [Semantic Versioning](https://semver.org/lang/ja/) に従います。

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
