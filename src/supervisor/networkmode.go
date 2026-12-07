package supervisor

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"guacwin/src/config"
	"guacwin/src/tomcat"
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
//
// The address itself is never taken from the configuration when the guest can
// tell us what it currently holds. A DHCP lease renews, a static address may be
// wrong because somebody edited the router, and 10.0.2.15 in NAT is an internal
// detail of QEMU user-mode networking. The control channel asks the guest for
// `ip addr` / `ip route` / /etc/resolv.conf and every page shows that answer.

// NetworkState is the appliance's network configuration as the guest itself
// reports it over the control channel.
type NetworkState struct {
	// Address is the IPv4 address the guest currently holds (for example
	// 192.168.1.50 or 10.0.2.15). Empty until the guest has answered.
	Address string `json:"address"`
	// Prefix is the prefix length of that address (24 for 255.255.255.0).
	Prefix int `json:"prefix"`
	// Gateway is the default route the guest actually uses.
	Gateway string `json:"gateway"`
	// DNS lists the name servers in the guest's /etc/resolv.conf.
	DNS []string `json:"dns"`
	// Interface is the guest interface name (eth0, ...).
	Interface string `json:"interface"`
	// Mode is what the guest was told to use: nat, dhcp or static.
	Mode string `json:"mode"`
	// SSH reports whether the guest's dropbear is running.
	SSH bool `json:"ssh"`
	// Source is "guest" when the values came from the appliance, "config" when
	// they are only the configured fallback, or empty before anything was read.
	Source string `json:"source"`
	// Updated is when the values were read from the guest.
	Updated time.Time `json:"updated"`
	// Error is the last problem reading the state; the previous values are kept
	// so a page does not go blank because one query timed out.
	Error string `json:"error,omitempty"`
}

// CIDR renders the address with its prefix length ("192.168.1.50/24").
func (n NetworkState) CIDR() string {
	if n.Address == "" {
		return ""
	}
	if n.Prefix > 0 {
		return fmt.Sprintf("%s/%d", n.Address, n.Prefix)
	}
	return n.Address
}

// DNSList renders the name servers for a page.
func (n NetworkState) DNSList() string {
	if len(n.DNS) == 0 {
		return ""
	}
	return strings.Join(n.DNS, ", ")
}

// Known reports whether the guest has answered at least once.
func (n NetworkState) Known() bool {
	return n.Address != ""
}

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

// guestHost is the address a client on this PC (or guacd itself) uses to reach
// the appliance: loopback in NAT mode, the address the guest currently holds in
// bridged mode. Only when the guest has not answered yet does it fall back to
// the configured static address, so a stack can still start.
func (s *Supervisor) guestHost() string {
	cfg := s.cfg
	if !cfg.VM.Enabled || !cfg.Bridged() {
		return "127.0.0.1"
	}
	if st := s.networkState(); st.Address != "" {
		return st.Address
	}
	return cfg.StaticGuestAddress()
}

func (s *Supervisor) guacdEndpoint() (string, int) {
	cfg := s.cfg
	if !cfg.VM.Enabled || !cfg.Bridged() {
		return "127.0.0.1", cfg.VM.GuacdPort
	}
	return s.guestHost(), config.GuacdGuestPort
}

// GuestAddress is the appliance's own IPv4 address as the guest reports it.
// In NAT mode that is the internal 10.0.2.15; in bridged mode the LAN address.
// When the guest has not answered yet, a configured static address is returned
// so the pages have something to show; use NetworkState for the raw state.
func (s *Supervisor) GuestAddress() string {
	if st := s.networkState(); st.Address != "" {
		return st.Address
	}
	if s.cfg.Bridged() {
		return s.cfg.StaticGuestAddress()
	}
	return ""
}

// NetworkState returns the last network report of the appliance. It is empty
// until the guest has answered: a configured address is not shown as the
// current one.
func (s *Supervisor) NetworkState() NetworkState {
	return s.networkState()
}

func (s *Supervisor) networkState() NetworkState {
	s.netMu.Lock()
	defer s.netMu.Unlock()
	st := s.netState
	if len(st.DNS) > 0 {
		st.DNS = append([]string(nil), st.DNS...)
	}
	return st
}

