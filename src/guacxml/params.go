// Package guacxml: connection parameter catalogue.
//
// Every parameter documented for Guacamole 1.6.0 (guacamole-server 1.6.0) is
// listed here with a Japanese label and description so the management console
// can render a real form instead of a raw "key=value" text box. The catalogue is
// also used to decide which parameters belong to a protocol: anything else the
// user typed is kept verbatim as a custom parameter.
package guacxml

import "strings"

// Option is one choice of a select field.
type Option struct {
	Value string
	Label string
}

// Field is one Guacamole connection parameter.
type Field struct {
	Name        string
	Label       string
	Description string
	// Type is text, password, number, checkbox, select or textarea.
	Type string
	// Default is used for a new connection. An empty default means "unset".
	Default string
	// Placeholder is shown in an empty input.
	Placeholder string
	// Options lists the allowed values of a select field.
	Options []Option
	// Rows is the height of a textarea.
	Rows int
}

// FieldGroup is a titled block of fields.
type FieldGroup struct {
	Label string
	// Open keeps the group expanded in the browser (the basic group).
	Open   bool
	Fields []Field
}

// Protocol describes one Guacamole protocol and its parameters.
type Protocol struct {
	ID          string
	Label       string
	Description string
	DefaultPort string
	Groups      []FieldGroup
}

func opt(value string) Option { return Option{Value: value, Label: value} }

func selectOpts(label string, values ...string) []Option {
	out := []Option{{Value: "", Label: "既定 (" + label + ")"}}
	for _, v := range values {
		out = append(out, Option{Value: v, Label: v})
	}
	return out
}

func txt(name, label, desc, def string) Field {
	return Field{Name: name, Label: label, Description: desc, Type: "text", Default: def}
}

func pw(name, label, desc string) Field {
	return Field{Name: name, Label: label, Description: desc, Type: "password"}
}

func num(name, label, desc, def string) Field {
	return Field{Name: name, Label: label, Description: desc, Type: "number", Default: def}
}

func check(name, label, desc string) Field {
	return Field{Name: name, Label: label, Description: desc, Type: "checkbox"}
}

func sel(name, label, desc, def string, opts []Option) Field {
	return Field{Name: name, Label: label, Description: desc, Type: "select", Default: def, Options: opts}
}

func area(name, label, desc string, rows int) Field {
	return Field{Name: name, Label: label, Description: desc, Type: "textarea", Rows: rows}
}

var onOff = []Option{
	{Value: "", Label: "既定"},
	{Value: "true", Label: "有効 (true)"},
	{Value: "false", Label: "無効 (false)"},
}

var colorDepths = []Option{
	{Value: "", Label: "既定 (32)"},
	{Value: "8", Label: "8 bit"},
	{Value: "16", Label: "16 bit"},
	{Value: "24", Label: "24 bit"},
	{Value: "32", Label: "32 bit"},
}

func clipboardCommon() []Field {
	return []Field{
		check("disable-copy", "コピーを禁止", "リモートからローカルへのコピーを禁止します。"),
		check("disable-paste", "貼り付けを禁止", "ローカルからリモートへの貼り付けを禁止します。"),
	}
}

func recordingCommon(graphical bool) []Field {
	fields := []Field{}
	if graphical {
		fields = append(fields,
			txt("recording-path", "録画の保存先", "Guacamole サーバー側でセッション録画を書き出すフォルダーです。guacd が書き込める必要があります。", ""),
			check("create-recording-path", "録画フォルダーを自動作成", "保存先が存在しない場合に作成します。"),
			txt("recording-name", "録画ファイル名", "録画ファイルの名前です。パラメータトークンが使えます。", ""),
			check("recording-exclude-output", "画面出力を録画しない", "画面の描画を含めず、入力だけを記録します。"),
			check("recording-exclude-mouse", "マウス操作を録画しない", "マウスイベントを録画から除きます。"),
			check("recording-include-keys", "キー操作を録画する", "キーボード入力を録画に含めます。"),
			check("recording-write-exiting", "終了時にも書き込む", "セッション終了時にも録画データを書き出します。"),
		)
	}
	return fields
}

