package supervisor

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"guacwin/src/config"
	"guacwin/src/logbus"
	"guacwin/src/platform"
)

// TestParseNetReportReadsEveryMode covers the three ways the appliance can get
// its address. The report is what the guest prints, so the test uses the exact
// `ip -o addr` / `ip route` / resolv.conf shapes.
func TestParseNetReportRunsEveryMode(t *testing.T) {
	nat := strings.Join([]string{
		"NET-BEGIN",
		"iface=eth0",
		"2: eth0    inet 10.0.2.15/24 scope global eth0\\       valid_lft forever preferred_lft forever",
		"2: eth0    inet6 fec0::5054:ff:fe12:3456/64 scope site dynamic flags 100\\       valid_lft 86387sec preferred_lft 14387sec",
		"2: eth0    inet6 fe80::5054:ff:fe12:3456/64 scope link\\       valid_lft forever preferred_lft forever",
		"1: lo    inet 127.0.0.1/8 scope host lo\\       valid_lft forever preferred_lft forever",
		"1: lo    inet6 ::1/128 scope host",
		"route:",
		"default via 10.0.2.2 dev eth0 ",
		"10.0.2.0/24 dev eth0 scope link  src 10.0.2.15",
		"dns:",
		"nameserver 10.0.2.3",
		"mode=nat",
		"plugins=rdp,ssh,vnc",
		"ssh=off",
		"NET-END",
	}, "\n")
	st := parseNetReport(nat)
	if st.Address != "10.0.2.15" || st.Prefix != 24 {
		t.Fatalf("NAT address = %q/%d", st.Address, st.Prefix)
	}
	if st.Gateway != "10.0.2.2" {
		t.Fatalf("NAT gateway = %q", st.Gateway)
	}
	if len(st.DNS) != 1 || st.DNS[0] != "10.0.2.3" {
		t.Fatalf("NAT DNS = %v", st.DNS)
	}
	if st.Mode != "nat" || st.Interface != "eth0" || st.SSH {
		t.Fatalf("NAT report fields = %+v", st)
	}

	dhcp := strings.Join([]string{
		"iface=ens3",
		"2: ens3    inet 192.168.1.77/24 brd 192.168.1.255 scope global dynamic ens3",
		"1: lo    inet 127.0.0.1/8 scope host lo",
		"route:",
		"default via 192.168.1.1 dev ens3 metric 202",
		"dns:",
		"nameserver 192.168.1.1",
		"nameserver 8.8.8.8",
		"mode=dhcp",
		"ssh=on",
		"NET-END",
	}, "\n")
	st = parseNetReport(dhcp)
	if st.Address != "192.168.1.77" || st.Prefix != 24 {
		t.Fatalf("DHCP address = %q/%d", st.Address, st.Prefix)
	}
	if st.Gateway != "192.168.1.1" {
		t.Fatalf("DHCP gateway = %q", st.Gateway)
	}
	if strings.Join(st.DNS, ",") != "192.168.1.1,8.8.8.8" {
		t.Fatalf("DHCP DNS = %v", st.DNS)
	}
	if !st.SSH {
		t.Fatal("ssh=on must be read")
	}

	static := strings.Join([]string{
		"iface=eth0",
		"2: eth0    inet 192.168.10.50/24 brd 192.168.10.255 scope global eth0",
		"route:",
		"default via 192.168.10.1 dev eth0",
		"dns:",
		"nameserver 192.168.10.1",
		"mode=static",
	}, "\n")
	st = parseNetReport(static)
	if st.Address != "192.168.10.50" || st.Prefix != 24 || st.Mode != "static" {
		t.Fatalf("static report = %+v", st)
	}

	// Nothing but loopback must never be mistaken for the appliance address,
	// and a link-local address is not a LAN address either.
	empty := parseNetReport("iface=eth0\n1: lo    inet 127.0.0.1/8 scope host lo\n2: eth0    inet 169.254.10.20/16 scope link eth0\n")
	if empty.Address != "" {
		t.Fatalf("loopback/link-local became the address: %q", empty.Address)
	}
}

