package guacxml

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultMappingIsUsable(t *testing.T) {
	m := Default()
	u := m.PrimaryUser()
	if u.Username == "" || u.Password == "" {
		t.Fatal("default user must have credentials")
	}
	if len(u.Connections) == 0 {
		t.Fatal("default mapping should contain a sample connection")
	}
	if err := u.Connections[0].Validate(); err != nil {
		t.Fatalf("default connection must be valid: %v", err)
	}
	if u.Connections[0].Name != "Sample Windows Desktop" {
		t.Fatalf("default connection name must be ASCII, got %q", u.Connections[0].Name)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "user-mapping.xml")

	m := Default()
	conn := Connection{Name: "Production-Server", Protocol: "ssh"}
	conn.Set("hostname", "10.1.2.3")
	conn.Set("port", "22")
	conn.Set("username", "root")
	conn.Sanitise()
	if err := conn.Validate(); err != nil {
		t.Fatal(err)
	}
	m.PrimaryUser().Connections = append(m.PrimaryUser().Connections, conn)
	if err := m.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "<?xml") {
		t.Fatal("file must start with an XML declaration")
	}
	if !strings.Contains(string(data), `<param name="hostname">10.1.2.3</param>`) {
		t.Fatalf("parameter serialisation looks wrong:\n%s", data)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	users := loaded.Users
	if len(users) != 1 || len(users[0].Connections) != 2 {
		t.Fatalf("unexpected structure after reload: %+v", users)
	}
	if got := users[0].Connections[1].Get("hostname"); got != "10.1.2.3" {
		t.Fatalf("hostname = %q", got)
	}
}

func TestLoadMissingFileReturnsDefault(t *testing.T) {
	m, err := Load(filepath.Join(t.TempDir(), "nope.xml"))
	if err != nil {
		t.Fatalf("missing file must not be an error: %v", err)
	}
	if len(m.Users) == 0 {
		t.Fatal("default mapping expected")
	}
}

func TestPasswordEncodings(t *testing.T) {
	u := &User{}
	u.SetPassword("secret", "plain")
	if !u.Verify("secret") || u.Encoding != "plain" {
		t.Fatal("plain password round trip failed")
	}
	u.SetPassword("secret", "sha256")
	if u.Password == "secret" {
		t.Fatal("sha256 encoding must not store the plaintext")
	}
	if len(u.Password) != 64 {
		t.Fatalf("sha256 hex length = %d", len(u.Password))
	}
	if !u.Verify("secret") || u.Verify("wrong") {
		t.Fatal("sha256 verification failed")
	}
}

func TestSanitiseOrdersHostnameFirst(t *testing.T) {
	c := Connection{Name: "  x  ", Protocol: " RDP "}
	c.Set("port", "3389")
	c.Set("hostname", "host")
	c.Set("", "ignored")
	c.Sanitise()
	if c.Name != "x" || c.Protocol != "rdp" {
		t.Fatalf("trim failed: %+v", c)
	}
	if len(c.Params) != 2 || c.Params[0].Name != "hostname" {
		t.Fatalf("hostname must come first: %+v", c.Params)
	}
}

func TestConnectionNameError(t *testing.T) {
	if err := ConnectionNameError("Sample Windows Desktop"); err != nil {
		t.Fatalf("ASCII name rejected: %v", err)
	}
	if err := ConnectionNameError(""); err == nil {
		t.Fatal("empty name must be rejected")
	}
	for _, name := range []string{"サンプル", "開発サーバー (RDP)", "café"} {
		if err := ConnectionNameError(name); err == nil {
			t.Fatalf("non ASCII name %q must be rejected", name)
		}
	}
}

