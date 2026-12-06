# FAQ

### WSL は本当に不要ですか

不要です。GuacWin が使うのは Windows の実行ファイル (guacwin.exe、java.exe、
qemu-system-x86_64.exe) だけです。Linux 側の guacd は QEMU のゲストで動きます。

### Docker Desktop は必要ですか

不要です。コンテナは使いません。

### Hyper-V は必要ですか

必須ではありません。WHPX (Windows Hypervisor Platform) が有効なら使い、
無効なら QEMU の TCG で動作します。TCG は遅いですが機能差はありません。

### 仮想マシンの中で使えますか

使えます。ただし入れ子の仮想化が無効な場合は TCG になります。
メモリは 4 GB 以上を割り当ててください。

### guacd を Windows ネイティブで動かせませんか

公式に Windows 版のバイナリが提供されていないため、GuacWin は QEMU のゲストで
動かしています。MSYS2 などで自前ビルドする方法はありますが、サポート対象外です。

### 音声やプリンタは使えますか

RDP のパラメータで `enable-audio=true`、`enable-printing=true` を指定すると
Guacamole の機能として利用できます (サーバー側の対応が必要です)。
GuacWin 側の追加設定はありません。

### ファイル転送はできますか

RDP の `enable-drive=true`、`drive-name=GuacWin` を指定すると、
Guacamole 内の「ファイル転送」メニューからブラウザ経由でアップロードできます。
ホストのフォルダーを直接マウントするわけではありません。

### ライセンスはどうなりますか

GuacWin 本体は MIT License (`Copyright (c) 2026 Hikaproj`) です。Guacamole、Tomcat は Apache-2.0、
Alpine は MIT、QEMU は GPL-2.0、Temurin は GPL-2.0 + Classpath Exception です。
再配布する場合は THIRD-PARTY-NOTICES.md を同梱してください。

### 設定を丸ごと別の PC に移せますか

`config\guacwin.json` と `data\guacamole\` をコピーしてください。
`runtime\` はサイズが大きいので移さず、移した先で
`fetch-runtime.ps1` を実行するのが簡単です。
