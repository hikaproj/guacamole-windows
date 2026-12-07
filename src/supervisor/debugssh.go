package supervisor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"guacwin/src/config"
	"guacwin/src/guacxml"
	"guacwin/src/vm"
)

// debugConnectionName is the name of the Guacamole connection GuacWin adds while
// the temporary SSH is on. It is deliberately ASCII: Guacamole cannot show a
// connection whose name contains Japanese characters.
const debugConnectionName = "QEMU Debug SSH"

// DebugSSH is the public snapshot of the temporary SSH server inside the
// appliance. It is off (and dropbear is not running) unless the management
// console switches it on.
type DebugSSH struct {
	// Available reports that the control channel answered, so the toggle works.
	Available bool   `json:"available"`
	Active    bool   `json:"active"`
	User      string `json:"user"`
	Password  string `json:"password"`
	// Port is the loopback port this PC connects to; GuestPort is the port
	// dropbear listens on inside the appliance.
	Port      int    `json:"port"`
	GuestPort int    `json:"guestPort"`
	Host      string `json:"host"`
	// ExpiresAt is when the guest closes the SSH server on its own.
	ExpiresAt time.Time `json:"expiresAt"`
	Remaining int       `json:"remainingSeconds"`
	// Connection is the Guacamole connection entry added for this session.
	Connection string `json:"connection"`
	Detail     string `json:"detail"`
}

// control opens the appliance control channel with the current token.
func (s *Supervisor) control() (*vm.ControlClient, error) {
	if !s.cfg.VM.Enabled {
		return nil, errors.New("QEMU アプライアンスを使っていないため制御チャネルはありません")
	}
	s.mu.Lock()
	running := s.guacd != nil && s.guacd.state == Running
	token := s.ctrlToken
	s.mu.Unlock()
	if !running {
		return nil, errors.New("guacd (QEMU アプライアンス) が起動していません。先に起動してください")
	}
	return vm.DialControl(s.cfg, token, 3*time.Second)
}

// DebugSSHStatus returns the current state of the temporary SSH server.
func (s *Supervisor) DebugSSHStatus() DebugSSH {
	s.debugMu.Lock()
	st := s.debug
	s.debugMu.Unlock()
	if st.Active {
		remaining := int(time.Until(st.ExpiresAt).Seconds())
		if remaining < 0 {
			remaining = 0
		}
		st.Remaining = remaining
	}
	if st.User == "" {
		st.User = "root"
	}
	st.Host = "127.0.0.1"
	return st
}

// RefreshDebugSSHStatus asks the guest whether dropbear is running. It is used by
// the console so a TTL that expired inside the guest is reflected in the UI.
func (s *Supervisor) RefreshDebugSSHStatus() DebugSSH {
	c, err := s.control()
	if err != nil {
		s.debugMu.Lock()
		s.debug.Available = false
		if s.debug.Active {
			s.debug.Detail = "アプライアンスに接続できないため状態を確認できません"
		}
		st := s.debug
		s.debugMu.Unlock()
		return st
	}
	defer c.Close()
	answer, err := c.Result("SSH STATUS", 5*time.Second)
	s.debugMu.Lock()
	defer s.debugMu.Unlock()
	if err != nil {
		s.debug.Available = false
		s.debug.Detail = "制御チャネルの応答がありません: " + err.Error()
		return s.debug
	}
	s.debug.Available = true
	on := strings.EqualFold(strings.TrimSpace(answer), "on")
	if !on && s.debug.Active {
		s.debug.Active = false
		s.debug.Detail = "ゲスト側で停止しました (期限切れ、または再起動)"
		s.debug.Password = ""
	}
	if on && !s.debug.Active {
		s.debug.Active = true
		if s.debug.Detail == "" {
			s.debug.Detail = "ゲスト側で SSH が動作しています"
		}
	}
	return s.debug
}

