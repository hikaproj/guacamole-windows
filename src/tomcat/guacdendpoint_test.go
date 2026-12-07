package tomcat

import (
	"strings"
	"testing"

	"guacwin/src/config"
	"guacwin/src/guacxml"
)

// TestSyncGuacdEndpointFollowsTheMode is the regression test for a mode change
// leaving Guacamole dialling the old address (127.0.0.1 with a host forward that
// no longer exists, or the previous LAN address).
func TestSyncGuacdEndpointFollowsTheMode(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if _, err := guacxml.WriteProperties(cfg.PropertiesPath(), guacxml.PropertiesOptions{
		GuacdHostname: "127.0.0.1",
		GuacdPort:     cfg.VM.GuacdPort,
	}); err != nil {
		t.Fatal(err)
	}
	changed, warning := SyncGuacdEndpoint(cfg, "192.168.1.50", 4822)
	if !changed || warning != "" {
		t.Fatalf("changed=%v warning=%q", changed, warning)
	}
	props, err := guacxml.LoadProperties(cfg.PropertiesPath())
	if err != nil {
		t.Fatal(err)
	}
	if props.Value("guacd-hostname") != "192.168.1.50" || props.Value("guacd-port") != "4822" {
		t.Fatalf("props = %q / %q", props.Value("guacd-hostname"), props.Value("guacd-port"))
	}
	// A second run changes nothing.
	if changed, _ := SyncGuacdEndpoint(cfg, "192.168.1.50", 4822); changed {
		t.Fatal("a matching endpoint must not be rewritten")
	}
}

// TestSyncGuacdEndpointLeavesAnExternalGuacdAlone covers the deliberate case: a
// properties file that names another machine is the user's choice.
func TestSyncGuacdEndpointLeavesAnExternalGuacdAlone(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if _, err := guacxml.WriteProperties(cfg.PropertiesPath(), guacxml.PropertiesOptions{
		GuacdHostname: "guacd.example.internal",
		GuacdPort:     4822,
	}); err != nil {
		t.Fatal(err)
	}
	changed, warning := SyncGuacdEndpoint(cfg, "192.168.1.50", 4822)
	if changed {
		t.Fatal("an external guacd must not be overwritten")
	}
	if !strings.Contains(warning, "guacd.example.internal") {
		t.Fatalf("warning should name the configured host: %q", warning)
	}
}
