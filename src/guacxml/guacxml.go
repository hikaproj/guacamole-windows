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
				// ASCII only: the Guacamole 1.6.0 client Base64-encodes the
				// connection name with window.btoa(), which throws for anything
				// above U+00FF and leaves the client stuck after login.
				Name:     "Sample Windows Desktop",
				Protocol: "rdp",
				Params: []Param{
					{Name: "hostname", Value: "192.168.1.10"},
					{Name: "port", Value: "3389"},
					{Name: "username", Value: ""},
					{Name: "password", Value: ""},
					// No "security" here: the Guacamole/FreeRDP default is to
					// negotiate with the server (NLA when it is offered and
					// required, TLS otherwise). Pinning NLA makes servers that
					// do not accept it fail in well under a second with
					// "Security negotiation failed (wrong security type?)".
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

// ---------------------------------------------------------------- names

// ConnectionNameError reports why name cannot be used as a Guacamole
// connection name, or nil when it can.
//
// The XML authentication provider uses the <connection name="..."> value as the
// connection identifier. The Guacamole 1.6.0 client runs that identifier through
// window.btoa() (ClientIdentifier.toString) and btoa() throws
// "DOMException: String contains an invalid character" for any character above
// U+00FF. A Japanese connection name therefore breaks the client right after
// login: the page never leaves the login screen. Printable ASCII is the only
// range that is safe end to end (the identifier also travels back through HTTP
// as Base64), so GuacWin keeps names in that range.
func ConnectionNameError(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("接続名を入力してください")
	}
	for _, r := range name {
		if r < 0x20 || r > 0x7e {
			return fmt.Errorf("接続名 %q に使えない文字 %q が含まれています。半角英数字と記号だけで入力してください "+
				"(Guacamole 1.6.0 の XML 認証では接続名がそのまま識別子になり、日本語などの全角文字を使うと "+
				"ログイン後に「DOMException: String contains an invalid character」で画面が止まります)",
				name, string(r))
		}
	}
	return nil
}

// FirstBadNameRune returns the first character ConnectionNameError rejects.
func FirstBadNameRune(name string) (rune, bool) {
	for _, r := range name {
		if r < 0x20 || r > 0x7e {
			return r, true
		}
	}
	return 0, false
}

// NameIssue is one connection whose name the Guacamole client cannot encode.
// The console lists these so the user can rename them without losing the rest
// of the connection settings.
type NameIssue struct {
	Username        string
	ConnectionIndex int
	Name            string
	Character       string
	Suggestion      string
}

// NameIssues returns every connection, in every account, whose name contains a
// character Guacamole cannot use.
func (m *Mapping) NameIssues() []NameIssue {
	var out []NameIssue
	for ui := range m.Users {
		u := &m.Users[ui]
		for ci := range u.Connections {
			c := u.Connections[ci]
			r, bad := FirstBadNameRune(c.Name)
			if !bad {
				continue
			}
			taken := make([]string, 0, len(u.Connections)-1)
			for i, other := range u.Connections {
				if i != ci {
					taken = append(taken, other.Name)
				}
			}
			out = append(out, NameIssue{
				Username:        u.Username,
				ConnectionIndex: ci,
				Name:            c.Name,
				Character:       string(r),
				Suggestion:      SuggestConnectionName(c.Name, taken),
			})
		}
	}
	return out
}

// NameIssueLines returns one ready-to-log Japanese warning per issue.
func (m *Mapping) NameIssueLines() []string {
	issues := m.NameIssues()
	lines := make([]string, 0, len(issues))
	for _, issue := range issues {
		lines = append(lines, fmt.Sprintf("接続名 %q (アカウント %q) に使えない文字 %q があります。"+
			"管理コンソールの「接続」で半角英数字の名前に変更してください "+
			"(このままだと Guacamole のログイン後に画面が止まります)",
			issue.Name, issue.Username, issue.Character))
	}
	return lines
}