func wolCommon() []Field {
	return []Field{
		check("wol-send-packet", "Wake-on-LAN を送信", "接続前に Magic Packet を送って対象ホストを起動します。"),
		txt("wol-mac-addr", "MAC アドレス", "Wake-on-LAN で起動するホストの MAC アドレスです。", ""),
		txt("wol-broadcast-addr", "ブロードキャスト先", "Magic Packet を送るブロードキャストアドレスです (既定 255.255.255.255)。", ""),
		num("wol-udp-port", "UDP ポート", "Magic Packet を送る UDP ポートです (既定 9)。", ""),
		num("wol-wait-time", "起動待ち時間 (秒)", "Magic Packet 送信後に接続を試みるまで待つ秒数です (既定 10)。", ""),
	}
}

// rdpProtocol lists every parameter of libguac-client-rdp 1.6.0.
func rdpProtocol() Protocol {
	return Protocol{
		ID:          "rdp",
		Label:       "RDP (Windows デスクトップ)",
		Description: "Windows や RDP サーバーにリモートデスクトップで接続します。",
		DefaultPort: "3389",
		Groups: []FieldGroup{
			{
				Label: "接続", Open: true,
				Fields: []Field{
					txt("hostname", "ホスト名 / IP アドレス", "接続する RDP サーバーのホスト名または IP アドレスです。", ""),
					num("port", "ポート", "RDP サーバーが待ち受けているポートです。既定は 3389 です。", "3389"),
					num("timeout", "接続タイムアウト (秒)", "サーバーの応答を待つ秒数です。超えると接続を中止します。", ""),
					txt("client-name", "クライアント名", "サーバーに通知するクライアント名です。既定は GuacWin のホスト名です。", ""),
					check("console", "コンソールセッションに接続", "管理者用のコンソールセッションに接続します (Windows Server 向け)。"),
					txt("initial-program", "起動するプログラム", "接続直後に実行するプログラムのフルパスです。", ""),
				},
			},
			{
				Label: "認証",
				Fields: []Field{
					txt("username", "ユーザー名", "認証に使うユーザー名です。", ""),
					pw("password", "パスワード", "認証に使うパスワードです。空欄なら接続時に尋ねられます。"),
					txt("domain", "ドメイン", "Active Directory などのドメイン名です。", ""),
					check("disable-auth", "認証を無効にする", "サーバー側の認証要求を行いません。特殊な構成向けです。"),
				},
			},
			{
				Label: "セキュリティ / 証明書",
				Fields: []Field{
					sel("security", "セキュリティモード", "接続の暗号化と認証方式です。既定はサーバーとのネゴシエーション (any) で、サーバーが NLA を要求すれば NLA、TLS だけなら TLS を使います。NLA 固定にすると、NLA に対応していないサーバー (xrdp や NLA を無効にした Windows など) では「Security negotiation failed (wrong security type?)」で即座に失敗します。", "",
						[]Option{{Value: "", Label: "既定 (any)"}, opt("any"), opt("nla"), opt("nla-ext"), opt("tls"), opt("vmconnect"), opt("rdp")}),
					Field{Name: "ignore-cert", Label: "サーバー証明書を無視", Description: "検証できない証明書でも接続します。自己署名証明書の社内サーバー向けです。", Type: "checkbox", Default: "true"},
					check("cert-tofu", "初回の証明書を信頼 (TOFU)", "最初に見た証明書を記憶し、以降は同じ証明書だけを許可します。"),
					txt("cert-fingerprints", "許可する証明書フィンガープリント", "カンマ区切りで「ハッシュ種別:フィンガープリント」を指定します。", ""),
				},
			},
			{
				Label: "画面",
				Fields: []Field{
					sel("color-depth", "色深度", "要求する色数です。帯域が細い場合は 16 bit に下げます。", "32", colorDepths),
					num("width", "幅 (ピクセル)", "要求する画面幅です。空欄ならブラウザーに合わせます。", ""),
					num("height", "高さ (ピクセル)", "要求する画面高さです。空欄ならブラウザーに合わせます。", ""),
					num("dpi", "DPI", "クライアント画面の解像度 (DPI) です。", ""),
					sel("resize-method", "リサイズ方法", "ブラウザーの大きさが変わったときのサーバー側の追従方法です。", "display-update",
						[]Option{{Value: "", Label: "既定 (display-update)"}, opt("display-update"), opt("reconnect")}),
					check("reconnect", "サイズ変更時に再接続", "画面サイズが変わったら一度切断し、新しいサイズで再接続します。"),
					txt("server-layout", "サーバー側キーボード配列", "サーバーが使うキーボード配列です (例: ja-jp-qwerty)。", ""),
					txt("timezone", "タイムゾーン", "サーバーへ通知するタイムゾーンです (例: Asia/Tokyo)。", ""),
				},
			},
			{
				Label: "クリップボード",
				Fields: append([]Field{
					sel("normalize-clipboard", "改行コードの変換", "クリップボードの改行を変換する方式です。", "",
						[]Option{{Value: "", Label: "既定 (変換しない)"}, opt("unix"), opt("windows")}),
				}, clipboardCommon()...),
			},
			{
				Label: "音声",
				Fields: []Field{
					check("disable-audio", "音声を無効にする", "リモートの音声をブラウザーへ送りません。帯域を節約できます。"),
					check("enable-audio-input", "マイク入力を有効にする", "ブラウザーのマイクをリモートへ送ります。"),
					check("console-audio", "コンソールでも音声を有効にする", "コンソールセッションで音声を明示的に有効にします。"),
				},
			},
			{
				Label: "ファイル転送 / 印刷 / デバイス",
				Fields: []Field{
					Field{Name: "enable-drive", Label: "ドライブ転送を有効にする", Description: "ブラウザーとリモートの間でファイルをやり取りできるようにします。", Type: "checkbox", Default: "true"},
					txt("drive-name", "ドライブ名", "リモート側に表示される共有フォルダー名です。", "GuacWin"),
					txt("drive-path", "保存先フォルダー", "guacd 側でファイルを置くフォルダーです。", ""),
					check("create-drive-path", "保存先を自動作成", "保存先フォルダーがなければ作成します。"),
					check("disable-download", "ダウンロードを禁止", "リモートからブラウザーへの取得を禁止します。"),
					check("disable-upload", "アップロードを禁止", "ブラウザーからリモートへの送信を禁止します。"),
					check("enable-printing", "印刷を有効にする", "リモートの印刷をブラウザーから PDF として受け取れるようにします。"),
					txt("printer-name", "プリンター名", "リモートに表示される仮想プリンターの名前です。", ""),
					check("enable-touch", "タッチ入力を有効にする", "タッチパネルやペンのマルチタッチ操作を送ります。"),
					txt("static-channels", "静的チャネル", "開いてパイプとして公開する RDP 静的チャネル名をカンマ区切りで指定します。", ""),
				},
			},
			{
				Label: "パフォーマンス",
				Fields: []Field{
					check("enable-wallpaper", "壁紙を表示", "デスクトップの壁紙を描画します。既定は無効で、帯域を節約します。"),
					check("enable-theming", "テーマを有効にする", "ウィンドウやコントロールのテーマを描画します。"),
					check("enable-font-smoothing", "フォントスムージング", "文字の輪郭を滑らかに描画します。"),
					check("enable-full-window-drag", "ウィンドウ全体をドラッグ", "移動中もウィンドウの中身を表示します。"),
					check("enable-desktop-composition", "デスクトップコンポジション", "半透明ウィンドウや影などの効果を許可します。"),
					check("enable-menu-animations", "メニューアニメーション", "メニューの開閉アニメーションを許可します。"),
					check("disable-bitmap-caching", "ビットマップキャッシュを無効化", "不具合のある RDP サーバー向けの回避策です。"),
					check("disable-offscreen-caching", "オフスクリーンキャッシュを無効化", "画面外領域のキャッシュを使いません。"),
					check("disable-glyph-caching", "グリフキャッシュを無効化", "フォントのキャッシュを使いません。"),
					check("disable-gfx", "GFX パイプラインを無効化", "Graphics Pipeline Extension を使わず従来の描画にします。"),
					check("force-lossless", "可逆圧縮のみを使う", "画質を優先し、非可逆圧縮を使いません。"),
				},
			},
			{
				Label: "リモートデスクトップゲートウェイ",
				Fields: []Field{
					txt("gateway-hostname", "ゲートウェイのホスト名", "RD ゲートウェイのホスト名または IP アドレスです。", ""),
					num("gateway-port", "ゲートウェイのポート", "RD ゲートウェイのポートです (既定 443)。", ""),
					txt("gateway-username", "ゲートウェイのユーザー名", "RD ゲートウェイで認証するユーザー名です。", ""),
					pw("gateway-password", "ゲートウェイのパスワード", "RD ゲートウェイで認証するパスワードです。"),
					txt("gateway-domain", "ゲートウェイのドメイン", "RD ゲートウェイで認証するドメインです。", ""),
				},
			},
			{
				Label: "RemoteApp",
				Fields: []Field{
					txt("remote-app", "RemoteApp プログラム", "起動する RemoteApp のエイリアスまたはプログラム名です。", ""),
					txt("remote-app-dir", "RemoteApp の作業フォルダー", "RemoteApp の作業ディレクトリです。", ""),
					txt("remote-app-args", "RemoteApp の引数", "RemoteApp に渡すコマンドライン引数です。", ""),
				},
			},
			{
				Label: "事前接続 / 接続ブローカー",
				Fields: []Field{
					num("preconnection-id", "事前接続 ID", "Hyper-V / VMConnect で接続先を選ぶための数値 ID です。", ""),
					txt("preconnection-blob", "事前接続ブロブ", "Hyper-V / VMConnect で接続先を識別する任意の文字列です。", ""),
					txt("load-balance-info", "ロードバランス情報", "接続ブローカーへ渡すクッキーや情報です。", ""),
				},
			},
			{
				Label:  "セッション録画",
				Fields: recordingCommon(true),
			},
			{
				Label:  "Wake-on-LAN",
				Fields: wolCommon(),
			},
		},
	}
}

