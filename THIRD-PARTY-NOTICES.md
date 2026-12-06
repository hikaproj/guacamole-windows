# GuacWin サードパーティ通知 (THIRD-PARTY-NOTICES)

GuacWin 本体 (`guacwin.exe` / `guacwin-tray.exe` / `guacwin-autostart.exe` と
インストーラ、スクリプト、ドキュメント) は **MIT License** (`Copyright (c) 2026
Hikaproj`) で提供されます。全文は `LICENSE` にあります。

GuacWin は、Guacamole を動かすために次のサードパーティ製ソフトウェアを
**公式配布元から取得して実行時に使用** します。これらは GuacWin の MIT
ライセンスの対象ではなく、それぞれのライセンスが適用されます。GuacWin の
インストーラは、下記のバイナリやソースを自前で同梱しているわけではありません
(Monaco Editor とアイコンを除く)。

| コンポーネント | バージョン | ライセンス | 取得元 | GuacWin での扱い |
| --- | --- | --- | --- | --- |
| Apache Guacamole (`guacamole.war`) | 1.6.0 | Apache License 2.0 | https://archive.apache.org/dist/guacamole/1.6.0/binary/ | `scripts/fetch-runtime.ps1` が取得し `runtime/tomcat/webapps` に配置 |
| Apache Guacamole server (`guacd`) | 1.6.0 (Alpine `community` パッケージ) | Apache License 2.0 | https://dl-cdn.alpinelinux.org/alpine/v3.25/community/ | Alpine ゲストの起動時に `apk` で導入、または initramfs に同梱 |
| Apache Tomcat | 9.0.x (取得時点の最新。既定のフォールバックは 9.0.124) | Apache License 2.0 | https://dlcdn.apache.org/tomcat/tomcat-9/ | `fetch-runtime.ps1` が zip を取得して `runtime/tomcat` に展開 |
| Eclipse Temurin JRE | 21 (GA, Windows x64) | GPL v2 with Classpath Exception | https://api.adoptium.net/v3/binary/latest/21/ga/windows/x64/jre/hotspot/normal/eclipse | `fetch-runtime.ps1` が取得して `runtime/jre` に展開 |
| QEMU (Windows build) | qemu-w64-setup (取得時点の最新) | GPL v2 | https://qemu.weilnetz.de/w64/ | `fetch-runtime.ps1` が取得し、`qemu-system-x86_64.exe` とファームウェアを `runtime/qemu` に配置 |
| SDL3 | 3.4.22 (`SDL3-3.4.22-win32-x64.zip`) | zlib License | https://github.com/libsdl-org/SDL/releases | QEMU が要求する `SDL3.dll` を `runtime/qemu` に配置 |
| Alpine Linux (netboot kernel / initramfs) | 3.25 (`vmlinuz-virt`, `initramfs-virt`) | GPL v2 ほか (カーネル)、各種フリーライセンス | https://dl-cdn.alpinelinux.org/alpine/v3.25/releases/x86_64/netboot/ | `guacwin vm prepare` が取得し、`guacd-initramfs.cpio.gz` を組み立てる |
| BusyBox | Alpine 3.25 同梱版 | GPL v2 | 上記 initramfs に含まれる | ゲストの `/init` が使用 |
| Monaco Editor | 0.52.2 | MIT License | https://github.com/microsoft/monaco-editor | **同梱** (`src/console/monaco`)。`user-mapping.xml` の編集画面で使用 |

## ライセンス全文の入手先

- Apache License 2.0: https://www.apache.org/licenses/LICENSE-2.0
- GPL v2: https://www.gnu.org/licenses/old-licenses/gpl-2.0.html
- GPL v2 with Classpath Exception: https://openjdk.org/legal/gplv2+ce.html
- zlib License: https://zlib.net/zlib_license.html
- MIT License: `LICENSE` に全文を記載

GPL のプログラム (QEMU、Alpine のカーネルと BusyBox) については、GuacWin が
ダウンロードするバイナリの対応するソースコードが、上記の各配布元 (QEMU は
https://qemu.weilnetz.de/ 、Alpine は https://git.alpinelinux.org/ と
https://git.busybox.net/busybox/ ) から入手できます。GuacWin はこれらの
プログラムを改変せずに、そのまま起動します。

## 商標

Apache Guacamole、Apache Tomcat、Apache は Apache Software Foundation の
商標です。GuacWin は Apache Software Foundation とは関係のない非公式の
ランチャーであり、承認や後援を受けていません。その他の製品名は、それぞれの
所有者の商標または登録商標です。

## 変更履歴

- 1.1.0 (2026-12-06): GuacWin 本体を Apache License 2.0 から MIT License に
  変更し、上表のとおりサードパーティのバージョン・ライセンス・取得元を明記。
  MIT の全文を `LICENSE` に、各言語の説明を `installer/licenses/` に追加。
