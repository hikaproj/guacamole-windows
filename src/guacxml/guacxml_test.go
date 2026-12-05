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
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "user-mapping.xml")

	m := Default()
	conn := Connection{Name: "本番サーバー", Protocol: "ssh"}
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
