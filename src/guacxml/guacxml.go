// Package guacxml reads and writes the two Guacamole configuration files that
// GuacWin manages for the user:
//
//   - user-mapping.xml  (XML authentication, one <authorize> block per user and
//     one <connection> per remote desktop, VNC or SSH target)
//   - guacamole.properties (where guacd lives)
//
// The XML dialect is the one documented for the Guacamole "XML" authentication
// extension; parameter names per protocol are the standard guacd parameters.
package guacxml

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Param is one <param name="...">value</param> entry.
type Param struct {
	Name  string `xml:"name,attr"`
	Value string `xml:",chardata"`
}

// Connection is one remote target shown in the Guacamole client.
type Connection struct {
	Name     string  `xml:"name,attr"`
	Protocol string  `xml:"protocol"`
	Params   []Param `xml:"param"`
}

// User is one <authorize> element.
type User struct {
	Username    string       `xml:"username,attr"`
	Password    string       `xml:"password,attr"`
	Encoding    string       `xml:"encoding,attr,omitempty"`
	Connections []Connection `xml:"connection"`
}

// Mapping is the whole user-mapping.xml document.
type Mapping struct {
	XMLName xml.Name `xml:"user-mapping"`
	Users   []User   `xml:"authorize"`
	// path remembers where the file came from so Save can be called without
	// repeating it.
	path string
}

// protocolDefaults lists the parameters that make sense for each protocol, in a
// sensible order. Values of "" mean "ask the user".
var protocolDefaults = map[string][]Param{
	"rdp": {
		{Name: "hostname", Value: ""},
		{Name: "port", Value: "3389"},
		{Name: "username", Value: ""},
		{Name: "password", Value: ""},
		{Name: "domain", Value: ""},
		{Name: "security", Value: "nla"},
		{Name: "ignore-cert", Value: "true"},
		{Name: "enable-drive", Value: "true"},
		{Name: "drive-name", Value: "GuacWin"},
		{Name: "resize-method", Value: "display-update"},
		{Name: "color-depth", Value: "32"},
		{Name: "width", Value: "1280"},
		{Name: "height", Value: "800"},
	},
	"vnc": {
		{Name: "hostname", Value: ""},
		{Name: "port", Value: "5900"},
		{Name: "password", Value: ""},
		{Name: "color-depth", Value: "32"},
		{Name: "clipboard-encoding", Value: ""},
	},
	"ssh": {
		{Name: "hostname", Value: ""},
		{Name: "port", Value: "22"},
		{Name: "username", Value: ""},
		{Name: "password", Value: ""},
		{Name: "font-size", Value: "12"},
		{Name: "terminal-type", Value: "xterm-256color"},
		{Name: "scrollback", Value: "1000"},
	},
	"telnet": {
		{Name: "hostname", Value: ""},
		{Name: "port", Value: "23"},
		{Name: "username", Value: ""},
		{Name: "password", Value: ""},
	},
}

// Protocols returns the protocols GuacWin offers, in display order.
func Protocols() []string { return []string{"rdp", "vnc", "ssh", "telnet"} }

// ProtocolLabel returns a short Japanese label for a protocol.
func ProtocolLabel(p string) string {
	switch strings.ToLower(p) {
	case "rdp":
		return "RDP (Windows デスクトップ)"
	case "vnc":
		return "VNC"
	case "ssh":
		return "SSH (ターミナル)"
	case "telnet":
		return "Telnet"
	default:
		return p
	}
}

// DefaultParams returns a copy of the default parameter set for protocol, with
// hostname left empty.
func DefaultParams(protocol string) []Param {
	src, ok := protocolDefaults[strings.ToLower(protocol)]
	if !ok {
		src = protocolDefaults["rdp"]
	}
	out := make([]Param, len(src))
	copy(out, src)
	return out
}

// DefaultPort returns the well known port for a protocol.
func DefaultPort(protocol string) string {
	switch strings.ToLower(protocol) {
	case "rdp":
		return "3389"
	case "vnc":
		return "5900"
	case "ssh":
		return "22"
	case "telnet":
		return "23"
	}
	return ""
}

// HashPassword returns the lowercase hex SHA-256 of the password, the format the
// Guacamole XML provider expects when encoding="sha256" is set.
func HashPassword(pw string) string {
	sum := sha256.Sum256([]byte(pw))
	return hex.EncodeToString(sum[:])
}