func vncProtocol() Protocol {
	return Protocol{
		ID:          "vnc",
		Label:       "VNC",
		Description: "VNC サーバーの画面を操作します。",
		DefaultPort: "5900",
		Groups: []FieldGroup{
			{
				Label: "接続", Open: true,
				Fields: []Field{
					txt("hostname", "ホスト名 / IP アドレス", "接続する VNC サーバーのホスト名または IP アドレスです。", ""),
					num("port", "ポート", "VNC サーバーのポートです。通常は 5900 + ディスプレイ番号です。", "5900"),
					num("autoretry", "自動再試行回数", "接続に失敗したときに再試行する回数です。", ""),
					txt("dest-host", "リピーターの接続先ホスト", "UltraVNC Repeater などのリピーターに要求する接続先です。", ""),
					num("dest-port", "リピーターの接続先ポート", "リピーターに要求する接続先ポートです。", ""),
					check("reverse-connect", "逆方向接続を使う", "VNC サーバーからの接続を待ち受けます。"),
					num("listen-timeout", "逆方向接続の待ち時間 (秒)", "逆方向接続で受信を待つ最大秒数です。", ""),
				},
			},
			{
				Label: "認証",
				Fields: []Field{
					txt("username", "ユーザー名", "認証に使うユーザー名です (サーバーが対応している場合)。", ""),
					pw("password", "パスワード", "VNC のパスワードです。空欄なら接続時に尋ねられます。"),
					sel("encodings", "使用するエンコーディング", "libvncclient に渡すエンコーディングを空白区切りで指定します。", "",
						[]Option{{Value: "", Label: "既定 (自動)"}, opt("tight"), opt("zrle"), opt("hextile"), opt("zlib"), opt("raw")}),
				},
			},
			{
				Label: "画面",
				Fields: []Field{
					sel("color-depth", "色深度", "要求する色数です。", "32", colorDepths),
					sel("cursor", "マウスカーソル", "カーソルをローカルで描くか、リモートの描画を使うかです。", "",
						[]Option{{Value: "", Label: "既定 (local)"}, opt("local"), opt("remote")}),
					check("swap-red-blue", "赤と青を入れ替える", "色がおかしい場合に R と B を入れ替えます。"),
					check("disable-server-input", "サーバー側入力を無効化", "接続中、サーバー側のローカル入力デバイスを無効にします。"),
					check("disable-display-resize", "画面サイズの同期を無効化", "ブラウザーのサイズをサーバーへ反映しません。"),
					check("read-only", "読み取り専用", "画面の閲覧だけを許可し、入力を受け付けません。"),
					num("compress-level", "圧縮レベル", "tight / zlib エンコーディングの圧縮レベル (0-9) です。", ""),
					num("quality-level", "画質レベル", "tight エンコーディングの JPEG 画質 (0-9) です。", ""),
					check("force-lossless", "可逆圧縮のみを使う", "画質を優先し、非可逆圧縮を使いません。"),
				},
			},
			{
				Label: "クリップボード",
				Fields: append([]Field{
					sel("clipboard-encoding", "クリップボードの文字コード", "VNC クリップボードで使う文字コードです。", "",
						[]Option{{Value: "", Label: "既定 (ISO 8859-1)"}, opt("UTF-8"), opt("UTF-16"), opt("CP1252")}),
				}, clipboardCommon()...),
			},
			{
				Label: "音声",
				Fields: []Field{
					check("enable-audio", "音声を有効にする", "PulseAudio 経由でリモートの音声を再生します。"),
					txt("audio-servername", "PulseAudio サーバー名", "音声を提供する PulseAudio サーバーのホスト名です。", ""),
				},
			},
			{
				Label:  "セッション録画",
				Fields: recordingCommon(true),
			},
			{
				Label:  "Wake-on-LAN",
				Fields: wolCommon(),
			},
		},
	}
}

