# Building from Source

## 必要なもの

| ツール | バージョン | 用途 |
| --- | --- | --- |
| Go | 1.21 以降 | ランチャーのビルド (標準ライブラリのみ、cgo 不要) |
| Python 3 | 3.8 以降 | アイコン生成、cpio 操作、開発用テスト (任意) |
| NSIS | 3.11 以降 | Windows インストーラ (任意) |
| PowerShell | 5.1 以降 | スクリプトの実行 |
| curl / tar | | アプライアンスのビルド (Linux) |

## 実行ファイルのリソース

3 つの exe には Windows のリソース (バージョン情報、マニフェスト、アイコン) を
埋め込みます。生成済みの `src\cmd\*\rsrc_windows_amd64.syso` をコミットしているため、
通常の `go build` だけで反映されます。バージョンやアイコンを変えたときは次を実行します。

```bash
go install github.com/tc-hib/go-winres@latest
./scripts/make-winres.sh
```

`CompanyName` と `LegalCopyright` は `Hikaproj`、`guacwin-autostart.exe` の
マニフェストは `requireAdministrator` です。

## ランチャーのビルド

### Windows

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build-launcher.ps1
```

`dist\guacwin.exe`、`dist\guacwin-tray.exe`、`dist\guacwin-autostart.exe` ができます。

### Linux / macOS (クロスコンパイル)

```bash
./scripts/build-launcher.sh
```

中身は次と同じです。

```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath \
  -ldflags "-s -w -X guacwin/src/version.Version=1.1.2" \
  -o dist/guacwin.exe ./src/cmd/guacwin
```

CGO を使わないので MinGW は不要です。

### ソースの構成

```
src/
  cmd/guacwin/          エントリポイント (CLI)
  cmd/guacwin-tray/     通知領域版のエントリポイント
  cmd/guacwin-autostart/ GuacWin 自動起動設定のエントリポイント
  gui/                  GuacWin 自動起動設定の Win32 GUI
  app/                  CLI の組み立て、各モード、サービスのホスト
  console/              管理コンソール (HTTP、テンプレート、静的ファイル)
  supervisor/           guacd と Tomcat の起動・停止・監視
  tomcat/               CATALINA_BASE の準備、server.xml、java のコマンドライン
  vm/                   QEMU の引数、initramfs の組み立て (cpio)、検出
  config/               guacwin.json の読み書き、パスの解決
  guacxml/              user-mapping.xml と guacamole.properties
  logbus/               リングバッファと SSE 配信
  platform/             プロセス、ブラウザ、管理者判定、Windows サービス
  tray/                 通知領域 (Win32 API)
  version/              バージョン情報
assets/                 アイコン (埋め込み) と生成スクリプト
vm/                     guacd-init.sh、cpio_tool.py、アプライアンスのビルド
```

## テスト

```bash
go vet ./...
go test ./...
```

カバーしている範囲:

| パッケージ | テスト内容 |
| --- | --- |
| `config` | 既定値、パスの解決、ポート重複の検出、保存と読み込み、ポータブル判定 |
| `guacxml` | XML の往復、パスワードのハッシュ、パラメータの整形、properties の生成 |
| `logbus` | リングバッファ、部分行の結合、購読と解除、遅い購読者 |
| `vm` | cpio の追記と 4 バイト境界、TRAILER、アクセラレータの引数 |

管理コンソールの動作確認 (Linux/macOS で実行可能):

```bash
go build -o /tmp/guacwin ./src/cmd/guacwin
python3 scripts/dev-smoke-test.py --binary /tmp/guacwin
```

40 項目 (各画面の描画、Monaco の同梱、XML API、guacamole.properties、CSRF トークン、設定の保存と検証、接続の追加と削除、
パスワードのハッシュ、SSE、Host 検証) を確認します。

## guacd アプライアンスのビルド

### 通常版 (Windows でも可)

```powershell
guacwin vm prepare
```

Alpine の netboot から `vmlinuz-virt` と `initramfs-virt` を取得し、
`/init` と `etc/apk/repositories` を追記して `guacd-initramfs.cpio.gz` を作ります。
ゲストは起動時に `guacamole-server` を Alpine のリポジトリから導入します。

### オフライン版 (Linux)

```bash
./vm/build-guacd-image.sh --offline
```

1. `initramfs-virt` を展開する
2. `apk.static` を `--usermode` で使い、`guacamole-server` を rootfs に展開する
3. `vm/guacd-init.sh` を `/init` として配置する
4. `vm/cpio_tool.py` で新しい initramfs に詰め直す

管理者権限は不要です。出力は `runtime/vm/` に置かれます。
`--offline` を付けない場合は通常版 (起動時に導入) を作ります。

## アイコンの再生成

```bash
python3 assets/tools/make-icons.py
```

`assets/icons/*.svg` (32 個) と `assets/guacwin.ico` (16〜256 px、8 サイズ) を生成します。
Pillow が必要です (ico のみ)。

## 配布物の作成

```powershell
powershell -ExecutionPolicy Bypass -File installer\build-installer.ps1
```

1. `dist\payload\` にインストーラ用のファイルを集める
2. `makensis "-DPRODUCT_VERSION=1.1.2" "-DPRODUCT_FILEVERSION=1.1.2.0" installer\guacwin.nsi` で `dist\GuacWin-Setup-1.1.2.exe`、
   同じく `installer\guacwin-user.nsi` で `dist\GuacWin-Setup-User-1.1.2.exe` を作る
3. `dist\GuacWin-Installer-1.0.7.zip`、`dist\GuacWin-Portable-1.0.7.zip`、`dist\GuacWin-Full-Source-1.0.7.zip` を作る
4. `runtime\vm\` にアプライアンスがあれば `dist\GuacWin-Guacd-Appliance-1.0.7.zip` も作る

Linux では `scripts/make-dist.sh` が同じ処理を行います (makensis は NSISDIR を設定して使用)。

## リリース時のチェックリスト

- [ ] `go vet ./...` と `go test ./...` が通る
- [ ] `python3 scripts/dev-smoke-test.py` が全項目成功
- [ ] `python3 scripts/check-powershell.py` が全ファイル OK
- [ ] `python3 scripts/check-emoji.py` が 0 件
- [ ] 2 つのインストーラが警告 0 でコンパイルできる
- [ ] `guacwin vm prepare` が成功し、`runtime\vm\` に 2 ファイルができる
- [ ] 絵文字が含まれていない (`python3 scripts/check-emoji.py` が 0 件)
- [ ] `GuacWin-Setup-1.1.2.exe` と `GuacWin-Setup-User-1.1.2.exe` のインストールとアンインストールを実機で確認
- [ ] `guacwin-autostart.exe` が UAC を出して開き、各ボタンが冪等に動くことを実機で確認
- [ ] アンインストール後に `runtime` とインストール先のフォルダーが残らないことを確認
- [ ] 旧バージョン (v1.0.0 / 1.0.1 / 1.0.2) からの上書きインストールを確認
- [ ] ポータブル版を USB メモリで起動確認
- [ ] VERSION、CHANGELOG、README の整合