// PrefixedHash returns a password value that can be stored in XML with
// encoding="sha256" while remaining readable in the file.
func PrefixedHash(pw string) string {
	return HashPassword(pw)
}

// RandomPassword returns a readable password that satisfies the Guacamole
// client's default flow (it is typed once at the login prompt).
func RandomPassword() string {
	const alphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	buf := make([]byte, 14)
	if _, err := rand.Read(buf); err != nil {
		return "guacwin-ChangeMe"
	}
	for i := range buf {
		buf[i] = alphabet[int(buf[i])%len(alphabet)]
	}
	return string(buf)
}

// Load reads path. A missing file yields a mapping with one default admin user
// (see Default) and is not written until Save is called.
func Load(path string) (*Mapping, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		m := Default()
		m.path = path
		return m, nil
	}
	if err != nil {
		return nil, fmt.Errorf("user-mapping.xml を読み取れません: %w", err)
	}
	var m Mapping
	if err := xml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("user-mapping.xml の XML が不正です: %w", err)
	}
	m.path = path
	if len(m.Users) == 0 {
		m.Users = Default().Users
	}
	return &m, nil
}

// Default returns a brand new mapping holding one administrator account with a
// random password. The caller is expected to show the password to the user once.
func Default() *Mapping {
	return &Mapping{
		Users: []User{{
			Username: "guacadmin",
			Password: RandomPassword(),
			Encoding: "plain",
			Connections: []Connection{{
				Name:     "サンプル Windows デスクトップ",
				Protocol: "rdp",
				Params: []Param{
					{Name: "hostname", Value: "192.168.1.10"},
					{Name: "port", Value: "3389"},
					{Name: "username", Value: ""},
					{Name: "password", Value: ""},
					{Name: "security", Value: "nla"},
					{Name: "ignore-cert", Value: "true"},
					{Name: "resize-method", Value: "display-update"},
					{Name: "color-depth", Value: "32"},
				},
			}},
		}},
	}
}

// Path returns where the mapping was loaded from.
func (m *Mapping) Path() string { return m.path }

// Save writes the document to path (or to the path it was loaded from).
func (m *Mapping) Save(path string) error {
	if path == "" {
		path = m.path
	}
	if path == "" {
		return errors.New("保存先が指定されていません")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	body, err := xml.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	out := append([]byte(xml.Header), body...)
	out = append(out, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	m.path = path
	return nil
}

// User returns the named user or nil.
func (m *Mapping) User(name string) *User {
	for i := range m.Users {
		if strings.EqualFold(m.Users[i].Username, name) {
			return &m.Users[i]
		}
	}
	return nil
}

// PrimaryUser returns the first configured user, which the console treats as the
// account the user signs in with.
func (m *Mapping) PrimaryUser() *User {
	if len(m.Users) == 0 {
		m.Users = Default().Users
	}
	return &m.Users[0]
}

// SetPassword stores pw using the given encoding ("plain" or "sha256").
func (u *User) SetPassword(pw, encoding string) {
	encoding = strings.ToLower(strings.TrimSpace(encoding))
	if encoding == "sha256" {
		u.Password = HashPassword(pw)
		u.Encoding = "sha256"
		return
	}
	u.Password = pw
	u.Encoding = "plain"
}

// Verify reports whether pw matches the stored password, honouring the encoding.
func (u *User) Verify(pw string) bool {
	if strings.EqualFold(u.Encoding, "sha256") {
		return strings.EqualFold(u.Password, HashPassword(pw))
	}
	return u.Password == pw
}

// Get returns the value of a connection parameter.
func (c Connection) Get(name string) string {
	for _, p := range c.Params {
		if strings.EqualFold(p.Name, name) {
			return p.Value
		}
	}
	return ""
}

// Set replaces or appends a connection parameter.
func (c *Connection) Set(name, value string) {
	for i := range c.Params {
		if strings.EqualFold(c.Params[i].Name, name) {
			c.Params[i].Value = value
			return
		}
	}
	c.Params = append(c.Params, Param{Name: name, Value: value})
}

// Delete removes a parameter.
func (c *Connection) Delete(name string) {
	out := c.Params[:0]
	for _, p := range c.Params {
		if !strings.EqualFold(p.Name, name) {
			out = append(out, p)
		}
	}
	c.Params = out
}

// Summary returns a short "user@host:port" style description for lists.
func (c Connection) Summary() string {
	host := c.Get("hostname")
	port := c.Get("port")
	user := c.Get("username")
	if host == "" {
		host = "(未設定)"
	}
	if port == "" {
		port = DefaultPort(c.Protocol)
	}
	out := host
	if port != "" {
		out += ":" + port
	}
	if user != "" {
		out = user + "@" + out
	}
	return out
}

// Clone returns a deep copy.
func (c Connection) Clone() Connection {
	out := c
	out.Params = append([]Param(nil), c.Params...)
	return out
}

// Sanitise drops empty parameters, trims values and keeps "hostname" first so
// the generated XML stays readable.
func (c *Connection) Sanitise() {
	kept := make([]Param, 0, len(c.Params))
	for _, p := range c.Params {
		p.Name = strings.TrimSpace(p.Name)
		p.Value = strings.TrimSpace(p.Value)
		if p.Name == "" {
			continue
		}
		kept = append(kept, p)
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if kept[i].Name == "hostname" {
			return true
		}
		if kept[j].Name == "hostname" {
			return false
		}
		return false
	})
	c.Params = kept
	c.Name = strings.TrimSpace(c.Name)
	c.Protocol = strings.ToLower(strings.TrimSpace(c.Protocol))
}

// Validate checks the fields the console edits.
func (c Connection) Validate() error {
	if strings.TrimSpace(c.Name) == "" {
		return errors.New("接続名を入力してください")
	}
	if c.Get("hostname") == "" {
		return fmt.Errorf("接続 %q のホスト名を入力してください", c.Name)
	}
	switch c.Protocol {
	case "rdp", "vnc", "ssh", "telnet":
	default:
		return fmt.Errorf("接続 %q のプロトコルが不正です: %q", c.Name, c.Protocol)
	}
	if p := c.Get("port"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("接続 %q のポート番号が不正です: %q", c.Name, p)
		}
	}
	return nil
}

