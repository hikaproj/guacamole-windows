package supervisor

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"guacwin/src/config"
	"guacwin/src/platform"
)

// probeProtocols are the protocols the appliance is expected to carry. Alpine
// splits guacd's protocol plug-ins into separate packages, so a "select" for a
// protocol that is not installed gets no answer at all (guacd logs a warning and
// closes). Trying each one tells "guacd is not running" apart from "this one
// plug-in is missing", and the first "args" reply proves the real guacd is
// reading the protocol.
var probeProtocols = []string{"rdp", "ssh", "vnc"}

// errGuacdSilent means the TCP connection was accepted but no guacd answered.
var errGuacdSilent = errors.New("接続は受け付けたが guacd が応答しません")

// probeGuacd opens addr and speaks the first line of the Guacamole protocol.
//
// A plain TCP connect is not evidence that guacd works: QEMU's host forwarding
// accepts the connection as soon as QEMU starts, even while the guest is still
// installing guacamole-server or has no working network. The old check declared
// "guacd が応答しました" on that empty acceptance, Tomcat started, and every
// Guacamole connection then failed - which is exactly the "still cannot
// connect" report this version fixes.
func probeGuacd(addr string, proto string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	if proto == "" {
		proto = "ssh"
	}
	instruction := fmt.Sprintf("%d.select,%d.%s;", len("select"), len(proto), proto)
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if _, err := conn.Write([]byte(instruction)); err != nil {
		return err
	}
	buf := make([]byte, 1024)
	n, err := conn.Read(buf)
	if err != nil {
		return fmt.Errorf("%w (%v)", errGuacdSilent, err)
	}
	reply := strings.TrimSpace(string(buf[:n]))
	if strings.HasPrefix(reply, "4.args") || strings.HasPrefix(reply, "5.error") {
		return nil
	}
	if reply == "" {
		return errGuacdSilent
	}
	return fmt.Errorf("guacd ではない応答が返りました: %q", truncate(reply, 80))
}

// probeTimeout is how long one protocol may take to answer. guacd answers in
// milliseconds on a machine with WHPX; under TCG in a container the guest can
// take about four seconds to hand the first byte back, and a too-short timeout
// made GuacWin report "no answer" for a working guacd.
const probeTimeout = 8 * time.Second

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// probeGuacdAny tries every expected protocol and returns the one that answered.
func probeGuacdAny(addr string, timeout time.Duration) (string, error) {
	var lastErr error
	for _, proto := range probeProtocols {
		if err := probeGuacd(addr, proto, timeout); err == nil {
			return proto, nil
		} else {
			lastErr = fmt.Errorf("%s: %w", proto, err)
		}
	}
	return "", lastErr
}

// waitGuacd waits until the appliance answers the Guacamole handshake on addr.
// The supervised QEMU process must stay alive; if it exits, the wait fails at
// once with the real reason instead of waiting out the timeout.
func (s *Supervisor) waitGuacd(addr string, timeout time.Duration, p *platform.Process) error {
	deadline := time.Now().Add(timeout)
	last := ""
	announced := false
	for {
		if p != nil && !p.Running() {
			return fmt.Errorf("%w: %s", errProcessExited, exitDetail(p))
		}
		proto, err := probeGuacdAny(addr, probeTimeout)
		if err == nil {
			if proto != "rdp" {
				// Nothing is wrong; note which plug-in answered so the log shows
				// what the appliance can actually do.
				s.bus.Addf("[guacwin] guacd の応答を確認しました (protocol=%s)", proto)
			}
			return nil
		}
		last = err.Error()
		// The guest installs guacamole-server on its first boot, which takes a
		// while on TCG. Say so once instead of looking stuck.
		if !announced && strings.Contains(last, "refused") {
			announced = true
		}
		if time.Now().After(deadline) {
			if ok, _ := s.guestPortOpen(config.GuacdGuestPort); ok {
				return fmt.Errorf("guacd は %s で待ち受けていますが、プロトコル (RDP/SSH/VNC) のプラグインが読み込まれておらず接続に応答しません。"+
					"アプライアンスを更新してください (`guacwin vm prepare --force`、または管理コンソールの「アプライアンスを取得・再作成」)", addr)
			}
			return fmt.Errorf("guacd が %s で Guacamole の接続に応答しません (%.0f 秒待機): %s",
				addr, timeout.Seconds(), last)
		}
		time.Sleep(700 * time.Millisecond)
	}
}

// GuacdProbe is the dashboard view of the last answer test.
type GuacdProbe struct {
	OK      bool      `json:"ok"`
	Address string    `json:"address"`
	Detail  string    `json:"detail"`
	At      time.Time `json:"at"`
}

// ProbeGuacdNow tests the guacd endpoint from this PC and records the result so
// the dashboard can show it without running a command.
func (s *Supervisor) ProbeGuacdNow() GuacdProbe {
	addr := s.GuacdEndpoint()
	proto, err := probeGuacdAny(addr, probeTimeout)
	result := GuacdProbe{OK: err == nil, Address: addr, At: time.Now()}
	if err != nil {
		result.Detail = err.Error()
		if ok, _ := s.guestPortOpen(config.GuacdGuestPort); ok {
			result.Detail = "guacd は待ち受けていますが、プロトコル (RDP/SSH/VNC) のプラグインが読み込まれていません。" +
				"アプライアンスを更新してください (`guacwin vm prepare --force`)"
		}
	} else {
		result.Detail = "Guacamole の接続を受け付けています (protocol=" + proto + ")"
	}
	s.mu.Lock()
	s.probe = result
	s.mu.Unlock()
	return result
}

// LastGuacdProbe returns the most recent answer test of this run.
func (s *Supervisor) LastGuacdProbe() GuacdProbe {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.probe
}