// EnableDebugSSH switches the guest SSH server on with a fresh password and adds
// a Guacamole connection that points at it.
//
// The password is random, the listener is published on loopback only, and both
// GuacWin and the guest close the server when ttl elapses (or when the stack is
// stopped), so a forgotten toggle cannot stay open.
func (s *Supervisor) EnableDebugSSH(ttl time.Duration) (DebugSSH, error) {
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	if ttl > 8*time.Hour {
		ttl = 8 * time.Hour
	}
	c, err := s.control()
	if err != nil {
		return s.DebugSSHStatus(), err
	}
	defer c.Close()

	password := guacxml.RandomPassword()
	// The guest may have to install dropbear first when an older prebuilt
	// appliance is in use, so the answer can take a while.
	answer, err := c.Result(fmt.Sprintf("SSH ON root %s %d", password, int(ttl.Seconds())), 120*time.Second)
	if err != nil {
		return s.DebugSSHStatus(), fmt.Errorf("ゲストの SSH を開始できません: %w", err)
	}
	port := config.SSHGuestPort
	if fields := strings.Fields(answer); len(fields) > 0 {
		if n, convErr := parseInt(fields[0]); convErr == nil && n > 0 {
			port = n
		}
	}
	s.bus.Addf("[guacwin] QEMU 内の一時 SSH を有効にしました (root@127.0.0.1:%d, %s で自動停止)", s.cfg.VM.SSHPort, ttl)

	name, addErr := s.addDebugConnection(password, port)
	if addErr != nil {
		s.bus.Addf("[guacwin] Guacamole 接続の追加に失敗しました: %v", addErr)
	}

	s.debugMu.Lock()
	s.debug = DebugSSH{
		Available:  true,
		Active:     true,
		User:       "root",
		Password:   password,
		Port:       s.cfg.VM.SSHPort,
		GuestPort:  port,
		Host:       "127.0.0.1",
		ExpiresAt:  time.Now().Add(ttl),
		Remaining:  int(ttl.Seconds()),
		Connection: name,
		Detail:     "ゲスト側で dropbear が動作しています",
	}
	if s.debugTimer != nil {
		s.debugTimer.Stop()
	}
	s.debugTimer = time.AfterFunc(ttl, func() {
		if err := s.DisableDebugSSH(); err != nil {
			s.bus.Addf("[guacwin] 一時 SSH の自動停止に失敗しました: %v", err)
		} else {
			s.bus.Addf("[guacwin] 一時 SSH を期限切れで停止しました")
		}
	})
	st := s.debug
	s.debugMu.Unlock()

	if addErr != nil {
		st.Detail = "SSH は有効ですが、Guacamole 接続を追加できませんでした: " + addErr.Error()
	}
	return st, nil
}

// DisableDebugSSH switches the guest SSH server off and removes the Guacamole
// connection again.
func (s *Supervisor) DisableDebugSSH() error {
	var firstErr error
	if c, err := s.control(); err == nil {
		if _, err := c.Result("SSH OFF", 10*time.Second); err != nil {
			firstErr = fmt.Errorf("ゲストの SSH を停止できません: %w", err)
		}
		c.Close()
	} else if s.debugActive() {
		firstErr = err
	}
	if err := s.removeDebugConnection(); err != nil && firstErr == nil {
		firstErr = err
	}
	s.debugMu.Lock()
	if s.debugTimer != nil {
		s.debugTimer.Stop()
		s.debugTimer = nil
	}
	s.debug.Active = false
	s.debug.Password = ""
	s.debug.Connection = ""
	s.debug.ExpiresAt = time.Time{}
	s.debug.Remaining = 0
	if firstErr == nil {
		s.debug.Detail = "停止しています"
	} else {
		s.debug.Detail = firstErr.Error()
	}
	s.debugMu.Unlock()
	if firstErr == nil {
		s.bus.Addf("[guacwin] QEMU 内の一時 SSH を無効にしました")
	}
	return firstErr
}

func (s *Supervisor) debugActive() bool {
	s.debugMu.Lock()
	defer s.debugMu.Unlock()
	return s.debug.Active
}

// CleanupDebugSSH removes a temporary SSH connection left behind by an earlier
// run (for example after GuacWin was killed while the SSH was on).
func (s *Supervisor) CleanupDebugSSH() {
	if err := s.removeDebugConnection(); err == nil {
		return
	}
}

// addDebugConnection writes the Guacamole connection that reaches the guest's
// SSH server. guacd runs inside the appliance, so the host there is 127.0.0.1
// (not 10.0.2.2, which would be this Windows PC).
func (s *Supervisor) addDebugConnection(password string, port int) (string, error) {
	path := s.cfg.UserMappingPath()
	m, err := guacxml.Load(path)
	if err != nil {
		return "", err
	}
	user := m.PrimaryUser()
	if user == nil {
		return "", errors.New("user-mapping.xml にアカウントがありません")
	}
	name := debugConnectionName
	for i := 2; user.ConnectionNameTaken(name, -1); i++ {
		name = fmt.Sprintf("%s %d", debugConnectionName, i)
	}
	conn := guacxml.Connection{Name: name, Protocol: "ssh"}
	conn.Set("hostname", "127.0.0.1")
	conn.Set("port", fmt.Sprintf("%d", port))
	conn.Set("username", "root")
	conn.Set("password", password)
	conn.Set("color-scheme", "green-black")
	conn.Sanitise()
	if err := conn.Validate(); err != nil {
		return "", err
	}
	user.Connections = append(user.Connections, conn)
	if err := m.Save(path); err != nil {
		return "", err
	}
	s.bus.Addf("[guacwin] Guacamole に接続 %q を追加しました (ログインし直すと表示されます)", name)
	return name, nil
}

// isDebugConnection recognises the entry GuacWin writes for the temporary SSH:
// an SSH connection to the guest itself with one of the names this feature uses.
// The host check keeps a user connection that merely shares the name alive.
func isDebugConnection(c guacxml.Connection) bool {
	name := strings.TrimSpace(c.Name)
	if name != debugConnectionName && !strings.HasPrefix(name, debugConnectionName+" ") {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(c.Protocol), "ssh") {
		return false
	}
	host := strings.Trim(strings.TrimSpace(c.Get("hostname")), "[]")
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}