func terminalDisplay() []Field {
	return []Field{
		txt("terminal-type", "端末タイプ (TERM)", "リモートへ通知する端末の種類です。", "xterm-256color"),
		num("font-size", "フォントサイズ", "ブラウザー側ターミナルの文字サイズです。", "12"),
		txt("font-name", "フォント名", "ブラウザー側ターミナルのフォントです。", ""),
		num("scrollback", "スクロールバック行数", "保持する過去ログの行数です。", "1000"),
		sel("color-scheme", "配色", "ターミナルの配色です。", "",
			[]Option{{Value: "", Label: "既定 (gray-black)"}, opt("black-white"), opt("gray-black"), opt("green-black"), opt("white-black")}),
		txt("background", "背景色", "ターミナルの背景色を #RRGGBB で指定します。", ""),
		sel("backspace", "Backspace の送信文字", "Backspace キーで送る制御文字です。", "",
			[]Option{{Value: "", Label: "既定 (^H)"}, {Value: "127", Label: "DEL (^?)"}, {Value: "8", Label: "BS (^H)"}}),
	}
}

func terminalCommon(text []Field) []Field {
	out := append([]Field{}, text...)
	out = append(out, clipboardCommon()...)
	out = append(out,
		txt("typescript-path", "操作ログの保存先", "ターミナルのやり取り (typescript) を書き出すフォルダーです。", ""),
		check("create-typescript-path", "保存先を自動作成", "保存先フォルダーがなければ作成します。"),
		txt("typescript-name", "操作ログのファイル名", "typescript のファイル名です。", ""),
		check("typescript-write-existing", "追記する", "既存の typescript に追記します。"),
	)
	return out
}

