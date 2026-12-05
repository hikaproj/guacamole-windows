# THIRD-PARTY-NOTICES

GuacWin 本体は Apache License 2.0 で提供されます。
GuacWin は次のソフトウェアを「取得して実行」します。いずれも再配布物には含まれず、
`scripts/fetch-runtime.ps1` が公式配布元からダウンロードします。

| ソフトウェア | バージョン | 提供元 | ライセンス | 取得元 |
| --- | --- | --- | --- | --- |
| Apache Guacamole (guacamole.war) | 1.6.0 | The Apache Software Foundation | Apache License 2.0 | https://archive.apache.org/dist/guacamole/1.6.0/ |
| Apache Tomcat | 9.0.x | The Apache Software Foundation | Apache License 2.0 | https://dlcdn.apache.org/tomcat/tomcat-9/ |
| Eclipse Temurin JRE | 21 | Eclipse Adoptium | GPL-2.0 with Classpath Exception | https://api.adoptium.net/ |
| Alpine Linux (netboot カーネル / initramfs) | 3.25 | Alpine Linux Development Team | MIT | https://dl-cdn.alpinelinux.org/alpine/ |
| guacamole-server (guacd) | 1.6.0-r4 | Alpine Linux (community) | Apache License 2.0 | https://dl-cdn.alpinelinux.org/alpine/v3.25/community/ |
| QEMU for Windows | 10.x | QEMU Project / Stefan Weil | GPL-2.0 | https://qemu.weilnetz.de/w64/ |
| NSIS (インストーラのビルド時のみ) | 3.x | NSIS Contributors | zlib/libpng | https://nsis.sourceforge.io/ |

## GuacWin が同梱するもの

| ファイル | 内容 | ライセンス |
| --- | --- | --- |
| `guacwin.exe` / `guacwin-tray.exe` | GuacWin 本体 (Go の標準ライブラリのみでビルド) | Apache License 2.0 |
| `assets/guacwin.ico` / `assets/icons/*.svg` | 自作アイコン | Apache License 2.0 |
| `vm/guacd-init.sh` / `vm/cpio_tool.py` | アプライアンスの init と cpio ツール | Apache License 2.0 |

## 注意

- Apache Guacamole と Apache Tomcat は The Apache Software Foundation のプロジェクトです。
  本プロジェクトは同財団とは関係のない非公式のランナーです。
- QEMU は GPL-2.0 です。GuacWin は QEMU を別プロセスとして起動するのみで、
  QEMU のコードをリンクしたり改変したりしていません。
- Alpine Linux のパッケージ (guacd を含む) は、起動時にゲストの RAM ディスクへ
  導入されます。ホストのファイルシステムには展開されません。
- 各ソフトウェアの全文のライセンスは、それぞれの配布物に含まれる LICENSE を
  参照してください。
