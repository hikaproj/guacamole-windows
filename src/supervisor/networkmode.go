package supervisor

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"guacwin/src/config"
	"guacwin/src/vm"
)

// This file holds the parts of the supervisor that depend on how the appliance
// is attached to the network.
//
// In NAT mode (the default) QEMU user-mode networking forwards a host loopback
// port to the guest's guacd, so GuacWin talks to 127.0.0.1:<guacd port>.
// In bridged mode the appliance owns an address on the LAN through a TAP
// adapter, and guacd is reached at that address on its own port; there is no
// host forward.

// GuacdEndpoint is host:port where guacd answers for the running mode.
func (s *Supervisor) GuacdEndpoint() string {
	host, port := s.guacdEndpoint()
	if host == "" {
		return "(アドレス未確定)"
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// GuacdHostPort is the guacd endpoint as separate values, for callers that
// have to write it into guacamole.properties.
func (s *Supervisor) GuacdHostPort() (string, int) { return s.guacdEndpoint() }

func (s *Supervisor) guacdEndpoint() (string, int) {
	cfg := s.cfg
	if !cfg.VM.Enabled {
		return "127.0.0.1", cfg.VM.GuacdPort
	}
	if !cfg.Bridged() {
		return "127.0.0.1", cfg.VM.GuacdPort
	}
	host := cfg.StaticGuestAddress()
	if host == "" {
		s.mu.Lock()
		host = s.guestAddr
		s.mu.Unlock()
	}
	return host, config.GuacdGuestPort
}

// GuestAddress is the appliance's own address on the LAN, or empty when the
// appliance uses NAT (the guest is 10.0.2.15 inside QEMU's private network).
func (s *Supervisor) GuestAddress() string {
	if !s.cfg.Bridged() {
		return ""
	}
	host, _ := s.guacdEndpoint()
	return host
}

// SSHEndpoint is where a client on this PC connects for the temporary SSH
// server: the loopback forward in NAT mode, the appliance itself in bridged
// mode.
func (s *Supervisor) SSHEndpoint() (string, int) {
	cfg := s.cfg
	if !cfg.Bridged() {
		port := cfg.VM.SSHPort
		if port == 0 {
			port = config.DefaultSSHPort
		}
		return "127.0.0.1", port
	}
	host, _ := s.guacdEndpoint()
	return host, config.SSHGuestPort
}

// SSHEndpointString renders SSHEndpoint for the pages.
func (s *Supervisor) SSHEndpointString() string {
	host, port := s.SSHEndpoint()
	if host == "" {
		return "-"
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// resolveGuestAddress discovers the appliance address in bridged DHCP mode over
// the control channel. In every other mode there is nothing to discover.
func (s *Supervisor) resolveGuestAddress(timeout time.Duration) error {
	cfg := s.cfg
	if !cfg.Bridged() {
		return nil
	}
	if cfg.IPModeValue() == config.IPModeStatic {
		// Validate() already checked the address; log it so the dashboard shows
		// what the appliance was told to use.
		s.bus.Addf("[guacwin] アプライアンスの単独 IP: %s/%d ゲートウェイ %s",
			cfg.VM.IPAddress, cfg.VM.PrefixLength, orDash(cfg.VM.Gateway))
		return nil
	}
	s.bus.Addf("[guacwin] アプライアンスの DHCP アドレスを制御チャネルから取得しています")
	deadline := time.Now().Add(timeout)
	for {
		if p := s.guacdProc(); p != nil && !p.Running() {
			return fmt.Errorf("%w: %s", errProcessExited, exitDetail(p))
		}
		if addr, err := s.guestAddressFromControl(); err == nil && addr != "" {
			s.mu.Lock()
			s.guestAddr = addr
			s.mu.Unlock()
			s.bus.Addf("[guacwin] アプライアンスのアドレス: %s (DHCP)", addr)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("アプライアンスが DHCP のアドレスを取得できませんでした (%.0f 秒待機)。"+
				"ルーターの DHCP と TAP ブリッジを確認するか、静的 IP を設定してください", timeout.Seconds())
		}
		time.Sleep(1200 * time.Millisecond)
	}
}

// guestPortOpen asks the guest (over the control channel) whether a port on the
// appliance itself accepts a TCP connection. It separates "guacd never started"
// from "guacd runs but has no protocol plug-in" when the host-side handshake
// gets no answer.
func (s *Supervisor) guestPortOpen(port int) (bool, string) {
	s.mu.Lock()
	token := s.ctrlToken
	s.mu.Unlock()
	c, err := vm.DialControl(s.cfg, token, 2*time.Second)
	if err != nil {
		return false, err.Error()
	}
	defer c.Close()
	answer, err := c.Result(fmt.Sprintf("NETTEST 127.0.0.1 %d", port), 8*time.Second)
	if err != nil {
		return false, err.Error()
	}
	return strings.Contains(answer, "reachable"), answer
}

// guestAddressFromControl asks the guest for its network report and returns the
// first IPv4 address of the appliance's interface.
func (s *Supervisor) guestAddressFromControl() (string, error) {
	s.mu.Lock()
	token := s.ctrlToken
	s.mu.Unlock()
	c, err := vm.DialControl(s.cfg, token, 3*time.Second)
	if err != nil {
		return "", err
	}
	defer c.Close()
	report, err := c.Block("NET", 6*time.Second)
	if err != nil {
		return "", err
	}
	return firstIPv4(report), nil
}

// inetLine matches the "inet 192.168.1.50/24 brd ..." part of `ip -o addr`.
var inetLine = regexp.MustCompile(`\binet\s+([0-9]{1,3}(?:\.[0-9]{1,3}){3})/([0-9]{1,2})`)

// firstIPv4 returns the first non-loopback IPv4 address in a network report.
func firstIPv4(report string) string {
	for _, line := range strings.Split(report, "\n") {
		m := inetLine.FindStringSubmatch(line)
		if len(m) != 3 {
			continue
		}
		if strings.HasPrefix(m[1], "127.") {
			continue
		}
		return m[1]
	}
	return ""
}

func orDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "-"
	}
	return v
}
