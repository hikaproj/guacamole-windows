# Configuration and Connections

## 設定ファイル

`config\guacwin.json` (インストーラ版は `C:\ProgramData\GuacWin\config\guacwin.json`)。
管理コンソールの「設定」画面から編集するのが簡単です。
手で編集した場合は GuacWin を再起動してください。

パスは GuacWin のルートからの相対パスで保存されます。
絶対パス (`C:\...`) を書くこともできます。

```json
{
  "dataDir": "data",
  "runtimeDir": "runtime",
  "logDir": "data/logs",
  "consoleAddr": "127.0.0.1",
  "consolePort": 38180,
  "openBrowser": true,
  "autoStart": true,
  "vm": {
    "enabled": true,
    "qemuExe": "runtime/qemu/qemu-system-x86_64.exe",
    "kernelPath": "runtime/vm/vmlinuz-virt",
    "initrdPath": "runtime/vm/guacd-initramfs.cpio.gz",
    "memoryMB": 512,
    "cpus": 2,
    "guacdPort": 34822,
    "accel": "auto",
    "offlineGuacd": false,
    "extraArgs": []
  },
  "tomcat": {
    "home": "runtime/tomcat",
    "javaExe": "runtime/jre/bin/java.exe",
    "port": 38080,
    "shutdownPort": 38005,
    "heapMB": 768,
    "warPath": "runtime/tomcat/webapps/guacamole.war",
    "bindAddr": "127.0.0.1"
  },
  "guac": {
    "port": 38080,
    "contextPath": "guacamole",
    "homeDir": "data/guacamole",
    "hostname": "127.0.0.1",
    "ssl": false
  }
}
```

### 主な項目

| キー | 既定 | 説明 |
| --- | --- | --- |
| `consolePort` | 38180 | 管理コンソールのポート (127.0.0.1 のみ) |
| `autoStart` | true | コンソール起動時にスタックも起動する |
| `openBrowser` | true | 起動時にブラウザを開く |
| `tomcat.port` | 38080 | Guacamole の URL のポート |
| `tomcat.bindAddr` | 127.0.0.1 | `0.0.0.0` にすると LAN に公開 |
| `tomcat.heapMB` | 768 | java の最大ヒープ |
| `vm.memoryMB` | 512 | guacd ゲストのメモリ |
| `vm.cpus` | 2 | ゲストの vCPU 数 |
| `vm.guacdPort` | 34822 | ホスト側 guacd ポート |
| `vm.accel` | auto | `auto` / `whpx` / `tcg` |
| `vm.offlineGuacd` | false | initramfs に guacd を同梱した場合に true |
| `vm.enabled` | false で外部 guacd | 既存の guacd に接続する場合 |

ポートは 1〜65535 で、相互に重複できません (保存時に検証されます)。

## 接続 (user-mapping.xml)

`data\guacamole\user-mapping.xml` は Guacamole 標準の XML 認証ファイルです。
管理コンソールの「接続」画面では、プロトコルごとの全パラメータを日本語の説明付きで
編集できます。RDP / VNC / SSH / Telnet / Kubernetes に対応し、プロトコルを変えると
フォームの項目が切り替わります。独自のパラメータは「その他のパラメータ」に残せます。

「XML エディタ」画面では、同梱の Monaco Editor でファイル全体を直接編集できます。
保存前に XML の妥当性を確認し、以前の内容を `user-mapping.xml.bak` に残します。

```xml
<?xml version="1.0" encoding="UTF-8"?>
<user-mapping>
  <authorize username="guacadmin" password="…" encoding="sha256">
    <connection name="開発サーバー (RDP)">
      <protocol>rdp</protocol>
      <param name="hostname">192.168.0.10</param>
      <param name="port">3389</param>
      <param name="username">devuser</param>
      <param name="password">…</param>
      <param name="security">nla</param>
      <param name="ignore-cert">true</param>
      <param name="resize-method">display-update</param>
      <param name="color-depth">32</param>
    </connection>
  </authorize>
</user-mapping>
```

- `<authorize>` 1 つが 1 ユーザーです。GuacWin は最初の 1 つを編集対象にします。
- `encoding="sha256"` のときは `password` に SHA-256 (16 進小文字) を保存します。
  管理コンソールで選べます。