// SSHEndpoint is where a client on this PC connects for the temporary SSH
// server: the loopback forward in NAT mode, the appliance itself in bridged
// mode. The address is the one the guest currently holds, not the configured
// one.
func (s *Supervisor) SSHEndpoint() (string, int) {
	cfg := s.cfg
	if !cfg.Bridged() {
		port := cfg.VM.SSHPort
		if port == 0 {
			port = config.DefaultSSHPort
		}
		return "127.0.0.1", port
	}
	return s.guestHost(), config.SSHGuestPort
}

// SSHEndpointString renders SSHEndpoint for the pages.
func (s *Supervisor) SSHEndpointString() string {
	host, port := s.SSHEndpoint()
	if host == "" {
		return "-"
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// RefreshNetworkState asks the guest for its network report and stores it. It
// is safe to call from the console, the background watcher and the start
// sequence at the same time: the control channel is serialised.
func (s *Supervisor) RefreshNetworkState(timeout time.Duration) NetworkState {
	if !s.cfg.VM.Enabled || !s.guacdRunning() {
		return s.NetworkState()
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	report, err := s.networkReport(timeout)
	if err != nil {
		s.netMu.Lock()
		s.netState.Error = err.Error()
		s.netMu.Unlock()
		return s.NetworkState()
	}
	return s.storeNetworkState(report)
}

// RefreshNetworkStateIfStale refreshes at most once per minAge, so the two
// second page poll does not flood the serial channel while still keeping the
// address current.
func (s *Supervisor) RefreshNetworkStateIfStale(minAge time.Duration) NetworkState {
	st := s.networkState()
	if st.Address != "" && !st.Updated.IsZero() && time.Since(st.Updated) < minAge {
		return s.NetworkState()
	}
	return s.RefreshNetworkState(4 * time.Second)
}

// RefreshNetworkStateAsync starts a refresh in the background when the stored
// state is older than minAge. The status endpoint uses it so its answer stays
// fast (a probe from the tray has a two second timeout) while the address still
// follows the guest.
func (s *Supervisor) RefreshNetworkStateAsync(minAge time.Duration) {
	if !s.cfg.VM.Enabled || !s.guacdRunning() {
		return
	}
	s.netMu.Lock()
	if s.netRefreshing {
		s.netMu.Unlock()
		return
	}
	st := s.netState
	if st.Address != "" && !st.Updated.IsZero() && time.Since(st.Updated) < minAge {
		s.netMu.Unlock()
		return
	}
	s.netRefreshing = true
	s.netMu.Unlock()

	go func() {
		defer func() {
			s.netMu.Lock()
			s.netRefreshing = false
			s.netMu.Unlock()
		}()
		s.RefreshNetworkState(4 * time.Second)
	}()
}

// networkReport reads the NET block from the appliance over the control
// channel.
func (s *Supervisor) networkReport(timeout time.Duration) (string, error) {
	var report string
	err := s.withControl(timeout, func(c *vm.ControlClient) error {
		out, err := c.Block("NET", timeout)
		report = out
		return err
	})
	return report, err
}

// storeNetworkState parses a NET report, keeps it and reacts to an address
// change: Guacamole reads guacd's address from guacamole.properties at start,
// so a changed address is written there and a restart is reported.
func (s *Supervisor) storeNetworkState(report string) NetworkState {
	st := parseNetReport(report)
	st.Source = "guest"
	st.Updated = time.Now()
	st.Error = ""

	s.netMu.Lock()
	prev := s.netState
	s.netState = st
	s.netMu.Unlock()

	if prev.Address != "" && prev.Address != st.Address {
		s.bus.Addf("[guacwin] アプライアンスの IP が %s から %s に変わりました", prev.Address, st.Address)
		if s.cfg.Bridged() {
			host, port := s.guacdEndpoint()
			changed, warning := tomcat.SyncGuacdEndpoint(s.cfg, host, port)
			if warning != "" {
				s.bus.Addf("[guacwin] 警告: %s", warning)
			}
			if changed {
				s.bus.Addf("[guacwin] guacamole.properties の guacd 接続先を %s:%d に更新しました。反映にはスタックの再起動が必要です", host, port)
			}
		}
	}
	if st.Address != "" && prev.Address == "" {
		s.bus.Addf("[guacwin] アプライアンスの現在の IP: %s (ゲートウェイ %s / DNS %s)",
			st.CIDR(), orDash(st.Gateway), orDash(st.DNSList()))
	}
	return s.NetworkState()
}

// startNetworkWatch refreshes the guest address every ten seconds while the
// appliance runs. A DHCP lease that renews, or a cable moved to another
// network, therefore becomes visible without restarting the stack.
func (s *Supervisor) startNetworkWatch() {
	s.mu.Lock()
	if s.netWatchStop != nil {
		close(s.netWatchStop)
		s.netWatchStop = nil
	}
	stop := make(chan struct{})
	s.netWatchStop = stop
	s.mu.Unlock()

	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				s.RefreshNetworkState(4 * time.Second)
			}
		}
	}()
}

