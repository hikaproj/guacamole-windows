# Security

GuacWin は「リモートデスクトップへの入口」を扱うため、既定値を安全側に寄せています。
このページは、何が守られていて何が守られていないかを明示するものです。

## 待ち受けアドレス

| サービス | 既定 | 変更 |
| --- | --- | --- |
| 管理コンソール | `127.0.0.1:38180` | `consoleBindMode` で 3 段階 (`loopback` / `loopback_proxy` / `all`) |
| Tomcat (Guacamole) | `127.0.0.1:38080` | 設定画面で `0.0.0.0` に変更可能 |
| guacd | ホスト `127.0.0.1:34822` | 標準 NAT では変更不可 (QEMU の hostfwd はループバック指定)。単独 IP モードではアプライアンスの LAN アドレス 4822 番 |
| デバッグ SSH | ホスト `127.0.0.1:34823` | 既定で停止。コンソールで有効にしたときだけ `root` にログインできる (ランダム or 固定パスワード、無期限も選べる) |
| 制御チャネル | ホスト `127.0.0.1:34824` (QEMU のシリアル) | 起動ごとのトークンが必要。ゲストのネットワーク診断と SSH の切り替えに使う |
| QEMU のモニタ | 無効 (`-monitor none`) | 変更不可 |

- 管理コンソールは既定で `127.0.0.1` だけで listen します。`all` (`0.0.0.0`) を選んだときだけ
  LAN に晒されます (ファイアウォールでポートを許可した場合のみ到達可能)。
- ゲストの guacd は `0.0.0.0:4822` で待ち受けますが、ホスト側のポートフォワードが
  ループバックのみなので、LAN からは到達できません。
- QEMU のユーザーモードネットワークは NAT で、ゲストへ外部から接続する経路は
  hostfwd だけです。

## 管理コンソールの保護

| 対策 | 内容 |
| --- | --- |
| 公開範囲の限定 | 既定は `loopback`: `127.0.0.1` `localhost` `::1` 以外の Host ヘッダーは 403。`loopback_proxy` はローカルのリバースプロキシだけを受け付け、`all` は任意の Host を受け付ける代わりに Origin を厳格に照合 |
| プロキシヘッダー | `loopback` では Host を変える `X-Forwarded-Host` / `Forwarded` が付いた要求を 403 (`X-Forwarded-For` だけなら無視)。`loopback_proxy` でのみ、直接の接続元がループバックであることを確認して信頼 |
| リクエストトークン | 起動ごとに生成する 128 bit のトークンを、フォームと `X-GuacWin-Token` ヘッダーで検証 |
| CSRF | 書き込み系の POST はすべてトークン必須。加えて `Origin` / `Referer` が Host (プロキシ経由なら `X-Forwarded-Host`) と一致しない POST は 403。`127.0.0.1` / `localhost` / `[::1]` と、この PC のホスト名・IP は同じサイトとして扱う (ポートが違えば別サイト)。`Origin` が空または `null` のときは、この PC 宛てで `Sec-Fetch-Site` が `cross-site` でない場合だけ通す (フォームの POST は `Referrer-Policy: no-referrer` の下で `Origin: null` になるため) |
| CSP | `default-src 'self'`。外部スクリプト、外部フォント、インラインスクリプトを禁止 |
| ヘッダー | `X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: same-origin` (参照元はコンソール内だけに渡す) |
| ボディ上限 | JSON のリクエストは 4 KB まで |

トークンはプロセス内のメモリだけに存在し、ファイルにもログにも残りません。

## 資格情報の保存

- `user-mapping.xml` は `data\guacamole\` に作成され、Windows の ACL により
  作成したユーザーだけが読み取れます (Program Files の下には置きません)。
- パスワードは次のいずれかで保存します。
  - `encoding="plain"`: 平文。ファイルを開けば読めます。
  - `encoding="sha256"`: SHA-256 (16 進)。Guacamole はハッシュ同士を比較します。
- リモート先のパスワードは、Guacamole の仕様上 `user-mapping.xml` に保存されます
  (guacd へは都度渡されます)。共有 PC では SHA-256 ではなく、
  そもそも接続先のパスワードを保存しない運用も検討してください。

## 何が守られていないか

- **管理コンソールには認証がありません。** 同じ Windows ユーザーでログオンしている
  プロセスは `http://127.0.0.1:38180/` にアクセスできます。これは「同じユーザーの
  デスクトップを信頼する」という設計です。共有アカウントで運用しないでください。
- **自動起動の適用は UAC を経由します。** 管理コンソールは `ShellExecuteEx` の
  `runas` で `guacwin autostart apply --scope machine` を起動し、Windows が表示する
  UAC の確認で承認された場合だけ、サービスと HKLM の登録を変更します。昇格する
  コマンドはこの 1 つに固定で、コンソールから任意のコマンドを管理者として実行する
  ことはできません。
- **Guacamole 自体は既定で HTTP です。** LAN に公開する場合は、TLS 終端
  (IIS、nginx、Caddy など) を前段に置いてください。
- **`0.0.0.0` にすると誰でもログイン画面に到達できます。** Guacamole の
  ログイン試行制限やネットワーク ACL を併用してください。
- **ゲスト OS は認証なしのシングルユーザーです。** ゲストへは QEMU のコンソールから
  しか入れず、ホスト側にシェルは公開されません。ゲストの中で追加のサービスを
  動かさないでください。
- **Windows サービスの実行アカウントは LocalSystem です。** 共有 PC や
  権限を絞りたい場合は、`sc.exe config GuacWin obj="NT AUTHORITY\LocalService"` で
  変更できます (データフォルダーの ACL も合わせて変更が必要です)。

## ネットワーク越しに公開する場合の推奨構成

```
インターネット
   |
   v
[ リバースプロキシ (TLS 終端) ]  --- 認証・レート制限
   |
   v  127.0.0.1:38080
[ Tomcat / guacamole.war ]  --- 待ち受けは 127.0.0.1 のまま
   |
   v  127.0.0.1:34822
[ guacd (QEMU ゲスト) ]
```

- Tomcat の待ち受けは `127.0.0.1` のまま、プロキシだけを公開します。
- 管理コンソールも外から使う場合は `consoleBindMode` を `loopback_proxy` にし、同じプロキシで
  `/` を `127.0.0.1:38180` へ転送してください。プロキシ側で必ず認証をかけてください
  (管理コンソール自体は LAN 向けの `all` モードでもパスワードを持ちません。トークンは
  ブラウザに配られるため、画面に到達できる相手は操作できます)。
- プロキシでは WebSocket の Upgrade を許可してください。
- 可能であれば、Guacamole の拡張 (TOTP、LDAP/AD 認証) の導入も検討します。

## 取得するソフトウェアの検証

`scripts\fetch-runtime.ps1` は Apache の配布物について `.sha512` を取得して照合します
(Tomcat と guacamole.war)。QEMU と Temurin は配布元の HTTPS と実行ファイルの
存在確認のみです。厳密に検証したい場合は、事前にハッシュを確認したうえで
`runtime\` に手動で配置してください。

## 脆弱性の報告

GuacWin 自体の問題はプロジェクトの Issue へ、Apache Guacamole の問題は
[Apache Security](https://apache.org/security/) へ報告してください。
