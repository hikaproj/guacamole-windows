package config

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestNetworkDefaultsToNAT keeps every existing installation on user-mode
// networking after the upgrade.
func TestNetworkDefaultsToNAT(t *testing.T) {
	c := Default(t.TempDir())
	if c.NetworkModeValue() != NetworkNAT {
		t.Fatalf("default network mode = %q", c.NetworkModeValue())
	}
	if c.Bridged() {
		t.Fatal("a fresh configuration must not be bridged")
	}
	if !strings.Contains(c.NetworkSummary(), "NAT") {
		t.Fatalf("summary should name NAT: %q", c.NetworkSummary())
	}
	if c.DNSServers() != nil {
		t.Fatalf("no DNS by default, got %v", c.DNSServers())
	}
}

// TestBridgedStaticValidatesAddresses makes sure a typo cannot reach QEMU.
func TestBridgedStaticValidatesAddresses(t *testing.T) {
	base := func() *Config {
		c := Default(t.TempDir())
		c.VM.NetworkMode = NetworkBridged
		c.VM.TapAdapter = "GuacWin TAP"
		c.VM.IPMode = IPModeStatic
		c.VM.IPAddress = "192.168.1.50"
		c.VM.PrefixLength = 24
		c.VM.Gateway = "192.168.1.1"
		c.VM.DNS = "192.168.1.1, 8.8.8.8"
		return c
	}
	if err := base().Validate(); err != nil {
		t.Fatalf("valid bridged configuration refused: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"no adapter", func(c *Config) { c.VM.TapAdapter = "" }, "TAP"},
		{"bad ip", func(c *Config) { c.VM.IPAddress = "192.168.1.300" }, "静的 IP"},
		{"loopback ip", func(c *Config) { c.VM.IPAddress = "127.0.0.1" }, "静的 IP"},
		{"bad prefix", func(c *Config) { c.VM.PrefixLength = 40 }, "プレフィックス"},
		{"bad gateway", func(c *Config) { c.VM.Gateway = "gw.local" }, "ゲートウェイ"},
		{"bad dns", func(c *Config) { c.VM.DNS = "not-an-ip" }, "DNS"},
		{"bad mode", func(c *Config) { c.VM.NetworkMode = "bridge" }, "ネットワークモード"},
		{"bad ip mode", func(c *Config) { c.VM.IPMode = "auto" }, "IP の割り当て"},
	}
	for _, tc := range cases {
		c := base()
		tc.mutate(c)
		err := c.Validate()
		if err == nil {
			t.Fatalf("%s: expected an error", tc.name)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: error %q does not mention %q", tc.name, err, tc.want)
		}
	}
}

// TestNetworkSurvivesSaveAndLoad covers the guacwin.json round trip the
// installer and the console rely on.
func TestNetworkSurvivesSaveAndLoad(t *testing.T) {
	root := t.TempDir()
	c := Default(root)
	c.VM.NetworkMode = NetworkBridged
	c.VM.TapAdapter = "GuacWin TAP"
	c.VM.IPMode = IPModeStatic
	c.VM.IPAddress = "10.20.30.40"
	c.VM.Netmask = "255.255.0.0"
	c.VM.Gateway = "10.20.0.1"
	c.VM.DNS = "10.20.0.1,1.1.1.1"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.VM.PrefixLength != 16 {
		t.Fatalf("netmask must become a prefix, got %d", c.VM.PrefixLength)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Bridged() || loaded.VM.TapAdapter != "GuacWin TAP" {
		t.Fatalf("network mode lost: %+v", loaded.VM)
	}
	if loaded.StaticGuestAddress() != "10.20.30.40" {
		t.Fatalf("static address = %q", loaded.StaticGuestAddress())
	}
	if got := loaded.DNSServers(); len(got) != 2 || got[1] != "1.1.1.1" {
		t.Fatalf("DNS = %v", got)
	}
	if !strings.Contains(loaded.NetworkSummary(), "10.20.30.40/16") {
		t.Fatalf("summary = %q", loaded.NetworkSummary())
	}
}

// TestSSHSettingsDefaultsAndValidation covers the fixed password, indefinite
// lifetime and persist flag the user asked for.
func TestSSHSettingsDefaultsAndValidation(t *testing.T) {
	c := Default(t.TempDir())
	if c.SSH.PasswordMode != SSHPasswordRandom {
		t.Fatalf("default password mode = %q", c.SSH.PasswordMode)
	}
	if c.SSHDuration().Minutes() != 30 {
		t.Fatalf("default lifetime = %v", c.SSHDuration())
	}
	if c.FixedSSHPassword() != "" {
		t.Fatal("random mode must not expose a fixed password")
	}

	c.SSH.PasswordMode = SSHPasswordFixed
	c.SSH.FixedPassword = "short"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "8 文字") {
		t.Fatalf("a short fixed password must be refused, got %v", err)
	}
	c.SSH.FixedPassword = "Secret-Pass-1"
	if err := c.Validate(); err != nil {
		t.Fatalf("a valid fixed password refused: %v", err)
	}
	if c.FixedSSHPassword() != "Secret-Pass-1" {
		t.Fatalf("fixed password = %q", c.FixedSSHPassword())
	}

	c.SSH.LifetimeMinutes = 0
	if c.SSHDuration() != 0 {
		t.Fatalf("0 minutes must mean indefinite, got %v", c.SSHDuration())
	}
	c.SSH.LifetimeMinutes = -5
	if err := c.Validate(); err == nil {
		t.Fatal("a negative lifetime must be refused")
	}
}

// TestSSHSettingsRoundTrip keeps the fixed password and persist flag in
// guacwin.json, which is what makes them survive a restart.
func TestSSHSettingsRoundTrip(t *testing.T) {
	root := t.TempDir()
	c := Default(root)
	c.SSH = SSHConfig{PasswordMode: SSHPasswordFixed, FixedPassword: "Keep-Me-12345", LifetimeMinutes: 0, Persist: true}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := filepath.Abs(FilePath(root)); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.SSH.FixedPassword != "Keep-Me-12345" || !loaded.SSH.Persist {
		t.Fatalf("SSH settings lost: %+v", loaded.SSH)
	}
	if !loaded.SSH.Persist {
		t.Fatal("persist must survive the round trip")
	}
}