func sshProtocol() Protocol {
	return Protocol{
		ID:          "ssh",
		Label:       "SSH (ターミナル)",
		Description: "SSH でシェルやコマンドを実行します。",
		DefaultPort: "22",
		Groups: []FieldGroup{
			{
				Label: "接続", Open: true,
				Fields: []Field{
					txt("hostname", "ホスト名 / IP アドレス", "接続する SSH サーバーのホスト名または IP アドレスです。", ""),
					num("port", "ポート", "SSH サーバーのポートです (既定 22)。", "22"),
					num("timeout", "接続タイムアウト (秒)", "サーバーの応答を待つ秒数です。", ""),
					num("server-alive-interval", "KeepAlive 間隔 (秒)", "無通信時にサーバーへ keepalive を送る間隔です。", ""),
					txt("host-key", "ホスト鍵", "known_hosts 形式のホスト鍵です。指定するとサーバー鍵を検証します。", ""),
				},
			},
			{
				Label: "認証",
				Fields: []Field{
					txt("username", "ユーザー名", "SSH のユーザー名です。", ""),
					pw("password", "パスワード", "SSH のパスワードです。空欄なら接続時に尋ねられます。"),
					area("private-key", "秘密鍵 (PEM)", "公開鍵認証に使う秘密鍵の内容をそのまま貼り付けます。", 5),
					pw("passphrase", "秘密鍵のパスフレーズ", "秘密鍵が暗号化されている場合のパスフレーズです。"),
					area("public-key", "公開鍵", "証明書ベース認証で使う Base64 の公開鍵です。", 3),
				},
			},
			{
				Label: "実行内容 / ロケール",
				Fields: []Field{
					txt("command", "実行するコマンド", "シェルの代わりに実行するコマンドです。空欄なら対話シェルになります。", ""),
					txt("locale", "ロケール", "SSH セッションで要求するロケールです (例: ja_JP.UTF-8)。", ""),
					txt("timezone", "タイムゾーン", "サーバーへ通知するタイムゾーンです (例: Asia/Tokyo)。", ""),
				},
			},
			{
				Label:  "ターミナル",
				Fields: terminalCommon(terminalDisplay()),
			},
			{
				Label: "SFTP (ファイル転送)",
				Fields: []Field{
					check("enable-sftp", "SFTP を有効にする", "ブラウザーからファイルをアップロード・ダウンロードできるようにします。"),
					txt("sftp-root-directory", "公開するルートフォルダー", "ブラウザーに表示するディレクトリです。", ""),
					check("sftp-disable-download", "ダウンロードを禁止", "リモートからブラウザーへの取得を禁止します。"),
					check("sftp-disable-upload", "アップロードを禁止", "ブラウザーからリモートへの送信を禁止します。"),
					// A separate SFTP server is rare but documented.
					txt("sftp-hostname", "SFTP サーバーのホスト名", "SSH とは別のサーバーへ SFTP する場合のホスト名です。", ""),
					num("sftp-port", "SFTP サーバーのポート", "別サーバーへ SFTP する場合のポートです (既定 22)。", ""),
					txt("sftp-username", "SFTP のユーザー名", "別サーバーへ SFTP する場合のユーザー名です。", ""),
					pw("sftp-password", "SFTP のパスワード", "別サーバーへ SFTP する場合のパスワードです。"),
					txt("sftp-directory", "SFTP の開始フォルダー", "SFTP の初期ディレクトリです。", ""),
					txt("sftp-host-key", "SFTP のホスト鍵", "別サーバーの known_hosts 形式のホスト鍵です。", ""),
					area("sftp-private-key", "SFTP の秘密鍵", "別サーバーへ SFTP する場合の秘密鍵です。", 4),
					pw("sftp-passphrase", "SFTP 秘密鍵のパスフレーズ", "SFTP の秘密鍵のパスフレーズです。"),
					area("sftp-public-key", "SFTP の公開鍵", "証明書ベース認証で使う Base64 の公開鍵です。", 3),
					num("sftp-timeout", "SFTP のタイムアウト (秒)", "SFTP 接続のタイムアウトです。", ""),
					num("sftp-server-alive-interval", "SFTP の KeepAlive 間隔 (秒)", "SFTP 接続の keepalive 間隔です。", ""),
				},
			},
			{
				Label:  "セッション録画",
				Fields: recordingCommon(false),
			},
			{
				Label:  "Wake-on-LAN",
				Fields: wolCommon(),
			},
		},
	}
}

