package vm

import (
	"strings"
	"testing"

	"guacwin/src/config"
)

// TestArgsNATForwardsHostPorts keeps the default mode working: the host forward
// is what the Windows side connects to, and both the guacd and the temporary SSH
// port must be published on loopback only.
func TestArgsNATForwardsHostPorts(t *testing.T) {
	cfg := config.Default(t.TempDir())
	args := strings.Join(Args(cfg, "tcg"), " ")
	for _, want := range []string{
		"user,id=net0,restrict=off",
		"hostfwd=tcp:127.0.0.1:34822-:4822",
		"hostfwd=tcp:127.0.0.1:34823-:22",
		"virtio-net-pci,netdev=net0",
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("NAT args missing %q: %s", want, args)
		}
	}
	if strings.Contains(args, "tap,") {
		t.Fatalf("NAT mode must not use a TAP adapter: %s", args)
	}
	if strings.Contains(args, "guacwin.net=") {
		t.Fatalf("NAT mode must not pass a network mode to the guest: %s", args)
	}
}

// TestArgsBridgedStaticConfiguresTAPAndGuestAddress covers the single IP mode:
// a TAP backend, the adapter name, the MAC and the address handed to the guest
// through the kernel command line.
func TestArgsBridgedStaticConfiguresTAPAndGuestAddress(t *testing.T) {
	cfg := config.Default(t.TempDir())
	cfg.VM.NetworkMode = config.NetworkBridged
	cfg.VM.TapAdapter = "GuacWin TAP"
	cfg.VM.IPMode = config.IPModeStatic
	cfg.VM.IPAddress = "192.168.1.50"
	cfg.VM.PrefixLength = 24
	cfg.VM.Gateway = "192.168.1.1"
	cfg.VM.DNS = "192.168.1.1, 8.8.8.8"
	cfg.VM.MacAddress = "52:54:00:AA:BB:CC"
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	args := strings.Join(Args(cfg, "tcg"), " ")
	for _, want := range []string{
		"tap,id=net0,ifname=GuacWin TAP,script=no,downscript=no",
		"mac=52:54:00:AA:BB:CC",
		"guacwin.net=static",
		"guacwin.ip=192.168.1.50",
		"guacwin.prefix=24",
		"guacwin.gw=192.168.1.1",
		"guacwin.dns=192.168.1.1,8.8.8.8",
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("bridged args missing %q: %s", want, args)
		}
	}
	if strings.Contains(args, "hostfwd") {
		t.Fatalf("bridged mode must not forward host ports: %s", args)
	}
}

// TestArgsBridgedDHCPTellsTheGuestToAsk covers DHCP mode: no address on the
// command line, just the instruction.
func TestArgsBridgedDHCPTellsTheGuestToAsk(t *testing.T) {
	cfg := config.Default(t.TempDir())
	cfg.VM.NetworkMode = config.NetworkBridged
	cfg.VM.TapAdapter = "Ethernet 3"
	cfg.VM.IPMode = config.IPModeDHCP
	args := strings.Join(Args(cfg, "tcg"), " ")
	if !strings.Contains(args, "guacwin.net=dhcp") {
		t.Fatalf("DHCP mode must tell the guest to ask for a lease: %s", args)
	}
	if strings.Contains(args, "guacwin.ip=") {
		t.Fatalf("DHCP mode must not pass a static address: %s", args)
	}
	if !strings.Contains(args, "mac="+DefaultMac) {
		t.Fatalf("bridged mode must use the default MAC: %s", args)
	}
}

// TestArgsBridgedEscapesACommaInTheAdapterName covers a Windows connection name
// that itself contains a comma: -netdev separates its values with commas, so an
// unescaped comma would cut the adapter name in half and QEMU would never find
// it. QEMU's option parser reads a doubled comma as a literal one.
func TestArgsBridgedEscapesACommaInTheAdapterName(t *testing.T) {
	cfg := config.Default(t.TempDir())
	cfg.VM.NetworkMode = config.NetworkBridged
	cfg.VM.TapAdapter = "TAP, LAN"
	cfg.VM.IPMode = config.IPModeDHCP
	args := strings.Join(Args(cfg, "tcg"), " ")
	if !strings.Contains(args, "ifname=TAP,, LAN") {
		t.Fatalf("a comma in the adapter name must be doubled for QEMU: %s", args)
	}
}
