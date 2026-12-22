package supervisor

import (
	"net"
	"os"
	"strings"
	"testing"

	"guacwin/src/config"
	"guacwin/src/guacxml"
	"guacwin/src/logbus"
)

// debugTestSupervisor returns a supervisor over an empty data directory.
func debugTestSupervisor(t *testing.T) (*Supervisor, *config.Config) {
	t.Helper()
	root := t.TempDir()
	cfg := config.Default(root)
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	m := guacxml.Default()
	m.Users[0].Connections = append(m.Users[0].Connections, guacxml.Connection{
		Name: "desktop", Protocol: "rdp",
		Params: []guacxml.Param{{Name: "hostname", Value: "10.0.2.2"}, {Name: "port", Value: "3389"}},
	})
	if err := m.Save(cfg.UserMappingPath()); err != nil {
		t.Fatal(err)
	}
	return New(cfg, logbus.New(32)), cfg
}

// TestDebugConnectionIsAddedAndRemoved covers the Guacamole side of the
// temporary SSH: the entry points at the guest itself (127.0.0.1, because guacd
// runs inside the appliance), it is named in ASCII, and removing it must leave
// the user's own connections alone.
func TestDebugConnectionIsAddedAndRemoved(t *testing.T) {
	sup, cfg := debugTestSupervisor(t)

	name, err := sup.addDebugConnection("s3cretpass", 22)
	if err != nil {
		t.Fatalf("addDebugConnection: %v", err)
	}
	if name != debugConnectionName {
		t.Fatalf("name = %q", name)
	}
	m, err := guacxml.Load(cfg.UserMappingPath())
	if err != nil {
		t.Fatal(err)
	}
	var found *guacxml.Connection
	for i := range m.Users[0].Connections {
		if m.Users[0].Connections[i].Name == name {
			found = &m.Users[0].Connections[i]
		}
	}
	if found == nil {
		t.Fatal("the debug connection was not written")
	}
	if found.Protocol != "ssh" {
		t.Fatalf("protocol = %q", found.Protocol)
	}
	if got := found.Get("hostname"); got != "127.0.0.1" {
		t.Fatalf("hostname = %q, want the guest itself", got)
	}
	if got := found.Get("port"); got != "22" {
		t.Fatalf("port = %q", got)
	}
	if got := found.Get("password"); got != "s3cretpass" {
		t.Fatalf("password = %q", got)
	}
	if got := found.Get("username"); got != "root" {
		t.Fatalf("username = %q", got)
	}

	if err := sup.removeDebugConnection(); err != nil {
		t.Fatalf("removeDebugConnection: %v", err)
	}
	m, err = guacxml.Load(cfg.UserMappingPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range m.Users[0].Connections {
		if strings.HasPrefix(c.Name, debugConnectionName) {
			t.Fatalf("the debug connection is still there: %q", c.Name)
		}
	}
	keptDesktop := false
	for _, c := range m.Users[0].Connections {
		if c.Name == "desktop" && c.Get("hostname") == "10.0.2.2" {
			keptDesktop = true
		}
	}
	if !keptDesktop {
		t.Fatalf("the user's own connection was removed: %+v", m.Users[0].Connections)
	}
}

// TestDebugConnectionNameDoesNotCollide keeps a user connection with the same
// name intact.
func TestDebugConnectionNameDoesNotCollide(t *testing.T) {
	sup, cfg := debugTestSupervisor(t)
	m, _ := guacxml.Load(cfg.UserMappingPath())
	m.Users[0].Connections = append(m.Users[0].Connections, guacxml.Connection{
		Name: debugConnectionName, Protocol: "ssh",
		Params: []guacxml.Param{{Name: "hostname", Value: "192.168.1.5"}},
	})
	if err := m.Save(cfg.UserMappingPath()); err != nil {
		t.Fatal(err)
	}
	name, err := sup.addDebugConnection("pw", 22)
	if err != nil {
		t.Fatal(err)
	}
	if name == debugConnectionName {
		t.Fatalf("name %q was reused", name)
	}
	// The user's own connection must survive the cleanup.
	if err := sup.removeDebugConnection(); err != nil {
		t.Fatal(err)
	}
	m, _ = guacxml.Load(cfg.UserMappingPath())
	kept := 0
	for _, c := range m.Users[0].Connections {
		if c.Name == debugConnectionName && c.Get("hostname") == "192.168.1.5" {
			kept++
		}
	}
	if kept != 1 {
		t.Fatalf("the user's own connection was removed: %+v", m.Users[0].Connections)
	}
}

// TestDebugSSHStatusDefaultsToOff makes sure a fresh process never reports an
// active SSH server and never exposes a password.
func TestDebugSSHStatusDefaultsToOff(t *testing.T) {
	sup, _ := debugTestSupervisor(t)
	st := sup.DebugSSHStatus()
	if st.Active || st.Password != "" {
		t.Fatalf("debug SSH must start off: %+v", st)
	}
	if st.User != "root" || st.Host != "127.0.0.1" {
		t.Fatalf("unexpected defaults: %+v", st)
	}
}

// TestEnableDebugSSHNeedsTheAppliance keeps the toggle honest when QEMU is not
// running.
func TestEnableDebugSSHNeedsTheAppliance(t *testing.T) {
	sup, _ := debugTestSupervisor(t)
	if _, err := sup.EnableDebugSSH(0, ""); err == nil {
		t.Fatal("enabling the debug SSH without a running appliance must fail")
	}
	if _, err := sup.NetworkReport(t.Context()); err == nil {
		t.Fatal("the network report without a running appliance must fail")
	}
	if st := sup.DebugSSHStatus(); st.Active {
		t.Fatalf("state changed after a failed enable: %+v", st)
	}
	if _, err := os.Stat(sup.cfg.UserMappingPath()); err != nil {
		t.Fatalf("user-mapping.xml disappeared: %v", err)
	}
}

// TestEnsureDebugPortsMovesBusyPorts keeps QEMU starting when another program
// already listens on the debug SSH or control channel port: QEMU exits when a
// chardev cannot bind, which would take the whole stack down.
func TestEnsureDebugPortsMovesBusyPorts(t *testing.T) {
	sup, cfg := debugTestSupervisor(t)

	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	busyPort := busy.Addr().(*net.TCPAddr).Port
	cfg.VM.ControlPort = busyPort
	cfg.VM.SSHPort = busyPort

	sup.ensureDebugPorts()

	if cfg.VM.ControlPort == busyPort {
		t.Fatalf("the control port %d is in use and was not moved", busyPort)
	}
	if cfg.VM.SSHPort == busyPort {
		t.Fatalf("the SSH port %d is in use and was not moved", busyPort)
	}
	if !portBindable(cfg.VM.ControlPort) || !portBindable(cfg.VM.SSHPort) {
		t.Fatalf("the replacement ports are not bindable: %d / %d", cfg.VM.ControlPort, cfg.VM.SSHPort)
	}
	if cfg.VM.ControlPort == cfg.VM.SSHPort {
		t.Fatalf("both features ended up on port %d", cfg.VM.ControlPort)
	}
}
