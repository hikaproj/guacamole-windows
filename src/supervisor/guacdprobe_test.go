package supervisor

import (
	"net"
	"strings"
	"testing"
	"time"

	"guacwin/src/config"
	"guacwin/src/logbus"
)

// fakeGuacd answers the handshake the way the real guacd does. reply == ""
// keeps the connection open without saying anything, which is exactly how QEMU's
// host forward behaves before the guest runs guacd.
func fakeGuacd(t *testing.T, reply string, closeAtOnce bool) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 64)
				_, _ = c.Read(buf)
				if reply != "" {
					_, _ = c.Write([]byte(reply))
				}
				if closeAtOnce {
					return
				}
				// Hold the connection open like a real server does.
				time.Sleep(2 * time.Second)
			}(conn)
		}
	}()
	return ln.Addr().String()
}

// TestProbeGuacdNeedsARealGuacamoleAnswer is the regression test for the
// "still cannot connect" report: a TCP connection that QEMU's forward accepts
// while the guest is not running guacd must NOT count as guacd answering.
func TestProbeGuacdNeedsARealGuacamoleAnswer(t *testing.T) {
	if err := probeGuacd(fakeGuacd(t, "4.args,5.host;", false), "ssh", 2*time.Second); err != nil {
		t.Fatalf("a guacd handshake reply must pass: %v", err)
	}
	if err := probeGuacd(fakeGuacd(t, "5.error,10.unsupported;", false), "ssh", time.Second); err != nil {
		t.Fatalf("an error instruction is still guacd answering: %v", err)
	}
	silent := fakeGuacd(t, "", false)
	start := time.Now()
	err := probeGuacd(silent, "ssh", time.Second)
	if err == nil {
		t.Fatal("a silent connection (QEMU host forward with no guacd) must fail")
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("the probe must give up on its own, took %v", time.Since(start))
	}
	if !strings.Contains(err.Error(), "guacd") {
		t.Fatalf("error should mention guacd: %v", err)
	}
	if err := probeGuacd(fakeGuacd(t, "HTTP/1.1 400 Bad Request\r\n", false), "ssh", time.Second); err == nil {
		t.Fatal("a program that is not guacd must be reported")
	}
}

// TestWaitGuacdFailsWhenTheProcessDies keeps the start sequence from waiting
// five minutes on a QEMU that already exited.
func TestWaitGuacdFailsWhenTheProcessDies(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	bus := logbus.New(16)
	sup := New(cfg, bus)
	err := sup.waitGuacd("127.0.0.1:1", 5*time.Second, nil)
	if err == nil {
		t.Fatal("nothing listens on port 1; the wait must fail")
	}
	if !strings.Contains(err.Error(), "guacd") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestFirstIPv4ReadsTheNetworkReport covers the DHCP discovery of the appliance
// address.
func TestFirstIPv4ReadsTheNetworkReport(t *testing.T) {
	report := strings.Join([]string{
		"iface=eth0",
		"2: eth0    inet 192.168.1.77/24 brd 192.168.1.255 scope global eth0",
		"1: lo    inet 127.0.0.1/8 scope host lo",
		"route:",
		"default via 192.168.1.1 dev eth0",
		"dns:",
		"nameserver 192.168.1.1",
		"mode=dhcp",
	}, "\n")
	if got := firstIPv4(report); got != "192.168.1.77" {
		t.Fatalf("firstIPv4 = %q", got)
	}
	// A report where only loopback has an address must not be mistaken for the
	// appliance address.
	loopOnly := "1: lo    inet 127.0.0.1/8 scope host lo\nmode=dhcp"
	if got := firstIPv4(loopOnly); got != "" {
		t.Fatalf("loopback must be ignored, got %q", got)
	}
}

// TestGuacdEndpointFollowsTheNetworkMode keeps the address Guacamole dials in
// step with the configured mode.
func TestGuacdEndpointFollowsTheNetworkMode(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default(root)
	bus := logbus.New(16)
	sup := New(cfg, bus)

	if got := sup.GuacdEndpoint(); got != "127.0.0.1:34822" {
		t.Fatalf("NAT endpoint = %q", got)
	}
	if host, port := sup.SSHEndpoint(); host != "127.0.0.1" || port != 34823 {
		t.Fatalf("NAT SSH endpoint = %s:%d", host, port)
	}

	cfg.VM.NetworkMode = config.NetworkBridged
	cfg.VM.TapAdapter = "GuacWin TAP"
	cfg.VM.IPMode = config.IPModeStatic
	cfg.VM.IPAddress = "192.168.1.50"
	cfg.VM.PrefixLength = 24
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := sup.GuacdEndpoint(); got != "192.168.1.50:4822" {
		t.Fatalf("bridged endpoint = %q", got)
	}
	if host, port := sup.SSHEndpoint(); host != "192.168.1.50" || port != 22 {
		t.Fatalf("bridged SSH endpoint = %s:%d", host, port)
	}
	if got := sup.GuestAddress(); got != "192.168.1.50" {
		t.Fatalf("guest address = %q", got)
	}
}