func TestAsciiName(t *testing.T) {
	cases := map[string]string{
		"サンプル Windows デスクトップ": "sanpuru Windows desukutoppu",
		"開発サーバー":              "saabaa",
		"コーヒー":                "koohii",
		"きって":                 "kitte",
		"ＡＢＣ１２３":              "ABC123",
		"本番":                  "Connection",
		"":                    "Connection",
	}
	for in, want := range cases {
		if got := AsciiName(in); got != want {
			t.Errorf("AsciiName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSuggestConnectionNameAvoidsDuplicates(t *testing.T) {
	got := SuggestConnectionName("サンプル", []string{"sanpuru"})
	if got != "sanpuru 2" {
		t.Fatalf("duplicate suggestion = %q", got)
	}
	got = SuggestConnectionName("サンプル", nil)
	if got != "sanpuru" {
		t.Fatalf("suggestion = %q", got)
	}
}

func TestNameIssuesCoverEveryAccount(t *testing.T) {
	m := Default()
	m.PrimaryUser().Connections = append(m.PrimaryUser().Connections,
		Connection{Name: "日本語の接続", Protocol: "rdp"})
	if _, err := m.AddUser("second", "password-2", "plain"); err != nil {
		t.Fatal(err)
	}
	m.Users[1].Connections = []Connection{
		{Name: "正常", Protocol: "ssh"},
		{Name: "Server-2", Protocol: "ssh"},
	}
	issues := m.NameIssues()
	if len(issues) != 2 {
		t.Fatalf("issues = %+v, want 2", issues)
	}
	if issues[0].Username != "guacadmin" || issues[1].Username != "second" {
		t.Fatalf("issues must cover both accounts: %+v", issues)
	}
	if issues[1].ConnectionIndex != 0 || issues[1].Name != "正常" {
		t.Fatalf("second issue = %+v", issues[1])
	}
	if issues[1].Suggestion != "Connection" {
		t.Fatalf("suggestion = %q", issues[1].Suggestion)
	}
	if lines := m.NameIssueLines(); len(lines) != 2 {
		t.Fatalf("log lines = %d", len(lines))
	}
}

func TestMultiAccountRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "user-mapping.xml")
	m := Default()
	m.PrimaryUser().Connections = append(m.PrimaryUser().Connections,
		Connection{Name: "Office-PC", Protocol: "rdp"})
	second, err := m.AddUser("SecondUser", "second-pass", "sha256")
	if err != nil {
		t.Fatal(err)
	}
	second.Connections = []Connection{
		{Name: "Jump-Host", Protocol: "ssh"},
		{Name: "Lab-VNC", Protocol: "vnc"},
	}
	if err := m.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Users) != 2 || len(loaded.Users[0].Connections) != 2 || len(loaded.Users[1].Connections) != 2 {
		t.Fatalf("unexpected structure: %+v", loaded.Users)
	}
	if loaded.Users[1].Username != "SecondUser" || !loaded.Users[1].Verify("second-pass") {
		t.Fatal("second account did not survive the round trip")
	}
	if loaded.Users[1].Encoding != "sha256" {
		t.Fatalf("second account encoding = %q", loaded.Users[1].Encoding)
	}
	if loaded.Users[0].Verify("second-pass") {
		t.Fatal("password leaked between accounts")
	}
	if got := loaded.Users[1].Connections[1].Name; got != "Lab-VNC" {
		t.Fatalf("connection name = %q", got)
	}
}

func TestAddUserValidation(t *testing.T) {
	m := Default()
	if _, err := m.AddUser("", "password-1", "plain"); err == nil {
		t.Fatal("empty username must be rejected")
	}
	if _, err := m.AddUser("new", "", "plain"); err == nil {
		t.Fatal("empty password must be rejected")
	}
	if _, err := m.AddUser("GUACADMIN", "password-1", "plain"); err == nil {
		t.Fatal("duplicate username must be rejected")
	}
	if _, err := m.AddUser("new", "password-1", "plain"); err != nil {
		t.Fatal(err)
	}
	if len(m.Users) != 2 {
		t.Fatalf("users = %d", len(m.Users))
	}
}

