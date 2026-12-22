package config

import (
	"os"
	"testing"

	"guacwin/src/session"
)

func TestSessionStoreStartsFromProperties(t *testing.T) {
	root := t.TempDir()
	cfg := Default(root)
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.GuacamoleHome(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.PropertiesPath(),
		[]byte("# 手書きのメモ\napi-session-timeout: 25\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := cfg.SessionStore()
	if err != nil {
		t.Fatal(err)
	}
	if store.Standard.Minutes != 25 {
		t.Fatalf("standard = %+v, want the value from guacamole.properties", store.Standard)
	}
}

func TestSaveSessionStoreWritesServerTimeout(t *testing.T) {
	root := t.TempDir()
	cfg := Default(root)
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.GuacamoleHome(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.PropertiesPath(),
		[]byte("# 残すコメント\nguacd-hostname: 127.0.0.1\napi-session-timeout: 60\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := cfg.SessionStore()
	if err != nil {
		t.Fatal(err)
	}
	store.Standard = session.Rule{Mode: session.ModeMinutes, Minutes: 30}
	store.SetUser("alice", session.Rule{Mode: session.ModeMinutes, Minutes: 240})
	if err := cfg.SaveSessionStore(store); err != nil {
		t.Fatal(err)
	}

	props, err := os.ReadFile(cfg.PropertiesPath())
	if err != nil {
		t.Fatal(err)
	}
	if !contains(string(props), "api-session-timeout: 240") {
		t.Fatalf("api-session-timeout must be raised to the longest rule:\n%s", props)
	}
	if !contains(string(props), "# 残すコメント") || !contains(string(props), "guacd-hostname: 127.0.0.1") {
		t.Fatalf("the rest of the file must survive:\n%s", props)
	}

	loaded, err := cfg.SessionStore()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Standard.Minutes != 30 || loaded.Users["alice"].Minutes != 240 {
		t.Fatalf("reloaded = %+v", loaded)
	}
}

func TestSessionGatewayPortsStayNextToThePublicPort(t *testing.T) {
	cfg := Default(t.TempDir())
	cfg.Tomcat.Port = 38080
	if got := cfg.InternalTomcatPort(); got != 39080 {
		t.Fatalf("InternalTomcatPort = %d", got)
	}
	if got := cfg.SessionGatewayListen(); got != "127.0.0.1:38080" {
		t.Fatalf("SessionGatewayListen = %q", got)
	}
	if got := cfg.SessionGatewayTarget().String(); got != "http://127.0.0.1:39080" {
		t.Fatalf("SessionGatewayTarget = %q", got)
	}
	cfg.SetTomcatHTTPPort(39080)
	if got := cfg.TomcatHTTPPort(); got != 39080 {
		t.Fatalf("TomcatHTTPPort = %d", got)
	}
	cfg.SetTomcatHTTPPort(0)
	if got := cfg.TomcatHTTPPort(); got != 38080 {
		t.Fatalf("TomcatHTTPPort after reset = %d", got)
	}
}

func contains(haystack, needle string) bool {
	if len(needle) == 0 {
		return true
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