// PropertiesOptions controls the generated guacamole.properties.
type PropertiesOptions struct {
	GuacdHostname string
	GuacdPort     int
	GuacdSSL      bool
	// SessionTimeout is the API session timeout in minutes (0 keeps guacd's
	// default of 10 minutes of inactivity for the WebSocket tunnel).
	SessionTimeout int
}

// RenderProperties produces the file contents.
func RenderProperties(o PropertiesOptions) string {
	if o.GuacdHostname == "" {
		o.GuacdHostname = "127.0.0.1"
	}
	if o.GuacdPort == 0 {
		o.GuacdPort = 34822
	}
	var b strings.Builder
	b.WriteString("# guacamole.properties - GuacWin が自動生成します\n")
	b.WriteString("# 変更した場合は GuacWin の管理コンソールから Tomcat を再起動してください。\n")
	b.WriteString("#\n")
	b.WriteString("# guacd (Guacamole プロキシデーモン) の接続先。\n")
	b.WriteString("# 標準では GuacWin が起動した QEMU アプライアンス内部の guacd に\n")
	b.WriteString("# 127.0.0.1:34822 でポートフォワードされます。\n")
	fmt.Fprintf(&b, "guacd-hostname: %s\n", o.GuacdHostname)
	fmt.Fprintf(&b, "guacd-port: %d\n", o.GuacdPort)
	fmt.Fprintf(&b, "guacd-ssl: %t\n", o.GuacdSSL)
	b.WriteString("\n# 認証は user-mapping.xml (XML 認証) を使用します。\n")
	b.WriteString("# 追加のユーザーや接続は管理コンソールから編集できます。\n")
	if o.SessionTimeout > 0 {
		b.WriteString("\n# アイドル状態が続いたときにセッションを切るまでの分数。\n")
		fmt.Fprintf(&b, "api-session-timeout: %d\n", o.SessionTimeout)
	}
	b.WriteString("\n# 画面録画を有効にする場合は次の 2 行のコメントを外してください。\n")
	b.WriteString("# recording-search-path: ${GUACAMOLE_HOME}/recordings\n")
	b.WriteString("# create-recording-path: true\n")
	return b.String()
}

// WriteProperties writes guacamole.properties if the content changed.
func WriteProperties(path string, o PropertiesOptions) (bool, error) {
	content := RenderProperties(o)
	if old, err := os.ReadFile(path); err == nil && string(old) == content {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return false, err
	}
	return true, nil
}
