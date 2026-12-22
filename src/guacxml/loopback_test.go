package guacxml

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsLoopbackHost(t *testing.T) {
	yes := []string{"127.0.0.1", "127.1.2.3", "localhost", "LOCALHOST", "::1", "[::1]", "0:0:0:0:0:0:0:1"}
	no := []string{"10.0.2.2", "192.168.1.10", "10.0.0.5", "example.local", "", "172.16.0.9", "169.254.10.1"}
	for _, host := range yes {
		if !IsLoopbackHost(host) {
			t.Fatalf("%q must be recognised as loopback", host)
		}
	}
	for _, host := range no {
		if IsLoopbackHost(host) {
			t.Fatalf("%q must not be treated as loopback", host)
		}
	}
}

func TestRewriteLoopbackHostOnlyTouchesTheLocalMachine(t *testing.T) {
	m := Default()
	user := m.PrimaryUser()
	user.Connections = []Connection{
		{Name: "local", Protocol: "rdp", Params: []Param{{Name: "hostname", Value: "127.0.0.1"}}},
		{Name: "lan", Protocol: "rdp", Params: []Param{{Name: "hostname", Value: "192.168.1.20"}}},
		{Name: "named", Protocol: "ssh", Params: []Param{{Name: "hostname", Value: "desktop.lan"}}},
		{Name: "alias", Protocol: "vnc", Params: []Param{{Name: "hostname", Value: "10.0.2.2"}}},
	}
	if !m.PrimaryUser().Connections[0].RewriteLoopbackHost() {
		t.Fatal("127.0.0.1 must be rewritten")
	}
	if got := m.PrimaryUser().Connections[0].Get("hostname"); got != GuestHostAlias {
		t.Fatalf("hostname = %q, want %q", got, GuestHostAlias)
	}
	for i := 1; i < 4; i++ {
		if m.PrimaryUser().Connections[i].RewriteLoopbackHost() {
			t.Fatalf("connection %q must not be rewritten", m.PrimaryUser().Connections[i].Name)
		}
	}
}

func TestRewriteLoopbackHostsReportsWhatChanged(t *testing.T) {
	m := Default()
	user := m.PrimaryUser()
	user.Connections = []Connection{
		{Name: "a", Protocol: "rdp", Params: []Param{{Name: "hostname", Value: "localhost"}}},
		{Name: "b", Protocol: "ssh", Params: []Param{{Name: "hostname", Value: "192.168.0.10"}}},
	}
	uses := m.LoopbackConnections()
	if len(uses) != 1 || uses[0].Connection != "a" {
		t.Fatalf("LoopbackConnections = %+v", uses)
	}
	changed := m.RewriteLoopbackHosts()
	if len(changed) != 1 {
		t.Fatalf("RewriteLoopbackHosts = %v", changed)
	}
	if again := m.RewriteLoopbackHosts(); len(again) != 0 {
		t.Fatalf("a second run must change nothing, got %v", again)
	}
}

func TestRewriteLoopbackHostSurvivesSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "user-mapping.xml")
	m := Default()
	m.PrimaryUser().Connections = []Connection{
		{Name: "desk", Protocol: "rdp", Params: []Param{{Name: "hostname", Value: "127.0.0.1"}, {Name: "port", Value: "3389"}}},
	}
	m.RewriteLoopbackHosts()
	if err := m.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.PrimaryUser().Connections[0].Get("hostname"); got != GuestHostAlias {
		t.Fatalf("loaded hostname = %q", got)
	}
	if _, err := os.Stat(path + ".bak"); err != nil {
		// Save may or may not keep a backup; a missing one is not a failure.
		_ = err
	}
}
