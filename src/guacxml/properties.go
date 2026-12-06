// Package guacxml: guacamole.properties catalogue and editor.
//
// The editor keeps the user's file as it is: comments, ordering and unknown
// properties survive a save, and only the values the console manages are
// rewritten. That makes it safe to keep hand written notes in the file.
package guacxml

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Property is one documented guacamole.properties option of Guacamole 1.6.0.
type Property struct {
	Name        string
	Label       string
	Description string
	// Type is text, number, checkbox or select.
	Type        string
	Default     string
	Placeholder string
	Options     []Option
}

var propertyCatalog = []Property{
	{
		Name: "guacd-hostname", Label: "guacd のホスト名",
		Description: "Guacamole が接続する guacd (プロキシデーモン) のホスト名です。GuacWin のアプライアンスは 127.0.0.1 で待ち受けます。",
		Type:        "text", Default: "127.0.0.1", Placeholder: "127.0.0.1",
	},
	{
		Name: "guacd-port", Label: "guacd のポート",
		Description: "guacd が待ち受けているポートです。GuacWin は QEMU のポートフォワードで 34822 をアプライアンス内の 4822 へ転送します。",
		Type:        "number", Default: "34822", Placeholder: "34822",
	},
	{
		Name: "guacd-ssl", Label: "guacd と SSL/TLS で通信",
		Description: "Web アプリと guacd の間を SSL/TLS で暗号化します。guacd 側にも証明書の設定が必要です。",
		Type:        "checkbox",
	},
	{
		Name: "api-session-timeout", Label: "セッションの有効期間 (分)",
		Description: "操作がないまま Guacamole のログインセッションを保持する分数です (全ユーザー共通)。既定は 60 分です。0 や小さい値を入れるとセッションがほぼ即時に切れます。ユーザーごとの期限は「設定」画面の「ログインセッションの期限」で設定してください。",
		Type:        "number", Default: "60", Placeholder: "60",
	},
	{
		Name: "api-max-request-size", Label: "HTTP リクエストの最大サイズ (バイト)",
		Description: "1 回の HTTP リクエストの本文として受け付ける最大バイト数です。0 は無制限です。既定は 2097152 (2 MB) です。",
		Type:        "number", Default: "2097152", Placeholder: "2097152",
	},
	{
		Name: "allowed-languages", Label: "表示言語の許可リスト",
		Description: "画面で選べる言語をカンマ区切りで制限します (例: ja, en)。空欄ならすべての言語を使えます。",
		Type:        "text", Placeholder: "ja, en",
	},
	{
		Name: "case-sensitivity", Label: "ユーザー名・グループ名の大文字小文字",
		Description: "ユーザー名とグループ名を大文字小文字で区別するかを選びます。",
		Type:        "select", Default: "enabled",
		Options: []Option{
			{Value: "enabled", Label: "両方を区別する (enabled)"},
			{Value: "usernames", Label: "ユーザー名だけ区別する (usernames)"},
			{Value: "group-names", Label: "グループ名だけ区別する (group-names)"},
			{Value: "disabled", Label: "どちらも区別しない (disabled)"},
		},
	},
	{
		Name: "enable-environment-properties", Label: "環境変数で設定を上書きする",
		Description: "有効にすると、guacamole.properties より先に環境変数 (GUACD_HOSTNAME など) を参照します。",
		Type:        "checkbox",
	},
	{
		Name: "extension-priority", Label: "拡張機能の読み込み順",
		Description: "拡張機能の名前空間を読み込み順にカンマ区切りで指定します。* は未指定の拡張機能すべてを表します。",
		Type:        "text", Placeholder: "saml, *",
	},
	{
		Name: "log-level", Label: "ログの詳細度",
		Description: "Web アプリのログに出す最も詳細なレベルです。既定は info です。",
		Type:        "select", Default: "info",
		Options: []Option{
			{Value: "error", Label: "error (エラーのみ)"},
			{Value: "warn", Label: "warn (警告以上)"},
			{Value: "info", Label: "info (既定)"},
			{Value: "debug", Label: "debug (デバッグ)"},
			{Value: "trace", Label: "trace (すべて)"},
		},
	},
	{
		Name: "skip-if-unavailable", Label: "失敗を無視する認証プロバイダー",
		Description: "内部エラーが起きても認証全体を中止しない認証プロバイダーの ID をカンマ区切りで指定します (例: mysql, ldap)。",
		Type:        "text", Placeholder: "mysql, ldap",
	},
}

// PropertiesCatalog returns the documented standard properties.
func PropertiesCatalog() []Property { return propertyCatalog }

// PropertyByName returns one property definition.
func PropertyByName(name string) (Property, bool) {
	for _, p := range propertyCatalog {
		if p.Name == name {
			return p, true
		}
	}
	return Property{}, false
}

// Properties is a loaded guacamole.properties file that preserves its layout.
type Properties struct {
	path   string
	lines  []string
	values map[string]string
}

// LoadProperties reads the file, creating an empty document when it is missing.
func LoadProperties(path string) (*Properties, error) {
	p := &Properties{path: path, values: map[string]string{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, fmt.Errorf("guacamole.properties を読み取れません: %w", err)
	}
	p.parse(string(data))
	return p, nil
}

var propertyLine = regexp.MustCompile(`^\s*([A-Za-z0-9][A-Za-z0-9._-]*)\s*[:=]\s*(.*?)\s*$`)

func (p *Properties) parse(text string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	p.lines = strings.Split(text, "\n")
	p.values = map[string]string{}
	for _, line := range p.lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "!") {
			continue
		}
		if m := propertyLine.FindStringSubmatch(line); m != nil {
			p.values[m[1]] = m[2]
		}
	}
}

// Path is the file the document belongs to.
func (p *Properties) Path() string { return p.path }

// Value returns the configured value, or the documented default.
func (p *Properties) Value(name string) string {
	if v, ok := p.values[name]; ok {
		return v
	}
	if def, ok := PropertyByName(name); ok {
		return def.Default
	}
	return ""
}

// All returns a copy of every property present in the file.
func (p *Properties) All() map[string]string {
	out := make(map[string]string, len(p.values))
	for k, v := range p.values {
		out[k] = v
	}
	return out
}

// Set changes one value. An empty value removes the property from the file so
// Guacamole falls back to its own default.
func (p *Properties) Set(name, value string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	value = strings.TrimSpace(value)
	if value == "" {
		delete(p.values, name)
		p.remove(name)
		return
	}
	p.values[name] = value
	replacement := name + ": " + value
	for i, line := range p.lines {
		if m := propertyLine.FindStringSubmatch(line); m != nil && m[1] == name {
			p.lines[i] = replacement
			return
		}
	}
	// Append below the last non-empty line.
	for len(p.lines) > 0 && strings.TrimSpace(p.lines[len(p.lines)-1]) == "" {
		p.lines = p.lines[:len(p.lines)-1]
	}
	p.lines = append(p.lines, replacement, "")
}

func (p *Properties) remove(name string) {
	out := p.lines[:0]
	for _, line := range p.lines {
		if m := propertyLine.FindStringSubmatch(line); m != nil && m[1] == name {
			continue
		}
		out = append(out, line)
	}
	p.lines = out
}

// Render returns the file content.
func (p *Properties) Render() string {
	text := strings.Join(p.lines, "\n")
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text
}

// Save writes the document atomically, creating the parent directory.
func (p *Properties) Save() error {
	if p.path == "" {
		return errors.New("保存先が指定されていません")
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o755); err != nil {
		return err
	}
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, []byte(p.Render()), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p.path)
}