func telnetProtocol() Protocol {
	return Protocol{
		ID:          "telnet",
		Label:       "Telnet",
		Description: "Telnet で端末に接続します。",
		DefaultPort: "23",
		Groups: []FieldGroup{
			{
				Label: "接続", Open: true,
				Fields: []Field{
					txt("hostname", "ホスト名 / IP アドレス", "接続する Telnet サーバーのホスト名または IP アドレスです。", ""),
					num("port", "ポート", "Telnet サーバーのポートです (既定 23)。", "23"),
					num("timeout", "接続タイムアウト (秒)", "サーバーの応答を待つ秒数です。", ""),
				},
			},
			{
				Label: "認証",
				Fields: []Field{
					txt("username", "ユーザー名", "ログインに使うユーザー名です。", ""),
					pw("password", "パスワード", "ログインに使うパスワードです。"),
					txt("username-regex", "ユーザー名プロンプトの正規表現", "ユーザー名の入力を待つ正規表現です。", ""),
					txt("password-regex", "パスワードプロンプトの正規表現", "パスワードの入力を待つ正規表現です。", ""),
					txt("login-success-regex", "ログイン成功の正規表現", "ログイン成功を判定する正規表現です。", ""),
					txt("login-failure-regex", "ログイン失敗の正規表現", "ログイン失敗を判定する正規表現です。", ""),
				},
			},
			{
				Label:  "ターミナル",
				Fields: terminalCommon(terminalDisplay()),
			},
			{
				Label:  "セッション録画",
				Fields: recordingCommon(false),
			},
			{
				Label:  "Wake-on-LAN",
				Fields: wolCommon(),
			},
		},
	}
}