// kanaRomaji maps one hiragana to romaji; katakana is folded onto the same table.
var kanaRomaji = map[rune]string{
	'あ': "a", 'い': "i", 'う': "u", 'え': "e", 'お': "o",
	'か': "ka", 'き': "ki", 'く': "ku", 'け': "ke", 'こ': "ko",
	'さ': "sa", 'し': "shi", 'す': "su", 'せ': "se", 'そ': "so",
	'た': "ta", 'ち': "chi", 'つ': "tsu", 'て': "te", 'と': "to",
	'な': "na", 'に': "ni", 'ぬ': "nu", 'ね': "ne", 'の': "no",
	'は': "ha", 'ひ': "hi", 'ふ': "fu", 'へ': "he", 'ほ': "ho",
	'ま': "ma", 'み': "mi", 'む': "mu", 'め': "me", 'も': "mo",
	'や': "ya", 'ゆ': "yu", 'よ': "yo",
	'ら': "ra", 'り': "ri", 'る': "ru", 'れ': "re", 'ろ': "ro",
	'わ': "wa", 'を': "wo", 'ん': "n",
	'が': "ga", 'ぎ': "gi", 'ぐ': "gu", 'げ': "ge", 'ご': "go",
	'ざ': "za", 'じ': "ji", 'ず': "zu", 'ぜ': "ze", 'ぞ': "zo",
	'だ': "da", 'ぢ': "ji", 'づ': "zu", 'で': "de", 'ど': "do",
	'ば': "ba", 'び': "bi", 'ぶ': "bu", 'べ': "be", 'ぼ': "bo",
	'ぱ': "pa", 'ぴ': "pi", 'ぷ': "pu", 'ぺ': "pe", 'ぽ': "po",
	'ゔ': "vu",
	'ぁ': "a", 'ぃ': "i", 'ぅ': "u", 'ぇ': "e", 'ぉ': "o",
	'ゃ': "ya", 'ゅ': "yu", 'ょ': "yo", 'ゎ': "wa",
	'ゕ': "ka", 'ゖ': "ke",
}

// kanaToRomaji returns the romaji for one kana character.
func kanaToRomaji(r rune) (string, bool) {
	if s, ok := kanaRomaji[r]; ok {
		return s, true
	}
	if r >= 0x30A1 && r <= 0x30F6 {
		if s, ok := kanaRomaji[r-0x60]; ok {
			return s, true
		}
	}
	switch r {
	case 'ヷ':
		return "va", true
	case 'ヸ':
		return "vi", true
	case 'ヹ':
		return "ve", true
	case 'ヺ':
		return "vo", true
	}
	return "", false
}

// AsciiName turns a Japanese connection name into a readable ASCII suggestion.
// Hiragana and katakana become romaji, full-width alphanumerics become their
// ASCII forms and characters with no ASCII form (kanji) are dropped. The result
// is only a suggestion: the user confirms or edits it before anything is saved.
func AsciiName(name string) string {
	runes := []rune(name)
	var b strings.Builder
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == 'っ' || r == 'ッ':
			// Small tsu doubles the consonant of the next kana (きって -> kitte).
			if i+1 < len(runes) {
				if next, ok := kanaToRomaji(runes[i+1]); ok && next != "" {
					c := next[0]
					if !strings.ContainsRune("aeioun", rune(c)) {
						b.WriteByte(c)
					}
				}
			}
		case r == 'ー':
			// Long vowel mark: repeat the last vowel (コーヒー -> koohii).
			s := b.String()
			if s != "" && strings.ContainsRune("aeiou", rune(s[len(s)-1])) {
				b.WriteByte(s[len(s)-1])
			} else {
				b.WriteByte('-')
			}
		case r == '、' || r == '。' || r == '・' || r == '，' || r == '．':
			b.WriteByte('-')
		case r == '「' || r == '」' || r == '『' || r == '』' || r == '【' || r == '】' || r == '〔' || r == '〕':
			// Brackets carry no sound; drop them.
		default:
			if s, ok := kanaToRomaji(r); ok {
				b.WriteString(s)
				continue
			}
			if r == 0x3000 {
				r = ' '
			}
			if r >= 0xFF01 && r <= 0xFF5E {
				r -= 0xFEE0
			}
			if r >= 0x20 && r <= 0x7e {
				b.WriteRune(r)
			}
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	for strings.Contains(out, "--") {
		out = strings.ReplaceAll(out, "--", "-")
	}
	out = strings.Trim(strings.Join(strings.Fields(out), " "), "-_ ")
	if out == "" {
		out = "Connection"
	}
	if rs := []rune(out); len(rs) > 64 {
		out = strings.TrimSpace(string(rs[:64]))
	}
	return out
}

// SuggestConnectionName returns an ASCII name that no other connection of the
// same account uses.
func SuggestConnectionName(name string, taken []string) string {
	base := AsciiName(name)
	used := make(map[string]bool, len(taken))
	for _, t := range taken {
		used[strings.ToLower(strings.TrimSpace(t))] = true
	}
	if !used[strings.ToLower(base)] {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s %d", base, i)
		if !used[strings.ToLower(candidate)] {
			return candidate
		}
	}
}

// ---------------------------------------------------------------- accounts