// TestNetworkStateDrivesEndpoints is the regression test for the user's report:
// in bridged mode the SSH guidance and the guacd endpoint must use the address
// the appliance holds now, not the value typed into the settings.
func TestNetworkStateDrivesEndpoints(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	cfg.VM.NetworkMode = config.NetworkBridged
	cfg.VM.TapAdapter = "GuacWin TAP"
	cfg.VM.IPMode = config.IPModeStatic
	cfg.VM.IPAddress = "192.168.1.50"
	cfg.VM.PrefixLength = 24
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	bus := logbus.New(32)
	sup := New(cfg, bus)

	// Before the guest answers, the configured value is the fallback.
	if got := sup.GuacdEndpoint(); got != "192.168.1.50:4822" {
		t.Fatalf("fallback endpoint = %q", got)
	}
	if host, port := sup.SSHEndpoint(); host != "192.168.1.50" || port != 22 {
		t.Fatalf("fallback SSH endpoint = %s:%d", host, port)
	}

	// The guest reports another address (the router gave it one, or the saved
	// value was stale). Everything must follow the guest.
	report := "iface=eth0\n2: eth0    inet 192.168.1.77/24 brd 192.168.1.255 scope global eth0\nroute:\ndefault via 192.168.1.1 dev eth0\ndns:\nnameserver 192.168.1.1\nmode=static"
	sup.netMu.Lock()
	sup.netState = parseNetReport(report)
	sup.netState.Source = "guest"
	sup.netState.Updated = time.Now()
	sup.netMu.Unlock()

	if got := sup.GuacdEndpoint(); got != "192.168.1.77:4822" {
		t.Fatalf("endpoint with a live address = %q", got)
	}
	if host, port := sup.SSHEndpoint(); host != "192.168.1.77" || port != 22 {
		t.Fatalf("SSH endpoint with a live address = %s:%d", host, port)
	}
	if got := sup.SSHEndpointString(); got != "192.168.1.77:22" {
		t.Fatalf("SSH endpoint string = %q", got)
	}
	if got := sup.GuestAddress(); got != "192.168.1.77" {
		t.Fatalf("GuestAddress = %q", got)
	}
	if st := sup.NetworkState(); st.Gateway != "192.168.1.1" || st.DNSList() != "192.168.1.1" {
		t.Fatalf("NetworkState = %+v", st)
	}
	if st := sup.Status().Network; st.Address != "192.168.1.77" {
		t.Fatalf("status must carry the live address, got %+v", st)
	}
}

// TestNetworkStateShowsNATAddress keeps the internal 10.0.2.15 visible: the
// user asked for the VM's current IP on every page, and in NAT mode that is the
// address the guest holds even though this PC reaches guacd on loopback.
func TestNetworkStateShowsNATAddress(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	bus := logbus.New(16)
	sup := New(cfg, bus)

	report := "iface=eth0\n2: eth0    inet 10.0.2.15/24 brd 10.0.2.255 scope global eth0\nroute:\ndefault via 10.0.2.2 dev eth0\ndns:\nnameserver 10.0.2.3\nmode=nat"
	sup.netMu.Lock()
	sup.netState = parseNetReport(report)
	sup.netState.Updated = time.Now()
	sup.netMu.Unlock()

	if got := sup.GuestAddress(); got != "10.0.2.15" {
		t.Fatalf("NAT guest address = %q", got)
	}
	if got := sup.GuacdEndpoint(); got != "127.0.0.1:34822" {
		t.Fatalf("NAT guacd endpoint = %q", got)
	}
	if host, port := sup.SSHEndpoint(); host != "127.0.0.1" || port != 34823 {
		t.Fatalf("NAT SSH endpoint = %s:%d", host, port)
	}
}

// TestRefreshNetworkStateReadsTheControlChannel drives the real query path
// against a fake appliance: one line in, one NET block out.
func TestRefreshNetworkStateReadsTheControlChannel(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 256)
		n, _ := conn.Read(buf)
		line := strings.TrimSpace(string(buf[:n]))
		if !strings.HasSuffix(line, "NET") {
			return
		}
		fmt.Fprint(conn, "NET-BEGIN\niface=eth0\n2: eth0    inet 192.168.5.44/24 brd 192.168.5.255 scope global eth0\nroute:\ndefault via 192.168.5.1 dev eth0\ndns:\nnameserver 192.168.5.1\nmode=dhcp\nssh=off\nNET-END\n")
		time.Sleep(200 * time.Millisecond)
	}()

	port := ln.Addr().(*net.TCPAddr).Port
	root := t.TempDir()
	cfg := config.Default(root)
	cfg.VM.ControlPort = port
	bus := logbus.New(64)
	sup := New(cfg, bus)
	// The supervisor only uses the appliance when the VM is enabled and the
	// guacd component is running; the control channel is a TCP socket, so the
	// fake is enough for this path.
	cfg.VM.Enabled = true
	sup.guacd.state = Running
	sup.guacd.proc = &platform.Process{}

	st := sup.RefreshNetworkState(3 * time.Second)
	if st.Address != "192.168.5.44" || st.Prefix != 24 {
		t.Fatalf("refreshed address = %q/%d", st.Address, st.Prefix)
	}
	if st.Gateway != "192.168.5.1" || st.DNSList() != "192.168.5.1" || st.Mode != "dhcp" {
		t.Fatalf("refreshed state = %+v", st)
	}
	if st.Source != "guest" {
		t.Fatalf("source = %q, want guest", st.Source)
	}
}

// TestRefreshNetworkStateKeepsValuesOnFailure keeps the page from going blank
// when one query times out.
func TestRefreshNetworkStateKeepsValuesOnFailure(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	cfg.VM.Enabled = true
	cfg.VM.ControlPort = 1 // nothing listens there
	bus := logbus.New(16)
	sup := New(cfg, bus)
	sup.guacd.state = Running
	sup.guacd.proc = &platform.Process{}
	sup.netMu.Lock()
	sup.netState = NetworkState{Address: "192.168.1.77", Prefix: 24, Gateway: "192.168.1.1", Updated: time.Now()}
	sup.netMu.Unlock()

	st := sup.RefreshNetworkState(time.Second)
	if st.Address != "192.168.1.77" || st.Gateway != "192.168.1.1" {
		t.Fatalf("a failed refresh must keep the last values, got %+v", st)
	}
	if st.Error == "" {
		t.Fatal("the failure should be reported in Error")
	}
}