- 接続を追加・変更したら、Guacamole クライアントを再読み込みしてください
  (Tomcat の再起動は不要です)。

## Guacamole 設定 (guacamole.properties)

管理コンソールの「Guacamole 設定」画面で、Guacamole 1.6.0 の標準オプションを
編集できます。

| プロパティ | 説明 |
| --- | --- |
| `guacd-hostname` / `guacd-port` / `guacd-ssl` | guacd の接続先と暗号化 |
| `api-session-timeout` | ログインセッションの有効期間 (分) |
| `api-max-request-size` | HTTP リクエスト本文の上限 (バイト) |
| `allowed-languages` | 表示できる言語の一覧 |
| `case-sensitivity` | ユーザー名・グループ名の大文字小文字 |
| `enable-environment-properties` | 環境変数による上書き |
| `extension-priority` | 拡張機能の読み込み順 |
| `log-level` | ログの詳細度 |
| `skip-if-unavailable` | 失敗を無視する認証プロバイダー |

コメント行と未知のプロパティは保存しても残ります。`guacd-port` を変更すると、
QEMU のポートフォワードも同じ番号に合わせます。

## プロトコル別のパラメータ

### RDP

| パラメータ | 例 | 説明 |
| --- | --- | --- |
| `hostname` | `192.168.0.10` | 必須 |
| `port` | `3389` | |
| `username` / `password` | | リモート側の資格情報 |
| `domain` | `CORP` | AD ドメイン |
| `security` | `nla` / `tls` / `rdp` / `any` | セキュリティ層 |
| `ignore-cert` | `true` | 証明書エラーを無視 |
| `enable-drive` | `true` | フォルダー共有を有効化 |
| `drive-name` | `GuacWin` | 共有名 (Guacamole 内の表示) |
| `resize-method` | `display-update` | 画面サイズの追従 |
| `color-depth` | `16` / `24` / `32` | |
| `width` / `height` | `1280` / `800` | 初期解像度 |

### VNC

| パラメータ | 例 | 説明 |
| --- | --- | --- |
| `hostname` / `port` | `192.168.0.20` / `5900` | |
| `password` | | VNC パスワード |
| `color-depth` | `32` | |
| `clipboard-encoding` | `ISO8859-1` | 文字化け対策 |

### SSH

| パラメータ | 例 | 説明 |
| --- | --- | --- |
| `hostname` / `port` | `192.168.0.30` / `22` | |
| `username` / `password` | | |
| `font-size` | `14` | 文字サイズ |
| `terminal-type` | `xterm-256color` | |
| `scrollback` | `1000` | 行数 |

### Telnet

| パラメータ | 例 |
| --- | --- |
| `hostname` / `port` | `192.168.0.40` / `23` |
| `username` / `password` | |

## 画面録画

`guacamole.properties` の次の 2 行のコメントを外すと、セッションが
`data\guacamole\recordings\` に保存されます。

```properties
recording-search-path: ${GUACAMOLE_HOME}/recordings
create-recording-path: true
```

再生には Guacamole の `guacenc` が必要です (この配布物には含まれません)。
録画ファイルは `.guac` 形式で、テキストエディタでは開けません。

## 外部の guacd を使う

別のマシンで guacd を動かしている場合は、VM を無効にできます。

```json
"vm": { "enabled": false, "guacdPort": 34822 }
```

`guacamole.properties` の `guacd-hostname` は `127.0.0.1` 固定で生成されるため、
外部ホストを使う場合は `guacamole.properties` を直接編集し、
`tomcat` を再起動してください (設定画面から guacd のホスト名は変更できません)。

## 環境変数

| 変数 | 効果 |
| --- | --- |
| `GUACWIN_ROOT` | ルートフォルダーの上書き (`--root` と同じ) |
| `GUACWIN_ALPINE_MIRROR` | Alpine のミラー URL を変更 (社内ミラーを使う場合) |

## ログ

- 管理コンソールの「ログ」: guacd (`guacd |`)、Tomcat (`tomcat |`)、GuacWin (`[guacwin]`)
- Tomcat の詳細ログ: `data\tomcat\logs\`
- アクセスログ: `data\tomcat\logs\access.*.log`