func kubernetesProtocol() Protocol {
	return Protocol{
		ID:          "kubernetes",
		Label:       "Kubernetes (コンテナ)",
		Description: "Kubernetes の Pod 内のコンテナに接続します。",
		DefaultPort: "443",
		Groups: []FieldGroup{
			{
				Label: "接続", Open: true,
				Fields: []Field{
					txt("hostname", "API サーバーのホスト名", "Kubernetes API サーバーのホスト名または IP アドレスです。", ""),
					num("port", "API サーバーのポート", "Kubernetes API のポートです (既定 443)。", "443"),
					txt("namespace", "名前空間", "Pod がある名前空間です。空欄なら default です。", ""),
					txt("pod", "Pod 名", "接続する Pod の名前です。", ""),
					txt("container", "コンテナ名", "接続するコンテナです。空欄なら Pod の最初のコンテナです。", ""),
					txt("exec-command", "実行するコマンド", "コンテナ内で実行するコマンドです。空欄なら既定のシェルです。", ""),
				},
			},
			{
				Label: "SSL / 証明書",
				Fields: []Field{
					Field{Name: "use-ssl", Label: "SSL/TLS を使う", Description: "API サーバーへ HTTPS で接続します。", Type: "checkbox", Default: "true"},
					check("ignore-cert", "証明書を無視", "API サーバーの証明書検証を省略します。"),
					area("ca-cert", "CA 証明書 (PEM)", "API サーバーの証明書に署名した CA の証明書です。", 4),
					area("client-cert", "クライアント証明書 (PEM)", "クライアント認証に使う証明書です。", 4),
					area("client-key", "クライアント秘密鍵 (PEM)", "クライアント認証に使う秘密鍵です。", 4),
				},
			},
			{
				Label:  "ターミナル",
				Fields: terminalCommon(terminalDisplay()),
			},
			{
				Label:  "セッション録画",
				Fields: recordingCommon(false),
			},
		},
	}
}

// catalog is built once; the slices are never modified.
var catalog = []Protocol{rdpProtocol(), vncProtocol(), sshProtocol(), telnetProtocol(), kubernetesProtocol()}

// Catalog returns every supported protocol in display order.
func Catalog() []Protocol { return catalog }

// Protocols returns the protocol identifiers in display order.
func Protocols() []string {
	out := make([]string, 0, len(catalog))
	for _, p := range catalog {
		out = append(out, p.ID)
	}
	return out
}

// LookupProtocol returns the protocol definition or nil.
func LookupProtocol(id string) *Protocol {
	id = strings.ToLower(strings.TrimSpace(id))
	for i := range catalog {
		if catalog[i].ID == id {
			return &catalog[i]
		}
	}
	return nil
}

// ProtocolLabel returns a short Japanese label for a protocol.
func ProtocolLabel(p string) string {
	if def := LookupProtocol(p); def != nil {
		return def.Label
	}
	return p
}

// DefaultPort returns the well known port for a protocol.
func DefaultPort(protocol string) string {
	if def := LookupProtocol(protocol); def != nil {
		return def.DefaultPort
	}
	return ""
}

// Fields returns every field of a protocol, flattened in display order.
func Fields(protocol string) []Field {
	def := LookupProtocol(protocol)
	if def == nil {
		return nil
	}
	var out []Field
	for _, g := range def.Groups {
		out = append(out, g.Fields...)
	}
	return out
}

// Groups returns the field groups for a protocol (RDP when unknown).
func Groups(protocol string) []FieldGroup {
	def := LookupProtocol(protocol)
	if def == nil {
		def = LookupProtocol("rdp")
	}
	return def.Groups
}

// FieldByName returns the definition of one parameter of a protocol.
func FieldByName(protocol, name string) (Field, bool) {
	for _, f := range Fields(protocol) {
		if strings.EqualFold(f.Name, name) {
			return f, true
		}
	}
	return Field{}, false
}

// KnownParam reports whether name belongs to the protocol's documented set.
func KnownParam(protocol, name string) bool {
	_, ok := FieldByName(protocol, name)
	return ok
}

// DefaultParams returns the default parameters of a protocol with the port and
// the usual security defaults filled in.
func DefaultParams(protocol string) []Param {
	var out []Param
	for _, f := range Fields(protocol) {
		if f.Default != "" && f.Name != "hostname" {
			out = append(out, Param{Name: f.Name, Value: f.Default})
		}
	}
	// The target host is always part of the form even though it has no default.
	return append([]Param{{Name: "hostname", Value: ""}}, out...)
}