// stopNetworkWatch ends the background refresh.
func (s *Supervisor) stopNetworkWatch() {
	s.mu.Lock()
	if s.netWatchStop != nil {
		close(s.netWatchStop)
		s.netWatchStop = nil
	}
	s.mu.Unlock()
}

// guacdRunning reports whether the appliance process is alive, which is what
// the control channel needs. The component may still be "starting": the guest
// answers the serial channel long before guacd accepts a connection, and the
// address is read in exactly that window.
func (s *Supervisor) guacdRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.guacd != nil && s.guacd.proc != nil && s.guacd.proc.Running()
}

// resolveGuestAddress fills the network state before the stack starts Tomcat.
// In bridged mode the guest's own answer is what counts: a static address is
// verified against it and a DHCP address is waited for. In NAT mode the query
// only feeds the display (10.0.2.15) and a failure is not fatal.
func (s *Supervisor) resolveGuestAddress(timeout time.Duration) error {
	cfg := s.cfg
	if !cfg.Bridged() {
		// The address is only for display in NAT mode (guacd is reached on
		// loopback), so a start never waits for it. QEMU binds its serial
		// socket about ten seconds into loading the 27 MB initramfs, and the
		// background watcher and the page poll read the address as soon as it
		// answers.
		if st := s.RefreshNetworkState(5 * time.Second); st.Address != "" {
			s.bus.Addf("[guacwin] アプライアンスの現在の IP: %s (NAT)", st.CIDR())
		} else {
			s.bus.Addf("[guacwin] 現在の VM IP は起動後に取得します")
		}
		return nil
	}
	if cfg.IPModeValue() == config.IPModeStatic {
		s.bus.Addf("[guacwin] 単独 IP (静的) の設定: %s/%d ゲートウェイ %s",
			cfg.VM.IPAddress, cfg.VM.PrefixLength, orDash(cfg.VM.Gateway))
		// A static address is known in advance, so the guest's answer is a
		// check rather than a wait. A minute is enough for the init to run; a
		// longer wait would only delay a start whose control channel is dead.
		if timeout > 60*time.Second {
			timeout = 60 * time.Second
		}
	} else {
		s.bus.Addf("[guacwin] アプライアンスの DHCP アドレスを制御チャネルから取得しています")
	}
	deadline := time.Now().Add(timeout)
	for {
		if p := s.guacdProc(); p != nil && !p.Running() {
			return fmt.Errorf("%w: %s", errProcessExited, exitDetail(p))
		}
		if st := s.RefreshNetworkState(6 * time.Second); st.Address != "" {
			if cfg.IPModeValue() == config.IPModeStatic && !strings.EqualFold(st.Address, cfg.VM.IPAddress) {
				s.bus.Addf("[guacwin] 警告: 設定した静的 IP %s と、アプライアンスが実際に持っている IP %s が一致しません。実際の IP を使用します",
					cfg.VM.IPAddress, st.Address)
			}
			s.bus.Addf("[guacwin] アプライアンスのアドレス: %s (%s, ゲートウェイ %s)",
				st.CIDR(), ipModeLabel(cfg.IPModeValue()), orDash(st.Gateway))
			return nil
		}
		if time.Now().After(deadline) {
			if cfg.IPModeValue() == config.IPModeStatic {
				s.bus.Addf("[guacwin] 警告: アプライアンスから IP を取得できませんでした。設定値 %s で続行します",
					orDash(cfg.StaticGuestAddress()))
				return nil
			}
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
	var answer string
	err := s.withControl(2*time.Second, func(c *vm.ControlClient) error {
		out, err := c.Result(fmt.Sprintf("NETTEST 127.0.0.1 %d", port), 8*time.Second)
		answer = out
		return err
	})
	if err != nil {
		return false, err.Error()
	}
	return strings.Contains(answer, "reachable"), answer
}

// inetLine matches the "inet 192.168.1.50/24 brd ..." part of `ip -o addr`.
var inetLine = regexp.MustCompile(`\binet\s+([0-9]{1,3}(?:\.[0-9]{1,3}){3})/([0-9]{1,2})`)

// addrInterface matches the "2: eth0    inet ..." prefix of `ip -o addr`.
var addrInterface = regexp.MustCompile(`^[0-9]+:\s+([^:\s]+)`)

// parseNetReport turns the appliance's NET block into a NetworkState. The
// report is what the guest printed for `ip -o addr`, `ip route` and
// /etc/resolv.conf, so it already reflects a renewed DHCP lease or a changed
// static address.
func parseNetReport(report string) NetworkState {
	st := NetworkState{}
	var candidates []NetworkState
	inDNS := false
	for _, raw := range strings.Split(report, "\n") {
		line := strings.TrimSpace(raw)
		switch line {
		case "":
			continue
		case "NET-BEGIN", "NET-END", "route:":
			inDNS = false
			continue
		case "dns:":
			inDNS = true
			continue
		}
		if strings.HasPrefix(line, "iface=") {
			st.Interface = strings.TrimSpace(strings.TrimPrefix(line, "iface="))
			continue
		}
		if strings.HasPrefix(line, "mode=") {
			st.Mode = strings.TrimSpace(strings.TrimPrefix(line, "mode="))
			continue
		}
		if strings.HasPrefix(line, "ssh=") {
			st.SSH = strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(line, "ssh=")), "on")
			continue
		}
		if inDNS {
			if server, ok := strings.CutPrefix(line, "nameserver "); ok {
				if server = strings.TrimSpace(server); server != "" {
					st.DNS = append(st.DNS, server)
				}
			}
			continue
		}
		if strings.HasPrefix(line, "default via ") {
			rest := strings.TrimSpace(strings.TrimPrefix(line, "default via "))
			if gw, _, found := strings.Cut(rest, " "); found {
				st.Gateway = strings.TrimSpace(gw)
			} else {
				st.Gateway = rest
			}
			continue
		}
		m := inetLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if strings.HasPrefix(m[1], "127.") || strings.HasPrefix(m[1], "169.254.") {
			continue
		}
		prefix, _ := strconv.Atoi(m[2])
		candidate := NetworkState{Address: m[1], Prefix: prefix}
		if im := addrInterface.FindStringSubmatch(line); im != nil {
			candidate.Interface = im[1]
		}
		candidates = append(candidates, candidate)
	}
	// Prefer the address on the interface the guest named; otherwise take the
	// first non-loopback one (the report prints the main interface before lo).
	for _, candidate := range candidates {
		if st.Interface != "" && candidate.Interface == st.Interface {
			st.Address = candidate.Address
			st.Prefix = candidate.Prefix
			break
		}
	}
	if st.Address == "" && len(candidates) > 0 {
		st.Address = candidates[0].Address
		st.Prefix = candidates[0].Prefix
		if st.Interface == "" {
			st.Interface = candidates[0].Interface
		}
	}
	return st
}

// firstIPv4 returns the first non-loopback IPv4 address in a network report.
// It is kept for callers and tests that only need the address.
func firstIPv4(report string) string { return parseNetReport(report).Address }

func ipModeLabel(mode string) string {
	if mode == config.IPModeStatic {
		return "静的"
	}
	return "DHCP"
}

func orDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "-"
	}
	return v
}
