package guacxml

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPropertiesPreserveCommentsAndUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "guacamole.properties")
	original := "# hand written note\nguacd-hostname: 127.0.0.1\nguacd-port: 4822\ncustom-extension: keep-me\n\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := LoadProperties(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Value("guacd-port"); got != "4822" {
		t.Fatalf("value = %q", got)
	}
	p.Set("guacd-port", "34822")
	p.Set("log-level", "debug")
	p.Set("custom-extension", "")
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, needle := range []string{"# hand written note", "guacd-port: 34822", "log-level: debug"} {
		if !strings.Contains(text, needle) {
			t.Fatalf("missing %q in:\n%s", needle, text)
		}
	}
	if strings.Contains(text, "custom-extension") {
		t.Fatalf("removed property must disappear:\n%s", text)
	}
}

func TestPropertiesValueFallsBackToDefault(t *testing.T) {
	p := &Properties{values: map[string]string{}}
	if got := p.Value("api-session-timeout"); got != "60" {
		t.Fatalf("default = %q, want 60", got)
	}
	if got := p.Value("guacd-port"); got != "34822" {
		t.Fatalf("default = %q, want 34822", got)
	}
}

func TestCatalogCoversAllProtocols(t *testing.T) {
	want := map[string]bool{"rdp": false, "vnc": false, "ssh": false, "telnet": false, "kubernetes": false}
	for _, p := range Catalog() {
		if _, ok := want[p.ID]; !ok {
			t.Fatalf("unexpected protocol %q", p.ID)
		}
		want[p.ID] = true
		seen := map[string]bool{}
		for _, f := range Fields(p.ID) {
			if seen[f.Name] {
				t.Fatalf("%s lists %q twice", p.ID, f.Name)
			}
			seen[f.Name] = true
			if f.Label == "" || f.Description == "" {
				t.Fatalf("%s/%s lacks a Japanese label or description", p.ID, f.Name)
			}
		}
	}
	for id, found := range want {
		if !found {
			t.Fatalf("missing protocol %q", id)
		}
	}
}