// removeDebugConnection drops every connection GuacWin added for the temporary
// SSH, leaving the user's own connections untouched.
func (s *Supervisor) removeDebugConnection() error {
	path := s.cfg.UserMappingPath()
	m, err := guacxml.Load(path)
	if err != nil {
		return err
	}
	changed := false
	for i := range m.Users {
		kept := m.Users[i].Connections[:0]
		for _, c := range m.Users[i].Connections {
			if isDebugConnection(c) {
				changed = true
				continue
			}
			kept = append(kept, c)
		}
		m.Users[i].Connections = kept
	}
	if !changed {
		return nil
	}
	if err := m.Save(path); err != nil {
		return err
	}
	s.bus.Addf("[guacwin] Guacamole から一時 SSH の接続を削除しました")
	return nil
}

// NetworkReport returns the guest's own view of the network: interfaces,
// addresses, routes, DNS and whether the temporary SSH is on. It goes over the
// serial control channel, so it also works when the guest has no network.
func (s *Supervisor) NetworkReport(ctx context.Context) (string, error) {
	c, err := s.control()
	if err != nil {
		return "", err
	}
	defer c.Close()
	return c.Block("NET", 8*time.Second)
}

// TestTarget asks the guest to open a TCP connection to host:port, which is what
// guacd does when a Guacamole connection starts. The answer shows whether the
// appliance (not this PC) can reach the target.
func (s *Supervisor) TestTarget(ctx context.Context, host string, port int) (string, error) {
	c, err := s.control()
	if err != nil {
		return "", err
	}
	defer c.Close()
	answer, err := c.Result(fmt.Sprintf("NETTEST %s %d", host, port), 12*time.Second)
	if err != nil {
		var ctlErr vm.ControlError
		if errors.As(err, &ctlErr) {
			return strings.TrimSpace(ctlErr.Message), nil
		}
		return "", err
	}
	return answer, nil
}

// PingFromGuest pings host from inside the appliance.
func (s *Supervisor) PingFromGuest(ctx context.Context, host string) (string, error) {
	c, err := s.control()
	if err != nil {
		return "", err
	}
	defer c.Close()
	answer, err := c.Result("PINGHOST "+host, 12*time.Second)
	if err != nil {
		var ctlErr vm.ControlError
		if errors.As(err, &ctlErr) {
			return strings.TrimSpace(ctlErr.Message), nil
		}
		return "", err
	}
	return answer, nil
}

func parseInt(v string) (int, error) {
	var n int
	_, err := fmt.Sscanf(strings.TrimSpace(v), "%d", &n)
	return n, err
}

// orUnknownVersion keeps log lines readable when an older appliance did not
// record its version.
func orUnknownVersion(v string) string {
	if strings.TrimSpace(v) == "" {
		return "unknown"
	}
	return v
}

// portBindable reports whether GuacWin can bind a loopback port. A plain
// connect probe is not enough: a port that is bound but not accepting would look
// free here and QEMU would still fail to start.
func portBindable(port int) bool {
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

// ephemeralPort asks the kernel for a free loopback port.
func ephemeralPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

// ensureDebugPorts keeps the appliance startable when a loopback port it wants
// is already in use. QEMU exits when a serial chardev or a host forward cannot
// bind, which would take the whole stack down, so the debug ports move to the
// next free number and the console follows them.
func (s *Supervisor) ensureDebugPorts() {
	cfg := s.cfg
	if cfg.VM.SSHPort == 0 {
		cfg.VM.SSHPort = config.DefaultSSHPort
	}
	if cfg.VM.ControlPort == 0 {
		cfg.VM.ControlPort = config.DefaultControlPort
	}
	used := map[int]bool{}
	for _, item := range []struct {
		name string
		port *int
	}{
		{"デバッグ SSH", &cfg.VM.SSHPort},
		{"制御チャネル", &cfg.VM.ControlPort},
	} {
		base := *item.port
		if portBindable(base) && !used[base] {
			used[base] = true
			continue
		}
		moved := 0
		for candidate := base + 1; candidate <= base+20 && candidate < 65535; candidate++ {
			if used[candidate] {
				continue
			}
			if portBindable(candidate) {
				*item.port = candidate
				used[candidate] = true
				moved = candidate
				break
			}
		}
		if moved == 0 {
			if free, err := ephemeralPort(); err == nil {
				*item.port = free
				moved = free
			}
		}
		if moved != 0 {
			s.bus.Addf("[guacwin] %s のポート %d は使用中のため %d で開きます", item.name, base, moved)
		} else {
			s.bus.Addf("[guacwin] %s のポート %d が使用中で、代わりの空きポートも見つかりませんでした", item.name, base)
		}
	}
}