// AddUser appends an account. Usernames are compared case-insensitively because
// the console looks users up that way; two accounts that differ only by case
// would make one of them unreachable from the console.
func (m *Mapping) AddUser(username, password, encoding string) (*User, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, errors.New("ユーザー名を入力してください")
	}
	if strings.IndexFunc(username, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return nil, errors.New("ユーザー名に使えない文字が含まれています")
	}
	if password == "" {
		return nil, errors.New("パスワードを入力してください")
	}
	for i := range m.Users {
		if strings.EqualFold(m.Users[i].Username, username) {
			return nil, fmt.Errorf("ユーザー名 %q は既に使われています", username)
		}
	}
	u := User{Username: username}
	u.SetPassword(password, encoding)
	m.Users = append(m.Users, u)
	return &m.Users[len(m.Users)-1], nil
}

// RenameUser changes u's username after checking it is still unique.
func (m *Mapping) RenameUser(u *User, newName string) error {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return errors.New("ユーザー名を入力してください")
	}
	if strings.IndexFunc(newName, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return errors.New("ユーザー名に使えない文字が含まれています")
	}
	for i := range m.Users {
		if &m.Users[i] == u {
			continue
		}
		if strings.EqualFold(m.Users[i].Username, newName) {
			return fmt.Errorf("ユーザー名 %q は既に使われています", newName)
		}
	}
	u.Username = newName
	return nil
}

// DeleteUser removes an account. The last account is kept so the user cannot
// lock themselves out of the Guacamole client.
func (m *Mapping) DeleteUser(username string) error {
	if len(m.Users) <= 1 {
		return errors.New("最後の 1 アカウントは削除できません (削除すると Guacamole にログインできなくなります)")
	}
	username = strings.TrimSpace(username)
	idx := -1
	for i := range m.Users {
		if strings.EqualFold(m.Users[i].Username, username) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("アカウント %q が見つかりません", username)
	}
	m.Users = append(m.Users[:idx], m.Users[idx+1:]...)
	return nil
}

// TotalConnections counts the connections of every account.
func (m *Mapping) TotalConnections() int {
	n := 0
	for i := range m.Users {
		n += len(m.Users[i].Connections)
	}
	return n
}

// Connection returns the connection at index, or nil.
func (u *User) Connection(index int) *Connection {
	if index < 0 || index >= len(u.Connections) {
		return nil
	}
	return &u.Connections[index]
}

// ConnectionNameTaken reports whether another connection of this account
// already uses name (index is the connection being edited, or -1).
func (u *User) ConnectionNameTaken(name string, index int) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	for i := range u.Connections {
		if i == index {
			continue
		}
		if strings.ToLower(strings.TrimSpace(u.Connections[i].Name)) == name {
			return true
		}
	}
	return false
}

// RenameConnection changes one connection name, keeping names unique inside the
// account. Only the name is touched; parameters and protocol stay as they are.
func (u *User) RenameConnection(index int, newName string) error {
	c := u.Connection(index)
	if c == nil {
		return errors.New("接続が見つかりません")
	}
	newName = strings.TrimSpace(newName)
	if err := ConnectionNameError(newName); err != nil {
		return err
	}
	if u.ConnectionNameTaken(newName, index) {
		return fmt.Errorf("接続名 %q はこのアカウントで既に使われています", newName)
	}
	c.Name = newName
	return nil
}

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
	c.Name = strings.TrimSpace(c.Name)
	c.Protocol = strings.ToLower(strings.TrimSpace(c.Protocol))
	kept := make([]Param, 0, len(c.Params))
	for _, p := range c.Params {
		p.Name = strings.TrimSpace(p.Name)
		p.Value = strings.TrimSpace(p.Value)
		if p.Name == "" {
			continue
		}
		// Known parameters with an empty value mean "use guacd's default",
		// but a custom parameter is kept even when empty because GuacWin
		// cannot know what an extension expects.
		if p.Value == "" && KnownParam(c.Protocol, p.Name) {
			continue
		}
		kept = append(kept, p)
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if kept[i].Name == "hostname" {
			return kept[j].Name != "hostname"
		}
		return false
	})
	c.Params = kept
}

// Validate checks the fields the console edits.
func (c Connection) Validate() error {
	if err := ConnectionNameError(c.Name); err != nil {
		return err
	}
	if c.Get("hostname") == "" {
		return fmt.Errorf("接続 %q のホスト名を入力してください", c.Name)
	}
	switch c.Protocol {
	case "rdp", "vnc", "ssh", "telnet", "kubernetes":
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