func TestRenameUserKeepsConnectionsAndChecksDuplicates(t *testing.T) {
	m := Default()
	u := m.PrimaryUser()
	if _, err := m.AddUser("second", "password-2", "plain"); err != nil {
		t.Fatal(err)
	}
	if err := m.RenameUser(u, "second"); err == nil {
		t.Fatal("renaming onto an existing account must fail")
	}
	if err := m.RenameUser(u, "  "); err == nil {
		t.Fatal("empty username must fail")
	}
	before := len(u.Connections)
	if err := m.RenameUser(u, "Admin-2"); err != nil {
		t.Fatal(err)
	}
	if u.Username != "Admin-2" || len(u.Connections) != before {
		t.Fatalf("rename changed more than the name: %+v", u)
	}
}

func TestDeleteUserKeepsLastAccount(t *testing.T) {
	m := Default()
	if err := m.DeleteUser("guacadmin"); err == nil {
		t.Fatal("the last account must not be deletable")
	}
	if _, err := m.AddUser("second", "password-2", "plain"); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteUser("second"); err != nil {
		t.Fatal(err)
	}
	if len(m.Users) != 1 || m.Users[0].Username != "guacadmin" {
		t.Fatalf("unexpected users after delete: %+v", m.Users)
	}
	if err := m.DeleteUser("missing"); err == nil {
		t.Fatal("unknown account must be reported")
	}
}

func TestRenameConnection(t *testing.T) {
	u := Default().PrimaryUser()
	u.Connections = append(u.Connections, Connection{Name: "Second", Protocol: "ssh"})
	if err := u.RenameConnection(0, "Second"); err == nil {
		t.Fatal("duplicate connection name must be rejected")
	}
	if err := u.RenameConnection(0, "日本語"); err == nil {
		t.Fatal("non ASCII name must be rejected")
	}
	if err := u.RenameConnection(9, "Name"); err == nil {
		t.Fatal("missing connection must be reported")
	}
	if err := u.RenameConnection(0, "Renamed"); err != nil {
		t.Fatal(err)
	}
	if u.Connections[0].Name != "Renamed" || u.Connections[0].Get("hostname") != "192.168.1.10" {
		t.Fatalf("rename must only touch the name: %+v", u.Connections[0])
	}
}

func TestValidateRequiresHostname(t *testing.T) {
	c := Connection{Name: "x", Protocol: "rdp"}
	if err := c.Validate(); err == nil {
		t.Fatal("missing hostname must be rejected")
	}
	c.Set("hostname", "h")
	c.Set("port", "99999")
	if err := c.Validate(); err == nil {
		t.Fatal("invalid port must be rejected")
	}
}

func TestDefaultParamsPerProtocol(t *testing.T) {
	for _, p := range Protocols() {
		params := DefaultParams(p)
		if len(params) == 0 {
			t.Fatalf("no defaults for %s", p)
		}
		found := false
		for _, item := range params {
			if item.Name == "hostname" {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s defaults must include hostname", p)
		}
		if DefaultPort(p) == "" {
			t.Fatalf("no default port for %s", p)
		}
	}
}

func TestRenderProperties(t *testing.T) {
	out := RenderProperties(PropertiesOptions{GuacdHostname: "127.0.0.1", GuacdPort: 34822})
	for _, needle := range []string{"guacd-hostname: 127.0.0.1", "guacd-port: 34822", "guacd-ssl: false"} {
		if !strings.Contains(out, needle) {
			t.Fatalf("missing %q in:\n%s", needle, out)
		}
	}
}

func TestWritePropertiesIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "guacamole.properties")
	opts := PropertiesOptions{GuacdPort: 34822}
	changed, err := WriteProperties(path, opts)
	if err != nil || !changed {
		t.Fatalf("first write: changed=%v err=%v", changed, err)
	}
	changed, err = WriteProperties(path, opts)
	if err != nil || changed {
		t.Fatalf("second write must be a no-op: changed=%v err=%v", changed, err)
	}
}
